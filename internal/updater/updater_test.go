package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCompareVersion(t *testing.T) {
	cases := []struct {
		a, b string
		want int
		err  bool
	}{
		{"V0.2.5", "V0.2.5", 0, false},
		{"v0.2.5", "V0.2.5", 0, false},
		{"V0.2.6", "V0.2.5", 1, false},
		{"V0.2.5", "V0.2.6", -1, false},
		{"V0.2.10", "V0.2.9", 1, false},
		{"V0.10.0", "V0.2.99", 1, false},
		{"V1.0.0", "V0.99.99", 1, false},
		{"0.2.5", "V0.2.5", 0, true},
		{"V0.2.5-beta", "V0.2.5", 0, true},
		{"V0.2", "V0.2.5", 0, true},
	}
	for _, tc := range cases {
		got, err := CompareVersion(tc.a, tc.b)
		if (err != nil) != tc.err {
			t.Errorf("CompareVersion(%q, %q) err=%v wantErr=%v", tc.a, tc.b, err, tc.err)
			continue
		}
		if !tc.err && got != tc.want {
			t.Errorf("CompareVersion(%q, %q)=%d want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCheckLatest(t *testing.T) {
	hash := strings.Repeat("a", 64)
	var rel githubRelease
	status := http.StatusOK
	c := &Client{HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		body, err := json.Marshal(rel)
		return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body))}, err
	})}}
	ctx := context.Background()

	// 1. Update available with asset.digest.
	rel = githubRelease{
		TagName: "V0.2.6",
		HTMLURL: "https://github.com/release",
		Assets: []githubAsset{
			{Name: "notes.txt", Digest: "sha256:" + hash, BrowserDownloadURL: "https://github.com/notes.txt"},
			{Name: "MouseHub.V0.2.6.exe", Size: 123, Digest: "sha256:" + strings.ToUpper(hash), BrowserDownloadURL: "https://github.com/MouseHub.V0.2.6.exe"},
		},
	}
	info, hasUpdate, err := c.CheckLatest(ctx, "V0.2.5")
	if err != nil || !hasUpdate || info == nil || info.SHA256 != hash || info.AssetName != "MouseHub.V0.2.6.exe" {
		t.Fatalf("digest case: info=%+v hasUpdate=%v err=%v", info, hasUpdate, err)
	}

	// Neither a neighboring asset nor the release body authenticates this file.
	rel.Body = "更新说明\nSHA-256：`" + hash + "`\n"
	for _, digest := range []string{"", "sha256:abc", "sha512:" + hash} {
		rel.Assets[1].Digest = digest
		if info, found, err := c.CheckLatest(ctx, "V0.2.5"); err == nil || found || info != nil || !strings.Contains(err.Error(), "SHA-256") {
			t.Fatalf("accepted invalid asset digest %q: info=%+v found=%v err=%v", digest, info, found, err)
		}
	}

	// 3. Up to date.
	if info, hasUpdate, err = c.CheckLatest(ctx, "V0.2.6"); err != nil || hasUpdate || info != nil {
		t.Fatalf("up-to-date case: info=%+v hasUpdate=%v err=%v", info, hasUpdate, err)
	}

	// 4. Draft and prerelease ignored.
	rel.Draft = true
	if _, hasUpdate, err = c.CheckLatest(ctx, "V0.2.5"); err != nil || hasUpdate {
		t.Fatalf("draft ignored failed: hasUpdate=%v err=%v", hasUpdate, err)
	}
	rel.Draft, rel.Prerelease = false, true
	if _, hasUpdate, err = c.CheckLatest(ctx, "V0.2.5"); err != nil || hasUpdate {
		t.Fatalf("prerelease ignored failed: hasUpdate=%v err=%v", hasUpdate, err)
	}
	rel.Prerelease = false

	// 5. Missing executable asset.
	rel.Assets[1].Digest = "sha256:" + hash
	for _, name := range []string{"checksums.txt", "mousehub.other.exe", "MouseHub.V0.2.5.exe", "mousehub.V0.2.6.exe"} {
		rel.Assets[1].Name = name
		if _, _, err = c.CheckLatest(ctx, "V0.2.5"); err == nil {
			t.Fatalf("accepted unexpected release asset %q", name)
		}
	}

	// 6. HTTP error.
	status = http.StatusForbidden
	if _, _, err = c.CheckLatest(ctx, "V0.2.5"); err == nil {
		t.Fatal("expected error on HTTP 403")
	}
}

func TestDownloadAndStage(t *testing.T) {
	// Use an actual AMD64 PE as data only. Nothing downloaded is executed.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	payload, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	current := filepath.Join(dir, "MouseHub.exe")
	body := payload
	requests, preflights, progress := 0, 0, 0
	var versionErr error
	c := &Client{
		HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			requests++
			// Guarantee two separate one-byte reads, regardless of TCP buffering.
			r := io.MultiReader(bytes.NewReader(body[:1]), bytes.NewReader(body[1:2]), bytes.NewReader(body[2:]))
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(r)}, nil
		})},
		VerifyBinary: func(path, tag string) error {
			preflights++
			if tag != "V0.2.6" || filepath.Dir(path) != dir {
				t.Fatalf("preflight path=%q tag=%q", path, tag)
			}
			return versionErr
		},
	}
	hash := func(b []byte) string {
		sum := sha256.Sum256(b)
		return hex.EncodeToString(sum[:])
	}
	info := ReleaseInfo{Tag: "V0.2.6", AssetName: "MouseHub.V0.2.6.exe", DownloadURL: "https://github.com/MouseHub.V0.2.6.exe",
		Size: int64(len(payload)), SHA256: hash(payload)}
	ctx := t.Context()
	first, err := DownloadAndStage(ctx, c, info, current, func(done, total int64) { progress++ })
	if err != nil || preflights != 1 || progress == 0 {
		t.Fatalf("split header: preflights=%d progress=%d err=%v", preflights, progress, err)
	}
	second, err := DownloadAndStage(ctx, c, info, current, nil)
	if err != nil || first == second {
		t.Fatalf("expected exclusive files: first=%q second=%q err=%v", first, second, err)
	}
	for _, path := range []string{first, second} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}

	arm := bytes.Clone(payload)
	machine := binary.LittleEndian.Uint32(arm[0x3c:]) + 4
	binary.LittleEndian.PutUint16(arm[machine:], pe.IMAGE_FILE_MACHINE_ARM64)
	invalid := []byte("NOT-A-PE-FILE")
	malformed := []byte("MZfake-pe-payload")
	for _, tc := range []struct {
		name                         string
		data                         []byte
		digest                       string
		wantRequests, wantPreflights int
	}{
		{"missing digest", payload, "", 0, 0},
		{"malformed digest", payload, "abc", 0, 0},
		{"wrong digest", payload, strings.Repeat("0", 64), 1, 0},
		{"non-MZ", invalid, hash(invalid), 1, 0},
		{"invalid PE", malformed, hash(malformed), 1, 0},
		{"non-AMD64", arm, hash(arm), 1, 0},
		{"bad version", payload, info.SHA256, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body = tc.data
			requests, preflights = 0, 0
			versionErr = errors.New("bad version")
			candidate := info
			candidate.Size, candidate.SHA256 = int64(len(body)), tc.digest
			path, err := DownloadAndStage(ctx, c, candidate, current, nil)
			if err == nil || path != "" || requests != tc.wantRequests || preflights != tc.wantPreflights {
				t.Fatalf("path=%q err=%v requests=%d preflights=%d", path, err, requests, preflights)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatalf("failed stage left files=%v err=%v", files, err)
			}
		})
	}
}

func TestSwapExecutableAndCleanupBoundary(t *testing.T) {
	dir := t.TempDir()
	current := filepath.Join(dir, "MouseHub.exe")
	staged := filepath.Join(dir, "MouseHub.update.tmp")
	backup := current + ".old"

	if err := os.WriteFile(current, []byte("old-bin"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("new-bin"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := swapExecutable(current, staged, backup); err != nil {
		t.Fatalf("swapExecutable failed: %v", err)
	}
	if got, _ := os.ReadFile(current); string(got) != "new-bin" {
		t.Fatalf("current=%q, want new-bin", got)
	}
	if got, _ := os.ReadFile(backup); string(got) != "old-bin" {
		t.Fatalf("backup=%q, want old-bin", got)
	}

	// A failed first move must leave both the current file and recovery copy intact.
	missing := filepath.Join(dir, "missing.tmp")
	if err := swapExecutable(current, missing, backup); err == nil || !strings.Contains(err.Error(), "无法备份") {
		t.Fatalf("existing backup not protected: %v", err)
	}
	// A conflicting current file prevents rollback. Report both errors and
	// the backup path without overwriting either file.
	cause := errors.New("second rename failed")
	err := restoreBackup(current, backup, cause)
	if !errors.Is(err, cause) || !errors.Is(err, os.ErrExist) || !strings.Contains(err.Error(), backup) ||
		!strings.Contains(err.Error(), "回滚失败") || strings.Contains(err.Error(), "已回滚") {
		t.Fatalf("lost rollback failure: %v", err)
	}
	if got, _ := os.ReadFile(backup); string(got) != "old-bin" {
		t.Fatalf("lost backup: %q", got)
	}
	CleanupOldBinary(backup)

	// Now the first rename can succeed and the missing staged file fails the second.
	if err := swapExecutable(current, missing, backup); !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "已回滚") {
		t.Fatalf("expected a checked rollback after second rename failure: %v", err)
	}
	if got, _ := os.ReadFile(current); string(got) != "new-bin" {
		t.Fatalf("rollback failed: current=%q", got)
	}

	// CleanupOldBinary must delete only .old paths.
	keep := filepath.Join(dir, "config.json")
	if err := os.WriteFile(keep, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	CleanupOldBinary(keep)
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("CleanupOldBinary deleted a non-.old file!")
	}
	if err := os.WriteFile(backup, []byte("old"), 0700); err != nil {
		t.Fatal(err)
	}
	CleanupOldBinary(backup)
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		t.Fatal("CleanupOldBinary did not delete .old file")
	}
}

func TestWaitForProcessExitTimeout(t *testing.T) {
	if err := WaitForProcessExit(os.Getpid(), 0); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting for a live process must report timeout: %v", err)
	}
}
