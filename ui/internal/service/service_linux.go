package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
)

const coreName = "fastp2p"

func installedBinary() string { return "/usr/local/fastpeer/fastp2p" }

func installed() bool {
	for _, p := range []string{"/etc/systemd/system/fastpeer.service", "/etc/init.d/fastpeer"} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

// The terminal interface owns the screen, so it cannot hand the terminal to
// sudo. It shows the command instead, unless it already runs as root.
func elevate(ctx context.Context, program string, arguments []string, _ Action) error {
	if os.Geteuid() != 0 {
		return ManualError{sudoCommand(program, arguments)}
	}
	out, err := exec.CommandContext(ctx, program, arguments...).CombinedOutput()
	if err != nil {
		return failure(out, err.Error())
	}
	return nil
}

func quiet(*exec.Cmd) {}

func managerCommand(verb string) (string, []string) {
	if _, err := os.Stat("/run/systemd/system"); err == nil {
		return "/usr/bin/systemctl", []string{verb, "fastpeer.service"}
	}
	return "/etc/init.d/fastpeer", []string{verb}
}

func activity(ctx context.Context) activityState {
	program, args := managerCommand("status")
	if program == "/usr/bin/systemctl" {
		args[0] = "is-active"
	}
	err := exec.CommandContext(ctx, program, args...).Run()
	if err == nil {
		return active
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 3 {
		return inactive
	}
	return unknown
}

func changeActivity(ctx context.Context, a Action) error {
	verb := "stop"
	if a == Start {
		verb = "start"
	}
	program, args := managerCommand(verb)
	// A cached sudo ticket or command-specific sudo rule works inside the TUI.
	// Never let sudo take over the terminal while NSGo is reading it.
	if os.Geteuid() != 0 {
		const sudo = "/usr/bin/sudo"
		check := append([]string{"-n", "-l", "--", program}, args...)
		if exec.CommandContext(ctx, sudo, check...).Run() != nil {
			return ManualError{sudoCommand(program, args)}
		}
		run := append([]string{"-n", "--", program}, args...)
		out, err := exec.CommandContext(ctx, sudo, run...).CombinedOutput()
		if err != nil {
			return failure(out, err.Error())
		}
		return nil
	}
	return elevate(ctx, program, args, a)
}
