package updater

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeechsh/fastpeer/ui/internal/manifest"
)

func assetOf(name string, b []byte) asset {
	return asset{Name: name, Size: int64(len(b)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(b))}
}
func testIndex(tag string, override ...asset) manifest.Index {
	m := manifest.Index{Schema: 1, Repository: repo, Tag: tag}
	for _, target := range []string{"macos-arm64", "macos-x86_64", "linux-x86_64", "linux-aarch64", "windows-x86_64"} {
		a, c := names(tag, target)
		for _, name := range []string{a, c} {
			value := assetOf(name, []byte(name))
			for _, o := range override {
				if o.Name == name {
					value = o
				}
			}
			m.Assets = append(m.Assets, value)
		}
	}
	return m
}
func signTest(t *testing.T, m manifest.Index) ([]byte, string) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string][]byte{"payload": payload, "signature": ed25519.Sign(key, payload)})
	if err != nil {
		t.Fatal(err)
	}
	return data, string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}
func TestRejectRelease(t *testing.T) {
	const tag = "fastpeer-v1.2.3"
	for _, tc := range []struct {
		name   string
		change func(*manifest.Index)
	}{
		{"missing", func(m *manifest.Index) { m.Assets = m.Assets[:1] }},
		{"duplicate", func(m *manifest.Index) { m.Assets = append(m.Assets, m.Assets[0]) }},
		{"large", func(m *manifest.Index) { m.Assets[0].Size = limit + 1 }},
		{"digest", func(m *manifest.Index) { m.Assets[0].Digest = "sha256:abc" }},
		{"repository", func(m *manifest.Index) { m.Repository = "other/repo" }},
		{"schema", func(m *manifest.Index) { m.Schema++ }},
		{"path", func(m *manifest.Index) { m.Tag += "/evil" }},
	} {
		m := testIndex(tag)
		tc.change(&m)
		data, pub := signTest(t, m)
		if _, err := manifest.Verify(data, pub); err == nil {
			t.Fatal(tc.name)
		}
	}
	r := Release{Tag: tag}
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
		if manifest.Redirect(req, []*http.Request{from}) == nil {
			t.Fatal(dest)
		}
	}
}

func TestManifestAuthenticity(t *testing.T) {
	index := testIndex("fastpeer-v1.2.3")
	data, pub := signTest(t, index)
	if _, err := manifest.Verify(data, manifest.PublicKey); err == nil {
		t.Fatal("trusted a foreign signer")
	}
	var env map[string][]byte
	if err := json.Unmarshal(data, &env); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"payload", "signature"} {
		env[field][0] ^= 1
		raw, err := json.Marshal(env)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = manifest.Verify(raw, pub); err == nil {
			t.Fatal("accepted tampered", field)
		}
		env[field][0] ^= 1
	}
	raw, _ := json.Marshal(index)
	if _, err := manifest.Verify(raw, pub); err == nil {
		t.Fatal("accepted unsigned index")
	}
}
func TestManifestRedirectChain(t *testing.T) {
	request := func(url string) *http.Request {
		r, err := http.NewRequest("GET", url, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := request(latest)
	tagged := request("https://github.com/" + repo + "/releases/download/fastpeer-v1.2.3/update.json")
	cdn := request("https://release-assets.githubusercontent.com/a")
	if manifest.Redirect(tagged, []*http.Request{first}) != nil || manifest.Redirect(cdn, []*http.Request{first, tagged}) != nil {
		t.Fatal("legitimate release redirect refused")
	}
	for _, url := range []string{"https://github.com/other/repo/releases/download/fastpeer-v1.2.3/update.json", tagged.URL.String() + ".exe", tagged.URL.String() + "?next=evil"} {
		if manifest.Redirect(request(url), []*http.Request{first}) == nil {
			t.Fatal(url)
		}
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(q *http.Request) (*http.Response, error) { return f(q) }

func TestMirrorManifestFallback(t *testing.T) {
	original := client
	t.Cleanup(func() { client = original })
	data, pub := signTest(t, testIndex("fastpeer-v1.2.3"))
	for _, reason := range []string{"http", "signature", "outdated"} {
		t.Run(reason, func(t *testing.T) {
			var hosts []string
			wanted := "fastpeer-v1.2.3"
			if reason == "outdated" {
				wanted = "fastpeer-v1.2.4"
			}
			client = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
				hosts = append(hosts, req.URL.Host)
				body, status := data, 200
				if req.URL.Host == "gh.cslee.cc" {
					if reason == "http" {
						status = 502
					}
					if reason == "signature" {
						body = []byte("{}")
					}
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body))}, nil
			})}
			r, err := latestFor(context.Background(), "linux-x86_64", pub, wanted)
			if err != nil || r.Tag != "fastpeer-v1.2.3" || strings.Join(hosts, ",") != "gh.cslee.cc,github.com" {
				t.Fatal(hosts, r.Tag, err)
			}
		})
	}
}

func TestPackageDownload(t *testing.T) {
	before := client
	t.Cleanup(func() { client = before })
	for _, variant := range []string{"ok", "mirror-corrupt", "tamper", "duplicate", "link", "wrong-core", "missing"} {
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
			core := assetOf(b, []byte("fastp2p.exe"))
			if variant == "wrong-core" {
				core = assetOf(b, []byte("mismatch"))
			}
			r, err := releaseFor(testIndex("fastpeer-v1.2.3", assetOf(a, data.Bytes()), core), "windows-x86_64")
			if err != nil {
				t.Fatal(err)
			}
			if variant == "tamper" {
				data.Bytes()[1] ^= 1
			}
			client = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
				if variant == "mirror-corrupt" && req.URL.Host == "gh.cslee.cc" {
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("truncated package"))}, nil
				}
				if (req.URL.Host != "github.com" && req.URL.Host != "gh.cslee.cc") || req.URL.Path != "/"+repo+"/releases/download/"+r.Tag+"/"+a {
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
			if (err == nil) != (variant == "ok" || variant == "mirror-corrupt") {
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
