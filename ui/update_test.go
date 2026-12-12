package main

import (
	"context"
	"github.com/leeechsh/fastpeer/ui/internal/control"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"strings"
	"testing"
	"time"

	"github.com/leeechsh/fastpeer/ui/internal/updater"
)

func TestUpdateCommands(t *testing.T) {
	oldLatest, oldCurrent, oldInstall := latestRelease, currentRelease, installRelease
	t.Cleanup(func() { latestRelease, currentRelease, installRelease = oldLatest, oldCurrent, oldInstall })
	const tag = "fastpeer-v99.0.1"
	checks := 0
	latestRelease = func(context.Context) (updater.Release, error) { checks++; return updater.Release{Tag: tag}, nil }
	currentRelease = func() string { return "fastpeer-v0.1.1" }
	installed := ""
	installRelease = func(s string) error { installed = s; return nil }
	if code, out, _ := run(t, "", "update", "--check"); code != 0 || !strings.Contains(out, "99.0.1") || installed != "" {
		t.Fatalf("check %s", out)
	}
	if code, _, _ := run(t, "n\n", "update"); code != 0 || installed != "" {
		t.Fatal("confirmation ignored")
	}
	if code, _, _ := run(t, "", "update", "--yes"); code != 0 || installed != tag {
		t.Fatal("noninteractive update")
	}
	prior := checks
	if code, _, _ := run(t, "y\n", "update", "--rollback"); code != 0 || installed != "rollback" || checks != prior {
		t.Fatal("rollback must work offline")
	}
	for _, args := range [][]string{{"update", "--rollback", "--check"}, {"update", "--url", "http://localhost/"}, {"update", "--check", "--yes"}} {
		if code, _, _ := run(t, "", args...); code != 2 {
			t.Fatal(args)
		}
	}
}

func TestUpdateUI(t *testing.T) {
	oldLatest, oldCurrent, oldInstall := latestRelease, currentRelease, installRelease
	t.Cleanup(func() { latestRelease, currentRelease, installRelease = oldLatest, oldCurrent, oldInstall })
	latestRelease = func(context.Context) (updater.Release, error) { return updater.Release{Tag: "fastpeer-v99.1.0"}, nil }
	currentRelease = func() string { return "fastpeer-v0.1.2" }
	updated := make(chan string, 1)
	installRelease = func(tag string) error { updated <- tag; return nil }
	for _, viewer := range []bool{true, false} {
		t.Run(map[bool]string{true: "viewer", false: "operator"}[viewer], func(t *testing.T) {
			t.Setenv("FASTP2P_UI_SOCKET", t.TempDir()+"/missing")
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				m := initialModel(cx, control.Status{State: "stopped", ReadOnly: viewer})
				return screen(cx, m)
			}, nsgotest.Size(540, 900))
			app.Press("id:check-update")
			app.WaitUntil(3*time.Second, func() bool {
				return app.Exists("text:FastPeer " + strings.TrimSpace(versionFile) + " · 后台 0.1.2 · GitHub 正式版 99.1.0")
			})
			if app.Exists("id:apply-update") == viewer {
				t.Fatal("incorrect update permission")
			}
			if !viewer {
				app.Press("id:apply-update")
				app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:" + updateComplete) })
				if <-updated != "fastpeer-v99.1.0" {
					t.Fatal("wrong target")
				}
			}
		})
	}
}
