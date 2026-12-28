package hub

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"mousehub/internal/lamzu"
	"mousehub/internal/moondrop"
	"mousehub/internal/rapoo"
)

const maxMoondropMicGain = moondrop.MaxMicGain

type Parameters struct {
	Mode           string                `json:"mode"`
	Poll           int                   `json:"poll"`
	MotionSync     bool                  `json:"motionSync"`
	MotionSyncSet  bool                  `json:"motionSyncSet,omitempty"` // Rapoo: distinguishes explicit off from a legacy omission.
	Sleep          int                   `json:"sleep"`
	Trajectory     string                `json:"trajectory"`
	LOD            int                   `json:"lod,omitempty"`
	PowerSaving    int                   `json:"powerSaving,omitempty"`
	DeepSleep      int                   `json:"deepSleep,omitempty"`
	MicENC         bool                  `json:"micEnc,omitempty"`
	MicGainEnabled bool                  `json:"micGainEnabled,omitempty"`
	MicGain        int                   `json:"micGain,omitempty"`       // dB
	RFPower        string                `json:"rfPower,omitempty"`       // Rapoo
	RadioProtocol  string                `json:"radioProtocol,omitempty"` // Rapoo
	RapooRT        rapoo.RTSettings      `json:"rapooRT,omitzero"`        // VT2 RT only; legacy profiles omit it.
	RapooOptical   rapoo.OpticalSettings `json:"rapooOptical,omitzero"`   // VT3s optical mod only; gated by Config.DeviceOpticalMod.
}
type Profile struct {
	ID       string                 `json:"id"`
	Name     string                 `json:"name"`
	Settings map[string]*Parameters `json:"settings"`
	// Explicit inheritance is distinct from a legacy Rapoo profile awaiting
	// its first receiver-specific readback.
	RapooInherit map[string]bool `json:"rapooInherit,omitempty"`
}
type Binding struct {
	Process   string `json:"process"`
	ProfileID string `json:"profileID"`
	Brand     string `json:"brand,omitempty"`
	DeviceID  string `json:"deviceID,omitempty"`
}
type Config struct {
	Version          int               `json:"version"`
	Active           string            `json:"active"` // Fallback profile, never the profile currently being edited.
	AutoEnabled      bool              `json:"autoEnabled"`
	IntervalMS       int               `json:"intervalMS"` // Retained for v1 compatibility; the engine is event driven.
	Profiles         []Profile         `json:"profiles"`
	Bindings         []Binding         `json:"bindings"`
	DeviceNames      map[string]string `json:"deviceNames,omitempty"`
	DeviceOpticalMod map[string]bool   `json:"deviceOpticalMod,omitempty"`
}

// OpticalModEnabled reports whether optical-switch mod controls are enabled for d.
func (c Config) OpticalModEnabled(d Device) bool {
	return d.Brand == "rapoo" && rapoo.SupportsOpticalMod(d.MousePID) && c.DeviceOpticalMod[d.ID]
}

func effectiveParameters(c Config, d Device, p Parameters) Parameters {
	if d.Brand != "rapoo" {
		return p
	}
	if !c.OpticalModEnabled(d) {
		p.RapooOptical = rapoo.OpticalSettings{}
		return p
	}
	p.RapooOptical = EffectiveOptical(p.RapooOptical)
	return p
}

func DefaultConfig() Config {
	return Config{Version: 2, Active: "daily", AutoEnabled: true, IntervalMS: 1000, Bindings: []Binding{}, Profiles: []Profile{
		{ID: "daily", Name: "日常配置", Settings: map[string]*Parameters{"lamzu": {Mode: "office", Poll: 1000, Sleep: 30}, "vaxee": {Mode: "standard", Poll: 1000, Trajectory: "stable"}, "endgame": defaultEndgameParameters("daily"), "moondrop": defaultMoondropParameters(), "rapoo": defaultRapooParameters("daily")}},
		{ID: "game", Name: "游戏配置", Settings: map[string]*Parameters{"lamzu": {Mode: "20000fps", Poll: 2000, Sleep: 600}, "vaxee": {Mode: "competitive", Poll: 1000, Trajectory: "smooth"}, "endgame": defaultEndgameParameters("game"), "moondrop": defaultMoondropParameters(), "rapoo": defaultRapooParameters("game")}},
	}}
}

func defaultEndgameParameters(profileID string) *Parameters {
	if profileID == "game" || strings.HasSuffix(profileID, "-game") {
		return &Parameters{Mode: "competitive", Poll: 4000, LOD: 10, DeepSleep: 3}
	}
	return &Parameters{Mode: "standard", Poll: 1000, LOD: 10, PowerSaving: 1, DeepSleep: 2}
}

// ensureEndgameParameters lets pre-OP1w v2 configurations remain valid. The
// old format has no Endgame entry, so infer daily/game intent from its ID.
func ensureEndgameParameters(c *Config) {
	for i := range c.Profiles {
		p := &c.Profiles[i]
		if p.Settings == nil {
			p.Settings = map[string]*Parameters{}
		}
		if p.Settings["endgame"] == nil {
			p.Settings["endgame"] = defaultEndgameParameters(p.ID)
		}
	}
}

func defaultRapooParameters(profileID string) *Parameters {
	if profileID == "game" || strings.HasSuffix(profileID, "-game") {
		return &Parameters{Sleep: 600}
	}
	return &Parameters{Sleep: 120}
}

// Fill missing headset settings without changing explicitly saved settings.
func ensureMoondropParameters(c *Config) {
	for i := range c.Profiles {
		p := &c.Profiles[i]
		if p.Settings == nil {
			p.Settings = map[string]*Parameters{}
		}
		if p.Settings["moondrop"] == nil {
			p.Settings["moondrop"] = defaultMoondropParameters()
		}
	}
}

func NormalizeProcess(s string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), `\`, "/")
	return strings.ToLower(s[strings.LastIndex(s, "/")+1:])
}
func DeviceScope(d Device) string {
	if d.ID != "" {
		return d.Brand + ":" + d.ID
	}
	return d.Brand
}
func (p Profile) ForDevice(d Device) Parameters {
	if v := p.Settings[DeviceScope(d)]; v != nil {
		return *v
	}
	if v := p.Settings[d.Brand]; v != nil {
		return *v
	}
	if d.Brand == "moondrop" {
		return *defaultMoondropParameters()
	}
	return Parameters{}
}
func (p *Profile) EditDevice(d Device) *Parameters {
	key := DeviceScope(d)
	if d.Brand == "rapoo" {
		delete(p.RapooInherit, d.ID)
	}
	if p.Settings == nil {
		p.Settings = make(map[string]*Parameters)
	}
	if p.Settings[key] == nil {
		v := p.ForDevice(d)
		p.Settings[key] = &v
	}
	return p.Settings[key]
}
func (c Config) Find(id string) (Profile, bool) {
	for _, p := range c.Profiles {
		if p.ID == id {
			return p, true
		}
	}
	return Profile{}, false
}
func (c Config) Current() Profile {
	p, ok := c.Find(c.Active)
	if !ok {
		panic("validated config has no fallback")
	}
	return p
}
func (b Binding) Scope() string {
	return DeviceScope(Device{Brand: b.Brand, ID: b.DeviceID})
}

func (b Binding) key() string { return b.Process + "\x00" + b.Scope() }

type ProfileSource uint8

const (
	SourceDefault ProfileSource = iota
	SourceGlobal
	SourceBrand
	SourceDevice
)

type Resolution struct {
	Process, Global, Brand, Device, ProfileID string
	Reason                                    ProfileSource
}

// ResolveExplain is a pure lookup, also used to preview an inactive program.
func (c Config) ResolveExplain(d Device, process string) Resolution {
	r := Resolution{Process: NormalizeProcess(process), ProfileID: c.Active}
	for _, b := range c.Bindings {
		if b.Process != r.Process || b.ProfileID == "" || (b.Brand != "" && b.Brand != d.Brand) {
			continue
		}
		if b.DeviceID != "" && b.DeviceID != d.ID {
			continue
		}
		if _, ok := c.Find(b.ProfileID); !ok {
			continue
		}
		switch {
		case b.DeviceID != "":
			r.Device = b.ProfileID
		case b.Brand != "":
			r.Brand = b.ProfileID
		default:
			r.Global = b.ProfileID
		}
	}
	switch {
	case r.Device != "":
		r.ProfileID, r.Reason = r.Device, SourceDevice
	case r.Brand != "":
		r.ProfileID, r.Reason = r.Brand, SourceBrand
	case r.Global != "":
		r.ProfileID, r.Reason = r.Global, SourceGlobal
	}
	return r
}

func (c Config) Resolve(d Device, process string) (Parameters, string) {
	r := c.ResolveExplain(d, process)
	p, _ := c.Find(r.ProfileID)
	return p.ForDevice(d), p.ID
}

// Bind replaces every association for the program. A blank profile means added,
// but not bound yet. Use BindScoped to preserve the other brand scopes.
func (c *Config) Bind(process, id string) error {
	process = NormalizeProcess(process)
	if !validProcess(process) {
		return fmt.Errorf("请选择 .exe 程序")
	}
	if id != "" {
		if _, ok := c.Find(id); !ok {
			return fmt.Errorf("配置不存在")
		}
	}
	next := make([]Binding, 0, len(c.Bindings)+1)
	for _, b := range c.Bindings {
		if b.Process != process {
			next = append(next, b)
		}
	}
	c.Bindings = append(next, Binding{Process: process, ProfileID: id})
	return nil
}

// BindScoped updates or adds only the given (process, brand) association.
// A blank brand is global; a blank profile leaves that association unbound.
func (c *Config) BindScoped(process, brand, id string) error {
	return c.bindScope(process, brand, "", id)
}

func (c *Config) BindDevice(process string, d Device, id string) error {
	if d.Brand == "" || !validID(d.ID) {
		return fmt.Errorf("请选择设备")
	}
	return c.bindScope(process, d.Brand, d.ID, id)
}

func (c *Config) bindScope(process, brand, deviceID, id string) error {
	process = NormalizeProcess(process)
	if !validProcess(process) {
		return fmt.Errorf("请选择 .exe 程序")
	}
	if !validBindingBrand(brand) {
		return fmt.Errorf("关联设备无效")
	}
	if id != "" {
		if _, ok := c.Find(id); !ok {
			return fmt.Errorf("配置不存在")
		}
	}
	for i := range c.Bindings {
		b := &c.Bindings[i]
		if b.Process == process && b.Brand == brand && b.DeviceID == deviceID {
			b.ProfileID = id
			return nil
		}
	}
	c.Bindings = append(c.Bindings, Binding{Process: process, Brand: brand, DeviceID: deviceID, ProfileID: id})
	return nil
}

func validBindingBrand(brand string) bool {
	return brand == "" || brand == "lamzu" || brand == "vaxee" || brand == "endgame" || brand == "moondrop" || brand == "rapoo"
}

func (c *Config) RemoveProfile(id string) error {
	if len(c.Profiles) == 1 {
		return fmt.Errorf("至少保留一份配置")
	}
	if id == c.Active {
		return fmt.Errorf("请先将另一份配置设为默认")
	}
	if _, ok := c.Find(id); !ok {
		return fmt.Errorf("配置不存在")
	}
	ps := []Profile{}
	for _, p := range c.Profiles {
		if p.ID != id {
			ps = append(ps, p)
		}
	}
	c.Profiles = ps
	for i := range c.Bindings {
		if c.Bindings[i].ProfileID == id {
			c.Bindings[i].ProfileID = ""
		}
	}
	return nil
}
func validText(s string, limit int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit && strings.IndexFunc(s, unicode.IsControl) < 0
}

func validID(s string) bool {
	return strings.TrimSpace(s) != "" && validText(s, 100)
}

func validProcess(s string) bool {
	return s != "" && strings.HasSuffix(s, ".exe") && validText(s, 255)
}
func validateParams(brand string, p Parameters) error {
	if brand == "lamzu" {
		if p.Poll != 1000 && p.Poll != 2000 && p.Poll != 4000 && p.Poll != 8000 {
			return fmt.Errorf("%s 不支持 %d Hz", brand, p.Poll)
		}
		if p.Mode != "office" && p.Mode != "speed" && p.Mode != "20000fps" {
			return fmt.Errorf("LAMZU 性能模式无效")
		}
		if p.Sleep < 0 || p.Sleep > 65535 {
			return fmt.Errorf("休眠时间须为 0–65535 秒")
		}
		if p.Trajectory != "" && p.Trajectory != "smooth" && p.Trajectory != "stable" {
			return fmt.Errorf("LAMZU 追踪轨迹无效")
		}
		if p.LOD != 0 {
			if _, err := lamzu.EncodeLOD(p.LOD); err != nil {
				return fmt.Errorf("LAMZU 抬升高度须为 0.7、1.0 或 2.0 mm")
			}
		}
	} else if brand == "vaxee" {
		if p.Poll != 1000 && p.Poll != 2000 && p.Poll != 4000 {
			return fmt.Errorf("%s 不支持 %d Hz", brand, p.Poll)
		}
		if p.Mode != "standard" && p.Mode != "competitive" {
			return fmt.Errorf("VAXEE 性能模式无效")
		}
		if p.Mode == "standard" && p.Poll > 1000 {
			return fmt.Errorf("VAXEE 标准模式最高支持 1000 Hz")
		}
		if p.Trajectory != "smooth" && p.Trajectory != "stable" {
			return fmt.Errorf("追踪轨迹无效")
		}
	} else if brand == "endgame" {
		switch p.Poll {
		case 125, 1000, 2000, 4000:
		default:
			return fmt.Errorf("%s 不支持 %d Hz", brand, p.Poll)
		}
		if p.Mode != "standard" && p.Mode != "competitive" {
			return fmt.Errorf("Endgame 性能模式无效")
		}
		if (p.LOD < 7 || p.LOD > 17) && p.LOD != 20 {
			return fmt.Errorf("Endgame LOD 须为 7–17 或 20")
		}
		if p.PowerSaving < 0 || p.PowerSaving > 120 || p.DeepSleep < 0 || p.DeepSleep > 120 {
			return fmt.Errorf("Endgame 省电和深度休眠须为 0–120 分钟")
		}
		if p.Poll != 1000 && p.PowerSaving > 0 {
			return fmt.Errorf("Endgame 省电仅支持 1000 Hz")
		}
	} else if brand == "moondrop" {
		if p.MicGain < 0 || p.MicGain > maxMoondropMicGain {
			return fmt.Errorf("MOONDROP 麦克风增益须为 0–%d dB", maxMoondropMicGain)
		}
	} else if brand == "rapoo" {
		return rapooSettings(p).ValidateAny()
	} else {
		return fmt.Errorf("未知设备品牌 %q", brand)
	}
	return nil
}

func rapooSettings(p Parameters) rapoo.Settings {
	return rapoo.Settings{
		Poll: p.Poll, Mode: p.Mode, MotionSync: p.MotionSync, MotionSyncSet: p.MotionSyncSet, LOD: p.LOD, Sleep: p.Sleep,
		RFPower: p.RFPower, RadioProtocol: p.RadioProtocol, RT: p.RapooRT, Optical: p.RapooOptical,
	}
}

// sameParameters compares only settings the selected device family can apply.
func sameParameters(brand string, a, b Parameters) bool {
	if brand == "moondrop" {
		return a.MicENC == b.MicENC && a.MicGainEnabled == b.MicGainEnabled && a.MicGain == b.MicGain
	}
	if brand == "rapoo" {
		return a.Sleep == b.Sleep && a.Poll == b.Poll && a.Mode == b.Mode && a.LOD == b.LOD &&
			a.MotionSyncSet == b.MotionSyncSet && (!a.MotionSyncSet || a.MotionSync == b.MotionSync) &&
			a.RFPower == b.RFPower && a.RadioProtocol == b.RadioProtocol && a.RapooRT == b.RapooRT &&
			a.RapooOptical == b.RapooOptical
	}
	if a.Mode != b.Mode || a.Poll != b.Poll || a.MotionSync != b.MotionSync {
		return false
	}
	switch brand {
	case "lamzu":
		return a.Sleep == b.Sleep && a.Trajectory == b.Trajectory && a.LOD == b.LOD
	case "vaxee":
		return a.Trajectory == b.Trajectory
	case "endgame":
		return a.LOD == b.LOD && a.PowerSaving == b.PowerSaving && a.DeepSleep == b.DeepSleep
	default:
		return a == b
	}
}

// Unspecified settings leave the corresponding firmware values alone.
func matchesParameters(brand string, actual, want Parameters) bool {
	if brand == "lamzu" {
		if want.Trajectory == "" {
			actual.Trajectory = ""
		}
		if want.LOD == 0 {
			actual.LOD = 0
		}
	}
	if brand == "rapoo" {
		if want.Poll == 0 {
			actual.Poll = 0
		}
		if want.Mode == "" {
			actual.Mode = ""
		}
		if want.LOD == 0 {
			actual.LOD = 0
		}
		if !want.MotionSyncSet {
			actual.MotionSyncSet = false
		}
		if want.RFPower == "" {
			actual.RFPower = ""
		}
		if want.RadioProtocol == "" {
			actual.RadioProtocol = ""
		}
		if !want.RapooRT.Set {
			actual.RapooRT = rapoo.RTSettings{}
		}
		if !want.RapooOptical.Set {
			actual.RapooOptical = rapoo.OpticalSettings{}
		} else {
			if want.RapooOptical.KeyScanHz == 0 {
				actual.RapooOptical.KeyScanHz = 0
			}
			if want.RapooOptical.ReleaseDebounceMS == 0 {
				actual.RapooOptical.ReleaseDebounceMS = 0
			}
		}
	}
	return sameParameters(brand, actual, want)
}

func (c *Config) Validate() error {
	if c.DeviceNames == nil {
		c.DeviceNames = map[string]string{}
	}
	if c.DeviceOpticalMod == nil {
		c.DeviceOpticalMod = map[string]bool{}
	}
	if c.Version != 2 {
		return fmt.Errorf("不支持的配置版本")
	}
	for id, name := range c.DeviceNames {
		if !validID(id) || !validText(name, 60) {
			return fmt.Errorf("设备名称或编号无效")
		}
	}
	for id := range c.DeviceOpticalMod {
		if !validID(id) {
			return fmt.Errorf("光微动设备编号无效")
		}
	}
	ensureEndgameParameters(c)
	ensureMoondropParameters(c)
	if c.IntervalMS < 250 || c.IntervalMS > 10000 {
		return fmt.Errorf("无效检测间隔")
	}
	if len(c.Profiles) < 1 || len(c.Profiles) > 100 {
		return fmt.Errorf("配置数量须为 1–100")
	}
	seen := map[string]bool{}
	for i := range c.Profiles {
		p := &c.Profiles[i]
		if _, ok := p.Settings["rapoo"]; !ok {
			p.Settings["rapoo"] = defaultRapooParameters(p.ID)
		}
		if !validID(p.ID) || seen[p.ID] || !validText(p.Name, 60) || strings.TrimSpace(p.Name) == "" {
			return fmt.Errorf("配置名称或编号无效/重复")
		}
		p.Name = strings.TrimSpace(p.Name)
		seen[p.ID] = true
		for id, inherit := range p.RapooInherit {
			if !inherit || !validID(id) || p.Settings["rapoo:"+id] != nil {
				return fmt.Errorf("雷柏设备继承设置无效")
			}
		}
		if p.Settings["lamzu"] == nil || p.Settings["vaxee"] == nil || p.Settings["endgame"] == nil || p.Settings["moondrop"] == nil {
			return fmt.Errorf("配置缺少设备参数")
		}
		for key, v := range p.Settings {
			brand, id, scoped := strings.Cut(key, ":")
			if (scoped && !validID(id)) || brand == "" || !validBindingBrand(brand) || v == nil {
				return fmt.Errorf("未知设备参数")
			}
			if err := validateParams(brand, *v); err != nil {
				return err
			}
		}
	}
	if !seen[c.Active] {
		return fmt.Errorf("默认配置不存在")
	}
	if len(c.Bindings) > 500 {
		return fmt.Errorf("关联程序不能超过 500 个")
	}
	keys := map[string]bool{}
	for i := range c.Bindings {
		b := &c.Bindings[i]
		if strings.IndexFunc(b.Process, unicode.IsControl) >= 0 {
			return fmt.Errorf("关联程序无效")
		}
		b.Process = NormalizeProcess(b.Process)
		key := b.key()
		if !validProcess(b.Process) || keys[key] {
			return fmt.Errorf("关联程序无效或重复")
		}
		keys[key] = true
		if !validBindingBrand(b.Brand) || (b.DeviceID != "" && (b.Brand == "" || !validID(b.DeviceID))) {
			return fmt.Errorf("关联设备无效")
		}
		if b.ProfileID != "" && !seen[b.ProfileID] {
			return fmt.Errorf("程序关联的配置不存在")
		}
	}
	return nil
}
func Clone(c Config) Config {
	out := c
	out.DeviceNames = map[string]string{}
	for k, v := range c.DeviceNames {
		out.DeviceNames[k] = v
	}
	out.DeviceOpticalMod = map[string]bool{}
	for k, v := range c.DeviceOpticalMod {
		out.DeviceOpticalMod[k] = v
	}
	out.Profiles = append([]Profile(nil), c.Profiles...)
	out.Bindings = append([]Binding{}, c.Bindings...)
	for i, p := range c.Profiles {
		out.Profiles[i].RapooInherit = maps.Clone(p.RapooInherit)
		out.Profiles[i].Settings = map[string]*Parameters{}
		for k, v := range p.Settings {
			if v == nil {
				out.Profiles[i].Settings[k] = nil
			} else {
				x := *v
				out.Profiles[i].Settings[k] = &x
			}
		}
	}
	return out
}
func SaveConfig(path string, c Config) error {
	c = Clone(c)
	if err := c.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, data)
}

// Preserve the exact validated file, including legacy omissions. Never replace
// a good recovery copy with malformed data from an external editor.
func backupConfig(path string) error {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := DecodeConfig(data); err != nil {
		return fmt.Errorf("原配置损坏，已取消替换：%w", err)
	}
	return writeAtomic(path+".bak", data)
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".mousehub-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
func LoadConfig(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		c := DefaultConfig()
		return c, SaveConfig(path, c)
	}
	if err != nil {
		return Config{}, err
	}
	c, err := DecodeConfig(b)
	if err != nil {
		return c, err
	}
	var header struct{ Version int }
	_ = json.Unmarshal(b, &header)
	if header.Version == 1 {
		backup, err := os.OpenFile(path+".v1.bak", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			if _, err = backup.Write(b); err == nil {
				err = backup.Sync()
			}
			closeErr := backup.Close()
			if err != nil || closeErr != nil {
				os.Remove(backup.Name())
				return c, errors.Join(err, closeErr)
			}
		} else if !os.IsExist(err) {
			return c, err
		}
		if err = SaveConfig(path, c); err != nil {
			return c, err
		}
	}
	return c, nil
}
