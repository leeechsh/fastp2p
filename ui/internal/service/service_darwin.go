package service

import (
	"context"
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
	case Install:
		return "FastPeer 要安装或更新网络后台服务。创建虚拟网卡需要管理员权限，之后连接和断开不再需要。"
	case Uninstall:
		return "FastPeer 要卸载网络后台服务，保留配置和节点身份。"
	default:
		return "FastPeer 要卸载网络后台服务，并删除配置和节点身份。"
	}
}

func elevate(ctx context.Context, program string, a Action) error {
	args := append([]string{"-e", script, prompt(a), program}, a.args()...)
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
