package cores

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SHA-256 digests of the fallback sidecar executables bundled into the
// Windows release. The release workflow injects them with
//
//	-ldflags "-X github.com/mlz-vpn/mlz-vpn/engine/pkg/cores.pinnedPsiphonSHA256=..."
//
// after verifying the pinned upstream downloads. A build without a digest
// never executes that sidecar, so a binary dropped next to the app (or found
// on PATH) cannot be started by an elevated TUN-mode engine.
var (
	pinnedPsiphonSHA256  string
	pinnedTorSHA256      string
	pinnedLyrebirdSHA256 string
	// Wave 2.6.0: Android ships one binary per ABI, so digests are
	// per-architecture; a single digest could never match all ABIs.
	pinnedPsiphonSHA256Arm64  string
	pinnedPsiphonSHA256Arm    string
	pinnedPsiphonSHA256Amd64  string
	pinnedTorSHA256Arm64      string
	pinnedTorSHA256Arm        string
	pinnedTorSHA256Amd64      string
	pinnedLyrebirdSHA256Arm64 string
	pinnedLyrebirdSHA256Arm   string
	pinnedLyrebirdSHA256Amd64 string
)

func androidPin(arch, arm64, arm, amd64 string) string {
	switch arch {
	case "arm64":
		return arm64
	case "arm":
		return arm
	case "amd64":
		return amd64
	}
	return ""
}

// ErrSidecarUnavailable marks a fallback sidecar that is not shipped,
// not pinned in this build, or fails verification.
var ErrSidecarUnavailable = errors.New("fallback sidecar unavailable")

// PinnedBinary is a bundled executable and its expected SHA-256.
type PinnedBinary struct {
	File   string
	SHA256 string
}

// FallbackBinaries locates the bundled fallback sidecars. Dir is always the
// application's own cores directory; PATH and the user cache are never used.
type FallbackBinaries struct {
	Dir      string
	Psiphon  PinnedBinary
	Tor      PinnedBinary
	Lyrebird PinnedBinary
}

// DefaultFallbackBinaries returns the release layout: <exe dir>/cores with
// digests injected at build time.
func DefaultFallbackBinaries() FallbackBinaries {
	dir := ""
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		dir = filepath.Join(filepath.Dir(exe), "cores")
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	return FallbackBinaries{
		Dir:      dir,
		Psiphon:  PinnedBinary{File: "psiphon-tunnel-core" + ext, SHA256: pinnedPsiphonSHA256},
		Tor:      PinnedBinary{File: "tor" + ext, SHA256: pinnedTorSHA256},
		Lyrebird: PinnedBinary{File: "lyrebird" + ext, SHA256: pinnedLyrebirdSHA256},
	}
}

// AndroidFallbackBinaries locates fallback sidecars shipped as native
// libraries in the APK (wave 2.1.0): Android only executes binaries from
// nativeLibraryDir, so they ship as libmlz_*.so. Digests are injected at
// AAR build time exactly like Windows; without a digest nothing runs.
func AndroidFallbackBinaries(nativeLibDir string) FallbackBinaries {
	return FallbackBinaries{
		Dir:      nativeLibDir,
		Psiphon:  PinnedBinary{File: "libmlz_psiphon.so", SHA256: androidPin(runtime.GOARCH, pinnedPsiphonSHA256Arm64, pinnedPsiphonSHA256Arm, pinnedPsiphonSHA256Amd64)},
		Tor:      PinnedBinary{File: "libmlz_tor.so", SHA256: androidPin(runtime.GOARCH, pinnedTorSHA256Arm64, pinnedTorSHA256Arm, pinnedTorSHA256Amd64)},
		Lyrebird: PinnedBinary{File: "libmlz_lyrebird.so", SHA256: androidPin(runtime.GOARCH, pinnedLyrebirdSHA256Arm64, pinnedLyrebirdSHA256Arm, pinnedLyrebirdSHA256Amd64)},
	}
}

// Resolve returns the absolute path of a bundled sidecar after checking it is
// a regular file whose SHA-256 matches the pinned digest.
func (b FallbackBinaries) Resolve(p PinnedBinary) (string, error) {
	if b.Dir == "" || p.File == "" || filepath.Base(p.File) != p.File {
		return "", fmt.Errorf("%w: invalid sidecar location", ErrSidecarUnavailable)
	}
	want := strings.ToLower(strings.TrimSpace(p.SHA256))
	if len(want) != sha256.Size*2 {
		return "", fmt.Errorf("%w: %s has no pinned SHA-256 in this build", ErrSidecarUnavailable, p.File)
	}
	path := filepath.Join(b.Dir, p.File)
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("%w: %s is not bundled: %v", ErrSidecarUnavailable, p.File, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%w: %s is not a regular file", ErrSidecarUnavailable, p.File)
	}
	got, err := fileSHA256(path)
	if err != nil {
		return "", fmt.Errorf("%w: hash %s: %v", ErrSidecarUnavailable, p.File, err)
	}
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return "", fmt.Errorf("%w: %s SHA-256 mismatch (got %s)", ErrSidecarUnavailable, p.File, got)
	}
	return path, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// SidecarProcess is a running fallback sidecar exposing SOCKS5 on loopback.
type SidecarProcess struct {
	name   string
	socks  string
	cmd    *exec.Cmd
	done   chan struct{}
	ready  chan struct{}
	once   sync.Once
	mu     sync.Mutex
	tail   []string
	waitEr error
}

// SocksAddress is the loopback SOCKS5 endpoint sing-box should chain into.
func (p *SidecarProcess) SocksAddress() string { return p.socks }

// Stop kills the sidecar and waits briefly for it to exit.
func (p *SidecarProcess) Stop() {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	_ = p.cmd.Process.Kill()
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
	}
}

// Tail returns the last log lines (for diagnostics).
func (p *SidecarProcess) Tail() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.tail, "\n")
}

// WaitReady blocks until the sidecar reports an established tunnel, exits,
// or the timeout/context expires.
func (p *SidecarProcess) WaitReady(ctx context.Context, timeout time.Duration) error {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-p.ready:
		return nil
	case <-p.done:
		p.mu.Lock()
		err := p.waitEr
		p.mu.Unlock()
		return fmt.Errorf("%s exited before connecting: %v: %s", p.name, err, lastLine(p.Tail()))
	case <-timer.C:
		return fmt.Errorf("%s did not connect within %s: %s", p.name, timeout, lastLine(p.Tail()))
	case <-ctx.Done():
		return ctx.Err()
	}
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	if len(s) > 240 {
		s = s[:240]
	}
	return s
}

func (p *SidecarProcess) consume(r io.Reader, isReady func(string) bool) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		p.mu.Lock()
		p.tail = append(p.tail, line)
		if len(p.tail) > 40 {
			p.tail = p.tail[len(p.tail)-40:]
		}
		p.mu.Unlock()
		if isReady(line) {
			p.once.Do(func() { close(p.ready) })
		}
	}
}

func startSidecarProcess(name, bin string, args []string, dir string, stdin io.Reader, extraEnv []string, socks string, isReady func(string) bool) (*SidecarProcess, error) {
	// Like the main cores, sidecars outlive the request that started them.
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Stdin = stdin
	cmd.Env = append(sidecarEnv(), extraEnv...)
	hideWindow(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	p := &SidecarProcess{name: name, socks: socks, cmd: cmd, done: make(chan struct{}), ready: make(chan struct{})}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", name, err)
	}
	var readers sync.WaitGroup
	readers.Add(2)
	go func() { defer readers.Done(); p.consume(stdout, isReady) }()
	go func() { defer readers.Done(); p.consume(stderr, isReady) }()
	go func() {
		readers.Wait()
		err := cmd.Wait()
		p.mu.Lock()
		p.waitEr = err
		p.mu.Unlock()
		close(p.done)
	}()
	return p, nil
}

// sidecarEnv passes only what the sidecars need, so proxy variables or
// injected library paths from the user's environment do not leak in.
func sidecarEnv() []string {
	keep := []string{"SYSTEMROOT", "SystemRoot", "WINDIR", "TEMP", "TMP", "HOME", "USERPROFILE", "LOCALAPPDATA", "APPDATA"}
	env := make([]string, 0, len(keep))
	for _, k := range keep {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// psiphonReady matches the ConsoleClient notice emitted once at least one
// tunnel is established: {"data":{"count":1},"noticeType":"Tunnels",...}.
func psiphonReady(line string) bool {
	if !strings.Contains(line, `"Tunnels"`) {
		return false
	}
	var n struct {
		NoticeType string `json:"noticeType"`
		Data       struct {
			Count int `json:"count"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(line), &n) != nil {
		return false
	}
	return n.NoticeType == "Tunnels" && n.Data.Count > 0
}

func torReady(line string) bool {
	return strings.Contains(line, "Bootstrapped 100%")
}

// StartPsiphon launches the bundled, hash-verified Psiphon console client
// and waits until it has an established tunnel behind its loopback SOCKS port.
func StartPsiphon(ctx context.Context, bins FallbackBinaries, dataDir string, timeout time.Duration) (*SidecarProcess, error) {
	bin, err := bins.Resolve(bins.Psiphon)
	if err != nil {
		return nil, err
	}
	port, err := AllocateLoopbackPortInt()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	establish := int(timeout / time.Second)
	cfg, err := BuildPsiphonConfig(PsiphonOptions{SocksPort: port, DataDir: dataDir, EstablishLimit: establish})
	if err != nil {
		return nil, err
	}
	cfgPath := filepath.Join(dataDir, "psiphon.config")
	if err := os.WriteFile(cfgPath, cfg, 0o600); err != nil {
		return nil, err
	}
	socks := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	proc, err := startSidecarProcess("psiphon", bin,
		[]string{"-config", cfgPath, "-dataRootDirectory", dataDir},
		dataDir, nil, nil, socks, psiphonReady)
	if err != nil {
		return nil, err
	}
	if err := proc.WaitReady(ctx, timeout+10*time.Second); err != nil {
		proc.Stop()
		return nil, err
	}
	return proc, nil
}

// StartTor launches the bundled, hash-verified tor + lyrebird pair with
// Snowflake/obfs4 bridges and waits for a 100% bootstrap.
func StartTor(ctx context.Context, bins FallbackBinaries, dataDir string, timeout time.Duration) (*SidecarProcess, error) {
	return StartTorWithBridges(ctx, bins, dataDir, timeout, nil, nil)
}

// StartTorWithBridges is StartTor plus feed-provided Snowflake/WebTunnel
// bridge lines (wave 1.2.0), already ordered healthiest-first by the caller.
// Extra Snowflake lines precede the built-in ones; WebTunnel lines are
// added as their own pluggable transport.
func StartTorWithBridges(ctx context.Context, bins FallbackBinaries, dataDir string, timeout time.Duration, snowflake, webtunnel []string) (*SidecarProcess, error) {
	torBin, err := bins.Resolve(bins.Tor)
	if err != nil {
		return nil, err
	}
	if _, err := bins.Resolve(bins.Lyrebird); err != nil {
		return nil, err
	}
	port, err := AllocateLoopbackPortInt()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	// tor runs from the cores directory and execs lyrebird by bare name, so
	// the install path (which may contain spaces) never appears in the
	// whitespace-split ClientTransportPlugin line. On Windows CreateProcess
	// searches tor.exe's own directory first; elsewhere "./" pins it.
	lyrebird := "./" + bins.Lyrebird.File
	if runtime.GOOS == "windows" {
		lyrebird = bins.Lyrebird.File
	}
	snow := append(append([]string{}, snowflake...), TorSnowflakeBridges...)
	torrc, err := BuildTorrc(TorOptions{SocksPort: port, DataDir: dataDir, LyrebirdPath: lyrebird, Snowflake: snow, WebTunnel: webtunnel})
	if err != nil {
		return nil, err
	}
	socks := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	// The torrc is fed on stdin ("-f -") rather than from a user-writable
	// file, and --defaults-torrc points at a file the app never ships in its
	// own directory, so no per-user torrc can add options to an elevated tor.
	args := []string{"-f", "-", "--defaults-torrc", filepath.Join(bins.Dir, "torrc-defaults")}
	var env []string
	if runtime.GOOS == "linux" {
		// The Linux expert bundle ships libevent/OpenSSL next to tor (used
		// for development and the live tests; Windows tor.exe is static).
		env = append(env, "LD_LIBRARY_PATH="+bins.Dir)
	}
	proc, err := startSidecarProcess("tor", torBin, args, bins.Dir, strings.NewReader(torrc), env, socks, torReady)
	if err != nil {
		return nil, err
	}
	if err := proc.WaitReady(ctx, timeout); err != nil {
		proc.Stop()
		return nil, err
	}
	return proc, nil
}
