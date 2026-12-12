//go:build windows

package asi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os/exec"
	"time"
)

const windowsNetworkObserverID = "windows.iphelper.readonly"

// WindowsNetworkObserver reads the active Windows default-route table and
// DNS-server configuration using a fixed, read-only PowerShell query. It also
// performs one bounded lookup of a fixed public hostname to test resolver
// reachability. It never changes routes/DNS or controls the VPN.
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
	queryCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	const script = "$ErrorActionPreference='Stop'; $routes=@(Get-NetRoute -PolicyStore ActiveStore -DestinationPrefix '0.0.0.0/0' -ErrorAction SilentlyContinue); $dnsCount=0; if($routes.Count -gt 0){ $idx=($routes | Sort-Object RouteMetric | Select-Object -First 1 -ExpandProperty InterfaceIndex); $cfg=Get-DnsClientServerAddress -InterfaceIndex $idx -ErrorAction SilentlyContinue; $dnsCount=@($cfg | ForEach-Object { $_.ServerAddresses } | Where-Object { $_ }).Count }; [pscustomobject]@{route_count=$routes.Count;dns_count=$dnsCount} | ConvertTo-Json -Compress"
	cmd := exec.CommandContext(queryCtx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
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
	// Probe the system resolver with one fixed, non-user-specific hostname. This
	// proves resolver reachability only; it does not prove that the query used
	// the VPN tunnel or that the resolved destination is reachable.
	dnsState := StateDown
	dnsCtx, dnsCancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer dnsCancel()
	if answers, dnsErr := net.DefaultResolver.LookupHost(dnsCtx, "example.com"); dnsErr == nil && len(answers) > 0 {
		dnsState = StateUp
	}
	observations := []Observation{
		{Kind:ObservationRouteState,State:routeState,Source:windowsNetworkObserverID,ObservedAt:now,ExpiresAt:now.Add(ttl)},
		{Kind:ObservationDNSState,State:dnsState,Source:windowsNetworkObserverID,ObservedAt:now,ExpiresAt:now.Add(ttl)},
	}
	if err := ValidateObserverBatch(windowsNetworkObserverID,now,observations); err != nil { return nil, err }
	return observations,nil
}
