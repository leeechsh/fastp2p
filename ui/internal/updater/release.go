// Package updater installs the service and the user interface as one release.
// The gateway and the UI can supply a requested tag, never an origin or a path.
package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/leeechsh/fastpeer/ui/internal/manifest"
	"github.com/leeechsh/fastpeer/ui/internal/service"
)

const (
	mirror = "https://gh.cslee.cc"
	github = "https://github.com"
	repo   = manifest.Repository
	latest = manifest.Latest
	prefix = "fastpeer-v"
	limit  = 128 << 20
)

type asset = manifest.Asset
type Release struct {
	Tag           string
	archive, core asset
	platform      string
}

func validTag(s string) bool {
	return strings.HasPrefix(s, prefix) && strings.TrimSpace(s) == s && service.ParseTag(s) != nil
}
func platform() string {
	target := map[string]string{"darwin/amd64": "macos-x86_64", "darwin/arm64": "macos-arm64", "windows/amd64": "windows-x86_64", "linux/amd64": "linux-x86_64", "linux/arm64": "linux-aarch64"}
	return target[runtime.GOOS+"/"+runtime.GOARCH]
}
func names(tag, target string) (string, string) { return manifest.Names(tag, target) }

func releaseFor(m manifest.Index, target string) (Release, error) {
	r := Release{Tag: m.Tag, platform: target}
	archive, core := names(m.Tag, target)
	for _, a := range m.Assets {
		switch a.Name {
		case archive:
			r.archive = a
		case core:
			r.core = a
		}
	}
	if r.archive.Name == "" || r.core.Name == "" {
		return Release{}, errors.New("此版本没有当前平台的完整安装包")
	}
	return r, nil
}

var client = &http.Client{
	Transport:     &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, DisableCompression: true},
	CheckRedirect: manifest.Redirect,
}

func open(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, errors.New("发行地址无效")
	}
	req.Header.Set("User-Agent", "FastPeer-Updater")
	resp, err := client.Do(req)
	// Signed redirect URLs and their query parameters must not reach the UI.
	if err != nil {
		return nil, errors.New("连接 GitHub 失败，请检查网络或证书")
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub 返回 HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}
func Latest(ctx context.Context) (Release, error) {
	return latestFor(ctx, platform(), manifest.PublicKey, "")
}

// Each origin has its own deadline so a stalled mirror cannot consume the GitHub retry.
func latestFor(ctx context.Context, target, publicKey, wantedTag string) (Release, error) {
	path := strings.TrimPrefix(latest, github)
	release, mirrorErr := readManifest(ctx, mirror+path, target, publicKey, 8*time.Second)
	if mirrorErr == nil && (wantedTag == "" || release.Tag == wantedTag) {
		return release, nil
	}
	if ctx.Err() != nil {
		return Release{}, ctx.Err()
	}
	release, err := readManifest(ctx, latest, target, publicKey, 20*time.Second)
	if err != nil {
		return Release{}, errors.Join(mirrorErr, err)
	}
	return release, nil
}

func readManifest(ctx context.Context, url, target, publicKey string, timeout time.Duration) (Release, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	body, err := open(ctx, url)
	if err != nil {
		return Release{}, err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, manifest.MaxSize+1))
	if err != nil || len(data) > manifest.MaxSize {
		return Release{}, errors.New("读取发行信息失败")
	}
	index, err := manifest.Verify(data, publicKey)
	if err != nil {
		return Release{}, err
	}
	return releaseFor(index, target)
}

func (r Release) Available(core, ui string) (bool, error) {
	a, b, c := service.ParseTag(r.Tag), service.ParseTag(core), service.ParseTag(ui)
	if a == nil || b == nil || c == nil {
		return false, errors.New("仅支持已安装的正式版客户端")
	}
	if service.Newer(b, a) || service.Newer(c, a) {
		return false, errors.New("已安装的版本更新，拒绝降级")
	}
	return service.Newer(a, b) || service.Newer(a, c), nil
}
func matches(a asset, reader io.Reader) bool {
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(reader, a.Size+1))
	return err == nil && n == a.Size && a.Digest == "sha256:"+hex.EncodeToString(h.Sum(nil))
}
func (r Release) download(ctx context.Context, dir string) error {
	path := "/" + repo + "/releases/download/" + r.Tag + "/" + r.archive.Name
	name := filepath.Join(dir, "package")
	err := r.fetchArchive(ctx, mirror+path, name, 90*time.Second)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if retryErr := r.fetchArchive(ctx, github+path, name, 240*time.Second); retryErr != nil {
			return errors.Join(err, retryErr)
		}
	}
	defer os.Remove(name)
	return r.unpack(name, dir)
}

func (r Release) fetchArchive(ctx context.Context, url, name string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	body, err := open(ctx, url)
	if err != nil {
		return err
	}
	defer body.Close()
	file, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	ok := matches(r.archive, io.TeeReader(body, file))
	if err = file.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if !ok {
		os.Remove(name)
		return errVerify
	}
	return nil
}

var errVerify = errors.New("发行文件校验失败")

const macBins = "FastPeer.app/Contents/MacOS/"

// macIcon is optional: releases before the app icon have none, and the
// code signature covers it when present.
const macIcon = "FastPeer.app/Contents/Resources/AppIcon.icns"

// Extract only exact, fixed members. Archive paths never become output paths.
func (r Release) unpack(name, dir string) error {
	top := strings.TrimSuffix(strings.TrimSuffix(r.archive.Name, ".zip"), ".tar.gz") + "/"
	core, ui := "fastp2p", "fastpeer"
	wanted := map[string]bool{}
	if strings.HasPrefix(r.platform, "windows-") {
		core += ".exe"
		ui += ".exe"
	}
	if strings.HasPrefix(r.platform, "macos-") {
		core, ui = macBins+core, macBins+ui
		wanted["FastPeer.app/Contents/Info.plist"] = true
		wanted["FastPeer.app/Contents/_CodeSignature/CodeResources"] = true
		wanted[macIcon] = true
	}
	wanted[core], wanted[ui] = true, true
	extract := func(path string, mode os.FileMode, size int64, src io.Reader) error {
		key, ok := strings.CutPrefix(path, top)
		if !ok {
			return nil
		}
		pending, known := wanted[key]
		if !known {
			return nil
		}
		if !pending || !mode.IsRegular() || size <= 0 || size > limit {
			return errVerify
		}
		wanted[key] = false
		dst := filepath.Join(dir, filepath.FromSlash(key))
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return err
		}
		perm := os.FileMode(0644)
		if key == core || key == ui {
			perm = 0755
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
		if err != nil {
			return err
		}
		n, err := io.Copy(out, io.LimitReader(src, size+1))
		if e := out.Close(); e != nil {
			return e
		}
		if err != nil || n != size {
			return errVerify
		}
		return os.Chmod(dst, perm)
	}
	if strings.HasSuffix(r.archive.Name, ".zip") {
		z, err := zip.OpenReader(name)
		if err != nil {
			return errVerify
		}
		defer z.Close()
		if len(z.File) > 512 {
			return errVerify
		}
		for _, f := range z.File {
			if _, ok := wanted[strings.TrimPrefix(f.Name, top)]; !ok {
				continue
			}
			rd, e := f.Open()
			if e != nil {
				return errVerify
			}
			e = extract(f.Name, f.Mode(), int64(f.UncompressedSize64), rd)
			rd.Close()
			if e != nil {
				return e
			}
		}
	} else {
		f, err := os.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return errVerify
		}
		defer gz.Close()
		tr := tar.NewReader(io.LimitReader(gz, 3*limit))
		for count := 0; ; count++ {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil || count > 512 || h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
				return errVerify
			}
			if err = extract(h.Name, h.FileInfo().Mode(), h.Size, tr); err != nil {
				return err
			}
		}
	}
	for key, missing := range wanted {
		if missing && key != macIcon {
			return errVerify
		}
	}
	binary, err := os.Open(filepath.Join(dir, filepath.FromSlash(core)))
	if err != nil {
		return err
	}
	defer binary.Close()
	if !matches(r.core, binary) {
		return errVerify
	}
	return nil
}
