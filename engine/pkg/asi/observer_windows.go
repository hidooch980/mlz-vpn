//go:build windows

package asi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"time"
)

const windowsNetworkObserverID = "windows.iphelper.readonly"

// WindowsNetworkObserver reads the active Windows default-route table and
// DNS-server configuration using fixed, read-only PowerShell queries. It does
// not probe public hosts, change routes/DNS, or control the VPN.
type WindowsNetworkObserver struct {
	Timeout time.Duration
}

type windowsNetworkSnapshot struct {
	RouteCount int `json:"route_count"`
	DNSCount int `json:"dns_count"`
}

func (o WindowsNetworkObserver) ID() string { return windowsNetworkObserverID }

func (o WindowsNetworkObserver) Observe(ctx context.Context, now time.Time) ([]Observation, error) {
	if now.IsZero() { now = time.Now().UTC() }
	timeout := o.Timeout
	if timeout <= 0 || timeout > 5*time.Second { timeout = 2*time.Second }
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	const script = "$ErrorActionPreference='Stop'; $routes=@(Get-NetRoute -PolicyStore ActiveStore -DestinationPrefix '0.0.0.0/0' -ErrorAction SilentlyContinue); $dnsCount=0; if($routes.Count -gt 0){ $idx=($routes | Sort-Object RouteMetric | Select-Object -First 1 -ExpandProperty InterfaceIndex); $cfg=Get-DnsClientServerAddress -InterfaceIndex $idx -ErrorAction SilentlyContinue; $dnsCount=@($cfg | ForEach-Object { $_.ServerAddresses } | Where-Object { $_ }).Count }; [pscustomobject]@{route_count=$routes.Count;dns_count=$dnsCount} | ConvertTo-Json -Compress"
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	stdout, err := cmd.StdoutPipe()
	if err != nil { return nil, err }
	if err := cmd.Start(); err != nil { return nil, fmt.Errorf("start read-only Windows network query: %w", err) }
	raw, readErr := io.ReadAll(io.LimitReader(stdout, 16<<10+1))
	waitErr := cmd.Wait()
	if readErr != nil { return nil, readErr }
	if len(raw) == 0 || len(raw) > 16<<10 { return nil, fmt.Errorf("Windows network query output size is invalid") }
	if waitErr != nil { return nil, fmt.Errorf("Windows network query failed: %w", waitErr) }
	var snapshot windowsNetworkSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil { return nil, fmt.Errorf("decode Windows network snapshot: %w", err) }
	if snapshot.RouteCount < 0 || snapshot.DNSCount < 0 || snapshot.RouteCount > 4096 || snapshot.DNSCount > 256 {
		return nil, fmt.Errorf("Windows network snapshot counters are invalid")
	}
	ttl := 30*time.Second
	routeState := StateDown
	if snapshot.RouteCount > 0 { routeState = StateUp }
	// A configured resolver is not proof of DNS reachability; report UNKNOWN
	// until an approved, privacy-preserving resolver health probe exists.
	observations := []Observation{
		{Kind:ObservationRouteState,State:routeState,Source:windowsNetworkObserverID,ObservedAt:now,ExpiresAt:now.Add(ttl)},
		{Kind:ObservationDNSState,State:StateUnknown,Source:windowsNetworkObserverID,ObservedAt:now,ExpiresAt:now.Add(ttl)},
	}
	if err := ValidateObserverBatch(windowsNetworkObserverID,now,observations); err != nil { return nil, err }
	return observations,nil
}
