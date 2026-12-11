package main

import (
	"bytes"
	"encoding/json"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/leeechsh/fastp2p/ui/internal/control"
	"github.com/leeechsh/fastp2p/ui/internal/service"
)

// fakeControl answers like the C service: configure saves, connect goes online.
func fakeControl(t *testing.T) *[]control.Request {
	t.Helper()
	ln, err := net.Listen("unix", filepath.Join(t.TempDir(), "s"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	t.Setenv("FASTP2P_UI_SOCKET", ln.Addr().String())
	old := inspect
	t.Cleanup(func() { inspect = old })
	inspect = func() service.State { return service.State{Checked: true, Installed: true} }
	var mu sync.Mutex
	var got []control.Request
	state := control.Status{State: "stopped"}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			var r control.Request
			if json.NewDecoder(c).Decode(&r) == nil {
				mu.Lock()
				got = append(got, r)
				reply := map[string]any{"ok": true}
				switch r.Op {
				case "configure":
					if r.Host == "bad.example" {
						reply = map[string]any{"ok": false, "error": "请为此服务器输入 Token"}
					} else {
						state.Host, state.Port, state.Configured = r.Host, r.Port, true
					}
				case "connect":
					state.State, state.Wanted, state.Node = "online", true, "lab-node"
					state.Peers = []control.Peer{{Name: "peer-a", IP: "10.1.1.2", Link: "direct"}}
				}
				reply["status"] = state
				mu.Unlock()
				json.NewEncoder(c).Encode(reply)
			}
			c.Close()
		}
	}()
	return &got
}

func run(t *testing.T, input string, args ...string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	handled, code := runCLI(args, strings.NewReader(input), &out, &errs)
	if !handled {
		t.Fatal("not handled")
	}
	return code, out.String(), errs.String()
}

func TestCLI(t *testing.T) {
	got := fakeControl(t)
	token := "4" + strings.Repeat("2", 15)
	code, out, errs := run(t, token+"\n", "configure", "--server", "gw.example.test", "--token-stdin")
	if code != 0 || !strings.Contains(out, "gw.example.test:27183") || strings.Contains(out+errs, token) {
		t.Fatalf("%d %q %q", code, out, errs)
	}
	if r := (*got)[0]; r.Op != "configure" || r.Host != "gw.example.test" || r.Port != 27183 || r.Token != token {
		t.Fatalf("%+v", r)
	}
	if code, _, errs = run(t, "123\n", "configure", "--server", "gw.example.test", "--token-stdin"); code == 0 || !strings.Contains(errs, "16 位") {
		t.Fatal("short token accepted")
	}
	if code, _, errs = run(t, "", "configure", "--server", "bad.example:443", "--token-stdin"); code == 0 || !strings.Contains(errs, "请为此服务器输入 Token") {
		t.Fatal("service error not shown")
	}
	if code, _, _ = run(t, "", "configure"); code == 0 {
		t.Fatal("missing server accepted")
	}
	code, out, _ = run(t, "", "connect", "--wait", "3")
	if code != 0 || !strings.Contains(out, "已登录网关 · lab-node") || !strings.Contains(out, "peer-a  10.1.1.2  ·  直连") {
		t.Fatalf("%d %q", code, out)
	}
	if code, out, _ = run(t, "", "status"); code != 0 || !strings.Contains(out, "网关：gw.example.test:27183") {
		t.Fatal(out)
	}
	if code, _, _ = run(t, "", "nonsense"); code != 2 {
		t.Fatal("unknown command accepted")
	}
	if handled, _ := runCLI(nil, nil, nil, nil); handled {
		t.Fatal("no arguments must open the interface")
	}
}

func TestSplitServer(t *testing.T) {
	for in, want := range map[string]string{
		"vpn.example.com":     "vpn.example.com 27183",
		"vpn.example.com:443": "vpn.example.com 443",
		"[2001:db8::1]:27183": "2001:db8::1 27183",
		"2001:db8::1":         "2001:db8::1 27183",
		" 192.0.2.1:8443 ":    "192.0.2.1 8443",
	} {
		h, p, err := splitServer(in)
		if err != nil || h+" "+strconv.Itoa(p) != want {
			t.Fatalf("%q: %s %d %v", in, h, p, err)
		}
	}
	for _, bad := range []string{"", "host:0", "host:x", ":27183"} {
		if _, _, err := splitServer(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}

func TestFastPeerVersionWithoutBackend(t *testing.T) {
	t.Setenv("FASTP2P_UI_SOCKET", filepath.Join(t.TempDir(), "absent"))
	code, out, errs := run(t, "", "--version")
	if code != 0 || out != productLabel+"\n" || !strings.HasPrefix(out, "FastPeer ") || errs != "" {
		t.Fatalf("version = %d %q %q", code, out, errs)
	}
}
