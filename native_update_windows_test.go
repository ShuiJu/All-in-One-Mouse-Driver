package main

import (
	"bytes"
	"runtime"
	"testing"

	"mousehub/internal/updater"
)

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
