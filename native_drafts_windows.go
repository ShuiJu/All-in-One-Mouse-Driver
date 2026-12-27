package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"mousehub/internal/hub"
)

// Validate every active EDIT before changing any of the draft model.
func (u *nativeUI) overlayEdits(c *hub.Config) error {
	if len(u.editSpecs) == 0 {
		return nil
	}
	p := u.tuningParameters()
	before := p
	for _, field := range [...]struct {
		key, label string
		value      *int
		max        int
		unit       string
	}{
		{"sleep", "休眠时间", &p.Sleep, 65535, "秒"},
		{"powerSaving", "省电时长", &p.PowerSaving, 120, "分钟"},
		{"deepSleep", "深度休眠时长", &p.DeepSleep, 120, "分钟"},
	} {
		if raw, ok := u.editValue(field.key); ok {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 || n > field.max {
				return fmt.Errorf("%s须为 0–%d %s", field.label, field.max, field.unit)
			}
			*field.value = n
		}
	}
	if raw, ok := u.editValue("rapooSleep"); ok {
		seconds, err := parseRapooSleep(raw)
		if err != nil {
			return err
		}
		p.Sleep = seconds
	}
	if raw, ok := u.editValue("rapooVolumeLeft"); ok {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > 100 {
			return fmt.Errorf("左键音量须为 0–100 的整数")
		}
		p.RapooRT.BeepVolumeLeft = n
	}
	if raw, ok := u.editValue("rapooVolumeRight"); ok {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > 100 {
			return fmt.Errorf("右键音量须为 0–100 的整数")
		}
		p.RapooRT.BeepVolumeRight = n
	}
	if raw, ok := u.editValue("micGain"); ok && !applyMicGainEdit(&p, raw) {
		return errMicGainRange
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
	if before != p || hasName {
		id := u.profile().ID
		for i := range c.Profiles {
			profile := &c.Profiles[i]
			if profile.ID != id {
				continue
			}
			if before != p {
				*profile.EditDevice(u.tuningDevice()) = p
			}
			if hasName {
				profile.Name = name
			}
			break
		}
	}
	if hasDeviceName && c.DeviceNames[u.selected] != deviceName {
		if deviceName == "" {
			delete(c.DeviceNames, u.selected)
		} else {
			if c.DeviceNames == nil {
				c.DeviceNames = make(map[string]string)
			}
			c.DeviceNames[u.selected] = deviceName
		}
	}
	return nil
}

func (u *nativeUI) tuningDevice() hub.Device {
	if d := u.selectedDevice(); d != nil {
		return *d
	}
	return hub.Device{Brand: u.brand}
}

// If editing created a device override but its value returned to the
// inherited parameters, restore inheritance instead of saving a new override.
func (u *nativeUI) pruneRestoredOverride(c *hub.Config) {
	d := u.tuningDevice()
	if d.ID == "" {
		return
	}
	id, key := u.profile().ID, hub.DeviceScope(d)
	base, _ := u.state.Config.Find(id)
	if base.Settings[key] != nil {
		return
	}
	draft, ok := c.Find(id)
	if ok && draft.Settings[key] != nil && draft.Settings[d.Brand] != nil && *draft.Settings[key] == *draft.Settings[d.Brand] {
		delete(draft.Settings, key)
		if d.Brand == "rapoo" && base.RapooInherit[d.ID] {
			draft.RapooInherit[d.ID] = true
		}
	}
}

func equalDraft(a, b hub.Config) bool {
	if a.Version != b.Version || a.Active != b.Active || a.AutoEnabled != b.AutoEnabled || a.IntervalMS != b.IntervalMS ||
		!maps.Equal(a.DeviceNames, b.DeviceNames) || !sameBoolMap(a.DeviceOpticalMod, b.DeviceOpticalMod) ||
		!slices.Equal(a.Bindings, b.Bindings) {
		return false
	}
	return slices.EqualFunc(a.Profiles, b.Profiles, sameProfile)
}

func sameParameters(a, b *hub.Parameters) bool {
	return a == b || (a != nil && b != nil && *a == *b)
}

func sameProfile(a, b hub.Profile) bool {
	return a.ID == b.ID && a.Name == b.Name && maps.Equal(a.RapooInherit, b.RapooInherit) && maps.EqualFunc(a.Settings, b.Settings, sameParameters)
}

func (u *nativeUI) rawDirty(id string, device bool) bool {
	matches := func(c uiEditContext) bool {
		if device {
			return c.device == id
		}
		return c.profile == id
	}
	for key := range u.parkedEdits {
		if matches(key.uiEditContext) {
			return true
		}
	}
	for _, e := range u.edits {
		if e.visible && e.text != e.model && matches(e.context) {
			return true
		}
	}
	return false
}

func (u *nativeUI) profileDirty(p hub.Profile) bool {
	if !u.dirty {
		return false
	}
	base, ok := u.draftBase.Find(p.ID)
	return !ok || !sameProfile(p, base) || u.rawDirty(p.ID, false)
}

func (u *nativeUI) deviceDirty(d hub.Device) bool {
	if !u.dirty {
		return false
	}
	if u.rawDirty(d.ID, true) || u.config.DeviceNames[d.ID] != u.draftBase.DeviceNames[d.ID] ||
		u.config.DeviceOpticalMod[d.ID] != u.draftBase.DeviceOpticalMod[d.ID] {
		return true
	}
	key := hub.DeviceScope(d)
	for _, p := range u.config.Profiles {
		base, _ := u.draftBase.Find(p.ID)
		if !sameParameters(base.Settings[key], p.Settings[key]) || base.RapooInherit[d.ID] != p.RapooInherit[d.ID] {
			return true
		}
	}
	return false
}

func sameBoolMap(a, b map[string]bool) bool {
	for k, v := range a {
		if v != b[k] {
			return false
		}
	}
	for k, v := range b {
		if v != a[k] {
			return false
		}
	}
	return true
}

func (u *nativeUI) syncDirty() {
	if len(u.parkedEdits) != 0 {
		u.dirty = true
		return
	}
	for _, spec := range u.editSpecs {
		// A raw edit can semantically equal the committed value even when
		// the last collected draft differs. Preview without changing the model.
		if raw, ok := u.editValue(spec.key); spec.key != "programFilter" && ok && raw != spec.value {
			draft := hub.Clone(u.config)
			if err := u.overlayEdits(&draft); err != nil {
				u.dirty = true
				return
			}
			u.pruneRestoredOverride(&draft)
			u.dirty = !equalDraft(draft, u.state.Config)
			return
		}
	}
	u.dirty = !equalDraft(u.config, u.state.Config)
}

func (u *nativeUI) readyToSave() bool {
	if u.busy || !u.validEdits() {
		return false
	}
	if len(u.parkedEdits) != 0 {
		u.fail(fmt.Errorf("请修正或重置未保存的输入"))
		return false
	}
	return true
}

func (u *nativeUI) collect() error {
	if err := u.overlayEdits(&u.config); err != nil {
		u.dirty = true
		return err
	}
	u.pruneRestoredOverride(&u.config)
	u.dirty = len(u.parkedEdits) != 0 || !equalDraft(u.config, u.state.Config)
	return nil
}

// Keep the original immutable snapshot while the UI receives newer device
// states. A worker must never sample the base revision after a file dialog.
func (u *nativeUI) loadDraft() {
	u.draftBase, u.draftRevision = u.state.Config, u.state.ConfigRevision
	u.config = hub.Clone(u.draftBase)
}

func (u *nativeUI) draftSave() (hub.State, hub.Config) {
	base := hub.State{Config: u.draftBase, ConfigRevision: u.draftRevision}
	return base, hub.Clone(u.config)
}

func (u *nativeUI) requestReset() {
	if len(u.parkedEdits) != 0 {
		u.ask("重置所有更改？", "放弃更改", []string{"还有暂存的无效输入。重置会清除这些输入和所有未保存的更改。"}, u.discardEdits)
		return
	}
	u.discardEdits()
}

func (u *nativeUI) discardEdits() {
	if u.busy {
		return
	}
	u.loadDraft()
	u.clearEditDrafts()
	u.dirty, u.note, u.noteError = false, "", false
	u.menuID, u.copyTarget = "", ""
	u.cancelDrag()
	u.layout()
}

func (u *nativeUI) clearEditDrafts() {
	u.parkedEdits = nil
	for i := range u.edits {
		e := &u.edits[i]
		// Force the same pooled HWND to pick up the committed model on layout.
		e.context = uiEditContext{}
		u.setEditText(e, e.model)
	}
}

// Hiding the canvas or losing the selected device can retire an EDIT slot.
// Keep uncollectable text by field identity so it can still be fixed or reset.
func (u *nativeUI) parkInvalidEdits() {
	if err := u.collect(); err == nil {
		return
	}
	for _, spec := range u.editSpecs {
		e := u.findEdit(spec.key)
		if spec.key == "programFilter" || !spec.enabled || e == nil || e.context != u.editContext(e.key) || e.model == e.text {
			continue
		}
		u.parkEdit(e)
	}
}

func (u *nativeUI) parkEdit(e *uiEdit) {
	if u.parkedEdits == nil {
		u.parkedEdits = make(map[uiEditKey]string)
	}
	u.parkedEdits[uiEditKey{e.key, e.context}] = e.text
}
