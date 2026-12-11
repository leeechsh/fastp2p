package control

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestDialError(t *testing.T) {
	for _, tt := range []struct {
		platform string
		cause    error
		want     string
	}{
		{"windows", syscall.Errno(10013), "FastP2P Operators"},
		{"windows", os.ErrPermission, "FastP2P Operators"},
		{"windows", syscall.Errno(10061), "拒绝连接"},
		{"windows", os.ErrNotExist, "未找到"},
		{"linux", os.ErrPermission, "用户组"},
		{"linux", syscall.Errno(10013), "无法连接本机服务"},
	} {
		wrapped := &net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", tt.cause)}
		if got := dialError(wrapped, tt.platform); !strings.Contains(got.Error(), tt.want) {
			t.Errorf("%s %v: %s", tt.platform, tt.cause, got)
		}
	}
}

func TestViewerFallback(t *testing.T) {
	dir := t.TempDir()
	c := Client{Path: filepath.Join(dir, "c"), statusPath: filepath.Join(dir, "s")}
	t.Setenv("FASTP2P_UI_SOCKET", c.Path)
	if private := Default(); private.Path != c.Path || private.statusPath != "" {
		t.Fatal("private endpoint must never fall back to the system service")
	}
	type call struct {
		path    string
		request Request
	}
	calls := make(chan call, 12)
	listen := func(path string) {
		t.Helper()
		l, err := net.Listen("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				conn, err := l.Accept()
				if err != nil {
					return
				}
				conn.SetDeadline(time.Now().Add(2 * time.Second))
				var req Request
				if json.NewDecoder(conn).Decode(&req) == nil {
					calls <- call{path, req}
					// Even a malformed viewer reply cannot grant operator rights.
					enc := json.NewEncoder(conn)
					for _, state := range []string{"online", "stopped"} {
						enc.Encode(map[string]any{"ok": true, "status": Status{
							State: state, Host: "private.invalid", Port: 27183, Configured: true,
							Peers: []Peer{{Name: "visible"}},
						}})
						if req.Op != "watch" {
							break
						}
					}
				}
				conn.Close()
			}
		}()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	expect := func(path string, req Request) {
		t.Helper()
		select {
		case got := <-calls:
			if got.path != path || got.request != req {
				t.Fatal("wrong socket or unexpected request fields")
			}
		case <-ctx.Done():
			t.Fatal("missing request")
		}
	}
	listen(c.statusPath)
	for _, op := range []string{"configure", "connect", "disconnect", "unknown"} {
		if c.Do(ctx, Request{Op: op, Token: "sentinel"}) == nil {
			t.Fatalf("forwarded %s", op)
		}
	}
	if err := c.Do(ctx, Request{Op: "status", Token: "sentinel", Host: "private.invalid", Port: 27183}); err != nil {
		t.Fatal(err)
	}
	expect(c.statusPath, Request{Op: "status"})
	var seen []Status
	watch, stop := context.WithCancel(ctx)
	defer stop()
	c.Watch(watch, func(s Status) {
		seen = append(seen, s)
		if len(seen) == 3 {
			stop()
		}
	})
	expect(c.statusPath, Request{Op: "watch"})
	if len(seen) != 3 || seen[0].State != "online" || seen[1].State != "stopped" || seen[2].State != "unavailable" || len(seen[0].Peers) != 1 {
		t.Fatal("missing updates or disconnect")
	}
	for _, s := range seen {
		if !s.ReadOnly || s.Host != "" || s.Port != 0 || s.Configured {
			t.Fatal("viewer gained access")
		}
	}
	listen(c.Path)
	s, err := c.Get(ctx)
	if err != nil || s.ReadOnly || s.Host != "private.invalid" || !s.Configured {
		t.Fatal("operator control not preferred", err)
	}
	expect(c.Path, Request{Op: "status"})
	if err := c.Do(ctx, Request{Op: "connect"}); err != nil {
		t.Fatal(err)
	}
	expect(c.Path, Request{Op: "connect"})
}
