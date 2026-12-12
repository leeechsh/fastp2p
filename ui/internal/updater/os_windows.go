package updater

import (
	"errors"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// An elevation request must not derive its executable from a caller-supplied environment.
func installed() layout {
	programs, e1 := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	data, e2 := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if e1 != nil || e2 != nil {
		return layout{}
	}
	return layout{dir: filepath.Join(programs, "fastpeer"), profile: filepath.Join(data, "fastpeer", "config.conf"), core: "fastp2p.exe", ui: "fastpeer.exe", helper: "fastpeer-update.exe"}
}
func trusted(path string) error {
	if !filepath.IsAbs(path) {
		return errVerify
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attr, err := windows.GetFileAttributes(p)
	if err != nil {
		return err
	}
	if attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errVerify
	}
	return nil
}
func privileged() bool { return windows.GetCurrentProcessToken().IsElevated() }
func quiet(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}
func acquire(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{}); err != nil {
		f.Close()
		return nil, errBusy
	}
	return f, nil
}
func elevate(helper, tag string) error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	const script = `$ErrorActionPreference='Stop'
 $p=Start-Process -FilePath $env:FASTPEER_WORKER -ArgumentList @('--apply-release',$env:FASTPEER_TAG) -Verb RunAs -Wait -PassThru -WindowStyle Hidden
 exit $p.ExitCode`
	cmd := exec.Command(filepath.Join(dir, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", script)
	quiet(cmd)
	cmd.Env = append(os.Environ(), "FASTPEER_WORKER="+helper, "FASTPEER_TAG="+tag)
	if err = cmd.Run(); err != nil {
		return errors.New("授权已取消或更新失败，请在管理员 PowerShell 中检查服务状态")
	}
	return nil
}
func detach(helper, tag, id string) error {
	cmd := exec.Command(helper, "--supervise-update", tag, id)
	quiet(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
func (l layout) lifecycle(ready func(string, bool) error) lifecycle {
	change := func(target svc.State) error {
		m, err := mgr.Connect()
		if err != nil {
			return err
		}
		defer m.Disconnect()
		s, err := m.OpenService("fastpeer")
		if err != nil {
			return err
		}
		defer s.Close()
		requested := false
		for i := 0; i < 180; i++ {
			state, err := s.Query()
			if err != nil || state.State == target {
				return err
			}
			if target == svc.Stopped && state.State == svc.Running && !requested {
				_, err = s.Control(svc.Stop)
				if err != nil && !errors.Is(err, windows.ERROR_SERVICE_CANNOT_ACCEPT_CTRL) && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
					return err
				}
				requested = err == nil
			} else if target == svc.Running && state.State == svc.Stopped {
				if requested {
					break
				}
				if err = s.Start(); err != nil {
					return err
				}
				requested = true
			}
			time.Sleep(250 * time.Millisecond)
		}
		return errors.New("服务未能切换状态")
	}
	return lifecycle{ready: ready, stop: func() error { return change(svc.Stopped) }, start: func() error { return change(svc.Running) }}
}
