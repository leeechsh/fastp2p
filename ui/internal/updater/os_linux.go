package updater

import (
	"errors"
	"os"
	"os/exec"
)

func elevate(_ string, tag string) error {
	cmd := "sudo fastpeer update"
	if tag == "rollback" {
		cmd += " --rollback"
	}
	return errors.New("请在终端运行 " + cmd)
}
func detach(helper, tag, id string) error {
	if _, err := os.Stat("/run/systemd/system"); err == nil {
		return command("/usr/bin/systemd-run", "--quiet", "--collect", "--service-type=exec", helper, "--supervise-update", tag, id)
	}
	cmd := exec.Command(helper, "--supervise-update", tag, id)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
func (l layout) lifecycle(ready func(string, bool) error) lifecycle {
	run := func(action string) error {
		if _, err := os.Stat("/run/systemd/system"); err == nil {
			return command("/usr/bin/systemctl", action, "fastpeer.service")
		}
		return command("/etc/init.d/fastpeer", action)
	}
	return lifecycle{ready: ready, stop: func() error { return run("stop") }, start: func() error { return run("start") }}
}
