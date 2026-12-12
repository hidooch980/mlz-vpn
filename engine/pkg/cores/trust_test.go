package cores

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/updater"
)

func writeFakeCore(t *testing.T, dir, base, body string) (string, string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, coreExeName(base))
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(body))
	return p, hex.EncodeToString(sum[:])
}

func TestElevatedRunnerNeverUsesPATHOrUserDirs(t *testing.T) {
	install := t.TempDir()
	userDir := t.TempDir()
	writeFakeCore(t, userDir, "sing-box", "evil")
	t.Setenv("PATH", userDir)

	r := NewElevatedDesktopRunner(install, filepath.Join(install, "runtime"), nil)
	if _, err := r.resolveCoreBinary("sing-box"); err == nil || !strings.Contains(err.Error(), "never uses PATH") {
		t.Fatalf("elevated runner must not fall back to PATH, got %v", err)
	}

	want, _ := writeFakeCore(t, filepath.Join(install, "cores"), "sing-box", "good")
	got, err := r.resolveCoreBinary("sing-box")
	if err != nil || got != want {
		t.Fatalf("expected %s, got %s (%v)", want, got, err)
	}
}

func TestElevatedRunnerVerifiesEmbeddedDigest(t *testing.T) {
	install := t.TempDir()
	path, digest := writeFakeCore(t, filepath.Join(install, "cores"), "xray", "xray-v1")

	ok := NewElevatedDesktopRunner(install, t.TempDir(), map[string]string{"xray": strings.ToUpper(digest)})
	if got, err := ok.resolveCoreBinary("xray"); err != nil || got != path {
		t.Fatalf("matching digest must pass: %s %v", got, err)
	}

	if err := os.WriteFile(path, []byte("tampered"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ok.resolveCoreBinary("xray"); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("tampered core must be refused, got %v", err)
	}

	bad := NewElevatedDesktopRunner(install, t.TempDir(), map[string]string{"xray": "abc"})
	if _, err := bad.resolveCoreBinary("xray"); err == nil || !strings.Contains(err.Error(), "malformed") {
		t.Fatalf("malformed digest must be refused, got %v", err)
	}
}

func TestElevatedRunnerStartRefusesTamperedCore(t *testing.T) {
	install := t.TempDir()
	writeFakeCore(t, filepath.Join(install, "cores"), "sing-box", "tampered")
	r := NewElevatedDesktopRunner(install, filepath.Join(install, "runtime"), map[string]string{
		"sing-box": strings.Repeat("0", 64),
	})
	t.Cleanup(func() { _ = r.StopSingBox() })
	if err := r.StartSingBox(context.Background(), []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "refusing to launch") {
		t.Fatalf("expected refusal, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(install, "runtime", "sing-box.json")); err != nil {
		t.Fatalf("elevated configs must live under the install dir: %v", err)
	}
}

func TestElevatedSidecarManagerUsesInstallDirAndRefusesDownloads(t *testing.T) {
	cache := t.TempDir()
	m := NewManager(cache, "", true)
	if strings.HasPrefix(m.sidecarDir, cache) {
		t.Fatalf("elevated sidecars must not resolve from the user cache: %s", m.sidecarDir)
	}
	_, err := m.EnsureBinaryDownloaded(context.Background(), model.CoreGoodbyeDPI, "https://github.com/x", strings.Repeat("0", 64))
	if err == nil || !strings.Contains(err.Error(), "direct sidecar downloads are disabled") {
		t.Fatalf("direct sidecar downloads must be disabled in every privilege mode, got %v", err)
	}

	user := NewManager(cache, "", false)
	if user.sidecarDir != filepath.Join(cache, "sidecars") {
		t.Fatalf("unelevated sidecars stay in the cache: %s", user.sidecarDir)
	}
}

func TestElevatedRunnerUsesActiveVersionAndNeverFallsBack(t *testing.T) {
	if runtime.GOOS!="windows"{t.Skip("active pointers are used by the Windows elevated launcher")}
	install:=t.TempDir()
	active:=filepath.Join(install,"active")
	if err:=os.MkdirAll(active,0o700);err!=nil{t.Fatal(err)}
	pointer:=updater.ActiveCorePointer{Version:"2.0.0",EntryPoint:coreExeName("sing-box")}
	activeCorePath,digest:=writeFakeCore(t,filepath.Join(install,"cores","sing-box","2.0.0"),"sing-box","active-version")
	pointer.SHA256=digest
	pointerJSON,err:=json.Marshal(pointer);if err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(active,"sing-box.active"),pointerJSON,0o600);err!=nil{t.Fatal(err)}
	path:=activeCorePath
	writeFakeCore(t,filepath.Join(install,"cores"),"sing-box","legacy-version")
	r:=NewElevatedDesktopRunner(install,t.TempDir(),map[string]string{"sing-box":digest})
	got,err:=r.resolveCoreBinary("sing-box")
	if err!=nil||got!=path{t.Fatalf("active version not selected: got=%q want=%q err=%v",got,path,err)}
	if err:=os.WriteFile(path,[]byte("tampered"),0o755);err!=nil{t.Fatal(err)}
	if _,err:=r.resolveCoreBinary("sing-box");err==nil||!strings.Contains(err.Error(),"SHA-256 mismatch"){t.Fatalf("tampered active binary was not rejected: %v",err)}
	if err:=os.WriteFile(filepath.Join(active,"sing-box.active"),[]byte("{\"version\":\"../escape\",\"entry_point\":\"sing-box.exe\",\"sha256\":\""+strings.Repeat("0",64)+"\"}"),0o600);err!=nil{t.Fatal(err)}
	if _,err:=r.resolveCoreBinary("sing-box");err==nil{t.Fatal("malformed active pointer fell back to legacy core")}
}

func TestReadActiveCoreVersionRejectsSymlinkDirectory(t *testing.T) {
	root:=t.TempDir()
	target:=t.TempDir()
	if err:=os.Symlink(target,filepath.Join(root,"active"));err!=nil{t.Skipf("symlink unavailable: %v",err)}
	if _,_,err:=updater.ReadActiveCoreVersion(root,"sing-box");err==nil{t.Fatal("symlinked active directory accepted")}
}
