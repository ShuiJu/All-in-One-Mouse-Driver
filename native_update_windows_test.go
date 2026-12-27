package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"mousehub/internal/hub"
	"mousehub/internal/updater"
)

type blockedUpdateTransport chan context.Context

func (b blockedUpdateTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	b <- r.Context()
	<-r.Context().Done()
	return nil, r.Context().Err()
}

func TestForegroundUpdateCancellation(t *testing.T) {
	for _, operation := range []string{"check", "download"} {
		for _, event := range []string{"deactivate", "hide", "quit"} {
			t.Run(operation+"/"+event, func(t *testing.T) {
				u := uiFixture("settings", "endgame")
				engine, err := hub.NewEngine(filepath.Join(t.TempDir(), "config.json"), readOnlyHardware{},
					func() (string, error) { return "", nil }, func() map[string]bool { return nil })
				if err != nil {
					t.Fatal(err)
				}
				u.engine, u.visible = engine, true
				requests := make(blockedUpdateTransport, 1)
				u.upd.client.HTTPClient = &http.Client{Transport: requests}
				defer u.stopUpdates()
				if operation == "download" {
					u.upd.phase = updateAvailable
					u.upd.latest = &updater.ReleaseInfo{Tag: "V0.2.6", AssetName: "MouseHub.V0.2.6.exe",
						DownloadURL: "https://github.com/MouseHub.V0.2.6.exe", SHA256: strings.Repeat("a", 64)}
				}
				wantPhase, wantRelease := u.upd.phase, u.upd.latest
				u.maybeAutoCheckUpdate()
				u.onUpdateButton()
				if u.upd.task != nil || u.upd.checkedOnce {
					t.Fatal("visible but inactive window started an update")
				}
				u.foregroundActive = true
				if operation == "check" {
					u.maybeAutoCheckUpdate()
				} else {
					u.onUpdateButton()
				}
				var request context.Context
				select {
				case request = <-requests:
				case <-time.After(3 * time.Second):
					t.Fatal("request never reached the fake transport")
				}
				switch event {
				case "deactivate":
					u.syncForeground(false)
				case "hide":
					u.hide()
				case "quit":
					u.quit()
				}
				if !errors.Is(request.Err(), context.Canceled) || u.foregroundActive || u.upd.task != nil {
					t.Fatalf("request still eligible or running: %v", request.Err())
				}
				u.upd.workers.Wait()
				u.onUpdateNotice() // A delayed post must not turn cancellation into an error.
				if u.upd.phase != wantPhase || u.upd.latest != wantRelease || u.upd.statusText != "" {
					t.Fatalf("update not retryable: phase=%v release=%+v status=%q", u.upd.phase, u.upd.latest, u.upd.statusText)
				}
				if event == "deactivate" {
					u.foregroundActive = true
					u.onUpdateButton()
					if u.upd.task == nil {
						t.Fatal("manual retry blocked after reactivation")
					}
					u.stopUpdates()
					u.upd.workers.Wait()
				}
			})
		}
	}
}

func TestCancelUpdateDiscardsStagedResult(t *testing.T) {
	for _, queued := range []bool{true, false} {
		u := uiFixture("settings", "endgame")
		ctx, cancel := context.WithCancel(t.Context())
		task := &uiUpdateTask{ctx: ctx, cancel: cancel}
		u.upd.task, u.upd.phase = task, updateDownloading
		file := filepath.Join(t.TempDir(), "staged.exe")
		if err := os.WriteFile(file, []byte("staged"), 0600); err != nil {
			t.Fatal(err)
		}
		n := uiUpdateNotice{phase: updateInstalling, staged: file}
		if queued {
			task.send(n)
		}
		u.cancelUpdate()
		if !queued {
			task.send(n)
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("queued=%v: canceled update retained staged file: %v", queued, err)
		}
	}
}

func TestInstallUpdateHandoff(t *testing.T) {
	u := uiFixture("settings", "endgame")
	u.visible, u.foregroundActive = true, true
	u.upd.latest = &updater.ReleaseInfo{Tag: "V0.2.6"}
	n := uiUpdateNotice{phase: updateInstalling, exe: filepath.Join(t.TempDir(), "MouseHub.exe")}
	var err error
	u.data, err = resolveDataDirectory(n.exe, "portable data", false)
	if err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	// A change during the download must not be discarded by the handoff.
	u.dirty = true
	u.installUpdate(n, func(string, string, []string) error {
		t.Fatal("replacement started with pending edits")
		return nil
	})
	if !u.dirty || u.upd.phase != updateAvailable {
		t.Fatal("lost pending edits or retry state")
	}
	u.dirty = false
	launchErr := errors.New("launch failed")
	replace := func(_, _ string, args []string) error {
		if !slices.Equal(args, []string{"--data", filepath.Join(cwd, "portable data")}) {
			t.Fatalf("portable directory depends on child working directory: %q", args)
		}
		if !u.busy || u.upd.phase != updateInstalling || u.upd.handoff {
			t.Fatal("replacement was not exclusive")
		}
		for _, h := range u.hits {
			if strings.HasPrefix(h.id, "settings-import") || h.id == "settings-update" {
				t.Fatalf("active installation retained action %q", h.id)
			}
		}
		u.change(func() { t.Fatal("edit during replacement") })
		if launchErr == nil {
			// Even an unexpected late dirty flag must not strand a waiting child.
			u.dirty = true
		}
		return launchErr
	}
	u.installUpdate(n, replace)
	if u.busy || u.upd.handoff || u.upd.phase != updateError || !u.foregroundActive {
		t.Fatal("failed launch did not restore interaction")
	}
	launchErr = nil
	u.installUpdate(n, replace)
	if !u.upd.handoff || u.foregroundActive {
		t.Fatal("approved handoff did not enter the normal quit path")
	}
}

func TestUpdateBackupRequiresInitializedOwner(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "MouseHub.exe")
	backup := exe + ".old"
	if err := os.WriteFile(backup, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	u := &nativeUI{}
	u.cleanupUpdateBackup(1, exe, backup) // Window creation failed.
	u.hwnd = 1
	u.cleanupUpdateBackup(0, exe, backup) // The instance mutex was unavailable.
	u.cleanupUpdateBackup(1, exe, exe+".other.old")
	if got, err := os.ReadFile(backup); err != nil || string(got) != "original" {
		t.Fatalf("premature cleanup: %q %v", got, err)
	}
	u.cleanupUpdateBackup(1, exe, backup)
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		t.Fatalf("initialized owner retained backup: %v", err)
	}
}

func TestSettingsUpdateStateAndSidebarDot(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer releaseMouseImages()

	u := uiFixture("settings", "endgame")
	if !u.canvas.ensure(0, u.width, u.height) {
		t.Fatal("cannot allocate offscreen DIB")
	}
	defer u.canvas.destroy()
	defer u.fonts.destroy()

	// Idle state: normal button, no green badge or sidebar dot.
	u.layout()
	if u.text.upd.hasUpdate || u.text.upd.buttonText != "检查更新" || u.text.upd.buttonStyle != uiNormal || !u.text.upd.buttonOn {
		t.Fatalf("unexpected idle update state: %+v", u.text.upd)
	}
	hitCenter(t, u, "settings-update")
	u.renderFrame()
	u.canvas.flushGDI()
	idleDot := append([]byte(nil), u.canvas.bits[(718*u.width+196)*4:][:3]...)

	// Available state: green badge, primary update button, green dot in sidebar.
	u.upd.phase = updateAvailable
	u.upd.latest = &updater.ReleaseInfo{Tag: "V0.2.6", AssetName: "MouseHub.V0.2.6.exe"}
	u.layout()
	if !u.text.upd.hasUpdate || u.text.upd.badgeText != "有新版本" || u.text.upd.buttonText != "更新至 V0.2.6" || u.text.upd.buttonStyle != uiPrimary || !u.text.upd.buttonOn {
		t.Fatalf("unexpected available update state: %+v", u.text.upd)
	}
	u.renderFrame()
	u.canvas.flushGDI()
	availDot := u.canvas.bits[(718*u.width+196)*4:][:3]
	if bytes.Equal(idleDot, availDot) {
		t.Fatalf("sidebar update dot was not drawn: idle=%v available=%v", idleDot, availDot)
	}
	// Compare directly against uiGreen in BGR pixel format.
	wantB, wantG, wantR := byte(uiGreen&0xff), byte((uiGreen>>8)&0xff), byte((uiGreen>>16)&0xff)
	if availDot[0] != wantB || availDot[1] != wantG || availDot[2] != wantR {
		t.Fatalf("unexpected sidebar dot color BGR=%x, want %02x%02x%02x", availDot, wantB, wantG, wantR)
	}

	// Downloading state disables button.
	u.upd.phase = updateDownloading
	u.upd.statusText = "正在下载 V0.2.6 (52%)…"
	u.layout()
	if u.text.upd.buttonOn || u.text.upd.buttonText != "正在更新…" || u.text.upd.statusText != "正在下载 V0.2.6 (52%)…" {
		t.Fatalf("unexpected downloading update state: %+v", u.text.upd)
	}
	for _, h := range u.hits {
		if h.id == "settings-update" {
			t.Fatal("settings-update must not be clickable while downloading")
		}
	}

	// QA mode never hits the network.
	prevQA := qaMode
	qaMode = true
	defer func() { qaMode = prevQA }()
	u.upd.phase = updateIdle
	u.upd.latest = nil
	u.startCheckUpdate()
	if u.upd.phase != updateError || u.upd.statusText != "UI 验证模式不联网检查" {
		t.Fatalf("QA check update did not short-circuit offline: phase=%v text=%q", u.upd.phase, u.upd.statusText)
	}
}
