package service

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBundledAndCommand(t *testing.T) {
	dir := t.TempDir()
	core := filepath.Join(dir, "it's core")
	if err := os.WriteFile(core, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FASTP2P_UI_CORE", core)
	if Bundled() != core {
		t.Fatal("bundled core not found")
	}
	t.Setenv("FASTP2P_UI_CORE", dir)
	if Bundled() != "" {
		t.Fatal("a directory is not a program")
	}
	if got, want := sudoCommand(core, Install.args()), "sudo '"+dir+"/it'\\''s core' setup-service"; got != want {
		t.Fatalf("got %s", got)
	}
	if got := sudoCommand("/p", Uninstall.args()); got != "sudo '/p' uninstall --keep-config" {
		t.Fatal(got)
	}
	if got := sudoCommand("/p", Purge.args()); got != "sudo '/p' uninstall" {
		t.Fatal(got)
	}
}

func TestFailureMessage(t *testing.T) {
	if got := failure([]byte("first\nfastp2p: the service did not keep running.\n"), "x").Error(); got != "后台服务操作失败：fastp2p: the service did not keep running." {
		t.Fatal(got)
	}
	if got := failure([]byte("a\rlast\r"), "x").Error(); got != "后台服务操作失败：last" {
		t.Fatal(got)
	}
	if got := failure(nil, "fallback").Error(); got != "后台服务操作失败：fallback" {
		t.Fatal(got)
	}
}

func TestInspectWithoutCore(t *testing.T) {
	t.Setenv("FASTP2P_UI_CORE", filepath.Join(t.TempDir(), "absent"))
	s := Inspect()
	if !s.Checked || s.Core != "" || s.Outdated {
		t.Fatalf("%+v", s)
	}
	if runtime.GOOS == "linux" && os.Geteuid() != 0 {
		if err := Run(t.Context(), Install); err == nil {
			t.Fatal("install without a core succeeded")
		}
	}
}

func TestOutdatedComparesReleases(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses shell scripts as stand-in programs")
	}
	dir := t.TempDir()
	program := func(name, tag string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\necho "+tag+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	old := program("old", "fastp2p-client-v2.0.204-cslee.4")
	newer := program("new", "fastp2p-client-v2.0.204-cslee.10")
	same := program("same", "fastp2p-client-v2.0.204-cslee.10")
	dev := program("dev", "development")
	if !outdated(newer, old) {
		t.Fatal("a newer shipped program must offer the update")
	}
	// The gateway updated the service past the shipped program: never downgrade.
	if outdated(old, newer) || outdated(same, newer) {
		t.Fatal("offered a downgrade or a no-op update")
	}
	// Development builds have no tag; different files count as different.
	if !outdated(dev, newer) {
		t.Fatal("development build not compared by content")
	}
	peer := ParseTag("fastpeer-v0.1.1")
	if peer == nil || !Newer(peer, ParseTag("fastp2p-client-v9.9.999-cslee.99")) || Newer(ParseTag("fastp2p-client-v2.0.204-cslee.10"), peer) ||
		!Newer(ParseTag("fastpeer-v0.10.0"), ParseTag("fastpeer-v0.9.9")) || Newer(peer, peer) {
		t.Error("fastpeer tags out of order")
	}
	for _, bad := range []string{"fastpeer-v0.1", "fastpeer-v01.1.1", "fastpeer-v0.1.1-rc1", "development"} {
		if ParseTag(bad) != nil {
			t.Error("accepted", bad)
		}
	}
	if ShortTag("fastpeer-v0.1.1") != "0.1.1" || ShortTag("fastp2p-client-v2.0.204-cslee.8") != "旧版 cslee.8" {
		t.Error(ShortTag("fastpeer-v0.1.1"), ShortTag("fastp2p-client-v2.0.204-cslee.8"))
	}
	if ParseTag("fastp2p-client-v2.0.204") != nil || ParseTag(" fastp2p-client-v1.2.3-cslee.4\n") == nil {
		t.Fatal("tag parsing")
	}
}

// The tray looks for the service under the name the core registers.
func TestWindowsServiceName(t *testing.T) {
	src, err := os.ReadFile("../../../src/service.c")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "#define SERVICE_TITLE L\""+windowsService+"\"\n") {
		t.Fatalf("src/service.c does not register the %q service", windowsService)
	}
}

func TestLifecycleActionsNeverUninstall(t *testing.T) {
	for _, a := range []Action{Stop, Start} {
		if args := a.args(); args != nil {
			t.Fatalf("lifecycle action reached installer: %v", args)
		}
	}
}
