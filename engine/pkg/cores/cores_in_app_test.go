package cores

import (
	"os"
	"strings"
	"testing"
)

// Every shipped core must live inside the app itself: sing-box as libbox
// in the AAR and each sidecar as libmlz_*.so in the APK for every ABI.
// Nothing may need a separate install or a runtime download on the phone.
func TestAllCoresBundledInApp(t *testing.T) {
	yml, err := os.ReadFile("../../../.github/workflows/release.yml")
	if err != nil {
		t.Fatalf("read release workflow: %v", err)
	}
	s := string(yml)
	for _, lib := range []string{"psiphon", "tor", "lyrebird", "usque", "byedpi", "xray", "dnstt"} {
		if !strings.Contains(s, "libmlz_"+lib+".so") {
			t.Errorf("release workflow does not bundle libmlz_%s.so in the APK", lib)
		}
		if !strings.Contains(s, "lib/$1/libmlz_$name.so") {
			t.Error("release workflow lost the APK core-completeness check")
		}
	}
	// armeabi-v7a Xray is built from the pinned source, not skipped.
	if !strings.Contains(s, "GOARCH=arm") || !strings.Contains(s, "XTLS/Xray-core") {
		t.Error("armeabi-v7a Xray source build missing from release workflow")
	}
	// sing-box ships as libbox inside the gomobile AAR.
	if !strings.Contains(s, "mlz-core.aar") {
		t.Error("libbox AAR build missing from release workflow")
	}
	// Shipped catalog cores must name their in-APK library.
	for kind, d := range AllInCatalog() {
		if d.StatusFA == "" && d.Tier == TierOnDemandBinary && d.AndroidLib == "" {
			t.Errorf("shipped core %s has no in-APK AndroidLib", kind)
		}
	}
}
