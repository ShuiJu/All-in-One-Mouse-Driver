package hub

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
)

// A config ID can outlive many physical connections. A retired session keeps
// only the obligation to recheck settings, never a confirmed diff baseline.
type deviceSession struct {
	generation uint64
	recheck    bool
	retired    bool
}

func matchesRemoval(d Device, path, container string) bool {
	if c := d.containerID(); c != "" && container != "" {
		return strings.EqualFold(c, container)
	}
	return recoveryPathMatches(d.path, path) || (d.Brand == "rapoo" &&
		(recoveryPathMatches(d.hid.r.ReportPath, path) || recoveryPathMatches(d.hid.r.Path, path)))
}

func (e *Engine) DeviceRemoved(path, containerID string) {
	e.invalidateSessions(path, containerID, false)
}

// Resume invalidates pre-sleep confirmations, even if Windows recycled every
// interface and supplied no removal messages.
func (e *Engine) Resume() {
	e.invalidateSessions("", "", true)
}

func (e *Engine) invalidateSessions(path, containerID string, all bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sessionSeq++ // Also fences receivers first discovered by an in-flight scan.
	e.state.Devices = slices.DeleteFunc(e.state.Devices, func(d Device) bool {
		if !all && !matchesRemoval(d, path, containerID) {
			return false
		}
		id := d.ID
		_, confirmed := e.last[id]
		e.sessions[id] = deviceSession{generation: e.sessionSeq, recheck: confirmed || e.sessions[id].recheck, retired: true}
		e.forget(id)
		delete(e.recoveryTargets, id)
		delete(e.recoveryRequested, id)
		delete(e.recoveryLastNano, id)
		if e.reports != nil {
			if w := e.reports.active[id]; w != nil {
				w.cancel()
				delete(e.reports.active, id)
			}
		}
		return true
	})
	if all {
		e.emptyFailedScan = false
		clear(e.recoveryLastNano)
	}
	e.updateMouseRecoveryLocked()
	e.publishLocked()
	e.DevicesChanged()
}

func (c *engineApplyCache) forget(id string) {
	delete(c.last, id)
	delete(c.applyFailures, id)
	delete(c.batteryAt, id)
	delete(c.headsetProbeAt, id)
}

// Only the io owner can replace Config or complete an operation. UI callbacks
// keep ownership of activation, capture, incoming reasons and retry cooldowns.
// The operation's device results and caches are private until commitLocked.
type engineWork struct {
	engine *Engine
	state  State
	engineApplyCache
	sessions                              map[string]deviceSession
	revision, activation, captureRevision uint64
	foregroundEvent                       uint64
	recoveryTargets                       map[string]bool
	events                                []struct{ id, outcome, message string }
}

func (e *Engine) snapshotLocked() *engineWork {
	return &engineWork{
		engine: e, state: cloneState(e.state), sessions: maps.Clone(e.sessions),
		revision: e.sessionSeq, activation: e.activation.Load(), captureRevision: e.captureRevision,
		foregroundEvent: e.foregroundEvent.Load(),
		recoveryTargets: maps.Clone(e.recoveryTargets),
		engineApplyCache: engineApplyCache{
			last: maps.Clone(e.last), applyFailures: maps.Clone(e.applyFailures),
			batteryAt: maps.Clone(e.batteryAt), headsetProbeAt: maps.Clone(e.headsetProbeAt),
			configChanged: e.configChanged,
		},
	}
}

func (w *engineWork) active() bool { return w.engine.eligible(w.activation) }

func (w *engineWork) observing() bool {
	return w.active() && w.foregroundEvent == w.engine.foregroundEvent.Load()
}

// Publish a read-only preview. Keep the session, recovery and write caches
// private until commitLocked, and never resurrect a concurrently removed ID.
func (w *engineWork) publishProgress(completed *Device, pending string) {
	e := w.engine
	e.mu.Lock()
	prev := e.published.Load()
	if !w.observing() || e.sessionSeq != w.revision ||
		(completed == nil && (prev.RefreshingID == pending || len(prev.Devices) == 0)) {
		e.mu.Unlock()
		return
	}
	s := *prev
	s.RefreshingID = pending
	if completed != nil {
		s.Devices = slices.Clone(prev.Devices)
		if live := s.device(completed.ID); live != nil {
			*live = *completed
		} else {
			s.Devices = append(s.Devices, *completed)
		}
	}
	e.published.Store(&s)
	e.mu.Unlock()
	if e.changed != nil {
		e.changed()
	}
}

func (w *engineWork) currentLocked(id string) bool {
	e := w.engine
	if e.sessionSeq == w.revision {
		return true
	}
	s, known := e.sessions[id]
	return known && !s.retired && s.generation <= w.revision
}

func (w *engineWork) current(id string) bool {
	w.engine.mu.Lock()
	defer w.engine.mu.Unlock()
	return w.currentLocked(id)
}

func (w *engineWork) event(id, message string) {
	w.deviceEvent(id, "", message)
}

func (w *engineWork) deviceEvent(id, outcome, message string) {
	w.events = append(w.events, struct{ id, outcome, message string }{id, outcome, message})
}

// Claim a due capture only after discovery. A cancellation or a new capture
// during the foreground lookup or scan supersedes this request. Once claimed,
// the disk commit belongs to io and cannot clear a newly armed capture.
func (w *engineWork) finishCapture(proc string, fgErr error) {
	e := w.engine
	e.mu.Lock()
	if w.captureRevision != e.captureRevision || e.captureProfile == "" || time.Now().UnixMilli() < e.state.CaptureUntil {
		e.mu.Unlock()
		return
	}
	profile := e.captureProfile
	e.captureProfile, e.state.CaptureUntil = "", 0
	e.mu.Unlock()
	if fgErr != nil {
		w.event("", "捕获失败：无法读取前台程序")
		return
	}
	next := Clone(w.state.Config)
	if err := next.BindScoped(proc, "", profile); err != nil {
		w.event("", "捕获失败："+err.Error())
	} else if err := next.Validate(); err != nil {
		w.event("", err.Error())
	} else if err := SaveConfig(e.path, next); err != nil {
		w.event("", "保存失败："+err.Error())
	} else {
		w.state.Config = next
		w.state.ConfigRevision++
		w.invalidateDrift()
		w.configChanged = true
		w.event("", "已添加关联程序："+proc)
	}
}

func (w *engineWork) commitLocked(scan bool, discoverErr error) {
	e := w.engine
	for _, ev := range w.events {
		if ev.id == "" || w.currentLocked(ev.id) {
			e.recordEvent(ev.id, ev.outcome, ev.message)
		}
	}
	w.state.Events, w.state.CaptureUntil = e.state.Events, e.state.CaptureUntil
	present := make(map[string]bool, len(w.state.Devices))
	w.state.Devices = slices.DeleteFunc(w.state.Devices, func(d Device) bool {
		if !w.currentLocked(d.ID) {
			w.forget(d.ID)
			delete(w.recoveryTargets, d.ID)
			return true
		}
		present[d.ID] = true
		return false
	})
	for i := range w.state.Devices {
		d := &w.state.Devices[i]
		d.recovering = w.recoveryTargets[d.ID]
	}
	topologyChanged := false
	for id, s := range e.sessions {
		if present[id] {
			continue
		}
		w.forget(id)
		delete(e.recoveryLastNano, id)
		if !w.currentLocked(id) {
			// A concurrent removal must survive even an empty discovery.
			w.sessions[id] = s
		} else {
			delete(w.sessions, id)
			topologyChanged = true
		}
	}
	for id := range present {
		s := w.sessions[id]
		if s.generation == 0 || s.retired {
			e.sessionSeq++
			s.generation, s.retired = e.sessionSeq, false
			w.sessions[id] = s
			// First confirmations are produced before the new session gets
			// its generation. Only results surviving currentLocked reach here.
			if cached, ok := w.last[id]; ok {
				cached.generation = s.generation
				w.last[id] = cached
			}
			topologyChanged = true
		}
		if !w.recoveryTargets[id] && !e.recoveryRequested[id] {
			delete(e.recoveryLastNano, id)
		}
	}
	empty := discoverErr != nil && len(present) == 0 && w.state.Config.AutoEnabled && retryableHardwareError(discoverErr)
	if topologyChanged || !maps.Equal(e.recoveryTargets, w.recoveryTargets) || empty != e.emptyFailedScan {
		e.recoveryGeneration.Add(1)
	}
	e.sessions, e.state, e.engineApplyCache = w.sessions, w.state, w.engineApplyCache
	e.recoveryTargets, e.emptyFailedScan = w.recoveryTargets, empty
	e.updateMouseRecoveryLocked()
	blocked := !w.active() || e.state.Conflicts["rapoo"]
	if r := e.reports; r != nil && (scan || r.active == nil || r.blocked != blocked) {
		r.reconcile(e.state.Devices, present, blocked)
	}
	e.publishLocked()
}

var errSessionChanged = errors.New("设备已断开，请刷新后重试")
