//go:build windows

package asi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows/registry"
)

const windowsNetworkObserverID = "windows.powershell.readonly"

// WindowsNetworkObserver reads the active Windows default-route table and
// DNS-server configuration using a fixed, read-only PowerShell query. It also
// deliberately leaves DNS health UNKNOWN: configured resolver addresses do
// not prove reachability, and a system lookup may be answered by the hosts file.
// It never changes routes/DNS or controls the VPN.
type WindowsNetworkObserver struct {
	Timeout time.Duration
}

type windowsNetworkSnapshot struct {
	RouteCount int `json:"route_count"`
	DNSCount int `json:"dns_count"`
}

func (o WindowsNetworkObserver) ID() string { return windowsNetworkObserverID }

func (o WindowsNetworkObserver) Observe(ctx context.Context, now time.Time) ([]Observation, error) {
	if ctx == nil { return nil, fmt.Errorf("Windows observer context is nil") }
	if now.IsZero() { now = time.Now().UTC() }
	timeout := o.Timeout
	if timeout <= 0 || timeout > 5*time.Second { timeout = 2*time.Second }
	queryCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	const script = "$ErrorActionPreference='Stop'; $routes4=@(Get-NetRoute -PolicyStore ActiveStore -DestinationPrefix '0.0.0.0/0' -ErrorAction SilentlyContinue); $routes6=@(Get-NetRoute -PolicyStore ActiveStore -DestinationPrefix '::/0' -ErrorAction SilentlyContinue); $routes=@($routes4)+@($routes6); $dnsCount=0; if($routes.Count -gt 0){ $idx=($routes | Sort-Object RouteMetric | Select-Object -First 1 -ExpandProperty InterfaceIndex); $cfg=Get-DnsClientServerAddress -InterfaceIndex $idx -ErrorAction SilentlyContinue; $dnsCount=@($cfg | ForEach-Object { $_.ServerAddresses } | Where-Object { $_ }).Count }; [pscustomobject]@{route_count=$routes.Count;dns_count=$dnsCount} | ConvertTo-Json -Compress"
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`, registry.QUERY_VALUE)
	if err != nil { return nil, fmt.Errorf("open trusted Windows system registry key: %w",err) }
	systemRoot, _, valueErr := key.GetStringValue("SystemRoot")
	closeErr := key.Close()
	if valueErr != nil { return nil, fmt.Errorf("read trusted Windows SystemRoot: %w",valueErr) }
	if closeErr != nil { return nil, closeErr }
	if systemRoot == "" { return nil, fmt.Errorf("Windows SystemRoot is unavailable") }
	powershell := filepath.Join(systemRoot,"System32","WindowsPowerShell","v1.0","powershell.exe")
	cmd := exec.CommandContext(queryCtx, powershell, "-NoProfile", "-NonInteractive", "-Command", script)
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
	dnsState := StateUnknown
	observations := []Observation{
		{Kind:ObservationRouteState,State:routeState,Source:windowsNetworkObserverID,ObservedAt:now,ExpiresAt:now.Add(ttl)},
		{Kind:ObservationDNSState,State:dnsState,Source:windowsNetworkObserverID,ObservedAt:now,ExpiresAt:now.Add(ttl)},
	}
	if err := ValidateObserverBatch(windowsNetworkObserverID,now,observations); err != nil { return nil, err }
	return observations,nil
}
