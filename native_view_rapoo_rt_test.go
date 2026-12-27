package main

import (
	"strings"
	"testing"

	"mousehub/internal/hub"
	"mousehub/internal/rapoo"
)

func rapooRTFixture(t testing.TB, tab string) (*nativeUI, hub.Device) {
	t.Helper()
	u := uiFixture("rt", "rapoo")
	devices, err := (readOnlyHardware{allBrands: true}).Discover(nil)
	if err != nil || len(devices) < 6 {
		t.Fatalf("missing Rapoo QA devices: %v, %v", devices, err)
	}
	vt3s, vt2 := devices[4], devices[5]
	u.state.Devices = []hub.Device{vt3s, vt2}
	u.selected = vt2.ID
	u.rapooRTTab = tab
	u.editingProfile = "daily"
	base, _, err := (readOnlyHardware{}).ReadRapooProfileDefaults(vt2)
	if err != nil {
		t.Fatal(err)
	}
	base.Sleep = 120
	u.config.Profiles[0].Settings[hub.DeviceScope(vt2)] = &base
	u.layout()
	return u, vt2
}

func TestRapooRTUnavailableForOtherDevices(t *testing.T) {
	u := uiFixture("home", "rapoo")
	devices, err := (readOnlyHardware{allBrands: true}).Discover(nil)
	if err != nil || len(devices) < 6 {
		t.Fatalf("missing Rapoo QA devices: %v, %v", devices, err)
	}
	vt3s, vt2 := devices[4], devices[5]
	u.state.Devices = []hub.Device{vt3s, vt2}
	u.selected = vt3s.ID
	u.layout()
	if u.navEnabled("rt") {
		t.Fatal("VT3s exposes the VT2 RT key-trigger page")
	}
	for _, h := range u.hits {
		if h.id == "nav:rt" {
			t.Fatal("VT3s navigation exposes the key-trigger page")
		}
	}
	u.selected = vt2.ID
	u.layout()
	if !u.navEnabled("rt") {
		t.Fatal("VT2 RT navigation hides the key-trigger page")
	}
	hitCenter(t, u, "nav:rt")
	before := u.tuningParameters()
	u.selected = vt3s.ID
	u.view = "rt"
	u.layout()
	for _, h := range u.hits {
		if strings.HasPrefix(h.id, "rt:") || strings.HasPrefix(h.id, "rtTab:") {
			t.Fatalf("VT3s RT view exposed %q", h.id)
		}
	}
	if u.tuningParameters() != before {
		t.Fatal("opening the unavailable RT page changed parameters")
	}
}

func TestRapooRTTravelAndRapidDrafts(t *testing.T) {
	u, _ := rapooRTFixture(t, "")
	clickTuningControl(t, u, "rt:travelLeft:7")
	clickTuningControl(t, u, "rt:travelRight:10")
	p := u.tuningParameters()
	if p.RapooRT.TriggerTravelLeft != 7 || p.RapooRT.TriggerTravelRight != 10 || p.RapooRT.RTLevelLeft != 2 || p.RapooRT.RTLevelRight != 2 {
		t.Fatalf("travel edit = %+v", p.RapooRT)
	}
	clickTuningControl(t, u, "rtTab:rapid")
	clickTuningControl(t, u, "rt:leftRT:toggle")
	clickTuningControl(t, u, "rt:rightRT:level:9")
	p = u.tuningParameters()
	if p.RapooRT.RTLeft || !p.RapooRT.RTRight || p.RapooRT.RTLevelLeft != 2 || p.RapooRT.RTLevelRight != 9 ||
		p.RapooRT.TriggerTravelLeft != 7 || p.RapooRT.TriggerTravelRight != 10 {
		t.Fatalf("rapid trigger edit = %+v", p.RapooRT)
	}
	// Clicking a level while that side is off automatically enables RT and selects the level.
	clickTuningControl(t, u, "rt:leftRT:level:5")
	if p = u.tuningParameters(); !p.RapooRT.RTLeft || p.RapooRT.RTLevelLeft != 5 {
		t.Fatalf("level click did not auto-enable left RT: %+v", p.RapooRT)
	}
	u.navigate("performance")
	u.navigate("rt")
	if u.view != "rt" || u.rapooRTTab != "rapid" {
		t.Fatalf("RT tab did not survive navigation: view=%q tab=%q", u.view, u.rapooRTTab)
	}
	hitCenter(t, u, "rt:rightRT:level:9")
}

func TestRapooRTVibrationAndSoundDrafts(t *testing.T) {
	u, _ := rapooRTFixture(t, "vibration")
	clickTuningControl(t, u, "rt:feedback:2")
	clickTuningControl(t, u, "rt:vibLeft:10")
	clickTuningControl(t, u, "rt:vibRight:0")
	p := u.tuningParameters()
	if p.RapooRT.FeedbackType != 2 || p.RapooRT.VibrationPressLeft != 10 || p.RapooRT.VibrationReleaseLeft != 10 ||
		p.RapooRT.VibrationPressRight != 0 || p.RapooRT.VibrationReleaseRight != 0 {
		t.Fatalf("vibration edit = %+v", p.RapooRT)
	}
	clickTuningControl(t, u, "rtTab:sound")
	clickTuningControl(t, u, "rt:soundLeft:9")
	clickTuningControl(t, u, "rt:soundRight:1")
	p = u.tuningParameters()
	if p.RapooRT.BeepPressLeft != 9 || p.RapooRT.BeepReleaseLeft != 9 ||
		p.RapooRT.BeepPressRight != 1 || p.RapooRT.BeepReleaseRight != 1 {
		t.Fatalf("sound edit = %+v", p.RapooRT)
	}
	foundLeft, foundRight := false, false
	for i, spec := range u.editSpecs {
		if spec.key == "rapooVolumeLeft" {
			foundLeft = true
		}
		if spec.key == "rapooVolumeRight" {
			foundRight = true
		}
		u.edits[i] = uiEdit{key: spec.key, context: u.editContext(spec.key), model: spec.value, text: spec.value}
	}
	if !foundLeft || !foundRight {
		t.Fatal("sound tab is missing one or both volume inputs")
	}
	u.setInput("rapooVolumeLeft", "101")
	if err := u.collect(); err == nil {
		t.Fatal("accepted left volume 101")
	}
	if got := u.tuningParameters().RapooRT.BeepVolumeLeft; got != 0 {
		t.Fatalf("invalid volume changed the draft to %d", got)
	}
	u.setInput("rapooVolumeLeft", "-1")
	if err := u.collect(); err == nil {
		t.Fatal("accepted left volume -1")
	}
	u.setInput("rapooVolumeLeft", "100")
	u.setInput("rapooVolumeRight", "50")
	if err := u.collect(); err != nil {
		t.Fatalf("valid volumes rejected: %v", err)
	}
	p = u.tuningParameters()
	if p.RapooRT.BeepVolumeLeft != 100 || p.RapooRT.BeepVolumeRight != 50 {
		t.Fatalf("volume edit = %+v", p.RapooRT)
	}
}

func TestQAAllBrandsRapooRTDefaults(t *testing.T) {
	devices, err := (readOnlyHardware{allBrands: true}).Discover(nil)
	if err != nil || len(devices) < 6 {
		t.Fatalf("missing Rapoo QA devices: %v, %v", devices, err)
	}
	h := readOnlyHardware{}
	vt3s, _, err := h.ReadRapooProfileDefaults(devices[4])
	if err != nil || vt3s.RapooRT.Set {
		t.Fatalf("VT3s RT defaults = %+v, %v", vt3s.RapooRT, err)
	}
	vt2, _, err := h.ReadRapooProfileDefaults(devices[5])
	want := rapoo.RTSettings{Set: true, TriggerTravelLeft: 1, TriggerTravelRight: 3, RTLeft: true, RTRight: true,
		RTLevelLeft: 2, RTLevelRight: 2, FeedbackType: 0, VibrationPressLeft: 4, VibrationReleaseLeft: 4,
		VibrationPressRight: 3, VibrationReleaseRight: 3, BeepPressLeft: 6, BeepReleaseLeft: 6, BeepVolumeLeft: 0,
		BeepPressRight: 6, BeepReleaseRight: 6, BeepVolumeRight: 0}
	if err != nil || vt2.RapooRT != want {
		t.Fatalf("VT2 RT defaults = %+v, %v; want %+v", vt2.RapooRT, err, want)
	}
}

func rapooVT3sOpticalFixture(t testing.TB, view string, enabled bool) (*nativeUI, hub.Device) {
	t.Helper()
	u := uiFixture(view, "rapoo")
	devices, err := (readOnlyHardware{allBrands: true}).Discover(nil)
	if err != nil || len(devices) < 6 {
		t.Fatalf("missing Rapoo QA devices: %v, %v", devices, err)
	}
	vt3s, vt2 := devices[4], devices[5]
	u.state.Devices = []hub.Device{vt3s, vt2}
	u.selected = vt3s.ID
	u.editingProfile = "daily"
	base, _, err := (readOnlyHardware{}).ReadRapooProfileDefaults(vt3s)
	if err != nil {
		t.Fatal(err)
	}
	base.Sleep = 120
	u.config.Profiles[0].Settings[hub.DeviceScope(vt3s)] = &base
	u.state.Config = hub.Clone(u.config)
	if enabled {
		u.config.DeviceOpticalMod = map[string]bool{vt3s.ID: true}
		u.state.Config.DeviceOpticalMod = map[string]bool{vt3s.ID: true}
	}
	u.layout()
	return u, vt3s
}

func TestRapooVT3sOpticalToggleAndControls(t *testing.T) {
	u, vt3s := rapooVT3sOpticalFixture(t, "parameters", false)
	if u.navEnabled("rt") {
		t.Fatal("VT3s with optical mod disabled must hide nav:rt")
	}
	clickTuningControl(t, u, "rapooOpticalMod")
	if u.config.OpticalModEnabled(vt3s) || u.dirty || u.prompt == nil {
		t.Fatal("optical management changed before confirmation")
	}
	clickTuningControl(t, u, "prompt:accept")
	if !u.config.OpticalModEnabled(vt3s) || !u.dirty {
		t.Fatalf("clicking rapooOpticalMod did not enable & dirty draft: enabled=%v dirty=%v", u.config.OpticalModEnabled(vt3s), u.dirty)
	}
	if !u.navEnabled("rt") {
		t.Fatal("VT3s with optical mod enabled must unlock nav:rt")
	}
	wantDefault := rapoo.OpticalSettings{Set: true, KeyScanHz: 8000, DisableReleaseFloor: true, ReleaseDebounceMS: 0}
	if got := u.tuningParameters().RapooOptical; got != wantDefault {
		t.Fatalf("enabling optical mod prefilled %+v, want %+v", got, wantDefault)
	}

	// Navigate to optical tuning page and test all interactive controls.
	clickTuningControl(t, u, "nav:rt")
	if u.view != "rt" {
		t.Fatalf("nav:rt did not open rt view: %q", u.view)
	}
	clickTuningControl(t, u, "optical:scan:4000")
	if got := u.tuningParameters().RapooOptical; got.KeyScanHz != 4000 {
		t.Fatalf("scan click = %+v, want 4000 Hz", got)
	}
	clickTuningControl(t, u, "optical:lowDC")
	if got := u.tuningParameters().RapooOptical; got.DisableReleaseFloor {
		t.Fatalf("lowDC toggle did not enable 8ms floor: %+v", got)
	}
	// Clicking a release level while floor is ON must automatically lift floor and set level.
	clickTuningControl(t, u, "optical:release:2")
	if got := u.tuningParameters().RapooOptical; !got.DisableReleaseFloor || got.ReleaseDebounceMS != 2 {
		t.Fatalf("release:2 did not lift floor and set 2ms: %+v", got)
	}
	// Restore defaults sets 1000 Hz + enables 8ms floor while preserving ReleaseDebounceMS.
	clickTuningControl(t, u, "nav:parameters")
	clickTuningControl(t, u, "rapooOpticalMod")
	clickTuningControl(t, u, "optical:restore")
	if u.prompt != nil || !u.config.OpticalModEnabled(vt3s) {
		t.Fatal("restore disabled management before the defaults could be applied")
	}
	clickTuningControl(t, u, "nav:rt")
	if got := u.tuningParameters().RapooOptical; got.KeyScanHz != 1000 || got.DisableReleaseFloor || got.ReleaseDebounceMS != 2 {
		t.Fatalf("restore = %+v, want KeyScanHz=1000 DisableReleaseFloor=false ReleaseDebounceMS=2", got)
	}

	// Disabling optical mod while on "rt" safely redirects back to "parameters".
	delete(u.config.DeviceOpticalMod, vt3s.ID)
	u.layout()
	if u.view != "parameters" || u.navEnabled("rt") {
		t.Fatalf("disabling optical mod on rt view did not fall back safely: view=%q navEnabled=%v", u.view, u.navEnabled("rt"))
	}
}
