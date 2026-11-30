package main

import (
	"bytes"
	"fmt"
	"mousehub/internal/hub"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

func uiFixture(view, brand string) *nativeUI {
	c := hub.DefaultConfig()
	_ = c.Bind("cs2.exe", "")
	_ = c.Bind("notepad.exe", "daily")
	_ = c.Bind("valorant.exe", "game")
	_ = c.Bind("apex.exe", "game")
	devices, _ := (readOnlyHardware{}).Discover()
	if brand != "endgame" {
		devices = []hub.Device{{ID: "test-device", Brand: brand, Name: brand + " device", TrajectorySupported: true, IdentityStatus: hub.IdentityCurrent}}
	}
	return &nativeUI{view: view, width: uiWidth, height: uiHeight, config: hub.Clone(c),
		state: hub.State{Config: c, Devices: devices, Events: []hub.Event{{Time: "12:34:56", Message: "配置已保存"}}}}
}

func hitCenter(t testing.TB, u *nativeUI, id string) point {
	t.Helper()
	for _, h := range u.hits {
		if h.id == id {
			return point{(h.area.L + h.area.R) / 2, (h.area.T + h.area.B) / 2}
		}
	}
	t.Fatalf("%s: missing hit %q", u.view, id)
	return point{}
}

func TestVirtualHitPrecedence(t *testing.T) {
	u := uiFixture("profiles", "endgame")
	u.layout()
	close := hitCenter(t, u, "delete:program-card:cs2.exe:")
	if h := u.hitAt(close); h == nil || h.id != "delete:program-card:cs2.exe:" {
		t.Fatalf("card obscured close: %+v", h)
	}
	if got := u.dropAt(close); got != "cs2.exe" {
		t.Fatalf("close obscured a drag target: %q", got)
	}
	if h := u.hitAt(point{508, 540}); h != nil {
		t.Fatalf("right edge should not hit card: %+v", h)
	}

	u.view = "parameters"
	u.layout()
	u.toggleDropdown("lod")
	first := u.popupHits[0].area
	p := point{first.L + 8, first.T + 8}
	u.hits = append(u.hits, uiHit{id: "underlying", area: first})
	if base, h := hitAt(u.hits, p), u.hitAt(p); base == nil || base.id != "underlying" || h == nil || h.row != 1 {
		t.Fatalf("top dropdown row must cover underlying controls: base=%+v popup=%+v", base, h)
	}
}

func TestVirtualHoverPressAndRelease(t *testing.T) {
	u := uiFixture("home", "endgame")
	u.layout()
	p := hitCenter(t, u, "home.performance")
	if !u.moveHover(p) || u.moveHover(point{p.X + 1, p.Y}) {
		t.Fatal("motion within the same control must be deduplicated")
	}
	if !u.pressAt(p) || u.pressAt(p) || !u.down("home.performance") {
		t.Fatal("press must latch exactly once")
	}
	u.mouseUp(point{30, 400})
	if u.view != "home" || u.pressID != "" {
		t.Fatal("release outside clicked or left a pressed state")
	}
	if !u.pressAt(p) {
		t.Fatal("new press not accepted")
	}
	u.mouseUp(p)
	if u.view != "performance" || u.pressID != "" {
		t.Fatal("normal click failed to navigate")
	}
	u.setHover("one")
	if !u.setHover("") || u.setHover("") {
		t.Fatal("duplicate leave hover transition")
	}
}

func TestVirtualDropdownLODAndScroll(t *testing.T) {
	u := uiFixture("parameters", "endgame")
	u.layout()
	trigger := hitCenter(t, u, "lod")
	u.pressAt(trigger)
	u.mouseUp(trigger)
	if u.menuID != "lod" || len(u.popupHits) != 7 {
		t.Fatal("LOD must open with seven visible rows")
	}
	pick := func(row uiHit) point { return point{row.area.L + 10, row.area.T + 5} }
	u.scrollPopup(-120)
	if u.popupHits[0].row != 4 {
		t.Fatal("wheel did not reveal the next LOD entries")
	}
	u.scrollPopup(-120)
	last := u.popupHits[len(u.popupHits)-1]
	if last.row != 11 || last.area.B > 784 {
		t.Fatal("highest LOD must be reachable without leaving the content area")
	}
	p := pick(last)
	u.pressAt(p)
	u.mouseUp(p)
	if u.menuID != "" || u.parameters().LOD != 17 || !u.dirty {
		t.Fatal("virtual LOD selection was not applied")
	}
	u.toggleDropdown("lod")
	if rows := u.popupHits; rows[len(rows)-1].row != 11 {
		t.Fatal("reopening must reveal the selected LOD")
	}
	outside := hitCenter(t, u, "header:save") // a click outside only dismisses the modal popup
	if u.pressAt(outside) || u.menuID != "" {
		t.Fatal("outside click did not dismiss the dropdown exclusively")
	}
	u.state.Devices[0].GlassMode = true
	u.layout()
	u.toggleDropdown("lod")
	if len(u.popupHits) != 2 || u.activeDropdown().label(1) != "2.0 mm" {
		t.Fatal("Glass Mode popup has invalid choices")
	}
	if !u.keyDown(27) || u.menuID != "" {
		t.Fatal("Escape did not dismiss dropdown")
	}

	for i := range 20 {
		u.config.Profiles = append(u.config.Profiles, hub.Profile{ID: fmt.Sprintf("p%d", i), Name: fmt.Sprintf("Profile %d", i)})
	}
	u.navigate("performance")
	u.toggleDropdown("header:profile")
	u.scrollPopup(-60)
	if u.menuScroll != 0 {
		t.Fatal("partial wheel notch scrolled")
	}
	u.scrollPopup(-60)
	if u.menuScroll != 3 {
		t.Fatalf("wheel scroll offset = %d", u.menuScroll)
	}
	row := u.popupHits[0].area
	p = point{row.L + 10, row.T + 5}
	u.pressAt(p)
	u.scrollPopup(-120)
	u.mouseUp(p)
	if u.editingProfile != "p1" {
		t.Fatalf("wrong scrolled profile selected: %q", u.editingProfile)
	}
}

func TestDropdownPanelsKeepClearOfContextBar(t *testing.T) {
	for _, tc := range []struct{ triggerY, count int }{{13, 2}, {13, 100}, {200, 11}, {500, 11}, {745, 100}} {
		d := uiDropdown{x: 280, y: tc.triggerY, w: 440, h: 38, count: tc.count}
		_, y, _, h := d.panel()
		if y < 72 || y+h > 784 || h > 232 {
			t.Fatalf("trigger Y=%d, choices=%d: panel [%d,%d) exceeds the content viewport", tc.triggerY, tc.count, y, y+h)
		}
	}
}

func TestPowerSavingDisabledAtFourKHz(t *testing.T) {
	u := uiFixture("parameters", "endgame")
	u.layout()
	hitCenter(t, u, "powerSaving:1")
	setEndgamePoll(u.parameters(), 4000)
	u.layout()
	for i, s := range u.editSpecs {
		u.edits[i] = uiEdit{key: s.key, context: u.editContext(s.key), model: s.value, text: "120"}
	}
	for _, h := range u.hits {
		if h.id == "powerSaving:0" || h.id == "powerSaving:1" || h.id == "edit:powerSaving" {
			t.Fatalf("disabled power saving is still interactive: %s", h.id)
		}
	}
	if _, ok := u.editValue("powerSaving"); ok {
		t.Fatal("disabled power saving field must not be collected")
	}
	hitCenter(t, u, "edit:deepSleep")
	if err := u.collect(); err != nil || u.tuningParameters().PowerSaving != 0 || u.tuningParameters().DeepSleep != 120 {
		t.Fatalf("collect must update only deep sleep: %+v, %v", u.tuningParameters(), err)
	}
}

func TestLODNearestTickHoverAndClick(t *testing.T) {
	u := uiFixture("parameters", "endgame")
	for _, tc := range []struct {
		glass    bool
		x, value int
	}{{false, 328, 7}, {false, 329, 8}, {true, 499, 10}, {true, 500, 20}} {
		u.state.Devices[0].GlassMode = tc.glass
		u.layout()
		p := point{int32(tc.x), 445}
		u.moveHover(p)
		if id := fmt.Sprintf("lod:tick:%d", tc.value); !u.hot(id) {
			t.Fatalf("X=%d (Glass Mode=%v): hovered %q, want %q", tc.x, tc.glass, u.hoverID, id)
		}
		u.pressAt(p)
		u.mouseUp(p)
		if got := u.tuningParameters().LOD; got != tc.value {
			t.Fatalf("X=%d (Glass Mode=%v): selected %d, want %d", tc.x, tc.glass, got, tc.value)
		}
	}
}

func TestVirtualDragBindsProgram(t *testing.T) {
	u := uiFixture("profiles", "endgame")
	e, err := hub.NewEngine(filepath.Join(t.TempDir(), "config.json"), readOnlyHardware{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	u.engine, u.results = e, make(chan uiWorkResult, 1)
	u.layout()
	start := hitCenter(t, u, "profile-card:game")
	end := hitCenter(t, u, "program-card:cs2.exe:")
	u.pressAt(start)
	if u.dragTo(point{start.X + 6, start.Y}) || u.dragging {
		t.Fatal("exactly 6 px must remain a click")
	}
	if !u.dragTo(point{start.X + 7, start.Y}) || !u.dragging {
		t.Fatal("7 px must enter dragging")
	}
	u.dragTo(end)
	if u.dropProcess != "cs2.exe" {
		t.Fatalf("drop target = %q", u.dropProcess)
	}
	if !u.keyDown(27) || u.dragging || u.pressID != "" || u.dropProcess != "" {
		t.Fatal("Escape did not cancel captured drag")
	}
	u.pressAt(start)
	u.dragTo(end)
	u.mouseUp(end)
	if u.dragging || u.pressID != "" {
		t.Fatal("drag stayed active after drop")
	}
	select {
	case r := <-u.results:
		if r.failed {
			t.Fatal(r.note)
		}
		found := false
		for _, b := range r.state.Config.Bindings {
			if b.Process == "cs2.exe" && b.ProfileID == "game" {
				found = true
			}
		}
		if !found {
			t.Fatalf("program not saved with dragged profile: %+v", r.state.Config.Bindings)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("binding did not complete")
	}
}

func TestVirtualInputsCollectAtomically(t *testing.T) {
	u := uiFixture("parameters", "endgame")
	u.layout()
	for i, s := range u.editSpecs {
		u.edits[i] = uiEdit{key: s.key, context: u.editContext(s.key), model: s.value, text: s.value}
	}
	u.setInput("powerSaving", "5")
	u.setInput("deepSleep", "121")
	if err := u.collect(); err == nil || u.tuningParameters().PowerSaving != 1 {
		t.Fatal("invalid second field partially mutated parameters")
	}
	u.setInput("deepSleep", "120")
	if err := u.collect(); err != nil {
		t.Fatal(err)
	}
	if p := u.tuningParameters(); p.PowerSaving != 5 || p.DeepSleep != 120 {
		t.Fatalf("valid inputs did not commit: %+v", p)
	}
}

func TestObsidianViewsOffscreen(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer releaseMouseImages()
	for _, page := range uiPages {
		t.Run(page.id, func(t *testing.T) {
			u := uiFixture(page.id, "endgame")
			if !u.canvas.ensure(0, u.width, u.height) {
				t.Fatal("cannot allocate offscreen DIB")
			}
			defer u.canvas.destroy()
			defer u.fonts.destroy()
			before := hub.Clone(u.config)
			u.layout()
			u.renderFrame()
			if got := u.canvas.bits[(20*u.width+5)*4:][:3]; !bytes.Equal(got, []byte{0x1a, 0x12, 0x0e}) {
				t.Fatalf("missing sidebar: %v", got)
			}
			x := 700
			if page.id == "settings" {
				x = 800
			}
			if got := u.canvas.bits[(110*u.width+x)*4:][:3]; bytes.Equal(got, []byte{0x14, 0x0e, 0x0b}) {
				t.Fatalf("%s content surface is blank", page.id)
			}
			if !reflect.DeepEqual(before, u.config) {
				t.Fatal("rendering mutated the configuration")
			}
			if page.id == "parameters" {
				u.toggleDropdown("lod")
				u.renderFrame()
			}
		})
	}
}

func BenchmarkObsidianViews(b *testing.B) {
	bench := func(name, view string, popup bool) {
		b.Run(name, func(b *testing.B) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			u := uiFixture(view, "endgame")
			if !u.canvas.ensure(0, u.width, u.height) {
				b.Fatal("cannot allocate offscreen DIB")
			}
			defer u.canvas.destroy()
			defer u.fonts.destroy()
			defer releaseMouseImages()
			u.layout()
			if popup {
				u.toggleDropdown("lod")
				u.scrollPopup(-120)
			}
			u.renderFrame() // exclude font/asset warm-up
			b.ReportAllocs()
			for b.Loop() {
				u.renderFrame()
			}
		})
	}
	for _, page := range uiPages {
		bench(page.id, page.id, false)
	}
	bench("lod-popup-scrolled", "parameters", true)
}
