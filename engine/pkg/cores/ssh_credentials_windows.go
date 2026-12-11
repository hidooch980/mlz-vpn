//go:build windows

package cores

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	credTypeGeneric = 1
	credPersistLocalMachine = 2
	maxCredentialBlobBytes = 2560
	errorNotFound = syscall.Errno(1168)
)

var (
	advapi32 = windows.NewLazySystemDLL("advapi32.dll")
	procCredReadW = advapi32.NewProc("CredReadW")
	procCredWriteW = advapi32.NewProc("CredWriteW")
	procCredDeleteW = advapi32.NewProc("CredDeleteW")
	procCredFree = advapi32.NewProc("CredFree")
)

type credentialW struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        [2]uint32
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

type windowsSSHCredentialPayload struct {
	Password         string `json:"password"`
	PrivateKeyBase64 string `json:"private_key_base64"`
}

type windowsSSHCredentialProvider struct{}

func NewPlatformSSHCredentialProvider() SSHCredentialProvider {
	return windowsSSHCredentialProvider{}
}

func (windowsSSHCredentialProvider) ResolveSSHCredentials(ctx context.Context, nodeID string) (SSHCredentials, error) {
	if err := ctx.Err(); err != nil {
		return SSHCredentials{}, err
	}
	target, err := credentialTarget(nodeID)
	if err != nil {
		return SSHCredentials{}, err
	}
	targetPtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return SSHCredentials{}, err
	}
	var raw uintptr
	ok, _, callErr := procCredReadW.Call(
		uintptr(unsafe.Pointer(targetPtr)),
		uintptr(credTypeGeneric),
		0,
		uintptr(unsafe.Pointer(&raw)),
	)
	if ok == 0 {
		if errno, isErrno := callErr.(syscall.Errno); isErrno && errno == errorNotFound {
			return SSHCredentials{}, errors.New("SSH credential not found in Windows Credential Manager")
		}
		return SSHCredentials{}, fmt.Errorf("Windows Credential Manager read failed: %v", callErr)
	}
	defer procCredFree.Call(raw)
	entry := (*credentialW)(unsafe.Pointer(raw))
	if entry.Type != credTypeGeneric || entry.CredentialBlob == nil ||
		entry.CredentialBlobSize == 0 || entry.CredentialBlobSize > maxCredentialBlobBytes {
		return SSHCredentials{}, errors.New("invalid Windows SSH credential record")
	}
	blob := unsafe.Slice(entry.CredentialBlob, int(entry.CredentialBlobSize))
	var payload windowsSSHCredentialPayload
	if err := json.Unmarshal(blob, &payload); err != nil {
		return SSHCredentials{}, errors.New("invalid Windows SSH credential payload")
	}
	if payload.Password != "" && payload.PrivateKeyBase64 != "" {
		return SSHCredentials{}, errors.New("ambiguous Windows SSH credential payload")
	}
	var privateKey []byte
	if payload.PrivateKeyBase64 != "" {
		privateKey, err = base64.StdEncoding.DecodeString(payload.PrivateKeyBase64)
		if err != nil || len(privateKey) == 0 {
			return SSHCredentials{}, errors.New("invalid Windows SSH private key payload")
		}
	}
	if payload.Password == "" && len(privateKey) == 0 {
		return SSHCredentials{}, errors.New("empty Windows SSH credential")
	}
	return SSHCredentials{Password: payload.Password, PrivateKey: privateKey}, nil
}

// StoreWindowsSSHCredentials writes a per-user Generic Credential. Call this
// from a trusted native settings surface; never pass secrets on a command line.
func StoreWindowsSSHCredentials(nodeID, password string, privateKey []byte) error {
	if (password == "") == (len(privateKey) == 0) {
		return errors.New("exactly one SSH password or private key is required")
	}
	target, err := credentialTarget(nodeID)
	if err != nil {
		return err
	}
	payload := windowsSSHCredentialPayload{Password: password}
	if len(privateKey) > 0 {
		payload.PrivateKeyBase64 = base64.StdEncoding.EncodeToString(privateKey)
	}
	blob, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	defer func() {
		for i := range blob {
			blob[i] = 0
		}
	}()
	if len(blob) > maxCredentialBlobBytes {
		return fmt.Errorf("SSH credential exceeds Windows Credential Manager limit (%d bytes)", maxCredentialBlobBytes)
	}
	targetPtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	userPtr, _ := windows.UTF16PtrFromString("MLZ VPN SSH")
	entry := credentialW{
		Type:               credTypeGeneric,
		TargetName:         targetPtr,
		CredentialBlobSize: uint32(len(blob)),
		CredentialBlob:     &blob[0],
		Persist:            credPersistLocalMachine,
		UserName:           userPtr,
	}
	ok, _, callErr := procCredWriteW.Call(uintptr(unsafe.Pointer(&entry)), 0)
	if ok == 0 {
		return fmt.Errorf("Windows Credential Manager write failed: %v", callErr)
	}
	return nil
}

// DeleteWindowsSSHCredentials removes the record. Deleting a missing record is
// idempotent and reports success.
func DeleteWindowsSSHCredentials(nodeID string) error {
	target, err := credentialTarget(nodeID)
	if err != nil {
		return err
	}
	targetPtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	ok, _, callErr := procCredDeleteW.Call(uintptr(unsafe.Pointer(targetPtr)), uintptr(credTypeGeneric), 0)
	if ok == 0 {
		if errno, isErrno := callErr.(syscall.Errno); isErrno && errno == errorNotFound {
			return nil
		}
		return fmt.Errorf("Windows Credential Manager delete failed: %v", callErr)
	}
	return nil
}

func credentialTarget(nodeID string) (string, error) {
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" || len(nodeID) > 256 {
		return "", errors.New("invalid SSH credential identifier")
	}
	sum := sha256.Sum256([]byte(nodeID))
	return "MLZVPN/SSH/" + hex.EncodeToString(sum[:]), nil
}
