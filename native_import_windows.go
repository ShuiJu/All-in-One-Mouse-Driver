package main

import (
	"fmt"

	"mousehub/internal/hub"
)

type uiImport struct {
	base            hub.State
	source          hub.Config
	options         hub.ImportOptions
	page            int
	pages           string
	plan            hub.ImportPlan
	summary         [4]string
	warning, target string
	rows            [5]struct{ id, kind string }
	ready           bool
}

func newImport(base hub.State, source hub.Config) *uiImport {
	p := &uiImport{base: base, source: source, options: hub.ImportOptions{Mode: hub.ImportProfiles, Selected: map[string]bool{}}}
	for _, f := range source.Profiles {
		_, exists := base.Config.Find(f.ID)
		p.options.Selected[f.ID] = !exists
	}
	p.update()
	return p
}

// Recompute only when the user changes the import choices. The commit uses
// this exact plan, including the revision and optical confirmation policy.
func (p *uiImport) update() {
	plan, err := hub.PlanImport(p.base, p.source, p.options)
	p.plan, p.ready, p.warning, p.summary = plan, false, "", [4]string{}
	if err != nil {
		p.warning = err.Error()
		return
	}
	p.ready = plan.Added+plan.Replaced+plan.BindingsAdded > 0
	p.summary[0] = fmt.Sprintf("配置　新增 %d　替换 %d　移除 %d　　　设备独立设置　导入 %d　移除 %d", plan.Added, plan.Replaced, plan.Removed, plan.Overrides, plan.OverridesRemoved)
	conflict := "保留原绑定"
	if p.options.Mode == hub.ImportReplace {
		conflict = "以文件为准"
	}
	p.summary[1] = fmt.Sprintf("程序绑定　新增 %d　冲突 %d（%s）　移除 %d　跳过缺失配置 %d", plan.BindingsAdded, plan.Conflicts, conflict, plan.BindingsRemoved, plan.Missing)
	p.summary[2] = "默认配置　保持不变"
	if plan.DefaultChanged {
		p.summary[2] = "默认配置　" + plan.OldDefault + "　→　" + plan.NewDefault
	}
	p.summary[3] = "光微动管理　保持不变"
	if plan.NeedsConfirmation() || plan.OpticalDisabled > 0 {
		p.summary[3] = fmt.Sprintf("光微动管理　启用 %d 台　关闭 %d 台", plan.OpticalEnabled, plan.OpticalDisabled)
	}
	if p.options.Mode != hub.ImportReplace {
		for _, on := range p.source.DeviceOpticalMod {
			if on {
				p.summary[3] += "　·　不导入文件中的管理开关"
				break
			}
		}
	}
	if p.options.Mode == hub.ImportReplace {
		p.warning = "完整替换会移除文件中没有的配置和绑定。原配置将自动备份。"
	} else if p.options.Mode == hub.ImportBindings {
		p.warning = "仅添加同一程序和设备范围内尚不存在的绑定。"
	} else {
		p.warning = "已预选新增配置。勾选已有配置会替换其全部参数，程序绑定和默认配置保持不变。"
	}
}

func (u *nativeUI) cancelImport() {
	u.importing, u.note, u.noteError = nil, "", false
	u.layout()
}

func (u *nativeUI) commitImport() {
	p := u.importing
	if !u.foregroundActive || !u.visible || u.busy || p == nil || !p.ready {
		return
	}
	plan := p.plan
	commit := func(confirmed bool) {
		if !u.foregroundActive || !u.visible || u.importing != p {
			u.layout()
			return
		}
		u.startWork(func() error { return u.engine.CommitImport(plan, confirmed) }, "正在导入…", "配置已导入")
	}
	if !plan.NeedsConfirmation() && plan.OpticalDisabled == 0 {
		commit(false)
		return
	}
	var lines []string
	if plan.OpticalDisabled > 0 {
		lines = append(lines, opticalRetention, opticalRestore)
	}
	if plan.NeedsConfirmation() {
		lines = append(lines, "仅适用于已换装光微动小板的设备。各配置使用以下设置。")
		for _, o := range plan.OpticalSettings() {
			lines = append(lines, opticalDescription(o))
		}
	}
	u.ask("确认光微动管理变更？", "确认并导入", lines, func() { commit(true) })
}

var importModes = [...]struct{ id, label string }{
	{"import:replace", "完整替换配置"},
	{"import:profiles", "仅导入选中或新增配置"},
	{"import:bindings", "仅合并程序绑定"},
}

func (u *nativeUI) viewImport() {
	p := u.importing
	u.rectFill(0, 0, uiWidth, uiHeight, uiBG)
	u.card(142, 40, 996, 720, 18)
	u.label("导入预览", 174, 60, 500, 42, 24, uiBold, uiText, 0)
	for i, m := range importModes {
		x, mode := 174+i*314, hub.ImportMode(i)
		if u.building && !u.busy {
			u.hit(m.id, x, 118, 304, 42, func() { p.options.Mode = mode; p.page = 0; p.update(); u.layout() })
		}
		u.button(m.id, m.label, "", x, 118, 304, 42, tuningStyle(p.options.Mode == mode), !u.busy)
	}
	u.label(p.warning, 174, 172, 932, 28, 14, 500, uiAmber, 0)
	if p.options.Mode == hub.ImportBindings {
		u.label("找不到对应配置时", 174, 236, 234, 40, 15, 600, uiText, 0)
		if u.building {
			index := 0
			profiles := p.base.Config.Profiles
			for i, f := range profiles {
				if f.ID == p.options.MissingTarget {
					index = i + 1
				}
			}
			label := func(i int) string {
				if i == 0 {
					return "跳过该绑定"
				}
				return profiles[i-1].Name
			}
			p.target = label(index)
			if !u.busy {
				u.registerDropdown("import:target", 412, 236, 484, 40, len(profiles)+1, index, label, func(i int) {
					p.options.MissingTarget = ""
					if i > 0 {
						p.options.MissingTarget = profiles[i-1].ID
					}
					p.update()
					u.layout()
				})
			}
		}
		u.dropdown("import:target", p.target, 412, 236, 484, 40, !u.busy)
	} else {
		const size = 5
		u.label("文件中的配置", 174, 208, 250, 32, 15, 600, uiText, 0)
		page := u.profilePager("import:prev", "import:next", &p.page, &p.pages, len(p.source.Profiles), size, 986, 208)
		for j, f := range p.source.Profiles[page*size : min(len(p.source.Profiles), (page+1)*size)] {
			row, y := &p.rows[j], 248+40*j
			selected := p.options.Mode == hub.ImportReplace || p.options.Selected[f.ID]
			if u.building {
				row.id, row.kind = "import:select:"+f.ID, "新增"
				if old, ok := p.base.Config.Find(f.ID); ok {
					row.kind = "替换 · " + old.Name
				}
				if !u.busy && p.options.Mode == hub.ImportProfiles {
					u.hit(row.id, 174, y, 932, 36, func() { p.options.Selected[f.ID] = !selected; p.update(); u.layout() })
				}
			}
			fill, border := u.surface(row.id, selected, !u.busy)
			u.round(174, y, 932, 36, 8, fill, border)
			if selected {
				u.icon("check", 188, y+9, 18, uiAccentHover)
			}
			u.label(f.Name, 220, y, 454, 36, 14, 600, uiText, 0)
			u.label(row.kind, 686, y, 404, 36, 13, 500, uiMuted, dtRight)
		}
	}
	u.line(174, 456, 1106, 456, 1, uiDivider)
	for i, s := range p.summary {
		u.label(s, 174, 466+36*i, 932, 32, 14, 500, uiText, 0)
	}
	canCommit := p.ready && !u.busy && p.base.ConfigRevision == u.state.ConfigRevision
	msg := u.note
	if p.base.ConfigRevision != u.state.ConfigRevision {
		msg = "本地配置已更改，请取消后重新导入"
	}
	u.label(msg, 174, 626, 932, 30, 14, 600, uiAmber, 0)
	if u.building && !u.busy {
		u.hit("import:cancel", 812, 684, 124, 44, u.cancelImport)
		if canCommit {
			u.hit("import:commit", 948, 684, 158, 44, u.commitImport)
		}
	}
	u.button("import:cancel", "取消", "", 812, 684, 124, 44, uiNormal, !u.busy)
	u.button("import:commit", "确认导入", "", 948, 684, 158, 44, uiPrimary, canCommit)
}
