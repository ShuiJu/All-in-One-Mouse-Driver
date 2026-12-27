package main

import (
	"fmt"
	"mousehub/internal/hub"
	"os"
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
	return u.profile().EditDevice(u.tuningDevice())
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
	if lod >= 0 && lod < len(lodLabels) && lodLabels[lod].label != "" {
		return lodLabels[lod].label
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
	sync := "关"
	if p.MotionSync {
		sync = "开"
	}
	return fmt.Sprintf("LOD %s · %d Hz · 最高帧数 %s · 移动同步 %s · 省电 %s · 深度休眠 %s",
		endgameLODLabel(p.LOD), p.Poll, onOff(p.Mode == "competitive"), sync, minutes(p.PowerSaving), minutes(p.DeepSleep))
}

func brandDisplayName(brand string) string {
	switch brand {
	case "lamzu":
		return "LAMZU"
	case "vaxee":
		return "VAXEE"
	case "endgame":
		return "Endgame Gear"
	case "moondrop":
		return "MOONDROP"
	case "rapoo":
		return "雷柏"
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
	name := u.config.DeviceNames[d.ID]
	if name == "" {
		name = baseDeviceName(d)
	}
	for _, other := range u.state.Devices {
		if other.ID == d.ID {
			continue
		}
		otherName := u.config.DeviceNames[other.ID]
		if otherName == "" {
			otherName = baseDeviceName(other)
		}
		if strings.EqualFold(name, otherName) {
			return name + " · " + strings.ToUpper(d.ID[max(0, len(d.ID)-4):])
		}
	}
	return name
}

func baseDeviceName(d hub.Device) string {
	if deviceOnline(&d) && d.MouseModel != "" {
		return d.MouseModel
	}
	return d.Name
}

func (u *nativeUI) newProfile(duplicate bool) {
	if len(u.config.Profiles) >= 100 || !u.readyToSave() {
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
	u.saveCollected(configOnly)
}

func (u *nativeUI) addProgram() {
	if !u.readyToSave() {
		return
	}
	base, c := u.draftSave()
	u.work(func() error {
		path, err := u.pickFile(false, "添加程序", "应用程序\x00*.exe\x00\x00", "exe")
		if err != nil {
			return err
		}
		name := hub.NormalizeProcess(path)
		for _, b := range c.Bindings {
			if b.Process == name && b.Brand == "" {
				return fmt.Errorf("程序已添加")
			}
		}
		if err := c.BindScoped(name, "", ""); err != nil {
			return err
		}
		return u.engine.UpdateIfRevision(base, c)
	}, "程序已添加")
}

type saveIntent uint8

const (
	configOnly saveIntent = iota
	saveAndApply
)

// Only an explicit save on a parameter page can request a manual write.
// Profile management and device renaming always use configOnly.
func (u *nativeUI) parameterSaveIntent() saveIntent {
	if !u.config.AutoEnabled && u.selectedDevice() != nil {
		switch u.view {
		case "performance", "parameters", "rt":
			return saveAndApply
		}
	}
	return configOnly
}

func (u *nativeUI) save() {
	if u.readyToSave() {
		u.saveCollected(u.parameterSaveIntent())
	}
}

func (u *nativeUI) saveCollected(intent saveIntent) {
	u.dirty = len(u.parkedEdits) != 0 || !equalDraft(u.config, u.state.Config)
	base, c := u.draftSave()
	deviceID, profileID := u.selected, u.profile().ID
	apply := intent == saveAndApply
	success := "已保存"
	if apply {
		success = "已保存并应用到当前设备"
	}
	u.startWork(func() error {
		if err := u.engine.UpdateIfRevision(base, c); err != nil {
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
	u.syncDirty()
	if u.dirty {
		u.fail(fmt.Errorf("请先保存或重置更改"))
		return false
	}
	return true
}

func (u *nativeUI) importLegacy(brand string) { u.openImport(brand) }
func (u *nativeUI) importConfig()             { u.openImport("") }

func (u *nativeUI) openImport(brand string) {
	if !u.requireClean() {
		return
	}
	base, _ := u.draftSave()
	u.runWork("正在读取配置…", func() uiWorkResult {
		ext, title := "json", "导入配置"
		if brand != "" {
			ext, title = "conf", "导入 "+strings.ToUpper(brand)+" 配置"
		}
		path, err := u.pickFile(false, title, "配置文件\x00*."+ext+"\x00\x00", ext)
		if err != nil {
			return uiWorkResult{note: err.Error(), failed: true}
		}
		info, err := os.Stat(path)
		if err != nil || info.Size() > 1024*1024 {
			return uiWorkResult{note: "无法读取文件或文件超过 1 MB", failed: true}
		}
		var source hub.Config
		if brand != "" {
			source, err = hub.LegacySource(base.Config, brand, path)
		} else {
			var data []byte
			data, err = os.ReadFile(path)
			if err == nil {
				source, err = hub.DecodeConfig(data)
			}
		}
		if err != nil {
			return uiWorkResult{note: "配置文件无效，请检查格式和参数", failed: true}
		}
		return uiWorkResult{preview: newImport(base, source)}
	})
}

func (u *nativeUI) exportConfig() {
	if !u.requireClean() {
		return
	}
	c := hub.Clone(u.state.Config)
	u.work(func() error {
		path, err := u.pickFile(true, "导出配置", "配置文件\x00*.json\x00\x00", "json")
		if err != nil {
			return err
		}
		return hub.SaveConfig(path, c)
	}, "配置已导出")
}
