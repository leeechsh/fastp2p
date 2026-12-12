//go:build darwin || linux

package updater

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"runtime"
	"syscall"
)

func installed() layout {
	l := layout{dir: "/usr/local/fastpeer", profile: "/etc/fastpeer/config.conf", core: "fastp2p", ui: "fastpeer", helper: "fastpeer-update"}
	if runtime.GOOS == "darwin" {
		l.app = "/Applications/FastPeer.app"
	}
	return l
}
func (l layout) rename(src, dst string) error { return os.Rename(src, dst) }
func privileged() bool                        { return os.Geteuid() == 0 }
func quiet(*exec.Cmd)                         {}
func trusted(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if (!info.Mode().IsRegular() && !info.IsDir()) || info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0022 != 0 {
		return errors.New("安装路径非 root 所有或允许其他账户修改，请重新运行安装脚本")
	}
	return nil
}
func acquire(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		return nil, errBusy
	}
	return f, nil
}
