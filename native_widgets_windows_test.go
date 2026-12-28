package main

import (
	"bytes"
	"fmt"
	"mousehub/internal/hub"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func uiFixture(view, brand string) *nativeUI {
	c := hub.DefaultConfig()
	_ = c.Bind("cs2.exe", "")
	_ = c.Bind("notepad.exe", "daily")
	_ = c.Bind("valorant.exe", "game")
	_ = c.Bind("apex.exe", "game")
	devices, _ := (readOnlyHardware{allBrands: brand == "moondrop"}).Discover(nil)
	if brand == "moondrop" {
		devices = devices[3:4]
	} else if brand != "endgame" {
		devices = []hub.Device{{ID: "test-device", Brand: brand, Name: brand + " device", TrajectorySupported: true, IdentityStatus: hub.IdentityCurrent}}
		if brand == "lamzu" {
			devices[0].MousePID = 0x0009
		}
	}
	return &nativeUI{view: view, uiWindow: uiWindow{width: uiWidth, height: uiHeight}, config: hub.Clone(c), draftBase: c, draftRevision: 1,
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
	if process, brand := u.dropAt(close); process != "cs2.exe" || brand != "" {
		t.Fatalf("close obscured a drag target: %q / %q", process, brand)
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

func TestLayoutRefreshesOpenPopupAndDraft(t *testing.T) {
	u := uiFixture("parameters", "lamzu")
	u.layout()
	u.toggleDropdown("header:profile")
	u.config.Profiles[1].Name = "新名称"
	u.config.Profiles[1].Settings["lamzu"].LOD = 10
	u.layout()
	if len(u.popupHits) != 2 || u.activeDropdown().label(1) != "新名称" {
		t.Fatal("open menu retained the old draft")
	}
	u.state.Config = hub.Clone(u.config)
	area := u.popupHits[1].area
	u.width, u.height = 1920, 1200
	u.layout()
	if u.popupHits[1].area == area {
		t.Fatal("popup retained unscaled hit areas")
	}
	area = u.popupHits[1].area
	p := point{area.L + 5, area.T + 5}
	u.pressAt(p)
	u.mouseUp(p)
	if u.menuID != "" || len(u.popupHits) != 0 || u.text.profileTrigger != "新名称" || u.tuningParameters().LOD != 10 {
		t.Fatal("popup action did not select the edited profile")
	}
	u.state.Config.Profiles[0].Name = "已保存"
	u.layout()
	if u.text.activeProfile != "已保存" || u.text.profileTrigger != "新名称" {
		t.Fatal("committed profile and editing profile did not refresh independently")
	}
}

func TestImportLayoutRevokesStaleActions(t *testing.T) {
	u := uiFixture("profiles", "endgame")
	u.importing = newImport(u.state, u.config)
	u.layout()
	clickTuningControl(t, u, "import:select:daily")
	hitCenter(t, u, "import:commit")
	clickTuningControl(t, u, "import:select:daily")
	if u.importing.ready {
		t.Fatal("selection callback retained the previous selection")
	}
	clickTuningControl(t, u, "import:select:game")
	hitCenter(t, u, "import:commit")
	u.state.ConfigRevision++
	u.layout()
	for _, h := range u.hits {
		if h.id == "import:commit" {
			t.Fatal("stale import remained actionable")
		}
	}
}

func TestLayoutTracksBatteryValues(t *testing.T) {
	u := uiFixture("home", "endgame")
	u.layout()
	d := u.selectedDevice()
	*d.Battery, *d.Charging = 37, true
	u.layout()
	if u.text.batteryPercent != "37%" || u.text.batteryCharge != "充电中" {
		t.Fatal("battery labels did not follow the device snapshot")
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

func TestScaledHitGeometry(t *testing.T) {
	for _, width := range []int{1600, 1920, 2560} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			u := uiFixture("home", "endgame")
			u.width, u.height = width, width*uiHeight/uiWidth
			u.layout()
			home := u.box(294, 452, 170, 44)
			p := point{home.L, home.T}
			if h := u.hitAt(p); h == nil || h.id != "home.performance" || u.hitAt(point{home.R, home.T}) != nil {
				t.Fatal("scaled button bounds did not use half-open edges")
			}
			if !u.pressAt(p) {
				t.Fatal("scaled button could not be pressed")
			}
			u.mouseUp(p)
			if u.view != "performance" {
				t.Fatal("scaled button did not navigate")
			}
			u.navigate("parameters")
			for _, tc := range []struct{ boundary, left, right int }{{329, 7, 8}, {367, 8, 9}} {
				for side, want := range []int{tc.left, tc.right} {
					p := point{u.x(tc.boundary) + int32(side) - 1, u.y(445)}
					if !u.pressAt(p) || u.pressID != fmt.Sprintf("lod:tick:%d", want) {
						t.Fatalf("scaled LOD boundary %v hit %q, want %d", p, u.pressID, want)
					}
					u.mouseUp(p)
					if got := u.tuningParameters().LOD; got != want {
						t.Fatalf("scaled LOD click chose %d, want %d", got, want)
					}
				}
			}
			trigger := hitCenter(t, u, "lod")
			u.pressAt(trigger)
			u.mouseUp(trigger)
			d := u.activeDropdown()
			if d == nil || d.id != "lod" {
				t.Fatal("scaled LOD trigger did not open its popup")
			}
			u.scrollPopup(-240)
			x, y, w, h := d.panel()
			panel := u.box(x, y, w, h)
			if panel.T < u.y(uiMenuTop) || panel.B > u.y(uiMenuBottom) || panel.R > int32(width) {
				t.Fatalf("popup outside the scaled viewport: %+v", panel)
			}
			last := u.popupHits[len(u.popupHits)-1]
			p = point{last.area.R - 1, last.area.B - 1}
			if !contains(panel, p) || u.hitAt(point{last.area.R, p.Y}) != nil || u.hitAt(point{p.X, last.area.B}) != nil {
				t.Fatalf("scaled last option leaked past its bounds: %+v", last.area)
			}
			u.pressAt(p)
			u.mouseUp(p)
			if u.menuID != "" || u.tuningParameters().LOD != 17 {
				t.Fatal("scaled last option did not select 1.7 mm")
			}
			u.navigate("profiles")
			start := hitCenter(t, u, "profile-card:game")
			u.pressAt(start)
			slop := int32(width * uiDragSlop / uiWidth)
			if u.dragTo(point{start.X + slop, start.Y}) || !u.dragTo(point{start.X + slop + 1, start.Y}) {
				t.Fatal("drag threshold did not scale with the canvas")
			}
		})
	}
}

func TestNativeEditPoolLifecycle(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	u := uiFixture("parameters", "endgame")
	var err error
	u.engine, err = hub.NewEngine(filepath.Join(t.TempDir(), "config.json"), readOnlyHardware{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 8 {
		u.config.Profiles = append(u.config.Profiles, hub.Profile{ID: fmt.Sprintf("p%d", i), Name: fmt.Sprintf("Profile %d", i)})
	}
	// An off-screen, non-activating parent using a system class keeps this test
	// independent of tray registration, hooks, the message loop and real HID.
	const wsPopup = 0x80000000
	offscreen := -32000
	u.hwnd, _, err = winCreate.Call(0, uintptr(unsafe.Pointer(utf("STATIC"))), 0, wsPopup,
		uintptr(offscreen), uintptr(offscreen), uiWidth, uiHeight, 0, 0, 0, 0)
	if u.hwnd == 0 {
		t.Fatalf("create EDIT test parent: %v", err)
	}
	defer winDestroy.Call(u.hwnd)
	defer u.suspendCanvas()
	winShow.Call(u.hwnd, swShowNoActivate)
	u.visible = true
	u.layout()
	isWindow := user32.NewProc("IsWindow")
	check := func(h uintptr, wantVisible bool) {
		t.Helper()
		if exists, _, _ := isWindow.Call(h); exists == 0 {
			t.Fatalf("missing child window %#x", h)
		}
		if visible, _, _ := winIsVisible.Call(h); (visible != 0) != wantVisible {
			t.Fatalf("child %#x visibility = %v, want %v", h, visible != 0, wantVisible)
		}
	}
	power, deep := u.editHandle("powerSaving"), u.editHandle("deepSleep")
	check(power, true)
	check(deep, true)
	u.layout()
	if u.editHandle("powerSaving") != power || u.editHandle("deepSleep") != deep {
		t.Fatal("layout replaced an existing EDIT slot")
	}
	winSetFocus.Call(power)
	u.editCommand(power, enSetFocus) // STATIC does not forward EDIT notifications.
	u.toggleDropdown("header:profile")
	check(power, false)
	check(deep, true)
	if u.editHandle("powerSaving") != 0 || u.edits[0].hwnd != power {
		t.Fatal("popup did not hide and retain the overlapped EDIT")
	}
	u.keyDown(vkEscape)
	check(power, true)
	if focus, _, _ := user32.NewProc("GetFocus").Call(); focus != power {
		t.Fatal("Escape lost edit focus")
	}
	u.navigate("profiles")
	if u.editHandle("programFilter") != deep {
		t.Fatal("program filter allocated another control")
	}
	u.programPage = 2
	winSend.Call(deep, wmSetText, 0, uintptr(unsafe.Pointer(utf("Note"))))
	u.editCommand(deep, enChange)
	if u.programPage != 0 || u.text.programMatches != 1 || u.text.programs[0].binding.Process != "notepad.exe" {
		t.Fatal("typing failed to filter or reset the page")
	}
	u.navigate("overview")
	if u.editHandle("deviceName") != power {
		t.Fatal("navigation did not reuse the first HWND for a different field")
	}
	check(deep, false)
	u.suspendCanvas()
	if u.edits != ([uiEditCount]uiEdit{}) {
		t.Fatalf("suspended pool retained state: %+v", u.edits)
	}
	for _, h := range []uintptr{power, deep} {
		if exists, _, _ := isWindow.Call(h); exists != 0 {
			t.Fatalf("suspend kept EDIT window %#x", h)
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
		state := e.Snapshot()
		found := false
		for _, b := range state.Config.Bindings {
			if b.Process == "cs2.exe" && b.ProfileID == "game" {
				found = true
			}
		}
		if !found {
			t.Fatalf("program not saved with dragged profile: %+v", state.Config.Bindings)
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
			u.canvas.flushGDI() // Direct reads of bits bypass the raster entry points.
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

func TestHeadsetNavigationKeepsPerformanceRoute(t *testing.T) {
	u := uiFixture("home", "moondrop")
	u.layout()
	if got := uiPages[1].titleForBrand(u.brand); got != "麦克风设置" {
		t.Fatalf("headset navigation title = %q", got)
	}
	if got := uiPages[1].titleForBrand("endgame"); got != "性能调校" {
		t.Fatalf("mouse navigation title = %q", got)
	}
	clickTuningControl(t, u, "nav:performance")
	if u.view != "performance" {
		t.Fatalf("microphone settings routed to %q", u.view)
	}
}

func TestSettingsSupportedBrandsFit(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	u := uiFixture("settings", "moondrop")
	if !u.canvas.ensure(0, u.width, u.height) {
		t.Fatal("cannot allocate offscreen DIB")
	}
	defer u.canvas.destroy()
	defer u.fonts.destroy()
	if w := u.labelWidth(supportedBrandList, settingsValueSize, 500); w > 300 {
		t.Fatalf("supported brands label is %d px wide; 300 px available", w)
	}
}

func BenchmarkObsidianViews(b *testing.B) {
	bench := func(name, view, popup, brand string) {
		b.Run(name, func(b *testing.B) {
			for _, rebuild := range []bool{false, true} {
				mode := "render"
				if rebuild {
					mode = "layout+render"
				}
				b.Run(mode, func(b *testing.B) {
					runtime.LockOSThread()
					defer runtime.UnlockOSThread()
					u := uiFixture(view, brand)
					if name == "import-preview" {
						u.importing = newImport(u.state, u.config)
					}
					if brand == "moondrop" && (view == "performance" || view == "parameters") {
						u.editingProfile = "game"
					}
					if popup == "header:profile" {
						for i := range 8 {
							u.config.Profiles = append(u.config.Profiles, hub.Profile{ID: fmt.Sprint(i), Name: fmt.Sprintf("Profile %d", i)})
						}
					}
					if !u.canvas.ensure(0, u.width, u.height) {
						b.Fatal("cannot allocate offscreen DIB")
					}
					defer u.fonts.destroy()
					defer u.canvas.destroy()
					defer releaseMouseImages()
					u.layout()
					if popup != "" {
						u.toggleDropdown(popup)
						u.scrollPopup(-120)
					}
					u.renderFrame() // exclude font/asset warm-up
					b.ReportAllocs()
					for b.Loop() {
						if rebuild {
							u.layout()
						}
						u.renderFrame()
					}
				})
			}
		})
	}
	for _, page := range uiPages {
		bench(page.id, page.id, "", "endgame")
	}
	bench("import-preview", "profiles", "", "endgame")
	bench("lod-popup-scrolled", "parameters", "lod", "endgame")
	bench("profile-popup-scrolled", "parameters", "header:profile", "endgame")
	for _, brand := range []string{"lamzu", "vaxee"} {
		bench(brand+"-performance", "performance", "", brand)
		bench(brand+"-parameters", "parameters", "", brand)
	}
	for _, page := range uiPages {
		if page.id == "rt" {
			continue
		}
		bench("moondrop-"+page.id, page.id, "", "moondrop")
	}
	bench("moondrop-mic-gain-popup-scrolled", "parameters", "micGain", "moondrop")
	b.Run("long-error-text/render", func(b *testing.B) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		u := uiFixture("home", "endgame")
		u.note, u.noteError = strings.Repeat("硬件错误：无线设置读回失败。", 80), true
		if !u.canvas.ensure(0, u.width, u.height) {
			b.Fatal("cannot allocate offscreen DIB")
		}
		defer u.fonts.destroy()
		defer u.canvas.destroy()
		u.layout()
		u.renderFrame()
		b.ReportAllocs()
		for b.Loop() {
			u.renderFrame()
		}
	})
	benchRapoo := func(name, view, tab string) {
		b.Run(name, func(b *testing.B) {
			for _, rebuild := range []bool{false, true} {
				mode := "render"
				if rebuild {
					mode = "layout+render"
				}
				b.Run(mode, func(b *testing.B) {
					runtime.LockOSThread()
					defer runtime.UnlockOSThread()
					u, _ := rapooRTFixture(b, tab)
					u.view = view
					if !u.canvas.ensure(0, u.width, u.height) {
						b.Fatal("cannot allocate offscreen DIB")
					}
					defer u.fonts.destroy()
					defer u.canvas.destroy()
					defer releaseMouseImages()
					u.layout()
					u.renderFrame()
					b.ReportAllocs()
					for b.Loop() {
						if rebuild {
							u.layout()
						}
						u.renderFrame()
					}
				})
			}
		})
	}
	benchRapoo("rapoo-performance", "performance", "")
	benchRapoo("rapoo-parameters", "parameters", "")
	benchRapoo("rapoo-rt-travel", "rt", "travel")
	benchRapoo("rapoo-rt-rapid", "rt", "rapid")
	benchRapoo("rapoo-rt-vibration", "rt", "vibration")
	benchRapoo("rapoo-rt-sound", "rt", "sound")
	b.Run("rapoo-vt3s-optical", func(b *testing.B) {
		for _, rebuild := range []bool{false, true} {
			mode := "render"
			if rebuild {
				mode = "layout+render"
			}
			b.Run(mode, func(b *testing.B) {
				runtime.LockOSThread()
				defer runtime.UnlockOSThread()
				u, _ := rapooVT3sOpticalFixture(b, "rt", true)
				if !u.canvas.ensure(0, u.width, u.height) {
					b.Fatal("cannot allocate offscreen DIB")
				}
				defer u.fonts.destroy()
				defer u.canvas.destroy()
				defer releaseMouseImages()
				u.layout()
				u.renderFrame()
				b.ReportAllocs()
				for b.Loop() {
					if rebuild {
						u.layout()
					}
					u.renderFrame()
				}
			})
		}
	})
}
