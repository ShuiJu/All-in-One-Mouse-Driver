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
	"mousehub/internal/platform"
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
	Profile             string      `json:"profile"` // Last confirmed application.
	ResolvedProfile     string      `json:"resolvedProfile,omitempty"`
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
	// observation is a discovery-only settings decode. It is consumed by the
	// engine at most once and never serialized or reused across sessions.
	observation      Parameters
	observationValid bool
	linkOnly         bool // MOONDROP confirmed the link without probing optional status.
	manualTarget     string
	lastResult       string
	recovering       bool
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
	Discover(blocked map[string]bool) ([]Device, error)
	Apply(Device, Parameters) error
	Battery(Device) (*int, *bool)
}
type WindowsHardware struct{}

func (WindowsHardware) HIDTransactions() uint64 { return platform.HIDTransfers() }

func deviceID(brand, path string) string {
	return fmt.Sprintf("%s-%x", brand, sha256.Sum256([]byte(strings.ToLower(path))))[:22]
}
func (WindowsHardware) Discover(blocked map[string]bool) ([]Device, error) {
	return discover(false, blocked, func() bool { return false }, true)
}

// Probe includes supported device readbacks without applying anything.
func (WindowsHardware) Probe(blocked map[string]bool) ([]Device, error) {
	return discover(true, blocked, nil, true)
}

// Foreground-only discovery can stop between receivers. Required topology
// scans still identify online devices when optional status work expires.
type foregroundDiscovery interface {
	discoverForEngine(blocked map[string]bool, active func() bool, required bool) ([]Device, error)
	observeHeadset(Device, func() bool) Device
}

func (WindowsHardware) discoverForEngine(blocked map[string]bool, active func() bool, required bool) ([]Device, error) {
	return inventoryDevices(blocked, active, required)
}

func (WindowsHardware) observeHeadset(d Device, active func() bool) Device {
	return observeMoondrop(d, func(info moondrop.DeviceInfo) (moondrop.Snapshot, error) {
		return moondrop.Observe(info, active)
	})
}

func (w *engineWork) refreshHeadset(refresher identityRefresher, d Device) Device {
	if hw, ok := refresher.(foregroundDiscovery); ok {
		return hw.observeHeadset(d, w.observing)
	}
	return refresher.RefreshIdentity(d)
}

func discover(probe bool, blocked map[string]bool, active func() bool, required bool) ([]Device, error) {
	ds, err := inventoryDevices(blocked, active, required)
	for i, d := range ds {
		if d.Brand == "moondrop" && !blocked[d.Brand] && !probe {
			ds[i] = (WindowsHardware{}).observeHeadset(d, active)
		} else {
			ds[i] = inspectDevice(d, probe, blocked)
		}
	}
	return ds, err
}

// Resolve stable receiver IDs before doing settings or link probes. The
// engine can then inspect the selected control first, in the same I/O lane.
func inventoryDevices(blocked map[string]bool, active func() bool, required bool) ([]Device, error) {
	out := []Device{}
	var errs []error
	inventory, inventoryErr := platform.EnumerateHIDInventory()
	if inventory == nil {
		return nil, inventoryErr
	}
	defer inventory.Close()
	if inventoryErr != nil {
		errs = append(errs, inventoryErr)
	}
	ls, err := lamzu.EnumerateLamzuDevicesFromInventory(inventory)
	if err != nil {
		errs = append(errs, err)
	}
	seen := map[string]bool{}
	for _, d := range ls {
		if !required && !active() {
			return nil, nil
		}
		p := strings.ToLower(d.Path)
		if !lamzu.IsControlDevice(d) || seen[p] {
			continue
		}
		seen[p] = true
		device := Device{Brand: "lamzu", Name: "LAMZU 8K Receiver", path: d.Path, hid: deviceHandles{l: d}}
		out = append(out, device)
	}
	if !required && !active() {
		return nil, nil
	}
	vs, err := vaxee.EnumerateVaxeeDevicesFromInventory(inventory)
	if err != nil {
		errs = append(errs, err)
	}
	if len(vs) > 0 {
		if !required && !active() {
			return nil, nil
		}
		controls, e := vaxee.SelectControls(vs, !blocked["vaxee"])
		if e != nil {
			errs = append(errs, e)
		}
		for _, d := range controls {
			if !required && !active() {
				return nil, nil
			}
			device := Device{Brand: "vaxee", Name: "VAXEE 接收器", path: d.Path, hid: deviceHandles{v: d}}
			out = append(out, device)
		}
	}
	if !required && !active() {
		return nil, nil
	}
	es, err := endgame.EnumerateDevicesFromInventory(inventory)
	if err != nil {
		errs = append(errs, err)
	}
	for _, d := range es {
		if !required && !active() {
			return nil, nil
		}
		device := Device{Brand: "endgame", Name: "OP1w 4K v2", path: d.Path, hid: deviceHandles{e: d}}
		out = append(out, device)
	}
	if !required && !active() {
		return nil, nil
	}
	ms, err := moondrop.EnumerateFromInventory(inventory)
	if err != nil {
		errs = append(errs, err)
	}
	for _, d := range ms {
		if !required && !active() {
			return nil, nil
		}
		device := Device{Brand: "moondrop", Name: d.Model(), path: d.Path, hid: deviceHandles{m: d}}
		out = append(out, device)
	}
	if !required && !active() {
		return nil, nil
	}
	rs := rapoo.EnumerateFromInventory(inventory)
	for _, d := range rs {
		if !required && !active() {
			return nil, nil
		}
		device := Device{Brand: "rapoo", Name: rapoo.ModelForPID(d.PID), path: d.Path, hid: deviceHandles{r: d}}
		out = append(out, device)
	}
	assignDeviceIDs(out)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, errors.Join(errs...)
}

// Passive enumeration may identify a receiver while another tool owns it.
// Never issue a protocol command for such a receiver, even in probe mode.
func inspectDevice(d Device, probe bool, blocked map[string]bool) Device {
	if blocked[d.Brand] {
		d.IdentityStatus = IdentityUnavailable
		d.Status = "其他配置工具正在运行，已暂停设备通信"
		return d
	}
	if probe && d.Brand == "endgame" {
		return observeEndgame(d, true)
	}
	d = readDeviceIdentity(d)
	if probe && d.Brand == "rapoo" {
		hw := WindowsHardware{}
		if p, err := hw.ReadSettings(d); err == nil {
			d.Applied = &p
		} else {
			d.Status = err.Error()
		}
		d.Battery, d.Charging = hw.Battery(d)
	}
	return d
}

// RefreshIdentity reuses the already-selected HID control interface without
// enumerating receivers. A MOONDROP receiver PID identifies the model, not its link state.
func (WindowsHardware) RefreshIdentity(d Device) Device {
	return readDeviceIdentity(d)
}

func readDeviceIdentity(d Device) Device {
	d.MousePID, d.MouseModel, d.IdentityCode = 0, "", ""
	d.Battery, d.Charging, d.Applied, d.observationValid = nil, nil, nil, false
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
		if err != nil {
			return identityFailure(d, err)
		}
		setMouseIdentity(&d, id.MousePID, id.Model, "鼠标固件版本回复中的 PID")
		_, err = lamzu.ReadTrajectory(d.hid.l)
		d.TrajectorySupported = err == nil
	case "vaxee":
		d.Name = "VAXEE 接收器"
		d.TrajectorySupported = true
		id, err := vaxee.ReadIdentity(d.hid.v)
		if err != nil {
			return identityFailure(d, err)
		}
		setMouseIdentity(&d, id.MousePID, id.Model, "接收器鼠标 PID 查询")
		d.Name = id.Model
		if d.Name == "" {
			d.Name = "VAXEE 鼠标"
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
		return identityFailure(d, err)
	}
	setMouseIdentity(&d, endgame.WiredPID, d.Name, "鼠标设备信息回复中的 PID")
	d.GlassMode = settings.GlassMode
	d.observation = endgameParameters(settings)
	d.observationValid = true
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

// Untyped errors include legacy transport and discovery failures. A decoded
// protocol, capability, validation or verification error cannot be fixed by
// moving the mouse.
func retryableHardwareError(err error) bool {
	switch platform.HIDKind(err) {
	case 0, platform.HIDTransport, platform.HIDTimeout:
		return err != nil
	default:
		return false
	}
}

func validateHardwareRequest(d Device, p Parameters) error {
	if err := validateParams(d.Brand, p); err != nil {
		return platform.HIDInvalid.Errorf("%w", err)
	}
	if d.Brand == "rapoo" {
		if err := rapooSettings(p).ValidateFor(d.hid.r.PID); err != nil {
			return platform.HIDInvalid.Errorf("%w", err)
		}
	}
	return nil
}

func (WindowsHardware) applyLamzu(d Device, p Parameters) (Parameters, error) {
	if err := validateHardwareRequest(d, p); err != nil {
		return Parameters{}, err
	}
	if p.LOD != 0 && !lamzu.SupportsLOD(d.MousePID) {
		return Parameters{}, platform.HIDUnsupported.Errorf("unsupported LAMZU LOD target")
	}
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
			return Parameters{}, lamzu.ErrTrajectoryUnsupported
		}
		mode := lamzu.TrajStable
		if p.Trajectory == "smooth" {
			mode = lamzu.TrajSmooth
		}
		trajectory = &mode
	}
	if err := lamzu.ApplyLamzuSetting(d.path, m, lamzu.PollingRate(p.Poll), p.MotionSync, p.Sleep, trajectory, p.LOD); err != nil {
		return Parameters{}, err
	}
	return verifyApplied(d, p)
}

func (hw WindowsHardware) Apply(d Device, p Parameters) error {
	if d.Brand == "lamzu" {
		_, err := hw.applyLamzu(d, p)
		return err
	}
	if err := validateHardwareRequest(d, p); err != nil {
		return err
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
	_, err = verifyApplied(d, p)
	return err
}
func (WindowsHardware) ApplyRapoo(d Device, prev *rapoo.Baseline, next Parameters) (byte, error) {
	if err := validateHardwareRequest(d, next); err != nil {
		return 0, err
	}
	return rapoo.ApplySettingsDiff(d.hid.r, prev, rapooSettings(next))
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
	d.linkOnly = s.LinkOnly
	if !s.Online {
		return identityFailure(d, err)
	}
	setMouseIdentity(&d, d.hid.m.PID, d.Name, "接收器在线状态回复")
	d.Status = "在线"
	d.Firmware, d.Battery = s.Firmware, s.Battery
	d.MicENCSupported, d.MicGainSupported = s.ENCSupported, s.GainSupported
	if err == nil && !s.LinkOnly {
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
