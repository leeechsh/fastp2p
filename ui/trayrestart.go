//go:build !nsgotui && (darwin || windows)

package main

import (
	"os"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

// An update replaces the tray's program under it, whether the tray or the
// gateway started the update. The running tray keeps the old one in memory,
// so it starts again once a different program has settled at its path.
const restartPoll = 5 * time.Second

type programStamp struct {
	size    int64
	modTime time.Time
}

func stampOf(path string) (programStamp, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return programStamp{}, false
	}
	return programStamp{info.Size(), info.ModTime()}, true
}

// replaced reports a change once two polls agree on a new program, so a
// swap still in progress never starts a half-installed tray.
type replacedWatch struct {
	start, pending programStamp
	seen           bool
}

func (w *replacedWatch) poll(now programStamp, ok bool) bool {
	if !ok || now == w.start {
		w.seen = false
		return false
	}
	if w.seen && now == w.pending {
		return true
	}
	w.pending, w.seen = now, true
	return false
}

func restartWhenReplaced(cx *core.Scope) {
	path, err := os.Executable()
	if err != nil {
		return
	}
	start, ok := stampOf(path)
	if !ok {
		return
	}
	w := &replacedWatch{start: start}
	go func() {
		for range time.Tick(restartPoll) {
			if w.poll(stampOf(path)) {
				cx.Post(func() { desktop.Restart(cx) })
				return
			}
		}
	}()
}
