package main

import (
	"fmt"
	"mousehub/internal/hub"
	"os"
	"strconv"
	"strings"
	"time"
)

func (u *nativeUI) profile() *hub.Profile {
	for i := range u.config.Profiles {
		if u.config.Profiles[i].ID == u.editingProfile {
			return &u.config.Profiles[i]
		}
	}
	for i := range u.config.Profiles {
		if u.config.Profiles[i].ID == u.config.Active {
			return &u.config.Profiles[i]
		}
	}
	return &u.config.Profiles[0] // Engine config is validated before building a scene.
}

func (u *nativeUI) selectedDevice() *hub.Device {
	for i := range u.state.Devices {
		if u.state.Devices[i].ID == u.selected {
			return &u.state.Devices[i]
		}
	}
	return nil
}

func (u *nativeUI) incaTrajectorySupported() bool {
	d := u.selectedDevice()
	return d != nil && d.Brand == "lamzu" && d.TrajectorySupported && d.Status != "离线" &&
		d.IdentityStatus != hub.IdentityCached && d.IdentityStatus != hub.IdentityDisconnected
}

const devicesPerPage = 4

func devicePageBounds(count, page int) (start, end, maxPage int) {
	if count <= 0 {
		return 0, 0, 0
	}
	maxPage = (count - 1) / devicesPerPage
	start = min(max(0, page), maxPage) * devicesPerPage
	return start, min(start+devicesPerPage, count), maxPage
}

func (u *nativeUI) parameters() *hub.Parameters {
	if d := u.selectedDevice(); d != nil {
		return u.profile().EditDevice(*d)
	}
	return u.profile().EditDevice(hub.Device{Brand: u.brand})
}

func applyEndgamePreset(p *hub.Parameters, mode string) {
	p.Mode, p.MotionSync = mode, false
	if mode == "competitive" {
		p.Poll, p.PowerSaving, p.DeepSleep = 4000, 0, 3
	} else {
		p.Poll, p.PowerSaving, p.DeepSleep = 1000, 1, 2
	}
}

var endgameStandardLODOptions = []int{7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17}
var endgameGlassLODOptions = []int{10, 20}

func (u *nativeUI) endgameLODOptions() []int {
	if d := u.selectedDevice(); d != nil && d.GlassMode {
		return endgameGlassLODOptions
	}
	return endgameStandardLODOptions
}

func endgameLODLabel(lod int) string {
	if lod >= 0 && lod < len(endgameLODText) && endgameLODText[lod].label != "" {
		return endgameLODText[lod].label
	}
	return fmt.Sprintf("%.1f mm", float64(lod)/10)
}

func setEndgamePoll(p *hub.Parameters, poll int) {
	p.Poll = poll
	if poll != 1000 {
		p.PowerSaving = 0
	}
}

func onOff(on bool) string {
	if on {
		return "开启"
	}
	return "关闭"
}

func endgameSummary(p hub.Parameters) string {
	minutes := func(n int) string {
		if n > 0 {
			return fmt.Sprintf("%d 分钟", n)
		}
		return "关闭"
	}
	return fmt.Sprintf("LOD %s · %d Hz · 最高帧数%s · Motion Sync %s · 省电%s · 深度休眠%s",
		endgameLODLabel(p.LOD), p.Poll, onOff(p.Mode == "competitive"), onOff(p.MotionSync), minutes(p.PowerSaving), minutes(p.DeepSleep))
}

func brandDisplayName(brand string) string {
	switch brand {
	case "lamzu":
		return "LAMZU"
	case "vaxee":
		return "VAXEE"
	case "endgame":
		return "Endgame Gear"
	default:
		return brand
	}
}

func mouseIdentityText(d *hub.Device) string {
	if d == nil || d.IdentityStatus == hub.IdentityCached || d.IdentityStatus == hub.IdentityUnavailable || d.IdentityStatus == hub.IdentityDisconnected {
		return "离线"
	}
	if d.MouseModel != "" {
		return d.MouseModel
	}
	if d.IdentityCode != "" {
		return "未识别（" + d.IdentityCode + "）"
	}
	return "未取得型号"
}

func (u *nativeUI) displayName(d hub.Device) string {
	if name := u.config.DeviceNames[d.ID]; name != "" {
		return name
	}
	for _, other := range u.state.Devices {
		if other.ID != d.ID && other.Name == d.Name {
			return d.Name + " · " + strings.ToUpper(d.ID[max(0, len(d.ID)-4):])
		}
	}
	return d.Name
}

// Validate every active input before writing any of them to the edit model.
func (u *nativeUI) collect() error {
	if len(u.editSpecs) == 0 {
		return nil
	}
	var numbers [3]int
	var numericChanged bool
	p := u.tuningParameters()
	for i, field := range [...]struct {
		key           string
		previous, max int
		errorMessage  string
	}{
		{"sleep", p.Sleep, 65535, "休眠时间须为 0–65535 秒"},
		{"powerSaving", p.PowerSaving, 120, "Power Saving 须为 0–120 分钟"},
		{"deepSleep", p.DeepSleep, 120, "Deep Sleep 须为 0–120 分钟"},
	} {
		numbers[i] = field.previous
		if raw, ok := u.editValue(field.key); ok {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 || n > field.max {
				return fmt.Errorf("%s", field.errorMessage)
			}
			numbers[i] = n
			numericChanged = numericChanged || n != field.previous
		}
	}
	name, hasName := u.editValue("name")
	if hasName {
		if err := validateEditText("配置名称", name, true); err != nil {
			return err
		}
	}
	deviceName, hasDeviceName := u.editValue("deviceName")
	if hasDeviceName {
		if err := validateEditText("设备名称", deviceName, false); err != nil {
			return err
		}
	}
	if numericChanged {
		target := u.parameters()
		target.Sleep, target.PowerSaving, target.DeepSleep = numbers[0], numbers[1], numbers[2]
		u.dirty = true
	}
	if hasName && u.profile().Name != name {
		u.profile().Name = name
		u.dirty = true
	}
	if hasDeviceName && u.config.DeviceNames[u.selected] != deviceName {
		if deviceName == "" {
			delete(u.config.DeviceNames, u.selected)
		} else {
			if u.config.DeviceNames == nil {
				u.config.DeviceNames = make(map[string]string)
			}
			u.config.DeviceNames[u.selected] = deviceName
		}
		u.dirty = true
	}
	return nil
}

func (u *nativeUI) newProfile(duplicate bool) {
	if u.busy || len(u.config.Profiles) >= 100 || !u.validEdits() {
		return
	}
	var p hub.Profile
	if duplicate {
		p = hub.Clone(hub.Config{Profiles: []hub.Profile{*u.profile()}}).Profiles[0]
		chars := []rune(p.Name)
		p.Name = string(chars[:min(55, len(chars))]) + " · 副本"
	} else {
		p = hub.DefaultConfig().Profiles[0]
		p.Name = "新配置"
	}
	p.ID = fmt.Sprintf("profile-%d", time.Now().UnixNano())
	u.config.Profiles = append(u.config.Profiles, p)
	u.editingProfile = p.ID
	u.profilePage = (len(u.config.Profiles) - 1) / 5
	u.saveCollected()
}

func (u *nativeUI) bindProgram(process, id string) {
	if u.busy || !u.validEdits() {
		return
	}
	if err := u.config.Bind(process, id); err != nil {
		u.fail(err)
		return
	}
	u.saveCollected()
}

func (u *nativeUI) addProgram() {
	if u.busy || !u.validEdits() {
		return
	}
	c := hub.Clone(u.config)
	u.work(func() error {
		path, err := u.pickFile(false, "添加程序", "应用程序\x00*.exe\x00\x00", "exe")
		if err != nil {
			return err
		}
		name := hub.NormalizeProcess(path)
		for _, b := range c.Bindings {
			if b.Process == name {
				return fmt.Errorf("程序已添加")
			}
		}
		if err := c.Bind(name, ""); err != nil {
			return err
		}
		return u.engine.Update(c)
	}, "程序已添加")
}

func (u *nativeUI) save() {
	if !u.busy && u.validEdits() {
		u.saveCollected()
	}
}

func (u *nativeUI) saveCollected() {
	u.dirty = true
	c := hub.Clone(u.config)
	deviceID, profileID := u.selected, u.profile().ID
	apply := !c.AutoEnabled && deviceID != "" && u.view != "overview"
	success := "已保存"
	if apply {
		success = "已保存并应用到当前设备"
	}
	u.startWork(func() error {
		if err := u.engine.Update(c); err != nil {
			return err
		}
		if apply {
			if err := u.engine.ApplyManual(deviceID, profileID); err != nil {
				return uiApplyError{fmt.Errorf("配置已保存，设备应用失败：%w", err)}
			}
		}
		return nil
	}, "正在保存…", success)
}

func (u *nativeUI) requireClean() bool {
	if u.busy {
		return false
	}
	if u.dirty {
		u.fail(fmt.Errorf("请先保存更改"))
		return false
	}
	return true
}

func (u *nativeUI) importLegacy(brand string) {
	if !u.requireClean() {
		return
	}
	u.work(func() error {
		path, err := u.pickFile(false, "导入 "+strings.ToUpper(brand), "配置文件\x00*.conf\x00\x00", "conf")
		if err != nil {
			return err
		}
		return u.engine.ImportLegacy(brand, path)
	}, "配置已导入")
}

func (u *nativeUI) importConfig() {
	if !u.requireClean() {
		return
	}
	u.work(func() error {
		path, err := u.pickFile(false, "导入配置", "配置文件\x00*.json\x00\x00", "json")
		if err != nil {
			return err
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if info.Size() > 1024*1024 {
			return fmt.Errorf("配置文件超过 1 MB")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		c, err := hub.DecodeConfig(data)
		if err != nil {
			return err
		}
		return u.engine.Update(c)
	}, "配置已导入")
}

func (u *nativeUI) exportConfig() {
	if !u.requireClean() {
		return
	}
	c := hub.Clone(u.config)
	u.work(func() error {
		path, err := u.pickFile(true, "导出配置", "配置文件\x00*.json\x00\x00", "json")
		if err != nil {
			return err
		}
		return hub.SaveConfig(path, c)
	}, "配置已导出")
}
