package updater

import (
	"fmt"
	"path"
	"strings"
)

func validateCoreArchiveInventory(asset CoreAsset) error {
	if asset.ArchiveFormat != "zip" {
		return fmt.Errorf("only explicitly declared zip archives are supported")
	}
	if len(asset.Files) == 0 || len(asset.Files) > MaxCoreArchiveFiles {
		return fmt.Errorf("archive file inventory count is invalid")
	}
	seen := make(map[string]struct{}, len(asset.Files))
	seenComponents := make(map[string]string, len(asset.Files)*2)
	var total int64
	entryPointFound := false
	for _, file := range asset.Files {
		if !validArchiveMemberPath(file.Path) {
			return fmt.Errorf("unsafe archive member path %q", file.Path)
		}
		folded := strings.ToLower(file.Path)
		if _, ok := seen[folded]; ok {
			return fmt.Errorf("duplicate or case-colliding archive member %q", file.Path)
		}
		seen[folded] = struct{}{}
		parts := strings.Split(file.Path,"/")
		for i:=range parts {
			prefix := strings.Join(parts[:i+1],"/")
			key := strings.ToLower(prefix)
			if previous,exists:=seenComponents[key]; exists && previous != prefix {
				return fmt.Errorf("case-colliding archive path component %q and %q",previous,prefix)
			}
			seenComponents[key] = prefix
		}
		if file.Size <= 0 || file.Size > MaxCoreExpandedBytes || !validSHA256Hex(file.SHA256) {
			return fmt.Errorf("invalid size or digest for archive member %q", file.Path)
		}
		if total > MaxCoreExpandedBytes-file.Size {
			return fmt.Errorf("expanded archive size exceeds limit")
		}
		total += file.Size
		if file.Path == asset.EntryPoint {
			entryPointFound = true
		}
	}
	for member := range seen {
		parts := strings.Split(member,"/")
		for i:=1;i<len(parts);i++ {
			parent := strings.Join(parts[:i],"/")
			if _,exists:=seen[parent]; exists {
				return fmt.Errorf("archive file/directory path collision at %q",parent)
			}
		}
	}
	if !validArchiveMemberPath(asset.EntryPoint) || !strings.HasSuffix(strings.ToLower(asset.EntryPoint), ".exe") || !entryPointFound {
		return fmt.Errorf("archive entry point is not in the signed file inventory")
	}
	return nil
}

// validArchiveMemberPath accepts only normalized relative slash-separated paths.
// It deliberately rejects Windows drive/UNC syntax and alternate separators.
func validArchiveMemberPath(name string) bool {
	if name == "" || len(name) > 240 || strings.ContainsAny(name, `\\:`) || strings.HasPrefix(name, "/") {
		return false
	}
	if path.Clean(name) != name || name == "." || strings.HasPrefix(name, "../") {
		return false
	}
	parts := strings.Split(name, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.HasSuffix(part, ".") {
			return false
		}
		device := strings.ToUpper(strings.SplitN(part,".",2)[0])
		if device=="CON" || device=="PRN" || device=="AUX" || device=="NUL" ||
			(device>= "COM1" && device <= "COM9") || (device >= "LPT1" && device <= "LPT9") {
			return false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') &&
				!(r >= '0' && r <= '9') && r != '.' && r != '_' && r != '-' {
				return false
			}
		}
	}
	return true
}
