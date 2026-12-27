package main

import (
	"fmt"
	"strconv"
	"strings"

	"mousehub/internal/hub"
)

type uiHardwareText struct {
	status, target, draft, differences, pages string
	color                                     uint32
	observed, canReapply, pending             bool
	rows                                      []uiDifference
	current                                   [3]string
}

type uiDifference struct{ label, actual, target string }

func (u *nativeUI) buildHardwareText(d hub.Device) {
	h := &u.text.hardware
	c := u.state.Config
	want, id := c.Target(d, u.state.Foreground)
	target, _ := c.Find(id)
	h.target, h.color = target.Name, uiMuted
	if editing := u.profile(); editing.ID != id || editing.Name != target.Name {
		h.draft = editing.Name
	}
	h.pending = u.state.RefreshingID == d.ID && u.foregroundActive
	failed := strings.HasPrefix(d.Status, "应用失败")
	unsupported := (d.Brand == "moondrop" && (!d.MicENCSupported || !d.MicGainSupported)) ||
		(d.Brand == "lamzu" && want.Trajectory != "" && !d.TrajectorySupported)
	switch {
	case u.state.Conflicts[d.Brand]:
		h.status, h.color = "请先退出其他驱动软件", uiAmber
	case h.pending:
		h.status, h.color = "正在刷新…", uiAccentHover
		h.observed = d.HasObservation()
	case d.IdentityStatus == hub.IdentityInvalid:
		h.status, h.color = "设备识别失败", uiRed
	case !deviceOnline(&d):
		h.status = "设备离线"
	case failed:
		h.status, h.color = "应用失败，请刷新设备", uiRed
		h.observed = d.HasObservation()
	case unsupported && !d.HasObservation() && d.Firmware != "":
		h.status, h.color = "当前固件不支持部分设置", uiAmber
	case !d.HasObservation():
		h.status = "请刷新设备以读取设置"
	default:
		h.observed = true
	}
	if !h.observed {
		return
	}
	plan := c.ObservedPlan(d, want)
	if u.view == "home" {
		if len(plan.Fields) > 3 {
			h.differences = fmt.Sprintf("%s等 %d 项", fieldList(plan.Fields[:2]), len(plan.Fields))
		} else {
			h.differences = fieldList(plan.Fields)
		}
	}
	h.canReapply = !unsupported && !h.pending
	if u.view == "overview" && len(plan.Fields) == 0 {
		p := d.Applied
		if d.Brand == "moondrop" {
			h.current[0], h.current[1] = "未获取", "未获取"
			if d.MicENCSupported && p.MicENC {
				h.current[0] = "双麦降噪"
			} else if d.MicENCSupported {
				h.current[0] = "原声拾音"
			}
			if d.MicGainSupported && !p.MicGainEnabled {
				h.current[1] = "关闭"
			} else if d.MicGainSupported && p.MicGain >= 0 && p.MicGain <= maxMicGain {
				h.current[1] = headsetGains[p.MicGain].label
			}
		} else {
			h.current[0], h.current[1], h.current[2] = deviceModeText(d.Brand, p.Mode), "—", onOff(p.MotionSync)
			if p.Poll > 0 {
				h.current[1] = fmt.Sprintf("%d Hz", p.Poll)
			}
			if d.Brand == "rapoo" {
				h.current[2] = rapooSleepShortText(p.Sleep)
			}
		}
	}
	switch {
	case len(plan.Fields) > 0:
		if !h.pending && !failed {
			h.status, h.color = "设备设置与配置不同", uiAmber
		}
		if u.view == "overview" {
			for _, field := range plan.Fields {
				if field == hub.RTField {
					h.addRTDifferences(*d.Applied, want)
					continue
				}
				h.rows = append(h.rows, uiDifference{fieldNames[field], settingValue(d.Brand, field, *d.Applied), settingValue(d.Brand, field, want)})
			}
		}
	case h.pending || failed:
		// Keep the last confirmed values visible without claiming a fresh match.
	case unsupported:
		h.status, h.color = "当前固件不支持部分设置", uiAmber
	case d.Status == "按键扫描率待重新应用":
		h.status, h.color = "请重新应用按键扫描率", uiAmber
	case !d.MatchesTarget(want):
		h.status, h.color = "部分设置无法读取", uiAmber
	}
}

func settingValue(brand string, field hub.SettingField, p hub.Parameters) string {
	switch field {
	case hub.ModeField:
		return deviceModeText(brand, p.Mode)
	case hub.PollField:
		return fmt.Sprintf("%d Hz", p.Poll)
	case hub.SyncField:
		return onOff(p.MotionSync)
	case hub.SleepField:
		if p.Sleep == 0 {
			return "关闭"
		}
		return fmt.Sprintf("%d 秒", p.Sleep)
	case hub.TrajectoryField:
		if p.Trajectory == "smooth" {
			return "顺滑"
		}
		return "稳定"
	case hub.LODField:
		return endgameLODLabel(p.LOD)
	case hub.PowerSavingField:
		if p.PowerSaving == 0 {
			return "关闭"
		}
		return fmt.Sprintf("%d 分钟", p.PowerSaving)
	case hub.DeepSleepField:
		if p.DeepSleep == 0 {
			return "关闭"
		}
		return fmt.Sprintf("%d 分钟", p.DeepSleep)
	case hub.ENCField:
		return onOff(p.MicENC)
	case hub.GainField:
		if !p.MicGainEnabled {
			return fmt.Sprintf("关（%d dB）", p.MicGain)
		}
		return fmt.Sprintf("+%d dB", p.MicGain)
	case hub.RFPowerField:
		for _, option := range rapooRFPowerOptions {
			if option.id == p.RFPower {
				return option.label
			}
		}
	case hub.ProtocolField:
		for _, option := range rapooProtocolOptions {
			if option.id == p.RadioProtocol {
				return option.label
			}
		}
	case hub.ScanField:
		return fmt.Sprintf("%d Hz", p.RapooOptical.KeyScanHz)
	case hub.FloorField:
		return onOff(p.RapooOptical.DisableReleaseFloor)
	case hub.DebounceField:
		return fmt.Sprintf("%d ms", p.RapooOptical.ReleaseDebounceMS)
	}
	return "—"
}

func (h *uiHardwareText) addRTDifferences(actual, desired hub.Parameters) {
	a, b := actual.RapooRT, desired.RapooRT
	add := func(label string, x, y int) {
		if x != y {
			h.rows = append(h.rows, uiDifference{label, strconv.Itoa(x), strconv.Itoa(y)})
		}
	}
	add("左键触发行程", a.TriggerTravelLeft, b.TriggerTravelLeft)
	add("右键触发行程", a.TriggerTravelRight, b.TriggerTravelRight)
	if a.RTLeft != b.RTLeft {
		h.rows = append(h.rows, uiDifference{"左键快速触发", onOff(a.RTLeft), onOff(b.RTLeft)})
	}
	if a.RTRight != b.RTRight {
		h.rows = append(h.rows, uiDifference{"右键快速触发", onOff(a.RTRight), onOff(b.RTRight)})
	}
	add("左键快速行程", a.RTLevelLeft, b.RTLevelLeft)
	add("右键快速行程", a.RTLevelRight, b.RTLevelRight)
	add("触感类型", a.FeedbackType+1, b.FeedbackType+1)
	add("左键按下触感", a.VibrationPressLeft, b.VibrationPressLeft)
	add("左键释放触感", a.VibrationReleaseLeft, b.VibrationReleaseLeft)
	add("右键按下触感", a.VibrationPressRight, b.VibrationPressRight)
	add("右键释放触感", a.VibrationReleaseRight, b.VibrationReleaseRight)
	add("左键按下音效", a.BeepPressLeft, b.BeepPressLeft)
	add("左键释放音效", a.BeepReleaseLeft, b.BeepReleaseLeft)
	add("右键按下音效", a.BeepPressRight, b.BeepPressRight)
	add("右键释放音效", a.BeepReleaseRight, b.BeepReleaseRight)
	add("左键音量", a.BeepVolumeLeft, b.BeepVolumeLeft)
	add("右键音量", a.BeepVolumeRight, b.BeepVolumeRight)
}

func (u *nativeUI) hardwareCard(d *hub.Device) {
	h := &u.text.hardware
	u.card(256, 314, 488, 462, 16)
	u.label("设备设置", 280, 334, 126, 34, 21, uiBold, uiText, 0)
	if h.observed && h.status != "" {
		u.label(h.status, 408, 334, 228, 34, 13, 600, h.color, dtRight)
	}
	refresh := !u.busy && u.state.RefreshingID == "" && !u.state.Conflicts[d.Brand]
	if u.building && refresh {
		u.hit("device:refresh", 650, 334, 70, 34, func() {
			u.refreshDevice(d.ID)
		})
	}
	u.button("device:refresh", "刷新", "", 650, 334, 70, 34, uiNormal, refresh)
	u.label("配置", 280, 382, 88, 26, 13, 500, uiMuted, 0)
	u.label(h.target, 374, 382, 208, 26, 14, 600, uiText, 0)
	const pageSize = 5
	page := u.profilePager("diff:prev", "diff:next", &u.diffPage, &h.pages, len(h.rows), pageSize, 600, 378)
	if len(h.rows) > 0 {
		u.label("不同的设置", 280, 425, 136, 24, 12, 500, uiMuted, 0)
		u.label("设备当前值", 424, 425, 136, 24, 12, 500, uiMuted, dtRight)
		u.label("配置值", 573, 425, 147, 24, 12, 500, uiMuted, dtRight)
		for i := page * pageSize; i < min(len(h.rows), (page+1)*pageSize); i++ {
			y := 454 + (i%pageSize)*39
			row := h.rows[i]
			u.line(280, y, 720, y, 1, uiDivider)
			u.label(row.label, 280, y+1, 136, 38, 13, 500, uiText, 0)
			u.label(row.actual, 424, y+1, 136, 38, 13, 600, uiAmber, dtRight)
			u.label(row.target, 573, y+1, 147, 38, 13, 600, uiText, dtRight)
		}
	} else if h.observed {
		labels := [...]string{"性能模式", "回报率", "移动同步"}
		count := len(labels)
		switch d.Brand {
		case "rapoo":
			labels[2] = "休眠时间"
		case "moondrop":
			count = 2
			labels[0], labels[1] = "拾音模式", "数字增益"
		}
		for i := range count {
			height := 216 / count
			y := 440 + height*i
			u.line(280, y, 720, y, 1, uiDivider)
			u.label(labels[i], 280, y, 152, height, 14, 500, uiMuted, 0)
			u.label(h.current[i], 440, y, 280, height, 16, 600, uiText, dtRight)
		}
	} else {
		u.label(h.status, 280, 502, 440, 42, 16, 600, h.color, dtCenter)
	}
	u.line(280, 660, 720, 660, 1, uiDivider)
	if h.draft != "" {
		u.label("正在编辑", 280, 668, 88, 29, 13, 500, uiMuted, 0)
		u.label(h.draft, 374, 668, 346, 29, 14, 600, uiText, 0)
	}
	reapply := h.canReapply && !u.busy && !u.dirty
	adopt := h.observed && !h.pending && !u.busy
	if u.building && reapply {
		id := d.ID
		u.hit("device:reapply", 280, 708, 180, 42, func() {
			if u.visible && u.foregroundActive && u.engine != nil && u.requireClean() {
				u.startWork(func() error {
					if err := u.engine.Reapply(id); err != nil {
						return fmt.Errorf("%s", hub.ApplyFailureResult(err))
					}
					return nil
				}, "正在应用配置…", "已重新应用配置")
			}
		})
	}
	if u.building && adopt {
		u.hit("device:adopt", 472, 708, 248, 42, u.adoptObserved)
	}
	u.button("device:reapply", "重新应用配置", "", 280, 708, 180, 42, uiNormal, reapply)
	adoptLabel := "复制设备设置到此配置"
	if h.draft != "" {
		adoptLabel = "复制到正在编辑的配置"
	}
	u.button("device:adopt", adoptLabel, "", 472, 708, 248, 42, uiNormal, adopt)
}

func (u *nativeUI) adoptObserved() {
	d := u.selectedDevice()
	if !u.visible || !u.foregroundActive || d == nil || !u.text.hardware.observed || u.text.hardware.pending || !u.readyToSave() {
		return
	}
	if err := u.config.AdoptObserved(u.profile(), *d); err != nil {
		u.fail(err)
		return
	}
	u.pruneRestoredOverride(&u.config)
	u.dirty = !equalDraft(u.config, u.state.Config)
	u.note, u.noteError = "已复制设备设置，请保存配置", false
	u.layout()
}
