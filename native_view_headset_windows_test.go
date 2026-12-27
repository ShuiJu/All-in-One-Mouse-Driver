package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"mousehub/internal/hub"
	"mousehub/internal/moondrop"
)

func TestHeadsetPerformanceEditsOnlyMicrophoneSettings(t *testing.T) {
	u := uiFixture("performance", "moondrop")
	u.layout()
	assertNoMouseTuning(t, u)
	clickTuningControl(t, u, "micENC:on")
	clickTuningControl(t, u, "micGain:0")
	if p := u.tuningParameters(); !p.MicENC || !p.MicGainEnabled || p.MicGain != 0 {
		t.Fatalf("ENC and 0 dB did not turn on independently: %+v", p)
	}
	if got := u.text.tuningSummary; !slices.Equal(got, []string{"双麦降噪", "数字增益 0 dB"}) {
		t.Fatalf("summary = %v", got)
	}
	clickTuningControl(t, u, "micGain:15")
	clickTuningControl(t, u, "micGain:off")
	if p := u.tuningParameters(); !p.MicENC || p.MicGainEnabled || p.MicGain != 15 {
		t.Fatalf("turning gain off changed ENC or discarded the setpoint: %+v", p)
	}
	clickTuningControl(t, u, "micENC:off")
	u.navigate("parameters")
	assertNoMouseTuning(t, u)
	clickTuningControl(t, u, "micGain:toggle")
	if got := u.text.tuningSummary; !slices.Equal(got, []string{"原声拾音", "数字增益 +15 dB"}) {
		t.Fatalf("advanced view did not recover the saved setpoint: %v", got)
	}
}

func assertNoMouseTuning(t *testing.T, u *nativeUI) {
	t.Helper()
	for _, h := range u.hits {
		if h.id == "motionSync" || h.id == "lod" || strings.HasPrefix(h.id, "poll:") || strings.HasPrefix(h.id, "mode:") || strings.HasPrefix(h.id, "trajectory:") {
			t.Fatalf("%s exposes mouse control %q", u.view, h.id)
		}
	}
}

func TestHeadsetGainSelectedVisuals(t *testing.T) {
	u := uiFixture("performance", "moondrop")
	u.canvas = *newMemoryCanvas(uiWidth, uiHeight)
	u.layout()
	clickTuningControl(t, u, "micGain:15")
	preset, off := hitCenter(t, u, "micGain:15"), hitCenter(t, u, "micGain:off")
	paint := func() { u.viewHeadsetPerformance(u.tuningParameters()) }
	paint()
	indicator := renderPixel{0xff, 0xc4, 0x98, 255}
	indicatorY := int(u.hitAt(preset).area.B) - 6
	requireRenderPixel(t, &u.canvas, int(preset.X), indicatorY, indicator)
	if top, bottom := pixelAt(&u.canvas, int(preset.X), 452), pixelAt(&u.canvas, int(preset.X), 566); top[1] <= bottom[1] {
		t.Fatalf("selected preset lacks a bright-to-dark gradient: top=%v, bottom=%v", top, bottom)
	}
	if n := testing.AllocsPerRun(30, paint); n != 0 {
		t.Fatalf("headset performance paint allocated %v times per run", n)
	}
	clickTuningControl(t, u, "micGain:off")
	paint()
	requireRenderPixel(t, &u.canvas, int(off.X), indicatorY, indicator)
	if got := pixelAt(&u.canvas, int(preset.X), indicatorY); got == indicator {
		t.Fatal("inactive preset retained its selection indicator")
	}

	u.navigate("parameters")
	u.viewHeadsetParameters(u.tuningParameters())
	requireRenderPixel(t, &u.canvas, 696, 445, bgraHeadsetPixel(uiMuted))
	clickTuningControl(t, u, "micGain:toggle")
	u.viewHeadsetParameters(u.tuningParameters())
	requireRenderPixel(t, &u.canvas, 696, 445, bgraHeadsetPixel(uiAccent))
	if n := testing.AllocsPerRun(30, func() { u.viewHeadsetParameters(u.tuningParameters()) }); n != 0 {
		t.Fatalf("headset parameters paint allocated %v times per run", n)
	}
}

func bgraHeadsetPixel(rgb uint32) renderPixel {
	return renderPixel{byte(rgb), byte(rgb >> 8), byte(rgb >> 16), 255}
}

func TestHeadsetGainRulerAndPopup(t *testing.T) {
	u := uiFixture("parameters", "moondrop")
	u.layout()
	var lastRight int32
	for n := range 16 {
		id := fmt.Sprintf("micGain:tick:%d", n)
		h := hitCenter(t, u, id)
		tick := u.hitAt(h)
		if tick == nil || tick.id != id || tick.area.L < lastRight || tick.area.R-tick.area.L < 26 {
			t.Fatalf("tick %d has a crowded or overlapping hit area: %+v", n, tick)
		}
		lastRight = tick.area.R
	}
	clickTuningControl(t, u, "micGain:tick:15")
	if p := u.tuningParameters(); !p.MicGainEnabled || p.MicGain != 15 {
		t.Fatalf("last tick did not select +15 dB: %+v", p)
	}
	clickTuningControl(t, u, "micGain:toggle")
	clickTuningControl(t, u, "micGain:tick:3")
	if p := u.tuningParameters(); !p.MicGainEnabled || p.MicGain != 3 {
		t.Fatalf("ruler did not enable a custom positive gain: %+v", p)
	}
	clickTuningControl(t, u, "micGain")
	d := u.activeDropdown()
	if d == nil || d.count != 16 || d.current != 3 || len(u.popupHits) != uiMenuMax || d.label(0) != "0 dB" || d.label(15) != "+15 dB" {
		t.Fatalf("unexpected gain popup: %+v, %d visible rows", d, len(u.popupHits))
	}
	if _, y, _, h := d.panel(); y < uiMenuTop || y+h > uiMenuBottom {
		t.Fatalf("gain popup escaped its canvas area: y=%d, h=%d", y, h)
	}
	u.scrollPopup(-120)
	u.scrollPopup(-120)
	u.scrollPopup(-120)
	u.scrollPopup(-120)
	u.scrollPopup(-120) // extra notch must clamp at the last page
	last := u.popupHits[len(u.popupHits)-1]
	if u.menuScroll != d.maxScroll() || last.row != 16 {
		t.Fatalf("wheel did not reach or clamp at +15 dB: scroll=%d, last=%d", u.menuScroll, last.row-1)
	}
	p := point{(last.area.L + last.area.R) / 2, (last.area.T + last.area.B) / 2}
	if !u.pressAt(p) {
		t.Fatal("could not press scrolled gain option")
	}
	u.mouseUp(p)
	if p := u.tuningParameters(); u.menuID != "" || !p.MicGainEnabled || p.MicGain != 15 {
		t.Fatalf("selecting scrolled option left menu %q and settings %+v", u.menuID, p)
	}
}

func TestHeadsetTuningRespectsIndependentFirmwareCapabilities(t *testing.T) {
	u := uiFixture("performance", "moondrop")
	d := &u.state.Devices[0]
	d.MicENCSupported, d.MicGainSupported = false, false
	c := headsetCapabilities(d)
	if !c.online || c.canSetENC() || c.canSetGain() || c.encHint != "需固件 1.5.0+" || c.gainHint != "需固件 1.5.0+" {
		t.Fatalf("expected upgrade requirements for an unsupported GM01: %+v", c)
	}
	d.MousePID = moondrop.GM01ProPID
	d.MicGainSupported = true
	u.layout()
	assertNoHeadsetHits(t, u, "micENC:")
	clickTuningControl(t, u, "micGain:5")
	c = headsetCapabilities(d)
	if c.encHint != "需固件 1.5.3+" || c.gainHint != "需固件 1.5.8+" {
		t.Fatalf("unexpected Pro upgrade hints: %+v", c)
	}

	d.MicGainSupported = false
	u.navigate("parameters")
	assertNoHeadsetHits(t, u, "micGain")
	if len(u.editSpecs) != 1 || u.editSpecs[0].enabled || u.text.headset.firmware != "v1.5.0" {
		t.Fatalf("unsupported gain has editable input or wrong firmware display: %+v, %+v", u.editSpecs, u.text.headset)
	}

	d.IdentityStatus = hub.IdentityCached
	u.layout()
	if u.text.headset.firmware != "未连接" || !u.editSpecs[0].enabled {
		t.Fatalf("offline device kept stale firmware or disabled draft editing: %+v, %+v", u.text.headset, u.editSpecs)
	}
	clickTuningControl(t, u, "micGain:tick:7")
	u.navigate("performance")
	clickTuningControl(t, u, "micENC:on")
	if got := u.text.tuningSummary; !slices.Equal(got, []string{"双麦降噪", "数字增益 +7 dB"}) {
		t.Fatalf("offline controls failed to edit the draft: %v", got)
	}
}

func assertNoHeadsetHits(t *testing.T, u *nativeUI, prefix string) {
	t.Helper()
	for _, h := range u.hits {
		if strings.HasPrefix(h.id, prefix) || strings.HasPrefix(h.id, "edit:"+prefix) {
			t.Fatalf("unsupported firmware left %q actionable", h.id)
		}
	}
}

func TestHeadsetNativeGainPreviewValidationAndLifecycle(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	u := uiFixture("parameters", "moondrop")
	// Start off at zero so previews and collection both differ from the model.
	p := u.config.Profiles[0].Settings["moondrop"]
	p.MicGain, p.MicGainEnabled = 0, false
	for i := range uiMenuMax {
		u.config.Profiles = append(u.config.Profiles, hub.Profile{ID: fmt.Sprintf("headset-%d", i), Name: fmt.Sprintf("Headset %d", i)})
	}
	u.state.Config = hub.Clone(u.config)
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
	winShow.Call(u.hwnd, swShowNoActivate)
	u.visible = true
	u.layout()
	edit := func(raw string) uintptr {
		t.Helper()
		h := u.editHandle("micGain")
		if h == 0 {
			t.Fatal("missing micGain EDIT")
		}
		winSend.Call(h, wmSetText, 0, uintptr(unsafe.Pointer(utf(raw))))
		u.editCommand(h, enChange) // the STATIC test parent does not forward EN_CHANGE
		return h
	}
	h := edit("3")
	edit("15")
	if !u.dirty || u.tuningParameters().MicGain != 0 || !u.text.headset.gainOn || u.text.headset.gain != 15 || u.text.headset.invalid || !slices.Contains(u.text.tuningSummary, "数字增益 +15 dB") {
		t.Fatalf("valid EDIT did not preview without committing: model=%+v, preview=%+v, summary=%v", u.tuningParameters(), u.text.headset, u.text.tuningSummary)
	}
	if n := testing.AllocsPerRun(30, u.updateHeadsetGainPreview); n != 0 {
		t.Fatalf("updating gain preview allocated %v times per run", n)
	}
	clickTuningControl(t, u, "header:profile")
	if visible, _, _ := winIsVisible.Call(h); visible != 0 || u.editHandle("micGain") != 0 || u.edits[0].hwnd != h {
		t.Fatal("profile popup did not hide and retain the overlapped EDIT")
	}
	u.closeDropdown()
	if visible, _, _ := winIsVisible.Call(h); visible == 0 || u.editHandle("micGain") != h || textOf(h) != "15" {
		t.Fatal("closing the profile popup did not restore the same EDIT and its raw text")
	}
	for _, raw := range []string{"16", "-1", "3.5", "", "bad"} {
		edit(raw)
		if !u.text.headset.invalid || u.readyToSave() || u.note != "麦克风数字增益需在 0–15 dB 之间" || !equalDraft(u.config, u.state.Config) {
			t.Fatalf("invalid gain %q was not rejected atomically: note=%q, preview=%+v", raw, u.note, u.text.headset)
		}
	}
	u.suspendCanvas()
	u.visible = true
	u.layout()
	h = u.editHandle("micGain")
	if h == 0 || textOf(h) != "bad" || !u.dirty || !u.text.headset.invalid {
		t.Fatal("tray hide lost the invalid input or its immediate feedback")
	}
	clickTuningControl(t, u, "header:reset")
	if u.editHandle("micGain") != h || textOf(h) != "0" || u.dirty || u.text.headset.invalid {
		t.Fatal("reset did not restore committed input in the retained HWND")
	}
	d := &u.state.Devices[0]
	d.Status = "离线"
	u.layout()
	edit("bad offline")
	d.Status, d.MicGainSupported = "在线", false
	u.layout()
	if u.editHandle("micGain") != 0 || u.text.headset.invalid || !u.dirty || u.readyToSave() {
		t.Fatal("an unsupported firmware result let the offline draft disappear")
	}
	u.chooseEditingProfile(1)
	d.MicGainSupported = true
	u.layout()
	if h := u.editHandle("micGain"); h == 0 || textOf(h) != "15" || u.text.headset.invalid {
		t.Fatal("parked offline draft leaked into a different profile")
	}
	u.chooseEditingProfile(0)
	if h := u.editHandle("micGain"); h == 0 || textOf(h) != "bad offline" || !u.text.headset.invalid {
		t.Fatal("returning to the original profile did not restore the offline draft")
	}
	clickTuningControl(t, u, "header:reset")
	edit("15")
	u.navigate("performance")
	if p := u.tuningParameters(); u.view != "performance" || !p.MicGainEnabled || p.MicGain != 15 {
		t.Fatalf("valid EDIT was not collected when leaving advanced tuning: %+v", p)
	}
}

func TestHeadsetGainDraftCollectsAtomicallyWithOtherEdit(t *testing.T) {
	u := uiFixture("parameters", "moondrop")
	p := u.config.Profiles[0].Settings["moondrop"]
	p.MicGain, p.MicGainEnabled = 0, false
	u.state.Config = hub.Clone(u.config)
	u.layout()
	u.editSpecs = append(u.editSpecs, uiEditSpec{key: "name", value: u.profile().Name, enabled: true})
	for i, spec := range u.editSpecs {
		u.edits[i] = uiEdit{key: spec.key, context: u.editContext(spec.key), model: spec.value, text: spec.value}
	}
	u.setInput("micGain", "15")
	u.setInput("name", " ")
	if err := u.collect(); err == nil || !equalDraft(u.config, u.state.Config) {
		t.Fatalf("invalid name partially committed a valid gain: %+v, %v", u.tuningParameters(), err)
	}
	u.setInput("micGain", "16")
	u.setInput("name", "麦克风测试")
	if err := u.collect(); err != errMicGainRange || !equalDraft(u.config, u.state.Config) {
		t.Fatalf("invalid gain partially committed a valid name: %q, %v", u.profile().Name, err)
	}
	u.setInput("micGain", "15")
	if err := u.collect(); err != nil || u.tuningParameters().MicGain != 15 || !u.tuningParameters().MicGainEnabled || u.profile().Name != "麦克风测试" {
		t.Fatalf("valid edits failed to collect together: %+v, %q, %v", u.tuningParameters(), u.profile().Name, err)
	}
}
