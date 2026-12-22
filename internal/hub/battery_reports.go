package hub

import (
	"context"
	"sync"

	"mousehub/internal/rapoo"
)

type batteryWatcher interface {
	watchBattery(context.Context, rapoo.DeviceInfo, func(int, *bool)) error
}

func (WindowsHardware) watchBattery(ctx context.Context, d rapoo.DeviceInfo, report func(int, *bool)) error {
	return rapoo.WatchBattery(ctx, d, report)
}

type batteryWatch struct {
	id     string
	info   rapoo.DeviceInfo
	ctx    context.Context
	cancel context.CancelFunc
}

type batteryUpdate struct {
	watch    *batteryWatch
	percent  int
	charging *bool
}

// Engine.mu guards active and blocked. Readers only send to Run, never touch
// engine state or call Wake: an input report must not cause another step.
type batteryReports struct {
	ctx     context.Context
	source  batteryWatcher
	active  map[string]*batteryWatch
	blocked bool
	updates chan batteryUpdate
	readers sync.WaitGroup
}

func (e *Engine) listenBattery(ctx context.Context) <-chan batteryUpdate {
	source, ok := e.hw.(batteryWatcher)
	if !ok {
		return nil
	}
	r := &batteryReports{ctx: ctx, source: source, updates: make(chan batteryUpdate)}
	e.mu.Lock()
	e.reports = r
	e.mu.Unlock()
	return r.updates
}

func (e *Engine) stopBattery() {
	e.mu.Lock()
	r := e.reports
	e.reports = nil
	e.mu.Unlock()
	if r != nil {
		// Run's context has cancelled all current and retiring readers.
		r.readers.Wait()
	}
}

func (r *batteryReports) removed(path, container string) {
	for _, w := range r.active {
		match := container == w.info.ContainerID
		if container == "" || w.info.ContainerID == "" {
			match = recoveryPathMatches(w.info.ReportPath, path) || recoveryPathMatches(w.info.Path, path)
		}
		if match {
			// Even a coalesced reconnect can reuse both the ID and HID path.
			w.cancel()
		}
	}
}

func (r *batteryReports) stopAll() {
	r.blocked = true
	for id, w := range r.active {
		w.cancel()
		delete(r.active, id)
	}
}

func (r *batteryReports) reconcile(devices []Device, present map[string]bool, blocked bool) {
	r.blocked = blocked
	for id, w := range r.active {
		if blocked || !present[id] {
			w.cancel()
			delete(r.active, id)
		}
	}
	if blocked || r.ctx.Err() != nil {
		return
	}
	if r.active == nil {
		r.active = make(map[string]*batteryWatch)
	}
	for i := range devices {
		d := &devices[i]
		if d.Brand != "rapoo" {
			continue
		}
		info := d.hid.r
		if old := r.active[d.ID]; old != nil {
			if old.info == info && old.ctx.Err() == nil {
				continue
			}
			old.cancel()
			delete(r.active, d.ID)
		}
		if info.ReportPath == "" {
			continue
		}
		ctx, cancel := context.WithCancel(r.ctx)
		w := &batteryWatch{id: d.ID, info: info, ctx: ctx, cancel: cancel}
		r.active[d.ID] = w
		r.readers.Add(1)
		go r.read(w)
	}
}

func (r *batteryReports) read(w *batteryWatch) {
	defer r.readers.Done()
	// On failure keep the last reading and retry only at the next discovery.
	defer w.cancel()
	r.source.watchBattery(w.ctx, w.info, func(percent int, charging *bool) {
		select {
		case r.updates <- batteryUpdate{w, percent, charging}:
		case <-w.ctx.Done():
		}
	})
}

func (e *Engine) acceptBattery(u batteryUpdate) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	w := u.watch
	if w.ctx.Err() != nil || !e.foregroundActive.Load() || e.reports == nil || e.reports.active[w.id] != w || e.state.Conflicts["rapoo"] {
		return false
	}
	for i := range e.state.Devices {
		d := &e.state.Devices[i]
		if d.ID != w.id || d.hid.r != w.info {
			continue
		}
		if d.Battery != nil && *d.Battery == u.percent && (d.Charging == nil) == (u.charging == nil) &&
			(d.Charging == nil || *d.Charging == *u.charging) {
			return false
		}
		d.Battery, d.Charging = &u.percent, u.charging
		e.publishLocked()
		return true
	}
	return false
}
