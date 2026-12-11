package service

import (
	"context"
	"os"
	"os/exec"
)

const coreName = "fastp2p"

func installedBinary() string { return "/usr/local/fastp2p/fastp2p" }

func installed() bool {
	for _, p := range []string{"/etc/systemd/system/fastp2p-client.service", "/etc/init.d/fastp2p"} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

// The terminal interface owns the screen, so it cannot hand the terminal to
// sudo. It shows the command instead, unless it already runs as root.
func elevate(ctx context.Context, program string, a Action) error {
	if os.Geteuid() != 0 {
		return ManualError{Command(program, a)}
	}
	out, err := exec.CommandContext(ctx, program, a.args()...).CombinedOutput()
	if err != nil {
		return failure(out, err.Error())
	}
	return nil
}

func quiet(*exec.Cmd) {}
