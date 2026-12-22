package hub

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
	"strings"

	"mousehub/internal/endgame"
	"mousehub/internal/lamzu"
	"mousehub/internal/moondrop"
	"mousehub/internal/rapoo"
	"mousehub/internal/vaxee"
)

type Device struct {
	ID                  string      `json:"id"`
	Brand               string      `json:"brand"`
	Name                string      `json:"name"`
	Battery             *int        `json:"battery"`
	Charging            *bool       `json:"charging"`
	Status              string      `json:"status"`
	Applied             *Parameters `json:"applied"`
	Profile             string      `json:"profile"`
	MousePID            uint16      `json:"mousePID"`
	MouseModel          string      `json:"mouseModel,omitempty"`
	IdentityStatus      string      `json:"identityStatus,omitempty"`
	IdentityCode        string      `json:"identityCode,omitempty"`
	IdentitySource      string      `json:"identitySource"`
	TrajectorySupported bool        `json:"trajectorySupported"`
	GlassMode           bool        `json:"glassMode,omitempty"`
	Firmware            string      `json:"firmware,omitempty"`
	MicENCSupported     bool        `json:"micEncSupported"`
	MicGainSupported    bool        `json:"micGainSupported"`
	path                string
	hid                 deviceHandles
}

func (d *Device) IsCharging() bool {
	return d.Charging != nil && *d.Charging
}

type deviceHandles struct {
	l lamzu.LamzuDeviceInfo
	v vaxee.VaxeeDeviceInfo
	e endgame.DeviceInfo
	m moondrop.DeviceInfo
	r rapoo.DeviceInfo
}
type Hardware interface {
	Discover() ([]Device, error)
	Apply(Device, Parameters) error
	Battery(Device) (*int, *bool)
}
type WindowsHardware struct{}

func deviceID(brand, path string) string {
	return fmt.Sprintf("%s-%x", brand, sha256.Sum256([]byte(strings.ToLower(path))))[:22]
}
func (WindowsHardware) Discover() ([]Device, error) {
	return discover(false)
}

// Probe includes supported device readbacks without applying anything.
func (WindowsHardware) Probe() ([]Device, error) {
	return discover(true)
}

func discover(probe bool) ([]Device, error) {
	out := []Device{}
	var errs []string
	ls, err := lamzu.EnumerateLamzuDevices()
	if err != nil {
		errs = append(errs, err.Error())
	}
	seen := map[string]bool{}
	for _, d := range ls {
		p := strings.ToLower(d.Path)
		if !lamzu.IsControlDevice(d) || seen[p] {
			continue
		}
		seen[p] = true
		device := readDeviceIdentity(Device{Brand: "lamzu", path: d.Path, hid: deviceHandles{l: d}}, false)
		out = append(out, device)
	}
	vs, err := vaxee.EnumerateVaxeeDevices()
	if err != nil {
		errs = append(errs, err.Error())
	}
	if len(vs) > 0 {
		controls, e := vaxee.SelectAllVaxeeControlPathsFrom(vs)
		if e != nil {
			errs = append(errs, e.Error())
		}
		for _, d := range controls {
			device := readDeviceIdentity(Device{Brand: "vaxee", path: d.Path, hid: deviceHandles{v: d}}, false)
			out = append(out, device)
		}
	}
	es, err := endgame.EnumerateDevices()
	if err != nil {
		errs = append(errs, err.Error())
	}
	for _, d := range es {
		device := observeEndgame(Device{Brand: "endgame", path: d.Path, hid: deviceHandles{e: d}}, probe)
		out = append(out, device)
	}
	ms, err := moondrop.Enumerate()
	if err != nil {
		errs = append(errs, err.Error())
	}
	for _, d := range ms {
		device := readDeviceIdentity(Device{Brand: "moondrop", path: d.Path, hid: deviceHandles{m: d}}, false)
		out = append(out, device)
	}
	rs, err := rapoo.Enumerate()
	if err != nil {
		errs = append(errs, err.Error())
	}
	for _, d := range rs {
		device := rapooIdentity(Device{Brand: "rapoo", path: d.Path, hid: deviceHandles{r: d}})
		if probe {
			hw := WindowsHardware{}
			p, err := hw.ReadSettings(device)
			if err == nil {
				device.Applied = &p
			} else {
				device.Status = err.Error()
			}
			device.Battery, device.Charging = hw.Battery(device)
		}
		out = append(out, device)
	}
	assignDeviceIDs(out)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if len(errs) > 0 {
		return out, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return out, nil
}

// RefreshIdentity reuses the already-selected HID control interface without
// enumerating receivers. A MOONDROP receiver PID identifies the model, not its link state.
func (WindowsHardware) RefreshIdentity(d Device) Device {
	return readDeviceIdentity(d, true)
}

func readDeviceIdentity(d Device, onActivity bool) Device {
	d.MousePID, d.MouseModel, d.IdentityCode = 0, "", ""
	d.IdentityStatus = IdentityUnavailable
	d.IdentitySource = "未收到有效鼠标身份回复"
	d.TrajectorySupported, d.GlassMode = false, false
	switch d.Brand {
	case "lamzu":
		d.Name = "LAMZU 8K Receiver"
		id, err := lamzu.ReadIdentity(d.hid.l)
		if errors.Is(err, lamzu.ErrNoMouse) {
			d.IdentityStatus = IdentityDisconnected
			d.IdentitySource = "接收器明确回复无鼠标连接"
			return d
		}
		if err == nil {
			setMouseIdentity(&d, id.MousePID, id.Model, "鼠标固件版本回复中的 PID")
		}
		if err == nil || onActivity {
			_, err := lamzu.ReadTrajectory(d.hid.l)
			d.TrajectorySupported = err == nil
		}
	case "vaxee":
		d.Name = "VAXEE 接收器"
		d.TrajectorySupported = true
		if id, err := vaxee.ReadIdentity(d.hid.v); err == nil {
			setMouseIdentity(&d, id.MousePID, id.Model, "接收器鼠标 PID 查询")
			d.Name = id.Model
			if d.Name == "" {
				d.Name = "VAXEE 鼠标"
			}
		}
	case "endgame":
		return observeEndgame(d, false)
	case "moondrop":
		return observeMoondrop(d, moondrop.Inspect)
	case "rapoo":
		return rapooIdentity(d)
	}
	return d
}

func rapooIdentity(d Device) Device {
	pid := d.hid.r.PID
	if pid == 0 {
		pid = rapoo.PID
	}
	d.Name = rapoo.ModelForPID(pid)
	setMouseIdentity(&d, pid, d.Name, "雷柏无线接收器 PID")
	return d
}

func observeEndgame(d Device, probe bool) Device {
	d.Name = "OP1w 4K v2"
	d.IdentityStatus = IdentityUnavailable
	d.IdentitySource = "未收到有效 OP1w 4K v2 设置读回"
	settings, err := endgame.ReadSettings(d.hid.e)
	if err != nil {
		return d
	}
	setMouseIdentity(&d, endgame.WiredPID, d.Name, "鼠标设备信息回复中的 PID")
	d.GlassMode = settings.GlassMode
	if probe {
		p := endgameParameters(settings)
		d.Applied = &p
		d.Battery, d.Charging = (WindowsHardware{}).Battery(d)
	}
	return d
}

func setMouseIdentity(d *Device, pid uint16, model, source string) {
	d.MousePID, d.MouseModel, d.IdentitySource = pid, model, source
	d.IdentityCode = fmt.Sprintf("PID 0x%04X", pid)
	d.IdentityStatus = IdentityCurrent
	if model == "" {
		d.IdentityStatus = IdentityUnknown
	}
}

// The control handles already carry the physical ContainerID from enumeration.
func (d Device) containerID() string {
	switch d.Brand {
	case "lamzu":
		return d.hid.l.ContainerID
	case "vaxee":
		return d.hid.v.ContainerID
	case "endgame":
		return d.hid.e.ContainerID
	case "moondrop":
		return d.hid.m.ContainerID
	case "rapoo":
		return d.hid.r.ContainerID
	default:
		return ""
	}
}

func assignDeviceIDs(ds []Device) {
	keys := make([]string, len(ds))
	counts := make(map[string]int, len(ds))
	for i, d := range ds {
		key := "path:" + devicePathKey(d.path)
		if container := strings.ToLower(strings.TrimSpace(d.containerID())); container != "" {
			key = "container:" + container
		}
		keys[i] = key
		counts[d.Brand+"|"+key]++
	}
	for i := range ds {
		d, key := &ds[i], keys[i]
		if counts[d.Brand+"|"+key] > 1 {
			// Only fall back to the full interface path when the physical
			// key is ambiguous. A busy serial handle cannot change the ID.
			key += "|path:" + strings.TrimSpace(d.path)
		}
		d.ID = deviceID(d.Brand, key)
	}
}
func (WindowsHardware) Apply(d Device, p Parameters) error {
	if err := validateParams(d.Brand, p); err != nil {
		return err
	}
	if d.Brand == "lamzu" {
		m := lamzu.PerfOffice
		if p.Mode == "speed" {
			m = lamzu.PerfSpeed
		}
		if p.Mode == "20000fps" {
			m = lamzu.Perf20000FPS
		}
		var trajectory *lamzu.TrajectoryMode
		if p.Trajectory != "" {
			if !d.TrajectorySupported {
				return lamzu.ErrTrajectoryUnsupported
			}
			mode := lamzu.TrajStable
			if p.Trajectory == "smooth" {
				mode = lamzu.TrajSmooth
			}
			trajectory = &mode
		}
		if err := lamzu.ApplyLamzuSetting(d.path, m, lamzu.PollingRate(p.Poll), p.MotionSync, p.Sleep, trajectory); err != nil {
			return err
		}
		return verifyApplied(d, p)
	}
	if d.Brand == "endgame" {
		return endgame.ApplySettings(d.hid.e, endgameSettings(p))
	}
	if d.Brand == "moondrop" {
		return moondrop.ApplySettings(d.hid.m, moondrop.Settings{MicENC: p.MicENC, MicGainEnabled: p.MicGainEnabled, MicGain: p.MicGain})
	}
	if d.Brand == "rapoo" {
		return rapoo.ApplySettings(d.hid.r, rapooSettings(p))
	}
	m := vaxee.PerfStandardMSOff
	if p.Mode == "competitive" {
		m = vaxee.PerfCompetitiveMSOff
	}
	if p.MotionSync {
		m += 2
	}
	t := vaxee.TrajStableControl
	if p.Trajectory == "smooth" {
		t = vaxee.TrajSmoothSensitive
	}
	_, err := vaxee.ApplyVaxeeProfileToAll([]vaxee.VaxeeDeviceInfo{d.hid.v}, m, vaxee.PollingRate(p.Poll), t)
	if err != nil {
		return err
	}
	return verifyApplied(d, p)
}
func (WindowsHardware) ApplyDiff(d Device, prev *Parameters, next Parameters) error {
	if d.Brand == "rapoo" {
		if err := validateParams(d.Brand, next); err != nil {
			return err
		}
		var prevRapoo *rapoo.Settings
		if prev != nil {
			s := rapooSettings(*prev)
			prevRapoo = &s
		}
		return rapoo.ApplySettingsDiff(d.hid.r, prevRapoo, rapooSettings(next))
	}
	return (WindowsHardware{}).Apply(d, next)
}

func (WindowsHardware) Battery(d Device) (*int, *bool) {
	var p int
	var ch, ok bool
	if d.Brand == "lamzu" {
		p, ch, ok = lamzu.ReadBattery(d.hid.l)
	} else if d.Brand == "endgame" {
		p, ch, ok = endgame.ReadBattery(d.hid.e)
	} else if d.Brand == "moondrop" {
		battery, _ := moondrop.ReadBattery(d.hid.m)
		return battery, nil
	} else if d.Brand == "rapoo" {
		battery, charging, err := rapoo.ReadBattery(d.hid.r)
		if err != nil {
			return nil, nil
		}
		return &battery, charging
	} else {
		p, ch, ok = vaxee.ReadBatteryVAXEE(d.hid.v)
	}
	if !ok {
		return nil, nil
	}
	return &p, &ch
}

func observeMoondrop(d Device, inspect func(moondrop.DeviceInfo) (moondrop.Snapshot, error)) Device {
	d.Name = d.hid.m.Model()
	d.IdentityStatus = IdentityUnavailable
	d.IdentitySource = "未收到耳机在线回复"
	d.Status = "离线"
	d.Battery, d.Charging, d.Applied = nil, nil, nil
	d.Firmware, d.MicENCSupported, d.MicGainSupported = "", false, false
	s, err := inspect(d.hid.m)
	if !s.Online {
		return d
	}
	setMouseIdentity(&d, d.hid.m.PID, d.Name, "接收器在线状态回复")
	d.Status = "在线"
	d.Firmware, d.Battery = s.Firmware, s.Battery
	d.MicENCSupported, d.MicGainSupported = s.ENCSupported, s.GainSupported
	if err == nil {
		p := moondropParameters(s.Settings)
		d.Applied = &p
	}
	return d
}

func moondropParameters(s moondrop.Settings) Parameters {
	return Parameters{MicENC: s.MicENC, MicGainEnabled: s.MicGainEnabled, MicGain: s.MicGain}
}

func endgameSettings(p Parameters) endgame.Settings {
	return endgame.Settings{
		Poll:        p.Poll,
		LOD:         p.LOD,
		PowerSaving: p.PowerSaving,
		DeepSleep:   p.DeepSleep,
		ForceMaxFPS: p.Mode == "competitive",
		MotionSync:  p.MotionSync,
	}
}

func endgameParameters(s endgame.Settings) Parameters {
	p := Parameters{
		Mode:        "standard",
		Poll:        s.Poll,
		LOD:         s.LOD,
		PowerSaving: s.PowerSaving,
		DeepSleep:   s.DeepSleep,
		MotionSync:  s.MotionSync,
	}
	if s.ForceMaxFPS {
		p.Mode = "competitive"
	}
	return p
}
