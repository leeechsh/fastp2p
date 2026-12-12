package updater

import (
	"errors"
	"github.com/leeechsh/fastpeer/ui/internal/control"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0755); err != nil {
		t.Fatal(err)
	}
}
func fixture(t *testing.T) (layout, string) {
	t.Helper()
	l := layout{dir: t.TempDir(), core: "core", ui: "ui", helper: "updater"}
	stage := l.state("stage-test")
	for _, dst := range l.files() {
		put(t, dst, "old")
		put(t, filepath.Join(stage, filepath.Base(dst)), "new")
	}
	put(t, l.path("profile"), "unchanged")
	return l, stage
}
func expect(t *testing.T, l layout, want string) {
	t.Helper()
	for _, dst := range append(l.files(), l.path("profile")) {
		expected := want
		if dst == l.path("profile") {
			expected = "unchanged"
		}
		if b, err := os.ReadFile(dst); err != nil || string(b) != expected {
			t.Fatalf("%s: %q %v", dst, b, err)
		}
	}
}
func TestRollbackAndManualRestore(t *testing.T) {
	for _, failure := range []string{"none", "start", "readiness", "second-rename", "last-rename", "stop"} {
		t.Run(failure, func(t *testing.T) {
			l, stage := fixture(t)
			starts, stops := 0, 0
			fail := errors.New("injected")
			if failure == "second-rename" || failure == "last-rename" {
				name := l.core
				if failure == "second-rename" {
					name = l.helper
				}
				if err := os.Remove(filepath.Join(stage, name)); err != nil {
					t.Fatal(err)
				}
			}
			life := lifecycle{
				stop: func() error {
					stops++
					if failure == "stop" {
						return fail
					}
					return nil
				},
				start: func() error {
					starts++
					if failure == "start" && starts == 1 {
						return fail
					}
					return nil
				},
				ready: func(tag string, wanted bool) error {
					if tag != "target" || !wanted {
						t.Fatal("lost target or intent")
					}
					expect(t, l, "new")
					if failure == "readiness" {
						return fail
					}
					return nil
				},
			}
			err := l.swap(life, stage, "target", true)
			if failure != "none" {
				if err == nil || starts < 1 || stops < 1 {
					t.Fatal("failed update not recovered", err, starts, stops)
				}
				expect(t, l, "old")
			} else {
				if err != nil {
					t.Fatal(err)
				}
				expect(t, l, "new")
				life.ready = func(s string, wanted bool) error {
					if wanted {
						t.Fatal("offline user reconnected")
					}
					return nil
				}
				previous, err := l.snapshot("previous")
				if err != nil {
					t.Fatal(err)
				}
				if err = l.swap(life, previous, "prior", false); err != nil {
					t.Fatal(err)
				}
				expect(t, l, "old")
			}
			if _, err = os.Stat(l.state("pending")); !os.IsNotExist(err) {
				t.Fatal("journal left after recovery")
			}
		})
	}
}
func TestInterruptedAndFailedRestore(t *testing.T) {
	l, stage := fixture(t)
	failed := errors.New("restart failed")
	n := 0
	life := lifecycle{stop: func() error {
		n++
		if n == 2 {
			return failed
		}
		return nil
	}, start: func() error { return failed }}
	if err := l.swap(life, stage, "new", true); err == nil || !strings.Contains(err.Error(), "pending") {
		t.Fatalf("lost rollback image %v", err)
	}
	life.start = func() error { return nil }
	if err := l.restore(life); err != nil {
		t.Fatal(err)
	}
	expect(t, l, "old")
}
func TestLockAndWorkerPolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	f, err := acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if f2, err := acquire(path); !errors.Is(err, errBusy) {
		if f2 != nil {
			f2.Close()
		}
		t.Fatal("parallel transaction")
	}
	for _, args := range [][]string{{"--gateway-update", "rollback"}, {"--gateway-update", "fastpeer-v1.2.3", "url"}, {"--apply-release", "../evil"}, {"--supervise-update", "rollback", "x"}} {
		if handled, ret := Worker(args); !handled || ret == 0 || ret == 42 {
			t.Fatal("unsafe args", args)
		}
	}
}

func TestHealthRequiresRunningReleaseAndIntent(t *testing.T) {
	for _, test := range []struct {
		state, tag string
		wanted, ok bool
	}{
		{"online", "new", true, true}, {"online", "old", true, false}, {"connecting", "new", true, false},
		{"failed", "new", true, false}, {"stopped", "new", false, true}, {"online", "new", false, false},
	} {
		s := control.Status{State: test.state, ReleaseTag: test.tag, Wanted: test.wanted}
		if ready(s, "new", test.wanted, true) != test.ok || ready(s, "new", !test.wanted, true) {
			t.Fatal(test)
		}
	}
}

func TestManualHealthWithGatewayUnavailable(t *testing.T) {
	for _, state := range []string{"connecting", "reconnecting"} {
		s := control.Status{State: state, ReleaseTag: "new", Wanted: true}
		if !ready(s, "new", true, false) || ready(s, "new", true, true) || ready(s, "old", true, false) {
			t.Fatal(state)
		}
		s.Error = "login rejected"
		if ready(s, "new", true, false) {
			t.Fatal("accepted explicit failure")
		}
	}
}
