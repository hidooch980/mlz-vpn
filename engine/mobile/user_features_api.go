package mobile

// Wave 1.3.0 gomobile surface: split tunneling, personal servers, usage.
// These work before the VPN service has created the orchestrator (the
// user adds a personal server while disconnected), so each call takes
// the app cache dir and falls back to the on-disk stores; when the
// orchestrator exists it is authoritative and uses the same files.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/orchestrator"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/personal"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/routing"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/usage"
)

func userJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return `{"error":"خطای داخلی هسته رخ داد؛ دوباره تلاش کنید."}`
	}
	return string(raw)
}

func userErrorJSON(err error) string {
	// Persian, credential-free by construction in package personal /
	// routing validation.
	return userJSON(map[string]any{"error": err.Error(), "message_fa": err.Error()})
}

func personalStoreFor(cacheDir string) *personal.Store {
	if cacheDir == "" {
		return personal.NewStore("")
	}
	return personal.NewStore(filepath.Join(cacheDir, "personal-servers.json"))
}

// SetSplitTunnelJSON validates and persists the per-app split choice
// (Android package names). Kotlin also stores it for VpnService.Builder.
func SetSplitTunnelJSON(cacheDir, raw string) (out string) {
	defer recoverJSON("SetSplitTunnelJSON", &out)
	var cfg routing.SplitTunnelConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return `{"error":"تنظیم تقسیم تونل نامعتبر بود."}`
	}
	if o := currentOrch(); o != nil {
		applied, err := o.SetSplitTunnel(cfg)
		if err != nil {
			return userErrorJSON(err)
		}
		return userJSON(map[string]any{"ok": true, "split_tunnel": applied})
	}
	normalized, err := cfg.Normalize(true)
	if err != nil {
		return userErrorJSON(err)
	}
	if cacheDir != "" {
		if data, err := json.Marshal(normalized); err == nil {
			_ = os.MkdirAll(cacheDir, 0o700)
			path := filepath.Join(cacheDir, "split-tunnel.json")
			tmp := path + ".tmp"
			if os.WriteFile(tmp, data, 0o600) == nil {
				_ = os.Chmod(tmp, 0o600)
				_ = os.Rename(tmp, path)
			}
		}
	}
	return userJSON(map[string]any{"ok": true, "split_tunnel": normalized})
}

// GetSplitTunnelJSON returns the persisted split choice (default off).
func GetSplitTunnelJSON(cacheDir string) (out string) {
	defer recoverJSON("GetSplitTunnelJSON", &out)
	if o := currentOrch(); o != nil {
		return userJSON(map[string]any{"split_tunnel": o.SplitTunnel()})
	}
	cfg := routing.DefaultSplitTunnel()
	if cacheDir != "" {
		if raw, err := os.ReadFile(filepath.Join(cacheDir, "split-tunnel.json")); err == nil {
			var stored routing.SplitTunnelConfig
			if json.Unmarshal(raw, &stored) == nil {
				if normalized, err := stored.Normalize(true); err == nil {
					cfg = normalized
				}
			}
		}
	}
	return userJSON(map[string]any{"split_tunnel": cfg})
}

type personalRequestJSON struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	Kind   personal.Kind `json:"kind"`
	Secret string        `json:"secret"`
}

// PersonalServersJSON lists personal entries without credentials.
func PersonalServersJSON(cacheDir string) (out string) {
	defer recoverJSON("PersonalServersJSON", &out)
	if o := currentOrch(); o != nil {
		return userJSON(map[string]any{"personal_servers": o.PersonalServers()})
	}
	return userJSON(map[string]any{"personal_servers": personalStoreFor(cacheDir).Public()})
}

// AddPersonalServerJSON validates/fetches and stores a personal entry.
func AddPersonalServerJSON(cacheDir, raw string) (out string) {
	defer recoverJSON("AddPersonalServerJSON", &out)
	var req personalRequestJSON
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		return `{"error":"درخواست افزودن سرور شخصی نامعتبر بود."}`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if o := currentOrch(); o != nil {
		entry, err := o.AddPersonalServer(ctx, req.Name, req.Kind, req.Secret)
		if err != nil {
			return userErrorJSON(err)
		}
		return userJSON(map[string]any{"personal_server": entry, "personal_servers": o.PersonalServers()})
	}
	store := personalStoreFor(cacheDir)
	entry, err := store.Add(ctx, req.Name, req.Kind, req.Secret)
	if err != nil {
		return userErrorJSON(err)
	}
	return userJSON(map[string]any{"personal_server": entry, "personal_servers": store.Public()})
}

// UpdatePersonalServerJSON renames and/or replaces a personal entry.
func UpdatePersonalServerJSON(cacheDir, raw string) (out string) {
	defer recoverJSON("UpdatePersonalServerJSON", &out)
	var req personalRequestJSON
	if err := json.Unmarshal([]byte(raw), &req); err != nil || req.ID == "" {
		return `{"error":"درخواست ویرایش سرور شخصی نامعتبر بود."}`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if o := currentOrch(); o != nil {
		entry, err := o.UpdatePersonalServer(ctx, req.ID, req.Name, req.Kind, req.Secret)
		if err != nil {
			return userErrorJSON(err)
		}
		return userJSON(map[string]any{"personal_server": entry, "personal_servers": o.PersonalServers()})
	}
	store := personalStoreFor(cacheDir)
	entry, err := store.Update(ctx, req.ID, req.Name, req.Kind, req.Secret)
	if err != nil {
		return userErrorJSON(err)
	}
	return userJSON(map[string]any{"personal_server": entry, "personal_servers": store.Public()})
}

// DeletePersonalServerJSON removes a personal entry.
func DeletePersonalServerJSON(cacheDir, id string) (out string) {
	defer recoverJSON("DeletePersonalServerJSON", &out)
	if o := currentOrch(); o != nil {
		if err := o.DeletePersonalServer(id); err != nil {
			return userErrorJSON(err)
		}
		return userJSON(map[string]any{"personal_servers": o.PersonalServers()})
	}
	store := personalStoreFor(cacheDir)
	if err := store.Delete(id); err != nil {
		return userErrorJSON(err)
	}
	return userJSON(map[string]any{"personal_servers": store.Public()})
}

// TestPersonalServersJSON probes/ranks personal nodes with the same
// engine pipeline as feed servers.
func TestPersonalServersJSON(cacheDir string) (out string) {
	defer recoverJSON("TestPersonalServersJSON", &out)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if o := currentOrch(); o != nil {
		return userJSON(map[string]any{"results": o.TestPersonalServers(ctx)})
	}
	nodes := personalStoreFor(cacheDir).Nodes()
	results := probe.ProbeNodes(ctx, nodes, model.EngineModeAuto,
		model.CountryPreference{Auto: true}, probe.TCPDialer{})
	ranked := probe.Prioritize(results, probe.PriorityInput{
		Mode: model.EngineModeAuto, AutoCountry: true,
	})
	scoreByID := map[string]float64{}
	for _, r := range ranked {
		scoreByID[r.Node.ID] = r.FinalScore
	}
	type result struct {
		Name    string  `json:"name"`
		Detail  string  `json:"detail"`
		DelayMS int     `json:"delay_ms"`
		OK      bool    `json:"ok"`
		Score   float64 `json:"score,omitempty"`
	}
	out2 := make([]result, 0, len(results))
	for _, r := range results {
		res := result{
			Name:   r.Node.Name,
			Detail: r.Node.Protocol + "@" + r.Node.Address,
			OK:     r.Err == nil && r.RealDelayMS > 0,
			Score:  scoreByID[r.Node.ID],
		}
		if res.OK {
			res.DelayMS = r.RealDelayMS
		}
		out2 = append(out2, res)
	}
	return userJSON(map[string]any{"results": out2})
}

// UsageJSON returns daily usage totals and recent sessions.
func UsageJSON(cacheDir string, days int32) (out string) {
	defer recoverJSON("UsageJSON", &out)
	if days <= 0 {
		days = 7
	}
	if o := currentOrch(); o != nil {
		return userJSON(map[string]any{"usage": o.UsageSummary(int(days))})
	}
	path := ""
	if cacheDir != "" {
		path = filepath.Join(cacheDir, "usage-history.json")
	}
	return userJSON(map[string]any{
		"usage": usage.NewStore(path).Summary(int(days), 20, time.Now()),
	})
}

// ── Competitor-gap wave: ad block + multihop switches ────────────────
// Both work before the orchestrator exists (the user flips them while
// disconnected): the persisted files in cacheDir are the same ones the
// orchestrator reads at Init, and when it exists it is authoritative.

// BlockAdsJSON reports the ad/malware block setting (default on).
func BlockAdsJSON(cacheDir string) (out string) {
	defer recoverJSON("BlockAdsJSON", &out)
	enabled := orchestrator.BlockAdsSetting(cacheDir)
	if o := currentOrch(); o != nil {
		enabled = o.BlockAds()
	}
	return userJSON(map[string]any{"ok": true, "enabled": enabled, "block_ads": enabled})
}

// SetBlockAdsJSON persists the ad/malware block setting; it applies on
// the next connect.
func SetBlockAdsJSON(cacheDir string, enabled bool) (out string) {
	defer recoverJSON("SetBlockAdsJSON", &out)
	applied := enabled
	if o := currentOrch(); o != nil {
		applied = o.SetBlockAds(enabled)
	} else {
		orchestrator.SetBlockAdsSetting(cacheDir, enabled)
	}
	return userJSON(map[string]any{"ok": true, "enabled": applied, "block_ads": applied})
}

// MultihopJSON reports the two-hop chain setting (default off).
func MultihopJSON(cacheDir string) (out string) {
	defer recoverJSON("MultihopJSON", &out)
	enabled := orchestrator.MultihopSetting(cacheDir)
	if o := currentOrch(); o != nil {
		enabled = o.Multihop()
	}
	return userJSON(map[string]any{"ok": true, "enabled": enabled, "multihop": enabled})
}

// SetMultihopJSON persists the two-hop chain setting; it applies on
// the next connect.
func SetMultihopJSON(cacheDir string, enabled bool) (out string) {
	defer recoverJSON("SetMultihopJSON", &out)
	applied := enabled
	if o := currentOrch(); o != nil {
		applied = o.SetMultihop(enabled)
	} else {
		orchestrator.SetMultihopSetting(cacheDir, enabled)
	}
	return userJSON(map[string]any{"ok": true, "enabled": applied, "multihop": applied})
}
