package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rel)
	}))
	defer srv.Close()

	c := &Client{APIURL: srv.URL, AllowAnyHost: true}
	ctx := context.Background()

	// 1. Update available with asset.digest.
	rel = githubRelease{
		TagName: "V0.2.6",
		HTMLURL: srv.URL + "/release",
		Assets: []githubAsset{
			{Name: "notes.txt", BrowserDownloadURL: srv.URL + "/notes.txt"},
			{Name: "MouseHub.V0.2.6.exe", Size: 123, Digest: "sha256:" + strings.ToUpper(hash), BrowserDownloadURL: srv.URL + "/MouseHub.V0.2.6.exe"},
		},
	}
	info, hasUpdate, err := c.CheckLatest(ctx, "V0.2.5")
	if err != nil || !hasUpdate || info == nil || info.SHA256 != hash || info.AssetName != "MouseHub.V0.2.6.exe" {
		t.Fatalf("digest case: info=%+v hasUpdate=%v err=%v", info, hasUpdate, err)
	}

	// 2. Fallback to SHA-256 in release body.
	rel.Assets[1].Digest = ""
	rel.Body = "更新说明\nSHA-256：`" + hash + "`\n"
	info, hasUpdate, err = c.CheckLatest(ctx, "V0.2.5")
	if err != nil || !hasUpdate || info.SHA256 != hash {
		t.Fatalf("body sha256 fallback: info=%+v hasUpdate=%v err=%v", info, hasUpdate, err)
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
	rel.Assets = []githubAsset{{Name: "checksums.txt", BrowserDownloadURL: srv.URL + "/checksums.txt"}}
	if _, _, err = c.CheckLatest(ctx, "V0.2.5"); err == nil {
		t.Fatal("expected error when exe asset is missing")
	}

	// 6. HTTP error.
	status = http.StatusForbidden
	if _, _, err = c.CheckLatest(ctx, "V0.2.5"); err == nil {
		t.Fatal("expected error on HTTP 403")
	}
}

func TestDownloadAndStage(t *testing.T) {
	payload := append([]byte("MZ"), []byte("fake-pe-payload-for-updater-test")...)
	sum := sha256.Sum256(payload)
	wantSHA := hex.EncodeToString(sum[:])

	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	dir := t.TempDir()
	currentExe := filepath.Join(dir, "MouseHub.exe")
	if err := os.WriteFile(currentExe, []byte("MZold"), 0700); err != nil {
		t.Fatal(err)
	}

	// 1. Valid download + SHA-256 + MZ + version preflight.
	body = payload
	var verifiedTag string
	var progressCalls int
	c := &Client{
		AllowAnyHost: true,
		VerifyBinary: func(path, wantTag string) error {
			verifiedTag = wantTag
			return nil
		},
	}
	info := ReleaseInfo{Tag: "V0.2.6", AssetName: "MouseHub.V0.2.6.exe", DownloadURL: srv.URL, Size: int64(len(payload)), SHA256: wantSHA}
	staged, err := DownloadAndStage(context.Background(), c, info, currentExe, func(done, total int64) {
		progressCalls++
	})
	if err != nil {
		t.Fatalf("DownloadAndStage failed: %v", err)
	}
	if verifiedTag != "V0.2.6" || progressCalls == 0 {
		t.Fatalf("verifiedTag=%q progressCalls=%d", verifiedTag, progressCalls)
	}
	_ = os.Remove(staged)

	// 2. SHA-256 mismatch cleans up staged .exe.
	badInfo := info
	badInfo.SHA256 = strings.Repeat("0", 64)
	if _, err := DownloadAndStage(context.Background(), c, badInfo, currentExe, nil); err == nil {
		t.Fatal("expected error for SHA-256 mismatch")
	}
	if entries, _ := filepath.Glob(filepath.Join(dir, "MouseHub.update.*.exe")); len(entries) != 0 {
		t.Fatalf("leftover staged files after SHA-256 failure: %v", entries)
	}

	// 3. Non-MZ header rejected and cleaned up.
	body = []byte("NOT-A-PE-FILE")
	badPE := info
	badPE.Size = int64(len(body))
	badPE.SHA256 = ""
	if _, err := DownloadAndStage(context.Background(), c, badPE, currentExe, nil); err == nil {
		t.Fatal("expected error for non-MZ payload")
	}
	if entries, _ := filepath.Glob(filepath.Join(dir, "MouseHub.update.*.exe")); len(entries) != 0 {
		t.Fatalf("leftover staged files after non-MZ failure: %v", entries)
	}

	// 4. Preflight failure rejected and cleaned up.
	body = payload
	c.VerifyBinary = func(path, wantTag string) error { return errors.New("bad version") }
	if _, err := DownloadAndStage(context.Background(), c, info, currentExe, nil); err == nil {
		t.Fatal("expected error for preflight failure")
	}
	if entries, _ := filepath.Glob(filepath.Join(dir, "MouseHub.update.*.exe")); len(entries) != 0 {
		t.Fatalf("leftover staged files after preflight failure: %v", entries)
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

	// Rollback when staged file is missing.
	missing := filepath.Join(dir, "missing.tmp")
	if err := swapExecutable(current, missing, backup); err == nil {
		t.Fatal("expected error when staged file is missing")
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
