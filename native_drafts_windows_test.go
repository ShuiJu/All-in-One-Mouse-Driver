package main

import (
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"unsafe"

	"mousehub/internal/hub"
)

func TestDraftPresetRevertRestoresInheritance(t *testing.T) {
	u := uiFixture("performance", "endgame")
	u.layout()
	profile := hitCenter(t, u, "header:profile")
	save := hitCenter(t, u, "header:save")
	click := func(id string) {
		p := hitCenter(t, u, id)
		u.pressAt(p)
		u.mouseUp(p)
	}
	click("poll:4000")
	if !u.dirty || u.tuningParameters().Poll != 4000 {
		t.Fatal("preset did not change the draft")
	}
	reset := hitCenter(t, u, "header:reset")
	if reset.X >= profile.X || hitCenter(t, u, "header:profile") != profile || hitCenter(t, u, "header:save") != save {
		t.Fatal("showing Reset moved existing header controls")
	}
	click("poll:1000")
	if !u.dirty || u.tuningParameters().PowerSaving != 0 {
		t.Fatal("changing the poll rate back also restored a timer that was cleared")
	}
	u.navigate("parameters")
	click("powerSaving:1")
	if u.dirty || !u.requireClean() || !equalDraft(u.config, u.state.Config) {
		t.Fatal("restoring the timer did not remove the temporary device override")
	}
}

func TestDraftResetAndRevertWithNativeEdit(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	u := uiFixture("parameters", "endgame")
	var err error
	u.engine, err = hub.NewEngine(filepath.Join(t.TempDir(), "config.json"), readOnlyHardware{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	const wsPopup = 0x80000000
	offscreen := -32000
	u.hwnd, _, err = winCreate.Call(0, uintptr(unsafe.Pointer(utf("STATIC"))), 0, wsPopup,
		uintptr(offscreen), uintptr(offscreen), uiWidth, uiHeight, 0, 0, 0, 0)
	if u.hwnd == 0 {
		t.Fatalf("create EDIT test parent: %v", err)
	}
	defer winDestroy.Call(u.hwnd)
	defer u.suspendCanvas()
	u.visible = true
	u.layout()
	edit := func(key, raw string) uintptr {
		t.Helper()
		h := u.editHandle(key)
		if h == 0 {
			t.Fatalf("missing EDIT %s", key)
		}
		winSend.Call(h, wmSetText, 0, uintptr(unsafe.Pointer(utf(raw))))
		u.editCommand(h, enChange) // the STATIC test parent does not forward EN_CHANGE
		return h
	}
	h := edit("powerSaving", "5")
	if !u.dirty || u.tuningParameters().PowerSaving != 1 {
		t.Fatal("typing committed the draft or failed to mark it dirty")
	}
	edit("powerSaving", " 01 ")
	if u.dirty || !u.requireClean() {
		t.Fatal("semantically identical numeric text blocked import/export")
	}
	edit("powerSaving", "bad")
	if !u.dirty || u.requireClean() || !u.noteError {
		t.Fatal("invalid text was treated as clean")
	}
	u.suspendCanvas()
	u.visible = true
	u.layout()
	h = u.editHandle("powerSaving")
	if !u.dirty || h == 0 || textOf(h) != "bad" {
		t.Fatal("tray hide lost the invalid input or its dirty state")
	}
	resetAt := hitCenter(t, u, "header:reset")
	u.pressAt(resetAt)
	u.mouseUp(resetAt)
	if h != u.editHandle("powerSaving") || textOf(h) != "1" || u.dirty || u.noteError || u.note != "" {
		t.Fatal("Reset did not restore the EDIT and clear feedback without replacing its HWND")
	}
	for _, tc := range []struct{ view, key, value, restored string }{
		{"overview", "deviceName", "临时设备名", ""},
		{"profiles", "name", "临时配置名", u.state.Config.Current().Name},
	} {
		u.navigate(tc.view)
		h = edit(tc.key, tc.value)
		if !u.dirty {
			t.Fatalf("%s did not become dirty", tc.view)
		}
		p := hitCenter(t, u, "header:reset")
		u.pressAt(p)
		u.mouseUp(p)
		if textOf(h) != tc.restored || u.dirty || !u.requireClean() {
			t.Fatalf("%s did not restore its committed text", tc.view)
		}
	}
	u.state.Devices = []hub.Device{{ID: "rapoo", Brand: "rapoo", IdentityStatus: hub.IdentityCurrent}}
	u.navigate("parameters")
	before := u.tuningParameters().Sleep
	edit("rapooSleep", "1")
	edit("rapooSleep", "12")
	if !slices.Contains(u.text.tuningSummary, "休眠 12 分钟") || u.tuningParameters().Sleep != before {
		t.Fatalf("multi-digit sleep edit did not preview independently of the model: %v", u.text.tuningSummary)
	}
}
