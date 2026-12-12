// Package manifest verifies the stable release index before trusting any metadata.
// Keep this package byte-identical in the independently built gateway and UI.
package manifest

import (
	"crypto/ed25519"
	"crypto/x509"
	_ "embed"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"regexp"
	"strings"
)

const Repository = "leeechsh/fastp2p"
const Latest = "https://github.com/" + Repository + "/releases/latest/download/update.json"
const MaxSize = 64 << 10
const Bridge = "fastp2p-client-v2.0.204-cslee.9"

//go:embed release.pub
var PublicKey string

var stable = regexp.MustCompile(`^fastpeer-v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
var digest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
var targets = [...]string{"macos-arm64", "macos-x86_64", "windows-x86_64", "linux-x86_64", "linux-aarch64"}

type Asset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}
type Index struct {
	Schema       int      `json:"schema"`
	Repository   string   `json:"repository"`
	Tag          string   `json:"tag"`
	Assets       []Asset  `json:"assets"`
	BridgeAssets []string `json:"cslee9_cores,omitempty"`
}

func Names(tag, target string) (string, string) {
	root := "fastpeer-" + strings.TrimPrefix(tag, "fastpeer-v") + "-" + target
	switch {
	case strings.HasPrefix(target, "linux-"):
		return root + ".tar.gz", "fastp2p-linux-static-" + strings.TrimPrefix(target, "linux-")
	case target == "windows-x86_64":
		return root + ".zip", "fastp2p-" + target + ".exe"
	default:
		return root + ".zip", "fastp2p-" + target
	}
}

func Verify(data []byte, publicPEM string) (Index, error) {
	var envelope struct{ Payload, Signature []byte }
	var index Index
	block, _ := pem.Decode([]byte(publicPEM))
	if len(data) > MaxSize || block == nil || json.Unmarshal(data, &envelope) != nil {
		return Index{}, errors.New("更新清单或发布公钥无效")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	key, ok := parsed.(ed25519.PublicKey)
	if err != nil || !ok || !ed25519.Verify(key, envelope.Payload, envelope.Signature) {
		return Index{}, errors.New("更新清单发布签名无效")
	}
	if json.Unmarshal(envelope.Payload, &index) != nil || index.Schema != 1 || index.Repository != Repository || !stable.MatchString(index.Tag) {
		return Index{}, errors.New("更新清单格式、来源或正式版本无效")
	}
	allowed := make(map[string]bool)
	bridge := make(map[string]bool)
	for _, t := range targets {
		a, c := Names(index.Tag, t)
		allowed[a], allowed[c], bridge[c] = true, true, true
	}
	for _, a := range index.Assets {
		if !allowed[a.Name] || a.Size <= 0 || a.Size > 128<<20 || !digest.MatchString(a.Digest) {
			return Index{}, errors.New("更新清单包含无效或重复的发行文件")
		}
		delete(allowed, a.Name)
	}
	if len(allowed) != 0 {
		return Index{}, errors.New("更新清单缺少平台发行文件")
	}
	for _, name := range index.BridgeAssets {
		if !bridge[name] {
			return Index{}, errors.New("过渡版本平台无效")
		}
		delete(bridge, name)
	}
	return index, nil
}

// Latest downloads redirect first to a tag in this repository, then to the CDN.
// A versioned package starts at the second hop.
func Redirect(req *http.Request, via []*http.Request) error {
	u := req.URL
	if len(via) > 0 && len(via) <= 2 && u.Scheme == "https" && u.User == nil && via[len(via)-1].URL.Host == "github.com" {
		if u.Host == "release-assets.githubusercontent.com" {
			return nil
		}
		if len(via) == 1 && via[0].URL.String() == Latest && u.Host == "github.com" && u.RawQuery == "" {
			path := strings.TrimPrefix(u.EscapedPath(), "/"+Repository+"/releases/download/")
			tag, asset, found := strings.Cut(path, "/")
			if found && stable.MatchString(tag) && asset == "update.json" {
				return nil
			}
		}
	}
	return errors.New("不允许的发行下载地址")
}
