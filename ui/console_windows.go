package main

import (
	"golang.org/x/sys/windows"
	"os"
)

// The tray is a GUI executable. Keep inherited pipes for scripted probes.
func attachConsole() {
	stdin, stdout, stderr := os.Stdin, os.Stdout, os.Stderr
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")
	if r, _, _ := proc.Call(0xffffffff); r == 0 {
		return
	}
	attach := func(f *os.File, name string, mode int) *os.File {
		if _, err := f.Stat(); err == nil {
			return f
		}
		if handle, err := os.OpenFile(name, mode, 0); err == nil {
			return handle
		}
		return f
	}
	os.Stdin = attach(stdin, "CONIN$", os.O_RDONLY)
	os.Stdout = attach(stdout, "CONOUT$", os.O_WRONLY)
	os.Stderr = attach(stderr, "CONOUT$", os.O_WRONLY)
}
