package resilience

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// DefaultCleanIPTTL is how long scanned clean IPs are trusted for one network.
const DefaultCleanIPTTL = 6 * time.Hour

// CleanIPCacheFile is the on-disk cache name inside the engine cache dir.
const CleanIPCacheFile = "cf-clean-ips.v1.json"

type cacheEntry struct {
	ScannedAt time.Time `json:"scanned_at"`
	SNI       string    `json:"sni"`
	Results   []CleanIP `json:"results"`
}

type cacheFile struct {
	Networks map[string]cacheEntry `json:"networks"`
}

// CleanIPCache persists ranked clean IPs per network key (Wi-Fi vs. each
// mobile operator see different clean edges) with a TTL.
type CleanIPCache struct {
	mu   sync.Mutex
	Path string
	TTL  time.Duration
	Now  func() time.Time
	// MaxNetworks bounds the file; oldest entries are evicted.
	MaxNetworks int
}

// NewCleanIPCache returns a cache stored in dir.
func NewCleanIPCache(dir string) *CleanIPCache {
	p := ""
	if dir != "" {
		p = filepath.Join(dir, CleanIPCacheFile)
	}
	return &CleanIPCache{Path: p, TTL: DefaultCleanIPTTL, Now: time.Now, MaxNetworks: 8}
}

func (c *CleanIPCache) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *CleanIPCache) load() cacheFile {
	f := cacheFile{Networks: map[string]cacheEntry{}}
	if c.Path == "" {
		return f
	}
	b, err := os.ReadFile(c.Path)
	if err != nil {
		return f
	}
	if json.Unmarshal(b, &f) != nil || f.Networks == nil {
		return cacheFile{Networks: map[string]cacheEntry{}}
	}
	return f
}

// Get returns fresh results for network, the scan time, and whether they are fresh.
func (c *CleanIPCache) Get(network string) ([]CleanIP, time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.load().Networks[network]
	if !ok {
		return nil, time.Time{}, false
	}
	ttl := c.TTL
	if ttl <= 0 {
		ttl = DefaultCleanIPTTL
	}
	fresh := c.now().Sub(e.ScannedAt) < ttl && len(e.Results) > 0
	return e.Results, e.ScannedAt, fresh
}

// Put stores ranked results for network (top 32 kept).
func (c *CleanIPCache) Put(network string, rep ScanReport) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Path == "" {
		return nil
	}
	f := c.load()
	res := rep.Results
	if len(res) > 32 {
		res = res[:32]
	}
	f.Networks[network] = cacheEntry{ScannedAt: c.now(), SNI: rep.SNI, Results: res}
	max := c.MaxNetworks
	if max <= 0 {
		max = 8
	}
	for len(f.Networks) > max {
		oldestKey := ""
		var oldest time.Time
		for k, e := range f.Networks {
			if oldestKey == "" || e.ScannedAt.Before(oldest) {
				oldestKey, oldest = k, e.ScannedAt
			}
		}
		delete(f.Networks, oldestKey)
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.Path), 0o755); err != nil {
		return err
	}
	tmp := c.Path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.Path)
}
