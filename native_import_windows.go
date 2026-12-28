package main

import (
	"fmt"

	"mousehub/internal/hub"
)

type uiImport struct {
	revision        uint64
	base            hub.State
	source          hub.Config
	options         hub.ImportOptions
	page            int
	pages           string
	plan            hub.ImportPlan
	summary         [5]string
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
	p.revision++
	plan, err := hub.PlanImport(p.base, p.source, p.options)
	p.plan, p.ready, p.warning, p.summary = plan, false, "", [5]string{}
	if err != nil {
		p.warning = err.Error()
		return
	}
	p.ready = plan.Added+plan.Replaced+plan.BindingsAdded > 0
	row := 0
	add := func(line string) {
		p.summary[row] = line
		row++
	}
	if plan.Added+plan.Replaced+plan.Removed > 0 {
		add(fmt.Sprintf("配置　新增 %d　替换 %d　删除 %d", plan.Added, plan.Replaced, plan.Removed))
	}
	if plan.Overrides+plan.OverridesRemoved > 0 {
		add(fmt.Sprintf("设备专用设置　导入 %d　删除 %d", plan.Overrides, plan.OverridesRemoved))
	}
	if plan.BindingsAdded+plan.Conflicts+plan.BindingsRemoved+plan.Missing > 0 {
		line := fmt.Sprintf("程序绑定　新增 %d", plan.BindingsAdded)
		if plan.Conflicts > 0 {
			if p.options.Mode == hub.ImportReplace {
				line += fmt.Sprintf("　替换 %d", plan.Conflicts)
			} else {
				line += fmt.Sprintf("　保留原绑定 %d", plan.Conflicts)
			}
		}
		if plan.BindingsRemoved > 0 {
			line += fmt.Sprintf("　删除 %d", plan.BindingsRemoved)
		}
		if plan.Missing > 0 {
			line += fmt.Sprintf("　缺少配置，跳过 %d 条", plan.Missing)
		}
		add(line)
	}
	if plan.DefaultChanged {
		add("默认配置　" + plan.OldDefault + "　→　" + plan.NewDefault)
	}
	if plan.NeedsConfirmation() || plan.OpticalDisabled > 0 {
		add(fmt.Sprintf("光微动改装　导入后开启 %d 台　关闭 %d 台", plan.OpticalEnabled, plan.OpticalDisabled))
	}
	switch p.options.Mode {
	case hub.ImportReplace:
		p.warning = "将自动备份原配置，并删除文件中没有的配置和程序绑定。"
	case hub.ImportBindings:
		p.warning = "保留已有绑定，只添加新的程序绑定。"
		if !p.ready {
			p.warning = "没有可添加的程序绑定"
		}
	case hub.ImportProfiles:
		p.warning = "选中已有配置会替换其中的所有设置。"
		if !p.ready {
			p.warning = "请选择要导入的配置。选中已有配置会替换其中的所有设置。"
		}
	}
	if p.options.Mode != hub.ImportReplace {
		for _, on := range p.source.DeviceOpticalMod {
			if on {
				p.warning += " 不导入光微动改装开关。"
				break
			}
		}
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
		lines = append(lines, "以下设置仅适用于已换装光微动小板的鼠标。")
		for _, o := range plan.OpticalSettings() {
			lines = append(lines, opticalDescription(o))
		}
	}
	u.ask("确认更改光微动设置？", "确认并导入", lines, func() { commit(true) })
}

var importModes = [...]struct{ id, label string }{
	{"import:replace", "替换全部配置"},
	{"import:profiles", "导入所选配置"},
	{"import:bindings", "仅导入程序绑定"},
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
		u.label("本地缺少对应配置时", 174, 236, 234, 40, 15, 600, uiText, 0)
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
					row.kind = "替换：" + old.Name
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
		if s == "" {
			break
		}
		u.label(s, 174, 466+31*i, 932, 30, 14, 500, uiText, 0)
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
