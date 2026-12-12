package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"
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

func elevate(ctx context.Context, program string, a Action) error {
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "FASTP2P_ELEVATE_PROGRAM="+program, "FASTP2P_ELEVATE_ARGS="+strings.Join(a.args(), " "))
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
