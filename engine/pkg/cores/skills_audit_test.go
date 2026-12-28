package cores

import (
	"os"
	"strings"
	"testing"
)

// Skills-library audit (vpn-architect + owasp-security/MASVS, 3.4.0):
// certificate verification must never be disabled by an imported
// personal config, in either core's generated configuration.
func TestCertVerificationNeverDisabled(t *testing.T) {
	for _, f := range []string{"singbox_config.go", "xray_config.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		for _, bad := range []string{`tls["insecure"] = true`, `tlsSettings["allowInsecure"] = true`} {
			if strings.Contains(s, bad) {
				t.Fatalf("%s still disables certificate verification: %s", f, bad)
			}
		}
	}
}
