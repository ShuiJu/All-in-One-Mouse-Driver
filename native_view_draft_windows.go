package main

import (
	"strings"

	"mousehub/internal/hub"
)

const (
	brandSettings  = "同品牌通用"
	deviceSettings = "仅此设备"
)

type uiDraftSummary struct {
	scope, target, fields        string
	overridden, canCopy, changes bool
	chips                        [6]struct{ x, w int }
}

var fieldNames = [...]string{
	hub.ModeField: "性能模式", hub.PollField: "回报率", hub.SyncField: "移动同步",
	hub.SleepField: "休眠", hub.TrajectoryField: "追踪轨迹", hub.LODField: "抬升高度",
	hub.PowerSavingField: "省电", hub.DeepSleepField: "深度休眠",
	hub.ENCField: "双麦降噪", hub.GainField: "数字增益",
	hub.RFPowerField: "无线发射功率", hub.ProtocolField: "无线协议", hub.RTField: "按键触发",
	hub.ScanField: "按键扫描率", hub.FloorField: "允许低于 8 ms", hub.DebounceField: "松开延迟",
}

func fieldList(fields []hub.SettingField) string {
	names := make([]string, len(fields))
	for i, f := range fields {
		names[i] = fieldNames[f]
	}
	return strings.Join(names, "、")
}

func (u *nativeUI) buildDraftActions() {
	d := u.tuningDevice()
	p := u.profile()
	t := &u.text.draft
	x := 280
	for i, text := range u.text.tuningSummary {
		// Reserve one CJK cell or a Latin digit per glyph at the logical
		// font size. The gain EDIT can change by one digit between layouts.
		w := 28
		for _, r := range text {
			if r < 128 {
				w += 8
			} else {
				w += uiSmall + 1
			}
		}
		if d.Brand == "moondrop" && i == 1 {
			w = max(w, 144)
		}
		t.chips[i].x, t.chips[i].w = x, min(w, 1228-x)
		x += w + 10
	}
	t.scope = brandSettings
	t.overridden = p.Overrides(d)
	if t.overridden {
		t.scope = deviceSettings
		if !u.busy {
			u.hit("draft:inherit", 880, 646, 148, 36, func() {
				u.change(func() {
					p.ResetDevice(d)
					u.copyTarget = ""
					// Discard text for this device only, even if the inherited
					// value equals the previous EDIT model.
					for i := range u.edits {
						if e := &u.edits[i]; e.context.device == d.ID && e.context.profile == p.ID {
							e.context = uiEditContext{}
						}
					}
				})
			})
		}
	}
	var names, ids []string
	index := -1
	for _, other := range u.state.Devices {
		if other.ID == d.ID {
			continue
		}
		plan, err := p.CopyPlan(d, other)
		if err != nil {
			continue
		}
		name := u.displayName(other)
		if other.ID == u.copyTarget {
			index = len(ids)
			t.target, t.fields = name, fieldList(plan.Fields)
			t.changes = len(plan.Fields) > 0
			if !t.changes {
				t.fields = "无需更改"
			} else if !u.busy {
				u.hit("draft:confirm", 1116, 699, 112, 38, func() {
					if u.busy || !u.validEdits() {
						return
					}
					// An EDIT may have changed since the preview was drawn.
					next, err := p.CopyPlan(d, other)
					if err != nil || next.Values != plan.Values {
						u.layout()
						return
					}
					*p.EditDevice(other) = plan.Values
					u.copyTarget, u.dirty = "", !equalDraft(u.config, u.state.Config) || len(u.parkedEdits) > 0
					u.note, u.noteError = "已复制，请保存配置", false
					u.layout()
				})
			}
		}
		names, ids = append(names, name), append(ids, other.ID)
	}
	if index < 0 {
		u.copyTarget = ""
	} else if !u.busy {
		u.hit("draft:cancel", 1028, 699, 78, 38, func() { u.copyTarget = ""; u.layout() })
	}
	t.canCopy = len(ids) > 0
	if t.canCopy && !u.busy {
		u.registerDropdown("draft:copy", 1038, 646, 190, 36, len(ids), index,
			func(i int) string { return names[i] }, func(i int) {
				if u.validEdits() {
					u.copyTarget = ids[i]
					u.layout()
				}
			})
	}
}

// The same two rows serve every tuning page. A copy preview temporarily
// replaces the chips, keeping the controls above it in their usual positions.
func (u *nativeUI) draftSummary() {
	if u.building {
		u.buildDraftActions()
		return
	}
	t := &u.text.draft
	u.card(256, 630, 996, 132, 16)
	u.label("参数预览", 280, 648, 106, 32, 20, uiBold, uiText, 0)
	scope := t.scope
	if u.text.headset.gainChanged {
		scope = deviceSettings
	}
	u.chip(scope, 392, 650, 102, 28, uiAccentHover, uiSelectedBG)
	if hw := &u.text.hardware; hw.status != "" {
		u.label(hw.status, 510, 648, 356, 32, 13, 500, hw.color, 0)
	}
	if t.overridden {
		u.button("draft:inherit", "恢复同品牌设置", "", 880, 646, 148, 36, uiNormal, !u.busy)
	}
	if t.canCopy {
		u.dropdown("draft:copy", "复制到其他设备", 1038, 646, 190, 36, !u.busy)
	}
	if t.target != "" {
		u.label("复制到", 280, 699, 50, 38, 13, 500, uiMuted, 0)
		u.label(t.target, 336, 699, 210, 38, 14, 600, uiText, 0)
		u.label(t.fields, 558, 699, 460, 38, 12, 500, uiMuted, 0)
		u.button("draft:cancel", "取消", "", 1028, 699, 78, 38, uiNormal, !u.busy)
		u.button("draft:confirm", "确认复制", "", 1116, 699, 112, 38, uiPrimary, !u.busy && t.changes)
		return
	}
	for i, text := range u.text.tuningSummary {
		chip := t.chips[i]
		u.chip(text, chip.x, 700, chip.w, 32, uiText, uiSub)
	}
}
