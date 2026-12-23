package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultLatestAPIURL   = "https://api.github.com/repos/ShuiJu/All-in-One-Mouse-Driver/releases/latest"
	MaxDownloadBytes      = 100 << 20 // 100 MiB
	maxAPIResponseBytes   = 4 << 20   // 4 MiB
	defaultRequestTimeout = 10 * time.Second
)

// ReleaseInfo describes a verified GitHub Release asset candidate for Mouse Hub.
type ReleaseInfo struct {
	Tag         string
	AssetName   string
	DownloadURL string
	Size        int64
	SHA256      string
	HTMLURL     string
}

// Client checks and downloads Mouse Hub updates from GitHub Releases.
// AllowAnyHost and VerifyBinary are injection points for isolated tests.
type Client struct {
	HTTPClient   *http.Client
	APIURL       string
	AllowAnyHost bool
	VerifyBinary func(path, wantTag string) error
}

var (
	semverRe     = regexp.MustCompile(`^[vV](\d+)\.(\d+)\.(\d+)$`)
	sha256HexRe  = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
	bodySHA256Re = regexp.MustCompile("(?i)SHA-?256[：:\\s]+`?([0-9a-f]{64})`?")
)

func parseVersion(s string) ([3]int, error) {
	m := semverRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return [3]int{}, fmt.Errorf("无效版本号：%q", s)
	}
	var out [3]int
	for i := range 3 {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return [3]int{}, fmt.Errorf("无效版本号：%q", s)
		}
		out[i] = n
	}
	return out, nil
}

// CompareVersion compares two VMAJOR.MINOR.PATCH strings (case-insensitive V prefix).
// It returns -1 if a < b, 0 if a == b, and 1 if a > b.
func CompareVersion(a, b string) (int, error) {
	va, err := parseVersion(a)
	if err != nil {
		return 0, err
	}
	vb, err := parseVersion(b)
	if err != nil {
		return 0, err
	}
	for i := range 3 {
		if va[i] < vb[i] {
			return -1, nil
		}
		if va[i] > vb[i] {
			return 1, nil
		}
	}
	return 0, nil
}

func (c *Client) allowAnyHost() bool {
	return c != nil && c.AllowAnyHost
}

func (c *Client) validateURL(rawURL string, download bool) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return fmt.Errorf("更新地址无效：%q", rawURL)
	}
	scheme := strings.ToLower(u.Scheme)
	if c.allowAnyHost() {
		if scheme != "http" && scheme != "https" {
			return fmt.Errorf("不支持的协议：%q", u.Scheme)
		}
		return nil
	}
	if scheme != "https" {
		return fmt.Errorf("更新地址必须使用 HTTPS：%q", rawURL)
	}
	host := strings.ToLower(u.Hostname())
	if download {
		switch host {
		case "github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com":
			return nil
		default:
			return fmt.Errorf("不允许的下载域名：%q", host)
		}
	}
	switch host {
	case "api.github.com", "github.com":
		return nil
	default:
		return fmt.Errorf("不允许的更新接口域名：%q", host)
	}
}

func (c *Client) httpClient(timeout time.Duration, download bool) *http.Client {
	if c != nil && c.HTTPClient != nil {
		return c.HTTPClient
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableKeepAlives = true
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("重定向次数过多")
			}
			return c.validateURL(req.URL.String(), download)
		},
	}
}

type githubRelease struct {
	TagName    string        `json:"tag_name"`
	Draft      bool          `json:"draft"`
	Prerelease bool          `json:"prerelease"`
	HTMLURL    string        `json:"html_url"`
	Body       string        `json:"body"`
	Assets     []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

func parseDigest(digest, body string) string {
	d := strings.TrimSpace(digest)
	if len(d) > 7 && strings.EqualFold(d[:7], "sha256:") {
		d = strings.TrimSpace(d[7:])
	}
	if sha256HexRe.MatchString(d) {
		return strings.ToLower(d)
	}
	if m := bodySHA256Re.FindStringSubmatch(body); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

func selectAsset(tag string, assets []githubAsset) (githubAsset, bool) {
	exact := "MouseHub." + tag + ".exe"
	for _, a := range assets {
		if strings.EqualFold(a.Name, exact) {
			return a, true
		}
	}
	for _, a := range assets {
		lower := strings.ToLower(a.Name)
		if strings.HasPrefix(lower, "mousehub.") && strings.HasSuffix(lower, ".exe") {
			return a, true
		}
	}
	return githubAsset{}, false
}

// CheckLatest queries GitHub Releases for a newer stable release than currentVersion.
func (c *Client) CheckLatest(ctx context.Context, currentVersion string) (*ReleaseInfo, bool, error) {
	apiURL := DefaultLatestAPIURL
	if c != nil && c.APIURL != "" {
		apiURL = c.APIURL
	}
	if err := c.validateURL(apiURL, false); err != nil {
		return nil, false, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, defaultRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "MouseHub/"+strings.TrimSpace(currentVersion))

	hc := c.httpClient(defaultRequestTimeout, false)
	defer hc.CloseIdleConnections()
	resp, err := hc.Do(req)
	if err != nil {
		return nil, false, fmt.Errorf("检查更新失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("检查更新失败（HTTP %d）", resp.StatusCode)
	}

	var rel githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAPIResponseBytes)).Decode(&rel); err != nil {
		return nil, false, fmt.Errorf("解析更新信息失败：%w", err)
	}
	if rel.Draft || rel.Prerelease {
		return nil, false, nil
	}
	cmp, err := CompareVersion(rel.TagName, currentVersion)
	if err != nil {
		return nil, false, err
	}
	if cmp <= 0 {
		return nil, false, nil
	}
	asset, ok := selectAsset(rel.TagName, rel.Assets)
	if !ok {
		return nil, false, fmt.Errorf("新版本 %s 未包含 MouseHub 可执行文件", rel.TagName)
	}
	if err := c.validateURL(asset.BrowserDownloadURL, true); err != nil {
		return nil, false, err
	}
	return &ReleaseInfo{
		Tag:         rel.TagName,
		AssetName:   asset.Name,
		DownloadURL: asset.BrowserDownloadURL,
		Size:        asset.Size,
		SHA256:      parseDigest(asset.Digest, rel.Body),
		HTMLURL:     rel.HTMLURL,
	}, true, nil
}
