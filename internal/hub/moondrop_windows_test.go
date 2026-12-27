package hub

import (
	"encoding/json"
	"errors"
	"testing"

	"mousehub/internal/moondrop"
)

func TestMoondropV2SettingsAndRouting(t *testing.T) {
	c := DefaultConfig()
	for i := range c.Profiles {
		delete(c.Profiles[i].Settings, "moondrop")
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	c, err = DecodeConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.BindScoped(`C:\games\CS2.EXE`, "moondrop", "game"); err != nil {
		t.Fatal(err)
	}
	d := Device{ID: "headset", Brand: "moondrop"}
	want := Parameters{MicGainEnabled: true, MicGain: 15}
	if p, id := c.Resolve(d, "notepad.exe"); p != want || id != "daily" {
		t.Fatalf("daily microphone config: %+v (%s)", p, id)
	}
	if p, id := c.Resolve(d, "cs2.exe"); p != want || id != "game" {
		t.Fatalf("game microphone config: %+v (%s)", p, id)
	}
	if _, id := c.Resolve(Device{Brand: "vaxee"}, "cs2.exe"); id != "daily" {
		t.Fatal("headset binding affected mouse")
	}
	p := c.Profiles[1].EditDevice(d)
	for _, gain := range []int{-1, 16} {
		p.MicGain = gain
		if err := c.Validate(); err == nil {
			t.Errorf("accepted %d dB", gain)
		}
	}
	p.MicGain = 0
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if matchesParameters("moondrop", *p, want) {
		t.Fatal("matched different gain")
	}
	p.MicGain = 15
	p.Poll = 8000 // Incidental mouse fields must not affect headset matching.
	if !matchesParameters("moondrop", *p, want) {
		t.Fatal("mouse fields changed headset matching")
	}
}

func TestMoondropDefaultDoesNotOverrideSavedSettings(t *testing.T) {
	d := Device{ID: "headset", Brand: "moondrop"}
	want := Parameters{MicGainEnabled: true, MicGain: 15}
	c := DefaultConfig()
	for _, p := range c.Profiles {
		if got := p.ForDevice(d); got != want {
			t.Errorf("%s default = %+v, want %+v", p.ID, got, want)
		}
	}
	var noSettings Profile
	if got := noSettings.ForDevice(d); got != want {
		t.Fatalf("unspecified headset = %+v", got)
	}
	*noSettings.EditDevice(d) = Parameters{}
	if got := noSettings.ForDevice(d); got != (Parameters{}) {
		t.Fatalf("editing an unset headset did not persist its explicit off state: %+v", got)
	}
	c.Profiles[0].Settings["moondrop"] = &Parameters{}
	c.Profiles[1].Settings["moondrop"] = &Parameters{MicGainEnabled: true}
	c.Profiles[1].Settings[DeviceScope(d)] = &Parameters{}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	c, err = DecodeConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Profiles[0].ForDevice(d); got != (Parameters{}) {
		t.Errorf("explicit brand off state overwritten: %+v", got)
	}
	if got := c.Profiles[1].ForDevice(Device{Brand: "moondrop", ID: "other"}); got != (Parameters{MicGainEnabled: true}) {
		t.Errorf("explicit enabled 0 dB overwritten: %+v", got)
	}
	if got := c.Profiles[1].ForDevice(d); got != (Parameters{}) {
		t.Errorf("device-specific off state lost brand precedence: %+v", got)
	}
}

func TestMoondropIdentityCachesOnlyPriorOnlineData(t *testing.T) {
	percent := 70
	d := Device{ID: "receiver", Brand: "moondrop", hid: deviceHandles{m: moondrop.DeviceInfo{PID: moondrop.GM01PID}}}
	offline := func(moondrop.DeviceInfo) (moondrop.Snapshot, error) {
		return moondrop.Snapshot{}, moondrop.ErrHeadsetOffline
	}
	if got := observeMoondrop(d, offline); got.IdentityStatus != IdentityUnavailable || got.Status != "离线" || got.Name != "MOONDROP GM01" || got.Battery != nil {
		t.Fatalf("offline receiver: %+v", got)
	}
	current := observeMoondrop(d, func(moondrop.DeviceInfo) (moondrop.Snapshot, error) {
		return moondrop.Snapshot{Online: true, Firmware: "1.5.0", Battery: &percent, Settings: moondrop.Settings{ENCSupported: true, GainSupported: true, MicENC: true, MicGainEnabled: true, MicGain: 4}}, nil
	})
	if current.IdentityStatus != IdentityCurrent || current.Firmware != "1.5.0" || !current.MicENCSupported || !current.MicGainSupported || current.Battery == nil || *current.Battery != percent || current.Applied == nil || current.Applied.MicGain != 4 {
		t.Fatalf("online headset: %+v", current)
	}
	cached := observeMoondrop(current, offline)
	if mergeMouseIdentity(&cached, current) || cached.IdentityStatus != IdentityCached || cached.Firmware != current.Firmware || !cached.MicENCSupported || cached.Battery != nil || cached.Applied != nil {
		t.Fatalf("cached headset: %+v", cached)
	}
	partial := observeMoondrop(d, func(moondrop.DeviceInfo) (moondrop.Snapshot, error) {
		return moondrop.Snapshot{Online: true}, errors.New("battery read failed")
	})
	if partial.IdentityStatus != IdentityCurrent || partial.Applied != nil {
		t.Fatalf("partial read: %+v", partial)
	}
}

func TestMoondropLinkOnlyRetainsOnlySameSessionMetadata(t *testing.T) {
	e, hw, _, _ := setup(t)
	d := Device{ID: "headset", Brand: "moondrop", path: "receiver", hid: deviceHandles{m: moondrop.DeviceInfo{PID: moondrop.GM01PID}}}
	battery := 82
	scan := func(s moondrop.Snapshot) Device {
		hw.devices = []Device{observeMoondrop(d, func(moondrop.DeviceInfo) (moondrop.Snapshot, error) { return s, nil })}
		e.Tick()
		return e.Snapshot().Devices[0]
	}
	activateWindow(e)
	scan(moondrop.Snapshot{Online: true, Firmware: "1.5.0", Battery: &battery, Settings: moondrop.Settings{GainSupported: true}})
	e.SetForeground(false)
	link := moondrop.Snapshot{Online: true, LinkOnly: true}
	if got := scan(link); got.Battery == nil || *got.Battery != battery || !got.MicGainSupported || got.Firmware != "1.5.0" || hw.batteries != 0 {
		t.Fatalf("background link check lost metadata or polled battery: %+v queries=%d", got, hw.batteries)
	}
	d.path = "replacement"
	if got := scan(link); got.Battery != nil || got.MicGainSupported || got.Firmware != "" {
		t.Fatalf("new session inherited old headset details: %+v", got)
	}
}
