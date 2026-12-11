//go:build !nsgotui && (darwin || windows)

package main

import (
	"testing"
	"time"

	"github.com/leeechsh/fastp2p/ui/internal/service"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

var desktopEnv = nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop})

func TestTrayOffersInstallAndOpensSettings(t *testing.T) {
	actions := fakeService(t, service.State{Checked: true}, nil)
	app := nsgotest.StartApp(t, trayApp, desktopEnv)
	app.WaitUntil(3*time.Second, func() bool { return len(app.Surfaces()) > 0 })
	settings := app.Surface("index:0")
	settings.Find("id:server")
	settings.Find("id:service")
	app.ClickTray("index:0", core.MouseButtonRight)
	app.ChoosePopup("安装后台服务…")
	if a := <-actions; a != service.Install {
		t.Fatal("unexpected action")
	}
}

func TestTrayPurgeAsksFirst(t *testing.T) {
	actions := fakeService(t, service.State{Checked: true, Installed: true}, nil)
	app := nsgotest.StartApp(t, trayApp, desktopEnv)
	app.ClickTray("index:0", core.MouseButtonRight)
	app.ChoosePopup("后台服务", "卸载并删除配置…")
	if len(app.Alerts()) != 1 {
		t.Fatal("no confirmation")
	}
	app.Answer(0)
	if len(actions) != 0 {
		t.Fatal("canceled purge ran")
	}
	app.ClickTray("index:0", core.MouseButtonRight)
	app.ChoosePopup("后台服务", "卸载并删除配置…")
	app.Answer(1)
	if a := <-actions; a != service.Purge {
		t.Fatal("unexpected action")
	}
}
