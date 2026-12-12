package updater

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

// This child stays alive after the simulated SCM has reported STOPPED.
func TestUpdateServiceChild(t *testing.T) {
	if os.Getenv("FASTPEER_TEST_WAIT_ON_STDIN") == "1" {
		_, _ = io.Copy(io.Discard, os.Stdin)
	}
}

type stoppingService struct {
	pid             uint32
	requested       bool
	reportedStopped chan struct{}
}

func (s *stoppingService) Query() (svc.Status, error) {
	if !s.requested {
		return svc.Status{State: svc.Running, ProcessId: s.pid}, nil
	}
	select {
	case <-s.reportedStopped:
	default:
		close(s.reportedStopped)
	}
	return svc.Status{State: svc.Stopped}, nil
}

func (s *stoppingService) Control(cmd svc.Cmd) (svc.Status, error) {
	if cmd != svc.Stop {
		return svc.Status{}, fmt.Errorf("unexpected control %d", cmd)
	}
	s.requested = true
	return svc.Status{State: svc.StopPending}, nil
}

func TestUpdateWaitsForOriginalServiceProcess(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		t.Run(fmt.Sprintf("timeout=%t", timeout), func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestUpdateServiceChild$")
			cmd.Env = append(os.Environ(), "FASTPEER_TEST_WAIT_ON_STDIN=1")
			in, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err = cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { in.Close(); _ = cmd.Process.Kill(); _ = cmd.Wait() })
			service := &stoppingService{pid: uint32(cmd.Process.Pid), reportedStopped: make(chan struct{})}
			limit := 5 * time.Second
			if timeout {
				limit = time.Second
			}
			done := make(chan error, 1)
			go func() { done <- stopService(service, time.Now().Add(limit)) }()
			select {
			case <-service.reportedStopped:
			case err := <-done:
				t.Fatalf("stop returned before STOPPED: %v", err)
			case <-time.After(5 * time.Second):
				t.Fatal("SCM was not queried after stop")
			}
			if timeout {
				if err := <-done; !errors.Is(err, windows.ERROR_TIMEOUT) {
					t.Fatalf("live process: %v", err)
				}
				return
			}
			select {
			case err := <-done:
				t.Fatalf("stop returned with original PID still alive: %v", err)
			case <-time.After(100 * time.Millisecond):
			}
			if err := in.Close(); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestUpdateWindowsLockedCore(t *testing.T) {
	for _, persistent := range []bool{false, true} {
		t.Run(fmt.Sprintf("persistent=%t", persistent), func(t *testing.T) {
			l, stage := fixture(t)
			// Windows os.Open omits FILE_SHARE_DELETE: reads succeed but the
			// installed core cannot be renamed while this handle is open.
			lock, err := os.Open(l.path(l.core))
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Close()
			stops, starts := 0, 0
			released := make(chan error, 1)
			life := lifecycle{stop: func() error {
				stops++
				if stops == 1 && !persistent {
					go func() {
						// Wait until the updater has actually replaced a preceding
						// file before releasing the core, independently of CPU load.
						deadline := time.Now().Add(2 * time.Second)
						for time.Now().Before(deadline) {
							if data, _ := os.ReadFile(l.path(l.helper)); string(data) == "new" {
								break
							}
							time.Sleep(10 * time.Millisecond)
						}
						time.Sleep(200 * time.Millisecond)
						released <- lock.Close()
					}()
				}
				return nil
			}, start: func() error { starts++; return nil }, ready: func(string, bool) error { return nil }}
			err = l.swap(life, stage, "target", true)
			if persistent {
				var errno windows.Errno
				if !errors.As(err, &errno) || (errno != windows.ERROR_SHARING_VIOLATION && errno != windows.ERROR_ACCESS_DENIED) {
					t.Fatalf("lost Win32 rename failure: %v", err)
				}
				data, readErr := os.ReadFile(l.state("update.log"))
				if readErr != nil || !strings.Contains(string(data), fmt.Sprintf("Win32 %d", errno)) || !strings.Contains(string(data), l.path(l.core)) {
					t.Fatalf("missing persistent diagnostic: %s (%v)", data, readErr)
				}
				if stops != 2 || starts != 1 {
					t.Fatalf("rollback stops=%d starts=%d", stops, starts)
				}
				expect(t, l, "old")
			} else {
				if releaseErr := <-released; releaseErr != nil {
					t.Fatal(releaseErr)
				}
				if err != nil || stops != 1 || starts != 1 {
					t.Fatalf("retry: %v stops=%d starts=%d", err, stops, starts)
				}
				expect(t, l, "new")
				backup, err := l.snapshot("previous")
				if err != nil {
					t.Fatal(err)
				}
				if data, err := os.ReadFile(filepath.Join(backup, l.core)); err != nil || string(data) != "old" {
					t.Fatalf("missing previous core: %q %v", data, err)
				}
			}
			if _, err := os.Stat(l.state("pending")); !os.IsNotExist(err) {
				t.Fatalf("unexpected pending journal: %v", err)
			}
		})
	}
}
