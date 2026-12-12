package updater

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func assetOf(name string, b []byte) asset {
	return asset{Name: name, Size: int64(len(b)), State: "uploaded", Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(b))}
}
func TestRejectRelease(t *testing.T) {
	no, yes := false, true
	a, b := names("fastpeer-v1.2.3", "windows-x86_64")
	m := metadata{"fastpeer-v1.2.3", &no, &no, []asset{assetOf(a, []byte("archive")), assetOf(b, []byte("core"))}}
	for _, tc := range []struct {
		name   string
		change func(*metadata)
	}{
		{"missing", func(d *metadata) { d.Assets = d.Assets[:1] }},
		{"duplicate", func(d *metadata) { d.Assets = append(d.Assets, d.Assets[0]) }},
		{"large", func(d *metadata) { d.Assets[0].Size = limit + 1 }},
		{"digest", func(d *metadata) { d.Assets[1].Digest = "sha256:abc" }},
		{"draft", func(d *metadata) { d.Draft = &yes }},
		{"pre", func(d *metadata) { d.Prerelease = &yes }},
		{"path", func(d *metadata) { d.Tag += "/evil" }},
	} {
		d := m
		d.Assets = append([]asset{}, m.Assets...)
		tc.change(&d)
		data, _ := json.Marshal(d)
		if _, err := parse(data, "windows-x86_64"); err == nil {
			t.Fatal(tc.name)
		}
	}
	r := Release{Tag: m.Tag}
	if ok, err := r.Available("fastpeer-v1.2.2", r.Tag); !ok || err != nil {
		t.Fatal("core behind")
	}
	if ok, err := r.Available(r.Tag, "fastpeer-v1.2.2"); !ok || err != nil {
		t.Fatal("UI behind")
	}
	for _, v := range []string{"development", "fastpeer-v1.2.4", ""} {
		if ok, err := r.Available(v, r.Tag); ok || err == nil {
			t.Fatal(v)
		}
	}
	for _, dest := range []string{"http://release-assets.githubusercontent.com/a", "https://release-assets.githubusercontent.com.bad/a", "https://evil@release-assets.githubusercontent.com/a"} {
		req, _ := http.NewRequest("GET", dest, nil)
		from, _ := http.NewRequest("GET", "https://github.com/x", nil)
		if redirect(req, []*http.Request{from}) == nil {
			t.Fatal(dest)
		}
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(q *http.Request) (*http.Response, error) { return f(q) }

func TestPackageDownload(t *testing.T) {
	before := client
	t.Cleanup(func() { client = before })
	for _, variant := range []string{"ok", "tamper", "duplicate", "link", "wrong-core", "missing"} {
		t.Run(variant, func(t *testing.T) {
			var data bytes.Buffer
			w := zip.NewWriter(&data)
			add := func(name string) {
				h := zip.FileHeader{Name: "fastpeer-1.2.3-windows-x86_64/" + name}
				if variant == "link" && name == "fastpeer.exe" {
					h.SetMode(os.ModeSymlink | 0777)
				}
				dst, err := w.CreateHeader(&h)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = io.WriteString(dst, name); err != nil {
					t.Fatal(err)
				}
			}
			add("fastp2p.exe")
			add("../../outside")
			if variant != "missing" {
				add("fastpeer.exe")
			}
			if variant == "duplicate" {
				add("fastp2p.exe")
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			a, b := names("fastpeer-v1.2.3", "windows-x86_64")
			no := false
			m := metadata{"fastpeer-v1.2.3", &no, &no, []asset{assetOf(a, data.Bytes()), assetOf(b, []byte("fastp2p.exe"))}}
			if variant == "wrong-core" {
				m.Assets[1] = assetOf(b, []byte("mismatch"))
			}
			info, _ := json.Marshal(m)
			r, err := parse(info, "windows-x86_64")
			if err != nil {
				t.Fatal(err)
			}
			if variant == "tamper" {
				data.Bytes()[1] ^= 1
			}
			client = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != "https://github.com/"+repo+"/releases/download/"+r.Tag+"/"+a {
					t.Fatal(req.URL)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data.Bytes()))}, nil
			})}
			root := t.TempDir()
			stage := filepath.Join(root, "stage")
			if err = os.Mkdir(stage, 0700); err != nil {
				t.Fatal(err)
			}
			err = r.download(context.Background(), stage)
			if (err == nil) != (variant == "ok") {
				t.Fatalf("download result: %v", err)
			}
			if _, e := os.Stat(filepath.Join(root, "outside")); !os.IsNotExist(e) {
				t.Fatal("escaped archive")
			}
		})
	}
}

// Releases before the app icon have no Resources; later ones carry the icon.
func TestMacIconOptional(t *testing.T) {
	for _, icon := range []bool{false, true} {
		var data bytes.Buffer
		w := zip.NewWriter(&data)
		members := []string{macBins + "fastp2p", macBins + "fastpeer", "FastPeer.app/Contents/Info.plist", "FastPeer.app/Contents/_CodeSignature/CodeResources"}
		if icon {
			members = append(members, macIcon)
		}
		for _, name := range members {
			dst, err := w.Create("fastpeer-1.2.3-macos-arm64/" + name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = io.WriteString(dst, name); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		archive := filepath.Join(root, "release.zip")
		if err := os.WriteFile(archive, data.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
		a, b := names("fastpeer-v1.2.3", "macos-arm64")
		r := Release{Tag: "fastpeer-v1.2.3", platform: "macos-arm64", archive: asset{Name: a}, core: assetOf(b, []byte(macBins+"fastp2p"))}
		stage := filepath.Join(root, "stage")
		if err := r.unpack(archive, stage); err != nil {
			t.Fatal(icon, err)
		}
		if _, err := os.Stat(filepath.Join(stage, filepath.FromSlash(macIcon))); (err == nil) != icon {
			t.Fatal(icon, err)
		}
	}
}

// Optional local smoke test using an unmodified release, no binaries executed.
func TestPublishedPackages(t *testing.T) {
	dir := os.Getenv("FASTPEER_TEST_RELEASE")
	if dir == "" {
		t.Skip("set FASTPEER_TEST_RELEASE to a local 0.1.2 release directory")
	}
	for _, target := range []string{"linux-x86_64", "linux-aarch64", "macos-arm64", "macos-x86_64", "windows-x86_64"} {
		a, b := names("fastpeer-v0.1.2", target)
		raw, err := os.ReadFile(filepath.Join(dir, b))
		if err != nil {
			t.Fatal(err)
		}
		r := Release{Tag: "fastpeer-v0.1.2", platform: target, archive: asset{Name: a}, core: assetOf(b, raw)}
		if err = r.unpack(filepath.Join(dir, a), t.TempDir()); err != nil {
			t.Fatal(target, err)
		}
	}
}
