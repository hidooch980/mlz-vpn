// Package personal stores the user's own servers (wave 1.3.0): a single
// config URI or a subscription link, kept beside the signed public feed
// and ranked/tested by the same engine.
//
// Safety rules, all fail-closed with Persian messages:
//   - subscription links must be HTTPS to a public host; plain HTTP,
//     loopback/private/link-local hosts and downgrade redirects are
//     rejected, the body is size-capped and redirects are bounded;
//   - a config (or subscription node) that disables TLS certificate
//     verification is rejected/dropped as insecure;
//   - credentials live only in the local store file (0600, atomic
//     replace). They are never logged, never put in an error string,
//     never returned by the public view and never merged into the
//     public feed.
package personal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/parser"
)

// Kind distinguishes a single config from a subscription link.
type Kind string

const (
	KindConfig       Kind = "config"
	KindSubscription Kind = "subscription"
)

// Limits keep a hostile or broken subscription from exhausting memory or
// the probe pool.
const (
	MaxSubscriptionBytes = 1 << 20 // 1 MiB
	MaxNodesPerEntry     = 200
	MaxEntries           = 20
	fetchTimeout         = 20 * time.Second
)

// Entry is one stored personal server source. Secret is the config URI or
// subscription URL and must never leave this package except into the
// generated core config of a connection the user asked for.
type Entry struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Kind          Kind         `json:"kind"`
	Secret        string       `json:"secret"`
	Nodes         []model.Node `json:"nodes,omitempty"`
	CreatedUnix   int64        `json:"created_unix"`
	UpdatedUnix   int64        `json:"updated_unix"`
	LastFetchUnix int64        `json:"last_fetch_unix,omitempty"`
}

// PublicEntry is the credential-free view shown in the UI, labelled
// «شخصی» so it is never confused with a public-feed server.
type PublicEntry struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Kind          Kind   `json:"kind"`
	LabelFA       string `json:"label_fa"`
	Detail        string `json:"detail"` // protocol@host:port or host; no credentials
	NodeCount     int    `json:"node_count"`
	CreatedUnix   int64  `json:"created_unix"`
	UpdatedUnix   int64  `json:"updated_unix"`
	LastFetchUnix int64  `json:"last_fetch_unix,omitempty"`
}

// Store persists entries in one JSON file. A corrupt file is never
// silently overwritten: mutations fail closed until the user removes it,
// so their saved servers are not destroyed by a parse hiccup.
type Store struct {
	mu      sync.Mutex
	path    string
	entries []Entry
	loadErr error
	client  *http.Client
	now     func() time.Time
	// lookupIP is injectable for tests; nil uses the system resolver.
	lookupIP func(ctx context.Context, host string) ([]net.IP, error)
}

// NewStore loads (or lazily creates) the store at path. Empty path means
// in-memory only (tests); nothing is persisted.
func NewStore(path string) *Store {
	s := &Store{path: path, now: time.Now}
	if path == "" {
		return s
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			s.loadErr = fmt.Errorf("فایل سرورهای شخصی خوانده نشد؛ دسترسی ذخیره‌سازی را بررسی کنید")
		}
		return s
	}
	var stored []Entry
	if err := json.Unmarshal(raw, &stored); err != nil {
		s.loadErr = fmt.Errorf("فایل سرورهای شخصی خراب است و برای حفظ داده‌های شما بازنویسی نمی‌شود؛ آن را دستی بررسی کنید")
		return s
	}
	s.entries = stored
	return s
}

// SetHTTPClient overrides the fetch client (tests).
func (s *Store) SetHTTPClient(c *http.Client) {
	s.mu.Lock()
	s.client = c
	s.mu.Unlock()
}

func (s *Store) httpClient() *http.Client {
	if s.client != nil {
		return s.client
	}
	return &http.Client{Timeout: fetchTimeout}
}

// Public lists credential-free entries in insertion order.
func (s *Store) Public() []PublicEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]PublicEntry, 0, len(s.entries))
	for _, e := range s.entries {
		out = append(out, e.public())
	}
	return out
}

func (e Entry) public() PublicEntry {
	detail := ""
	switch e.Kind {
	case KindSubscription:
		if u, err := url.Parse(e.Secret); err == nil {
			detail = u.Host // host only: path/query carry the token
		}
	default:
		if len(e.Nodes) > 0 {
			n := e.Nodes[0]
			detail = fmt.Sprintf("%s@%s:%d", n.Protocol, n.Address, n.Port)
		}
	}
	return PublicEntry{
		ID: e.ID, Name: e.Name, Kind: e.Kind, LabelFA: "شخصی",
		Detail: detail, NodeCount: len(e.Nodes),
		CreatedUnix: e.CreatedUnix, UpdatedUnix: e.UpdatedUnix,
		LastFetchUnix: e.LastFetchUnix,
	}
}

// Nodes returns every personal node, marked Personal and tagged, ready to
// merge with feed candidates for the same probing/ranking. Node IDs are
// namespaced per entry so history/ranking never collides with the feed.
func (s *Store) Nodes() []model.Node {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []model.Node
	for _, e := range s.entries {
		for i, n := range e.Nodes {
			n.Personal = true
			n.ID = fmt.Sprintf("personal-%s-%d", e.ID, i)
			if n.Weight <= 0 || n.Weight > 1 {
				n.Weight = 0.75
			}
			tags := append([]string(nil), n.Tags...)
			found := false
			for _, t := range tags {
				if t == "personal" {
					found = true
				}
			}
			if !found {
				tags = append(tags, "personal")
			}
			n.Tags = tags
			out = append(out, n)
		}
	}
	return out
}

// Count reports how many entries exist (status line).
func (s *Store) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

func cleanName(name, fallback string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = fallback
	}
	if r := []rune(name); len(r) > 64 {
		name = string(r[:64])
	}
	return name
}

// Add validates and stores a new personal config/subscription. The
// secret is parsed (config) or fetched+parsed (subscription) before
// anything is saved; any failure leaves the store untouched.
func (s *Store) Add(ctx context.Context, name string, kind Kind, secret string) (PublicEntry, error) {
	nodes, fetched, err := s.resolve(ctx, kind, secret)
	if err != nil {
		return PublicEntry{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadErr != nil {
		return PublicEntry{}, s.loadErr
	}
	if len(s.entries) >= MaxEntries {
		return PublicEntry{}, fmt.Errorf("حداکثر %d سرور شخصی می‌توان ذخیره کرد؛ یکی را حذف کنید", MaxEntries)
	}
	now := s.now().Unix()
	e := Entry{
		ID: newID(), Name: cleanName(name, defaultName(kind, nodes)),
		Kind: kind, Secret: strings.TrimSpace(secret), Nodes: nodes,
		CreatedUnix: now, UpdatedUnix: now,
	}
	if fetched {
		e.LastFetchUnix = now
	}
	s.entries = append(s.entries, e)
	if err := s.saveLocked(); err != nil {
		s.entries = s.entries[:len(s.entries)-1]
		return PublicEntry{}, err
	}
	return e.public(), nil
}

// Update renames an entry and optionally replaces its secret. An empty
// secret keeps the stored one. A replacement is fully validated/fetched
// first; on failure the old entry stays exactly as it was.
func (s *Store) Update(ctx context.Context, id, name string, kind Kind, secret string) (PublicEntry, error) {
	s.mu.Lock()
	idx := -1
	for i, e := range s.entries {
		if e.ID == id {
			idx = i
			break
		}
	}
	s.mu.Unlock()
	if idx < 0 {
		return PublicEntry{}, fmt.Errorf("سرور شخصی پیدا نشد؛ فهرست را تازه کنید")
	}
	secret = strings.TrimSpace(secret)
	var nodes []model.Node
	fetched := false
	if secret != "" {
		var err error
		nodes, fetched, err = s.resolve(ctx, kind, secret)
		if err != nil {
			return PublicEntry{}, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadErr != nil {
		return PublicEntry{}, s.loadErr
	}
	for i, e := range s.entries {
		if e.ID != id {
			continue
		}
		updated := e
		updated.Name = cleanName(name, e.Name)
		if secret != "" {
			updated.Kind = kind
			updated.Secret = secret
			updated.Nodes = nodes
			if fetched {
				updated.LastFetchUnix = s.now().Unix()
			}
		}
		updated.UpdatedUnix = s.now().Unix()
		s.entries[i] = updated
		if err := s.saveLocked(); err != nil {
			s.entries[i] = e
			return PublicEntry{}, err
		}
		return updated.public(), nil
	}
	return PublicEntry{}, fmt.Errorf("سرور شخصی پیدا نشد؛ فهرست را تازه کنید")
}

// Delete removes one entry. Unknown IDs are an error, not a silent no-op,
// so the UI never claims a deletion that did not happen.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadErr != nil {
		return s.loadErr
	}
	for i, e := range s.entries {
		if e.ID == id {
			removed := e
			s.entries = append(s.entries[:i], s.entries[i+1:]...)
			if err := s.saveLocked(); err != nil {
				s.entries = append(s.entries, Entry{})
				copy(s.entries[i+1:], s.entries[i:])
				s.entries[i] = removed
				return err
			}
			return nil
		}
	}
	return fmt.Errorf("سرور شخصی پیدا نشد؛ فهرست را تازه کنید")
}

// Refresh re-fetches every subscription entry (connect-time, best
// effort): a failed refresh keeps the previously cached nodes and never
// blocks the connection; it reports how many entries refreshed.
func (s *Store) Refresh(ctx context.Context) int {
	s.mu.Lock()
	type target struct {
		id, secret string
	}
	var targets []target
	for _, e := range s.entries {
		if e.Kind == KindSubscription {
			targets = append(targets, target{e.ID, e.Secret})
		}
	}
	s.mu.Unlock()
	refreshed := 0
	for _, t := range targets {
		nodes, _, err := s.resolve(ctx, KindSubscription, t.secret)
		if err != nil {
			continue
		}
		s.mu.Lock()
		for i, e := range s.entries {
			if e.ID == t.id {
				s.entries[i].Nodes = nodes
				s.entries[i].LastFetchUnix = s.now().Unix()
				refreshed++
			}
		}
		_ = s.saveLocked()
		s.mu.Unlock()
	}
	return refreshed
}

func defaultName(kind Kind, nodes []model.Node) string {
	if kind == KindSubscription {
		return "اشتراک شخصی"
	}
	if len(nodes) > 0 && strings.TrimSpace(nodes[0].Name) != "" {
		return nodes[0].Name
	}
	return "سرور شخصی"
}

func newID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// resolve validates a secret and returns its nodes. fetched=true for
// subscriptions. Error strings never contain the secret.
func (s *Store) resolve(ctx context.Context, kind Kind, secret string) ([]model.Node, bool, error) {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return nil, false, fmt.Errorf("کانفیگ یا لینک اشتراک خالی است")
	}
	switch kind {
	case KindConfig:
		// Competitor-gap formats: a pasted Clash YAML / sing-box JSON /
		// base64 blob is parsed with the same auto-detection as
		// subscriptions and may carry several servers in one entry.
		if format := parser.DetectSubscriptionFormat(secret); format == parser.FormatClashYAML ||
			format == parser.FormatSingBoxJSON || format == parser.FormatV2RayB64 {
			parsed := parser.ParseSubscriptionText(secret)
			nodes := make([]model.Node, 0, len(parsed))
			for _, n := range parsed {
				if parser.IsInsecureTLS(n) || n.Address == "" || n.Port <= 0 {
					continue
				}
				nodes = append(nodes, n)
				if len(nodes) >= MaxNodesPerEntry {
					break
				}
			}
			if len(nodes) == 0 {
				return nil, false, fmt.Errorf("در این کانفیگ هیچ سرور معتبر و امنی پیدا نشد؛ قالب Clash یا sing-box را بررسی کنید")
			}
			return nodes, false, nil
		}
		if strings.Contains(secret, "\n") {
			return nil, false, fmt.Errorf("برای چند کانفیگ، لینک اشتراک اضافه کنید؛ اینجا فقط یک کانفیگ تکی پذیرفته می‌شود")
		}
		node, err := parser.ParseURI(secret)
		if err != nil {
			return nil, false, fmt.Errorf("کانفیگ شخصی نامعتبر است؛ متن کامل کانفیگ (مثل vless://…) را بررسی کنید")
		}
		if parser.IsInsecureTLS(node) {
			return nil, false, fmt.Errorf("این کانفیگ بررسی گواهی TLS را خاموش کرده و ناامن است؛ برای امنیت شما پذیرفته نشد")
		}
		if node.Address == "" || node.Port <= 0 {
			return nil, false, fmt.Errorf("کانفیگ شخصی نشانی یا پورت معتبر ندارد")
		}
		return []model.Node{node}, false, nil
	case KindSubscription:
		nodes, err := s.fetchSubscription(ctx, secret)
		return nodes, true, err
	default:
		return nil, false, fmt.Errorf("نوع سرور شخصی نامعتبر است")
	}
}

// ValidateSubscriptionURL enforces HTTPS + public host, fail-closed.
func ValidateSubscriptionURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("لینک اشتراک نامعتبر است")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, fmt.Errorf("لینک اشتراک باید HTTPS باشد؛ لینک ناامن (HTTP) برای حفظ اعتبار شما پذیرفته نمی‌شود")
	}
	if err := checkPublicHost(u.Hostname()); err != nil {
		return nil, err
	}
	return u, nil
}

func checkPublicHost(host string) error {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".lan") {
		return fmt.Errorf("لینک اشتراک به نشانی محلی اشاره می‌کند و پذیرفته نمی‌شود")
	}
	if ip := net.ParseIP(host); ip != nil && !isPublicIP(ip) {
		return fmt.Errorf("لینک اشتراک به نشانی خصوصی/محلی اشاره می‌کند و پذیرفته نمی‌شود")
	}
	return nil
}

func isPublicIP(ip net.IP) bool {
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified())
}

// checkResolvedHost resolves the host and rejects if any answer is
// non-public (DNS-rebinding defence). Resolution failure is fail-closed.
func (s *Store) checkResolvedHost(ctx context.Context, host string) error {
	if net.ParseIP(host) != nil {
		return checkPublicHost(host)
	}
	lookup := s.lookupIP
	if lookup == nil {
		lookup = func(ctx context.Context, h string) ([]net.IP, error) {
			return net.DefaultResolver.LookupIP(ctx, "ip", h)
		}
	}
	ips, err := lookup(ctx, host)
	if err != nil || len(ips) == 0 {
		return fmt.Errorf("نام دامنهٔ لینک اشتراک حل نشد؛ اتصال اینترنت را بررسی کنید")
	}
	for _, ip := range ips {
		if !isPublicIP(ip) {
			return fmt.Errorf("لینک اشتراک به نشانی خصوصی/محلی اشاره می‌کند و پذیرفته نمی‌شود")
		}
	}
	return nil
}

func (s *Store) fetchSubscription(ctx context.Context, raw string) ([]model.Node, error) {
	u, err := ValidateSubscriptionURL(raw)
	if err != nil {
		return nil, err
	}
	if err := s.checkResolvedHost(ctx, u.Hostname()); err != nil {
		return nil, err
	}
	client := *s.httpClient()
	base := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return fmt.Errorf("redirect limit")
		}
		if !strings.EqualFold(req.URL.Scheme, "https") {
			return fmt.Errorf("insecure redirect")
		}
		if err := checkPublicHost(req.URL.Hostname()); err != nil {
			return err
		}
		if base != nil {
			return base(req, via)
		}
		return nil
	}
	fetchCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("لینک اشتراک نامعتبر است")
	}
	req.Header.Set("User-Agent", "MLZ-VPN/1.3.0")
	resp, err := client.Do(req)
	if err != nil {
		// Deliberately generic: the URL carries the user's token and must
		// not leak into logs or UI error text.
		return nil, fmt.Errorf("دریافت اشتراک شخصی ناموفق بود؛ لینک و اتصال اینترنت را بررسی کنید")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("سرور اشتراک پاسخ موفق نداد (کد %d)؛ لینک را بررسی کنید", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxSubscriptionBytes+1))
	if err != nil {
		return nil, fmt.Errorf("خواندن پاسخ اشتراک شخصی ناموفق بود")
	}
	if len(body) > MaxSubscriptionBytes {
		return nil, fmt.Errorf("حجم اشتراک شخصی بیش از حد مجاز است")
	}
	parsed := parser.ParseSubscriptionText(string(body))
	nodes := make([]model.Node, 0, len(parsed))
	for _, n := range parsed {
		if parser.IsInsecureTLS(n) {
			continue // insecure nodes are dropped, never connected to
		}
		if n.Address == "" || n.Port <= 0 {
			continue
		}
		nodes = append(nodes, n)
		if len(nodes) >= MaxNodesPerEntry {
			break
		}
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("در اشتراک شخصی هیچ سرور معتبر و امنی پیدا نشد")
	}
	return nodes, nil
}

// saveLocked persists atomically with owner-only permissions: the file
// contains the user's credentials.
func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	raw, err := json.Marshal(s.entries)
	if err != nil {
		return fmt.Errorf("ذخیرهٔ سرورهای شخصی ناموفق بود")
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("ذخیرهٔ سرورهای شخصی ناموفق بود")
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("ذخیرهٔ سرورهای شخصی ناموفق بود")
	}
	// WriteFile honours umask; force 0600 before the rename.
	_ = os.Chmod(tmp, 0o600)
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("ذخیرهٔ سرورهای شخصی ناموفق بود")
	}
	return nil
}
