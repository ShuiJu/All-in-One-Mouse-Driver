package hub

import (
	"errors"
	"strings"

	"mousehub/internal/platform"
)

func (w *engineWork) readSettings(d Device) (Parameters, *byte, error) {
	hw := w.engine.hw
	if d.Brand == "rapoo" {
		opt := w.state.Config.OpticalModEnabled(d)
		if reader, ok := hw.(rapooBankReader); ok {
			p, bank, err := reader.ReadRapooSettings(d, opt)
			return p, &bank, err
		}
		if reader, ok := hw.(opticalSettingsReader); ok {
			p, err := reader.ReadSettingsOpt(d, opt)
			return p, nil, err
		}
	}
	if reader, ok := hw.(settingsReader); ok {
		p, err := reader.ReadSettings(d)
		return p, nil, err
	}
	return Parameters{}, nil, platform.HIDUnsupported.Errorf("设备不支持读取设置")
}

// A readback can suppress an unwanted rewrite, but a stored scan byte cannot
// prove the high live rate after a bank change.
func (w *engineWork) observeCache(d *Device, want Parameters, kind string, bank *byte, seed bool) {
	cached, ok := w.last[d.ID]
	if !ok {
		if !seed {
			return
		}
		cached = applyCache{want: want, generation: w.sessions[d.ID].generation}
	}
	if bank != nil && (cached.activeBank == nil || *bank != *cached.activeBank) && requiresScanTransition(*d, cached.want) {
		delete(w.last, d.ID)
		d.Profile, d.Status = "", "按键扫描率待重新应用"
		return
	}
	cached.activeBank = bank
	cached.driftProfile = ""
	if !matchesParameters(d.Brand, *d.Applied, cached.want) {
		cached.driftProfile = kind
	}
	w.last[d.ID] = cached
}

var errRefreshExpired = errors.New("请回到 Mouse Hub 再次刷新")

// PrepareRefresh binds the click to its activation and topology before the UI
// dispatches it. An empty ID requests discovery. A single receiver reuses its
// known interface. Neither path consumes pending config/capture/recovery work.
func (e *Engine) PrepareRefresh(id string) func() error {
	e.mu.Lock()
	gen, rev := e.activation.Load(), e.sessionSeq
	e.mu.Unlock()
	return func() error {
		e.io.Lock()
		defer e.io.Unlock()
		e.mu.Lock()
		if !e.eligible(gen) || e.sessionSeq != rev || (id != "" && e.state.device(id) == nil) {
			e.mu.Unlock()
			return errRefreshExpired
		}
		w, first := e.snapshotLocked(), e.selectedDevice
		e.mu.Unlock()
		err := w.observeDevices(id, first)
		e.mu.Lock()
		defer e.mu.Unlock()
		if err != nil || !w.observing() || e.sessionSeq != rev {
			e.publishLocked() // retire progress including partial previews
			if err != nil {
				return err
			}
			return errRefreshExpired
		}
		if id == "" {
			e.cachedError = nil
		}
		w.commitLocked(id == "", e.cachedError)
		return nil
	}
}

func (w *engineWork) observeDevices(id, first string) error {
	e := w.engine
	blocked := e.conflicts()
	if !w.observing() {
		return errRefreshExpired
	}
	devices := w.state.Devices
	deferred, split := e.hw.(foregroundDiscovery)
	if id == "" {
		var err error
		if split {
			devices, err = deferred.discoverForEngine(blocked, w.observing, false)
		} else {
			devices, err = e.hw.Discover(blocked)
		}
		e.scans.Add(1)
		if err != nil {
			return errors.New("扫描未完成，已保留上次结果")
		}
		w.state.Conflicts, w.state.Error = blocked, ""
		clear(w.recoveryTargets)
	} else {
		first = id
	}
	// Keep inventory order stable while publishing the selection first.
	var completed *Device
	for _, priority := range []bool{true, false} {
		for i := range devices {
			d := &devices[i]
			if (id != "" && d.ID != id) || (d.ID == first) != priority {
				continue
			}
			if !w.observing() || !w.current(d.ID) {
				return errRefreshExpired
			}
			previous := w.state.device(d.ID)
			var old Device
			if previous != nil {
				old = *previous
			}
			if id != "" {
				w.state.Conflicts[d.Brand] = blocked[d.Brand]
			}
			if blocked[d.Brand] {
				d.Status = "其他配置工具正在运行，已暂停设备通信"
				delete(w.last, d.ID)
				continue
			}
			w.publishProgress(completed, d.ID)
			if !w.observing() || !w.current(d.ID) {
				return errRefreshExpired
			}
			completed = d
			if id != "" || split {
				d.Applied, d.observationValid = nil, false
				if r, ok := e.hw.(identityRefresher); ok {
					if d.Brand == "moondrop" {
						*d = w.refreshHeadset(r, *d)
					} else {
						*d = r.RefreshIdentity(*d)
					}
				}
			}
			if !w.observing() || !w.current(d.ID) {
				return errRefreshExpired
			}
			if old.ID != "" && (!strings.EqualFold(old.path, d.path) || old.containerID() != d.containerID() || mergeMouseIdentity(d, old)) {
				w.forget(d.ID)
				delete(w.sessions, d.ID)
				old = Device{}
			}
			if d.Brand != "moondrop" && d.Battery == nil {
				d.Battery, d.Charging = old.Battery, old.Charging
			}
			d.manualTarget = old.manualTarget
			if !w.state.Config.AutoEnabled && d.manualTarget == "" {
				d.manualTarget = old.Profile
			}
			w.observeDevice(d)
			message := "已刷新设置"
			switch {
			case d.IdentityStatus == IdentityInvalid:
				message = "设备识别失败"
			case identityOffline(*d):
				message = "已离线"
			case !d.HasObservation():
				message = "读取设置失败"
			}
			w.deviceEvent(d.ID, d.lastResult, d.Name+" · "+message)
		}
	}
	w.state.Devices = devices
	return nil
}

func (w *engineWork) observeDevice(d *Device) {
	id := d.ID
	c := w.state.Config
	d.Profile = ""
	d.lastResult = "读取失败"
	delete(w.recoveryTargets, id)
	if identityOffline(*d) || d.IdentityStatus == IdentityInvalid {
		d.Applied = nil
		d.Status = "离线"
		if d.IdentityStatus == IdentityInvalid {
			d.Status = "设备识别失败"
		} else if c.AutoEnabled {
			w.recoveryTargets[id] = true
		}
		delete(w.last, id)
		return
	}
	var bank *byte
	var err error
	switch {
	case d.observationValid:
		p := d.observation
		d.observationValid = false
		d.Applied = &p
	case d.Applied == nil:
		var p Parameters
		p, bank, err = w.readSettings(*d)
		if err == nil {
			d.Applied = &p
		}
	}
	if err != nil {
		d.Status = "读取设置失败"
		if retryableHardwareError(err) && d.Brand != "moondrop" {
			w.markDeviceOffline(d)
			if c.AutoEnabled {
				w.recoveryTargets[id] = true
			}
			return
		}
		if cached, ok := w.last[id]; ok {
			_, cached.driftProfile = c.Target(*d, w.state.Foreground)
			w.last[id] = cached
		}
		return
	}
	if d.Brand != "moondrop" && w.observing() && w.current(id) {
		if battery, charging := w.engine.hw.Battery(*d); battery != nil {
			d.Battery, d.Charging = battery, charging
		}
		w.engine.queries.Add(1)
	}
	w.recordObservation(d, bank)
}

func (w *engineWork) recordObservation(d *Device, bank *byte) {
	c := w.state.Config
	want, kind := c.Target(*d, w.state.Foreground)
	d.Profile = ""
	d.ResolvedProfile = kind
	d.lastResult, d.Status = "已读回设置", "已读回设置"
	if c.AutoEnabled {
		if d.MatchesTarget(want) {
			d.Profile = kind
		} else {
			d.Status = "设备设置与配置不同"
		}
		w.observeCache(d, want, kind, bank, !w.configChanged)
	}
}
