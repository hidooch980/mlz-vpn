package mobile

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
)

// SSHCredentialResolver is implemented by the Android host. Implementations
// must read credentials from Android Keystore-backed storage and return an
// empty/error payload when the credential is missing or cannot be decrypted.
type SSHCredentialResolver interface {
	ResolveSSHCredentials(nodeID string) string
}

type androidSSHCredentialPayload struct {
	Password         string `json:"password"`
	PrivateKeyBase64 string `json:"private_key_base64"`
}

type androidSSHCredentialProvider struct {
	resolver SSHCredentialResolver
}

func (p androidSSHCredentialProvider) ResolveSSHCredentials(ctx context.Context, nodeID string) (cores.SSHCredentials, error) {
	if err := ctx.Err(); err != nil {
		return cores.SSHCredentials{}, err
	}
	if p.resolver == nil || strings.TrimSpace(nodeID) == "" {
		return cores.SSHCredentials{}, errors.New("android SSH credential resolver unavailable")
	}
	raw := p.resolver.ResolveSSHCredentials(nodeID)
	if strings.TrimSpace(raw) == "" {
		return cores.SSHCredentials{}, errors.New("SSH credential not found")
	}
	var payload androidSSHCredentialPayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return cores.SSHCredentials{}, errors.New("invalid Android SSH credential response")
	}
	if payload.Password != "" && payload.PrivateKeyBase64 != "" {
		return cores.SSHCredentials{}, errors.New("ambiguous SSH credential: choose password or private key")
	}
	var privateKey []byte
	if payload.PrivateKeyBase64 != "" {
		decoded, err := base64.StdEncoding.DecodeString(payload.PrivateKeyBase64)
		if err != nil || len(decoded) == 0 {
			return cores.SSHCredentials{}, errors.New("invalid Android SSH private key payload")
		}
		privateKey = decoded
	}
	if payload.Password == "" && len(privateKey) == 0 {
		return cores.SSHCredentials{}, errors.New("SSH credential is empty")
	}
	return cores.SSHCredentials{Password: payload.Password, PrivateKey: privateKey}, nil
}

// SetSSHCredentialResolver attaches the native Android Keystore-backed resolver
// to the active orchestrator. No resolver is installed by default.
func SetSSHCredentialResolver(resolver SSHCredentialResolver) string {
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return `{"ok":false,"error":"engine not initialized"}`
	}
	o.SetSSHCredentialProvider(androidSSHCredentialProvider{resolver: resolver})
	return `{"ok":true}`
}
