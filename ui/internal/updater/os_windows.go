package updater

import (
	"errors"
	"fmt"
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

// The SCM can report STOPPED before the service process releases its image.
// Pin the original process while the SCM's PID is valid, before requesting stop.
type serviceControl interface {
	Query() (svc.Status, error)
	Control(svc.Cmd) (svc.Status, error)
}

func stopService(s serviceControl, deadline time.Time) error {
	var process windows.Handle
	var pid uint32
	defer func() {
		if process != 0 {
			windows.CloseHandle(process)
		}
	}()
	requested := false
	for time.Now().Before(deadline) {
		state, err := s.Query()
		if err != nil {
			return err
		}
		switch state.State {
		case svc.Stopped:
			if process == 0 {
				return nil // already stopped when queried
			}
			ms := max(0, time.Until(deadline).Milliseconds())
			result, err := windows.WaitForSingleObject(process, uint32(ms))
			if err != nil {
				return fmt.Errorf("wait for fastpeer PID %d: %w", pid, err)
			}
			if result != windows.WAIT_OBJECT_0 {
				return fmt.Errorf("wait for fastpeer PID %d: %w", pid, windows.ERROR_TIMEOUT)
			}
			return nil
		case svc.StopPending:
			if process == 0 {
				return errors.New("服务正在由其他进程停止，无法确认旧核心已退出")
			}
		case svc.Running, svc.Paused:
			if process == 0 {
				pid = state.ProcessId
				if pid == 0 {
					return errors.New("无法取得运行中服务的进程 ID")
				}
				process, err = windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
				if err != nil {
					return fmt.Errorf("open fastpeer PID %d: %w", pid, err)
				}
			}
			if state.ProcessId != pid {
				return errors.New("停止期间服务进程已改变")
			}
			if !requested {
				_, err = s.Control(svc.Stop)
				if err != nil && !errors.Is(err, windows.ERROR_SERVICE_CANNOT_ACCEPT_CTRL) && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
					return err
				}
				requested = err == nil
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("waiting for fastpeer service to stop: %w", windows.ERROR_TIMEOUT)
}

// Detached gateway workers have no console. Keep terminal failures in the
// installation's protected state directory, including the numeric native error.
func (l layout) recordError(operation string, err error) error {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		err = fmt.Errorf("%s (Win32 %d): %w", operation, uint32(errno), err)
	} else {
		err = fmt.Errorf("%s: %w", operation, err)
	}
	f, openErr := os.OpenFile(l.state("update.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if openErr != nil {
		return errors.Join(err, openErr)
	}
	_, writeErr := fmt.Fprintln(f, time.Now().Format(time.RFC3339Nano), err)
	return errors.Join(err, writeErr, f.Close())
}

func (l layout) rename(src, dst string) error {
	deadline := time.Now().Add(3 * time.Second)
	for {
		err := os.Rename(src, dst)
		if err == nil {
			return nil
		}
		// Mapped executables can also return ACCESS_DENIED or USER_MAPPED_FILE.
		busy := errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION) ||
			errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_USER_MAPPED_FILE)
		if !busy || !time.Now().Before(deadline) {
			return l.recordError("rename", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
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
		if target == svc.Stopped {
			if err := stopService(s, time.Now().Add(45*time.Second)); err != nil {
				return l.recordError("stop fastpeer", err)
			}
			return nil
		}
		requested := false
		for i := 0; i < 180; i++ {
			state, err := s.Query()
			if err != nil || state.State == target {
				return err
			}
			if state.State == svc.Stopped {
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
