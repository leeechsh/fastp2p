package updater

import (
	"errors"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

func elevate(helper, tag string) error {
	const script = `on run argv
 do shell script (quoted form of (item 1 of argv) & " --apply-release " & quoted form of (item 2 of argv)) with prompt "FastPeer 要替换核心和界面，并重启网络服务。" with administrator privileges
 end run`
	out, err := exec.Command("/usr/bin/osascript", "-e", script, helper, tag).CombinedOutput()
	if err != nil {
		return errors.New("授权取消或更新失败 " + strings.TrimSpace(string(out)))
	}
	return nil
}
func detach(helper, tag, id string) error {
	// launchd tears down the service's process group on bootout. Give the
	// supervisor its own session so it can restart the service and then exit.
	cmd := exec.Command(helper, "--supervise-update", tag, id)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
func (l layout) lifecycle(ready func(string, bool) error) lifecycle {
	ctl := func(args ...string) error { return command("/bin/launchctl", args...) }
	loaded := func() bool { return ctl("print", "system/top.fastpeer") == nil }
	stop := func() error {
		if loaded() {
			if err := ctl("bootout", "system/top.fastpeer"); err != nil {
				return err
			}
		}
		for i := 0; i < 100; i++ {
			if !loaded() {
				return nil
			}
			time.Sleep(200 * time.Millisecond)
		}
		return errors.New("后台服务无法停止")
	}
	start := func() error { return ctl("bootstrap", "system", "/Library/LaunchDaemons/top.fastpeer.plist") }
	return lifecycle{ready: ready, stop: stop, start: start}
}
