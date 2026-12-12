//go:build !windows

package asi

// PlatformObservers returns no OS observer on platforms whose native evidence
// is supplied through a platform bridge (Android) or is not implemented.
func PlatformObservers() []Observer { return nil }
