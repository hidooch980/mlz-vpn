//go:build windows

package cores

import (
	"encoding/csv"
	"fmt"
	"os/exec"
	"strings"
)

// protectSecretPath removes inherited ACLs and grants full access only to the
// current process identity and LocalSystem. It fails closed if Windows ACL
// tools cannot identify the current SID or apply the DACL.
func protectSecretPath(path string, directory bool) error {
	out, err := exec.Command("whoami.exe", "/user", "/fo", "csv", "/nh").Output()
	if err != nil { return fmt.Errorf("resolve current Windows SID: %w", err) }
	row, err := csv.NewReader(strings.NewReader(strings.TrimSpace(string(out)))).Read()
	if err != nil || len(row) < 2 { return fmt.Errorf("parse current Windows SID") }
	sid := strings.TrimSpace(row[len(row)-1])
	if !strings.HasPrefix(sid, "S-1-") { return fmt.Errorf("whoami returned an invalid Windows SID") }
	userGrant := "*" + sid + ":(F)"
	systemGrant := "*S-1-5-18:(F)"
	if directory {
		userGrant = "*" + sid + ":(OI)(CI)F"
		systemGrant = "*S-1-5-18:(OI)(CI)F"
	}
	reset := exec.Command("icacls.exe", path, "/reset")
	if output, err := reset.CombinedOutput(); err != nil {
		return fmt.Errorf("reset Windows ACL before hardening: %w: %s", err, strings.TrimSpace(string(output)))
	}
	cmd := exec.Command("icacls.exe", path, "/inheritance:r", "/grant:r", userGrant, systemGrant)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("apply restrictive Windows ACL: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}
