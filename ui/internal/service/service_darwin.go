package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

const coreName = "fastp2p"

func installedBinary() string { return "/usr/local/fastpeer/fastp2p" }

func installed() bool {
	_, err := os.Stat("/Library/LaunchDaemons/top.fastpeer.plist")
	return err == nil
}

// The program and its arguments reach the shell only through quoted form, so
// a path with spaces or quotes cannot change the command.
const script = `on run argv
set command to ""
repeat with i from 2 to count of argv
set command to command & quoted form of (item i of argv) & " "
end repeat
do shell script command & "2>&1" with prompt (item 1 of argv) with administrator privileges
end run`

var appleError = regexp.MustCompile(`(?s)execution error: (.*?)\s*\((-?\d+)\)\s*$`)

func prompt(a Action) string {
	switch a {
	case Start:
		return "FastPeer 要启动网络后台服务。"
	case Stop:
		return "FastPeer 要停止网络后台服务，当前隧道将断开，配置和节点身份会保留。"
	case Install:
		return "FastPeer 要安装或更新网络后台服务。创建虚拟网卡需要管理员权限，之后连接和断开不再需要。"
	case Uninstall:
		return "FastPeer 要卸载网络后台服务，保留配置和节点身份。"
	default:
		return "FastPeer 要卸载网络后台服务，并删除配置和节点身份。"
	}
}

func elevate(ctx context.Context, program string, arguments []string, a Action) error {
	args := append([]string{"-e", script, prompt(a), program}, arguments...)
	out, err := exec.CommandContext(ctx, "/usr/bin/osascript", args...).CombinedOutput()
	if err == nil {
		return nil
	}
	text := strings.TrimSpace(string(out))
	if m := appleError.FindStringSubmatch(text); m != nil {
		if m[2] == "-128" {
			return ErrCanceled
		}
		return failure([]byte(m[1]), "管理员授权失败")
	}
	return failure(out, err.Error())
}

func quiet(*exec.Cmd) {}

const job = "system/top.fastpeer"

func activity(ctx context.Context) activityState {
	out, err := exec.CommandContext(ctx, "/bin/launchctl", "print", job).Output()
	if err == nil {
		if strings.Contains(string(out), "\n\tstate = running\n") {
			return active
		}
		return transitioning
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 113 {
		return inactive
	}
	return unknown
}

func changeActivity(ctx context.Context, a Action) error {
	want, args := inactive, []string{"bootout", job}
	state := activity(ctx)
	if a == Start {
		want, args = active, []string{"bootstrap", "system", "/Library/LaunchDaemons/top.fastpeer.plist"}
		if state == transitioning {
			args = []string{"kickstart", job}
		}
	}
	if state == want {
		return nil
	}
	if err := elevate(ctx, "/bin/launchctl", args, a); err != nil {
		if activity(ctx) == want {
			return nil
		}
		return err
	}
	return waitActivity(ctx, want)
}
