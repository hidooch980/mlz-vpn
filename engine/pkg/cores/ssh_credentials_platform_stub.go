//go:build !windows

package cores

// NewPlatformSSHCredentialProvider returns nil outside Windows. Android
// installs its Keystore-backed resolver through the gomobile bridge.
func NewPlatformSSHCredentialProvider() SSHCredentialProvider { return nil }
