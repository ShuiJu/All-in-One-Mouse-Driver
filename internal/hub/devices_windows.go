package hub

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"mousehub/internal/endgame"
	"mousehub/internal/lamzu"
	"mousehub/internal/vaxee"
	"sort"
	"strings"
)

type Device struct {
	ID                  string      `json:"id"`
	Brand               string      `json:"brand"`
	Name                string      `json:"name"`
	Battery             *int        `json:"battery"`
	Charging            bool        `json:"charging"`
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
	path                string
	l                   lamzu.LamzuDeviceInfo
	v                   vaxee.VaxeeDeviceInfo
	e                   endgame.DeviceInfo
}
type Hardware interface {
	Discover() ([]Device, error)
	Apply(Device, Parameters) error
	Battery(Device) (*int, bool)
}
type WindowsHardware struct{}

func deviceID(brand, path string) string {
	return fmt.Sprintf("%s-%x", brand, sha256.Sum256([]byte(strings.ToLower(path))))[:22]
}
func (WindowsHardware) Discover() ([]Device, error) {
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
		device := readDeviceIdentity(Device{Brand: "lamzu", path: d.Path, l: d}, false)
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
			device := readDeviceIdentity(Device{Brand: "vaxee", path: d.Path, v: d}, false)
			out = append(out, device)
		}
	}
	es, err := endgame.EnumerateDevices()
	if err != nil {
		errs = append(errs, err.Error())
	}
	for _, d := range es {
		device := readDeviceIdentity(Device{Brand: "endgame", path: d.Path, e: d}, false)
		out = append(out, device)
	}
	assignDeviceIDs(out)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if len(errs) > 0 {
		return out, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return out, nil
}

// RefreshIdentity reuses the already-selected HID control interface; it does
// not enumerate receivers or trust their USB PID as the mouse's identity.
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
		id, err := lamzu.ReadIdentity(d.l)
		if errors.Is(err, lamzu.ErrNoMouse) {
			d.IdentityStatus = IdentityDisconnected
			d.IdentitySource = "接收器明确回复无鼠标连接"
			return d
		}
		if err == nil {
			setMouseIdentity(&d, id.MousePID, id.Model, "鼠标固件版本回复中的 PID")
		}
		if err == nil || onActivity {
			_, err := lamzu.ReadTrajectory(d.l)
			d.TrajectorySupported = err == nil
		}
	case "vaxee":
		d.Name = "VAXEE 接收器"
		d.TrajectorySupported = true
		if id, err := vaxee.ReadIdentity(d.v); err == nil {
			setMouseIdentity(&d, id.MousePID, id.Model, "接收器鼠标 PID 查询")
			d.Name = id.Model
			if d.Name == "" {
				d.Name = "VAXEE 鼠标"
			}
		}
	case "endgame":
		d.Name = "OP1w 4K v2"
		d.IdentitySource = "未收到有效 OP1w 4K v2 设置读回"
		if settings, err := endgame.ReadSettings(d.e); err == nil {
			setMouseIdentity(&d, endgame.WiredPID, d.Name, "鼠标设备信息回复中的 PID")
			d.GlassMode = settings.GlassMode
		}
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

func assignDeviceIDs(ds []Device) {
	keys := make([]string, len(ds))
	counts := make(map[string]int, len(ds))
	for i, d := range ds {
		key := "path:" + recoveryPathKey(d.path)
		container := d.v.ContainerID
		if d.Brand == "lamzu" {
			container = d.l.ContainerID
		} else if d.Brand == "endgame" {
			container = d.e.ContainerID
		}
		if container := strings.ToLower(strings.TrimSpace(container)); container != "" {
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
		return endgame.ApplySettings(d.e, endgameSettings(p))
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
	_, err := vaxee.ApplyVaxeeProfileToAll([]vaxee.VaxeeDeviceInfo{d.v}, m, vaxee.PollingRate(p.Poll), t)
	if err != nil {
		return err
	}
	return verifyApplied(d, p)
}
func (WindowsHardware) Battery(d Device) (*int, bool) {
	var p int
	var ch, ok bool
	if d.Brand == "lamzu" {
		p, ch, ok = lamzu.ReadBattery(d.l)
	} else if d.Brand == "endgame" {
		p, ch, ok = endgame.ReadBattery(d.e)
	} else {
		p, ch, ok = vaxee.ReadBatteryVAXEE(d.v)
	}
	if !ok {
		return nil, false
	}
	return &p, ch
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
