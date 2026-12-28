package main

import (
	"maps"
	"slices"

	"mousehub/internal/hub"
)

// Only the built labels, hit callbacks and control geometry are retained.
// Popup rows, native EDIT visibility, hover and painting still run each pass.
type uiLayoutKey struct {
	width, height                                    int
	view, selected, editing, preview, copyTo, tab    string
	filter, note, foreground, refreshing, stateError string
	profiles, programs, devices, activity, diff      int
	noteError, active                                bool
	capture                                          int64
	revision                                         uint64
	edits                                            [uiEditCount]uiEdit
	importing                                        *uiImport
	importRevision                                   uint64
	importPage                                       int
	updatePhase                                      updatePhase
	updateStatus, updateTag                          string
	hasRelease                                       bool
	// Callbacks can close over an element of the current draft.
	firstProfile *hub.Profile
}

type uiLayoutCache struct {
	valid            bool
	key              uiLayoutKey
	draft, committed hub.Config
	devices          []uiLayoutDevice
	events           []hub.Event
	conflicts        map[string]bool
}

func (u *nativeUI) reuseLayout() bool {
	c := &u.layoutCache
	// Rebuild transient controls and callbacks unconditionally.
	if u.dirty || u.busy || u.prompt != nil || len(u.parkedEdits) != 0 {
		c.valid = false
		return false
	}
	s := &u.state
	key := uiLayoutKey{
		width: u.width, height: u.height, view: u.view, selected: u.selected,
		editing: u.editingProfile, preview: u.previewProgram, copyTo: u.copyTarget, tab: u.rapooRTTab,
		filter: u.programFilter, note: u.note, noteError: u.noteError, active: u.foregroundActive,
		foreground: s.Foreground, refreshing: s.RefreshingID, stateError: s.Error,
		profiles: u.profilePage, programs: u.programPage, devices: u.devicePage, activity: u.activityPage, diff: u.diffPage,
		capture: s.CaptureUntil, revision: s.ConfigRevision, edits: u.edits, importing: u.importing,
	}
	if len(u.config.Profiles) > 0 {
		key.firstProfile = &u.config.Profiles[0]
	}
	if p := u.importing; p != nil {
		key.importRevision, key.importPage = p.revision, p.page
	}
	// Settings builds a button and a status label. The sidebar badge is
	// painted directly, even when the rest of the scene is reused.
	if u.view == "settings" {
		key.updatePhase, key.updateStatus = u.upd.phase, u.upd.statusText
		if r := u.upd.latest; r != nil {
			key.hasRelease, key.updateTag = true, r.Tag
		}
	}
	same := c.valid && c.key == key
	if !equalDraft(u.config, c.draft) {
		c.draft = hub.Clone(u.config)
		same = false
	}
	if !equalDraft(s.Config, c.committed) {
		c.committed = c.draft
		if !equalDraft(s.Config, c.committed) {
			c.committed = hub.Clone(s.Config)
		}
		same = false
	}
	if !maps.Equal(s.Conflicts, c.conflicts) {
		c.conflicts = maps.Clone(s.Conflicts)
		same = false
	}
	if !slices.Equal(s.Events, c.events) {
		c.events = append(c.events[:0], s.Events...)
		same = false
	}
	if len(c.devices) != len(s.Devices) {
		c.devices = make([]uiLayoutDevice, len(s.Devices))
		same = false
	}
	for i, d := range s.Devices {
		// Snapshot pointed-to data too. A new pointer invalidates callbacks
		// capturing an old device even if its display values still match.
		item := uiLayoutDevice{device: d, charging: d.IsCharging()}
		if d.Applied != nil {
			item.applied = *d.Applied
		}
		if d.Battery != nil {
			item.battery = *d.Battery
		}
		if c.devices[i] != item {
			c.devices[i] = item
			same = false
		}
	}
	c.valid, c.key = true, key
	return same
}

type uiLayoutDevice struct {
	device   hub.Device
	applied  hub.Parameters
	battery  int
	charging bool
}
