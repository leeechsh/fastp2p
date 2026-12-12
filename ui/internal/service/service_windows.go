package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const coreName = "fastp2p.exe"

func installedBinary() string {
	return filepath.Join(os.Getenv("ProgramFiles"), "fastpeer", "fastp2p.exe")
}

func installed() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+windowsService, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

// The program and arguments travel in the environment, never in the script.
const script = `$ErrorActionPreference='Stop'
try { $p = Start-Process -FilePath $env:FASTP2P_ELEVATE_PROGRAM -ArgumentList $env:FASTP2P_ELEVATE_ARGS -Verb RunAs -Wait -PassThru -WindowStyle Hidden }
catch { [Console]::Error.WriteLine('canceled'); exit 1223 }
exit $p.ExitCode`

func elevate(ctx context.Context, program string, arguments []string, _ Action) error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "FASTP2P_ELEVATE_PROGRAM="+program, "FASTP2P_ELEVATE_ARGS="+strings.Join(arguments, " "))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1223 {
		return ErrCanceled
	}
	if err != nil {
		return failure(out, "命令退出码 "+strings.TrimPrefix(err.Error(), "exit status "))
	}
	return nil
}

// quiet keeps a console program from flashing a window over the tray.
func quiet(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

func activity(_ context.Context) activityState {
	manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return unknown
	}
	defer windows.CloseServiceHandle(manager)
	name, _ := windows.UTF16PtrFromString(windowsService)
	handle, err := windows.OpenService(manager, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return unknown
	}
	service := mgr.Service{Handle: handle}
	defer service.Close()
	state, err := service.Query()
	if err != nil {
		return unknown
	}
	switch state.State {
	case svc.Running:
		return active
	case svc.Stopped:
		return inactive
	}
	return unknown
}

func changeActivity(ctx context.Context, a Action) error {
	want, verb := inactive, "stop"
	if a == Start {
		want, verb = active, "start"
	}
	if activity(ctx) == want {
		return nil
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	err = elevate(ctx, filepath.Join(dir, "sc.exe"), []string{verb, windowsService}, a)
	if err != nil && activity(ctx) != want {
		return err
	}
	return waitActivity(ctx, want)
}
