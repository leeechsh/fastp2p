//go:build nsgotui

package main

import (
	"os"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

func main() {
	handleWorker()
	if handled, code := runCLI(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); handled {
		os.Exit(code)
	}
	nsgo.Run(func(cx *core.Scope) core.Node { return screen(cx, newModel(cx)) })
}
