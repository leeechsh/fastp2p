// Package control speaks the local FastP2P service protocol. The endpoint is
// provisioned by the service; there is deliberately no TCP fallback.
package control

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

type Peer struct{ Name, IP, Link string }
type Status struct {
	State, Host, Node, Error string
	Port                     int
	Configured, Wanted       bool
	Peers                    []Peer
}
type Request struct {
	Op    string `json:"op"`
	Host  string `json:"host,omitempty"`
	Port  int    `json:"port,omitempty"`
	Token string `json:"token,omitempty"`
}
type Client struct{ Path string }

func Default() Client {
	p := os.Getenv("FASTP2P_UI_SOCKET")
	if p == "" {
		if runtime.GOOS == "windows" {
			p = filepath.Join(os.Getenv("ProgramFiles"), "fastp2p", "control.sock")
		} else if runtime.GOOS == "darwin" {
			p = "/private/var/fastp2p/control.sock"
		} else {
			p = "/var/run/fastp2p-control.sock"
		}
	}
	return Client{p}
}

func (c Client) stream(ctx context.Context, req Request, consume func(Status) bool) error {
	var dial net.Dialer
	conn, err := dial.DialContext(ctx, "unix", c.Path)
	if err != nil {
		return errors.New("无法连接本机服务，请检查服务版本、运行状态和操作权限")
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	if err = json.NewEncoder(conn).Encode(req); err != nil {
		return errors.New("本机请求发送失败")
	}
	lines := bufio.NewScanner(conn)
	for lines.Scan() {
		var msg struct {
			OK     bool
			Error  string
			Status Status
		}
		if json.Unmarshal(lines.Bytes(), &msg) != nil {
			return errors.New("无法读取本机服务响应")
		}
		if !msg.OK {
			return errors.New(msg.Error)
		}
		if !consume(msg.Status) {
			return nil
		}
	}
	return errors.New("本机服务连接已关闭")
}
func (c Client) Do(ctx context.Context, req Request) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return c.stream(ctx, req, func(Status) bool { return false })
}

// Get returns the current status once.
func (c Client) Get(ctx context.Context) (Status, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var got Status
	err := c.stream(ctx, Request{Op: "status"}, func(s Status) bool { got = s; return false })
	return got, err
}
func (c Client) Watch(ctx context.Context, update func(Status)) {
	delay := time.Second
	for ctx.Err() == nil {
		err := c.stream(ctx, Request{Op: "watch"}, func(s Status) bool { delay = time.Second; update(s); return true })
		if ctx.Err() != nil {
			return
		}
		update(Status{State: "unavailable", Error: err.Error()})
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		if delay < 8*time.Second {
			delay *= 2
		}
	}
}
