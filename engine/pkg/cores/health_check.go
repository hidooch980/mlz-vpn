package cores

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/updater"
)

type boundedHealthOutput struct {
	mu sync.Mutex
	data []byte
	limit int
}

func (b *boundedHealthOutput) Write(p []byte)(int,error){
	b.mu.Lock()
	defer b.mu.Unlock()
	n:=len(p)
	remaining:=b.limit-len(b.data)
	if remaining>0 {
		if remaining>n { remaining=n }
		b.data=append(b.data,p[:remaining]...)
	}
	return n,nil
}

// NewCoreHealthCheck returns a bounded, non-network health check for the
// supported desktop core CLI. It starts the candidate only with its version
// command; it never loads a tunnel config or opens a listener.
func NewCoreHealthCheck(component string) updater.CoreHealthCheck {
	return func(installed updater.InstalledCore) error {
		if component!="sing-box" && component!="xray" {
			return fmt.Errorf("no isolated CLI health check is defined for %q",component)
		}
		if installed.EntryPointPath=="" { return fmt.Errorf("candidate entry point path is empty") }
		expectedName:=component
		if runtime.GOOS=="windows"{expectedName += ".exe"}
		if !strings.EqualFold(filepath.Base(installed.EntryPointPath),expectedName){return fmt.Errorf("candidate entry point does not match %s",component)}
		ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second)
		defer cancel()
		cmd:=exec.CommandContext(ctx,installed.EntryPointPath,"version")
		hideWindow(cmd)
		output:=&boundedHealthOutput{limit:8<<10}
		cmd.Stdout=output
		cmd.Stderr=output
		if err:=cmd.Run();err!=nil {
			if ctx.Err()!=nil { return fmt.Errorf("%s candidate version probe timed out: %w",component,ctx.Err()) }
			return fmt.Errorf("%s candidate version probe failed: %w",component,err)
		}
		output.mu.Lock()
		emptyOutput := strings.TrimSpace(string(output.data)) == ""
		output.mu.Unlock()
		if emptyOutput {
			return fmt.Errorf("%s candidate returned empty version output",component)
		}
		return nil
	}
}
