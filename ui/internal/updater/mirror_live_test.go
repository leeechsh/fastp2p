package updater

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// Run explicitly on a real client host. All downloaded programs stay in a
// temporary directory. No update order or service-manager action is issued.
func TestLiveMirrorDownload(t *testing.T) {
	mode := os.Getenv("FASTPEER_TEST_MIRROR")
	if mode != "mirror" && mode != "fallback" {
		t.Skip("live mirror check disabled")
	}
	original := client
	defer func() { client = original }()
	copyClient := *original
	var mirrorCalls, originCalls int
	copyClient.Transport = transport(func(req *http.Request) (*http.Response, error) {
		host := req.URL.Host
		if strings.HasPrefix(req.URL.String(), mirror+"/") {
			mirrorCalls++
			if mode == "fallback" {
				return nil, errors.New("simulated mirror outage")
			}
		} else if host == "github.com" {
			originCalls++
		}
		return original.Transport.RoundTrip(req)
	})
	client = &copyClient
	ctx := context.Background()
	start := time.Now()
	r, err := Latest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	manifestTime := time.Since(start)
	dir := t.TempDir()
	start = time.Now()
	if err = r.download(ctx, dir); err != nil {
		t.Fatal(err)
	}
	downloadTime := time.Since(start)
	l := installed()
	l.dir = dir
	l.profile = l.path("absent.conf")
	if err = l.prepare(dir); err != nil {
		t.Fatal(err)
	}
	if err = l.validate(dir, r.Tag); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s %s bytes=%d manifest=%s download+unpack=%s mirror requests=%d github requests=%d", mode, r.Tag, r.archive.Size, manifestTime, downloadTime, mirrorCalls, originCalls)
	if mirrorCalls != 2 || (originCalls > 0) != (mode == "fallback") {
		t.Fatal("unexpected origin selection")
	}
}
