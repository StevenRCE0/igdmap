//go:build windows

package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/svc"
)

// MaybeRunWindowsService starts the SCM dispatcher when the process was launched
// by the Windows service control manager. handled is true when the process ran
// as a service and main should exit with code.
func MaybeRunWindowsService() (code int, handled bool) {
	isService, err := svc.IsWindowsService()
	if err != nil || !isService {
		return 0, false
	}
	if err := svc.Run(Name, &windowsService{}); err != nil {
		fmt.Fprintf(os.Stderr, "error: windows service: %v\n", err)
		return 1, true
	}
	return 0, true
}

type windowsService struct{}

func (windowsService) Execute(args []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending}

	logFile, log := openServiceLog()
	if logFile != nil {
		defer logFile.Close()
	}

	keeper, err := keeperFromArgs(os.Args[1:], log)
	if err != nil {
		fmt.Fprintf(log, "igdmap: %v\n", err)
		changes <- svc.Status{State: svc.Stopped}
		return false, 1
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		_ = keeper.Run(ctx)
		close(done)
	}()

	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for c := range r {
		switch c.Cmd {
		case svc.Interrogate:
			changes <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			changes <- svc.Status{State: svc.StopPending}
			cancel()
			<-done
			changes <- svc.Status{State: svc.Stopped}
			return false, 0
		}
	}
	cancel()
	<-done
	return false, 0
}

func openServiceLog() (*os.File, *os.File) {
	dir := os.Getenv("ProgramData")
	if dir == "" {
		dir = `C:\ProgramData`
	}
	dir = filepath.Join(dir, "igdmap")
	_ = os.MkdirAll(dir, 0o755)
	f, err := os.OpenFile(filepath.Join(dir, "service.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, os.Stderr
	}
	return f, f
}
