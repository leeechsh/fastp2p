package updater

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUpdateSupervisorRunsOutsideLaunchdInOwnProcessGroup(t *testing.T) {
	dir := t.TempDir()
	helper := filepath.Join(dir, "helper")
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	id := hex.EncodeToString(nonce[:])
	// A regression to launchctl submit must not leave a test job behind.
	label := "top.fastpeer.update." + id
	t.Cleanup(func() { _ = exec.Command("/bin/launchctl", "remove", label).Run() })
	const script = `#!/bin/sh
cd "$(dirname "$0")" || exit 1
printf '%s\n' "$@" "$$" "$(ps -o pgid= -p $$)" > started.tmp && mv started.tmp started
exit 1
`
	if err := os.WriteFile(helper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if err := detach(helper, "fastpeer-v1.2.3", id); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		data, err := os.ReadFile(filepath.Join(dir, "started"))
		if os.IsNotExist(err) {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		args := strings.Fields(string(data))
		if err != nil || len(args) != 5 || args[0] != "--supervise-update" || args[1] != "fastpeer-v1.2.3" || args[2] != id || args[3] != args[4] {
			t.Fatalf("supervisor arguments and process group: %q, %v", data, err)
		}
		if exec.Command("/bin/launchctl", "list", label).Run() == nil {
			t.Fatal("supervisor registered a launchd job")
		}
		return
	}
	t.Fatal("supervisor did not start")
}
