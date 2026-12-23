package hub

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mousehub/internal/moondrop"
)

type Event struct {
	Time    string `json:"time"`
	Message string `json:"message"`
}
type State struct {
	Config       Config          `json:"config"`
	Devices      []Device        `json:"devices"`
	Foreground   string          `json:"foreground"`
	Conflicts    map[string]bool `json:"conflicts"`
	Events       []Event         `json:"events"`
	Error        string          `json:"error"`
	CaptureUntil int64           `json:"captureUntil"`
}
type Engine struct {
	mu                sync.Mutex // Protects working state and the recovery queue.
	io                sync.Mutex // Serializes hardware and config operations.
	path              string
	state             State
	published         atomic.Pointer[State] // Immutable, independent of mu and io.
	hw                Hardware
	foreground        func() (string, error)
	conflicts         func() map[string]bool
	wake              chan struct{}
	visible           atomic.Bool
	foregroundActive  atomic.Bool
	visibilityChanged chan struct{}
	changed           func()
	// An empty profile means no foreground capture is armed; guarded by mu.
	captureProfile string
	engineApplyCache
	engineRecovery
	engineDiscovery
	engineMetrics
}

type engineApplyCache struct {
	last          map[string]applyCache
	applyFailures map[string]string
	configChanged bool
	batteryAt     map[string]time.Time
}

type engineRecovery struct {
	recoveryPending   atomic.Bool
	recoveryTargets   map[string]bool
	recoveryRequested map[string]bool
	recoveryLastNano  map[string]int64
	emptyFailedScan   bool
	headsetProbeAt    map[string]time.Time // Guarded by io; includes offline discovery attempts.
}

type engineDiscovery struct {
	scanRequested          atomic.Bool
	statusRefreshRequested atomic.Bool
	removedPaths           map[string]string // Interface path to ContainerID; guarded by mu.
	reports                *batteryReports   // Only while Run is active; guarded by mu.
	hasScanned             bool              // Guarded by io.
	cachedError            error
}

type engineMetrics struct {
	scans   atomic.Uint64
	writes  atomic.Uint64
	queries atomic.Uint64
}

type applyCache struct {
	want Parameters
	// A refresh observes drift without writing. Retry on a new profile or edit.
	driftProfile string
}

type settingsReader interface {
	ReadSettings(Device) (Parameters, error)
}

type opticalSettingsReader interface {
	ReadSettingsOpt(Device, bool) (Parameters, error)
}

type identityRefresher interface {
	RefreshIdentity(Device) Device
}

type diffApplier interface {
	ApplyDiff(d Device, prev *Parameters, next Parameters) error
}

type Counters struct{ DeviceScans, Writes, BatteryQueries uint64 }

func (e *Engine) Counters() Counters {
	return Counters{e.scans.Load(), e.writes.Load(), e.queries.Load()}
}

// NeedsRecovery reports whether the UI should listen for raw mouse input.
// Wireless headsets recover on engine events, not mouse activity.
func (e *Engine) NeedsRecovery() bool { return e.recoveryPending.Load() }

const (
	recoveryActivityCooldown = 2 * time.Second
	headsetRecoveryCooldown  = 10 * time.Second
	visibleRefreshInterval   = 45 * time.Second
)

// Keep the historical path-based device IDs when a ContainerID is unavailable.
func devicePathKey(path string) string {
	path = strings.ToLower(strings.TrimSpace(path))
	for _, marker := range []string{"&mi_", "#mi_", "&col", "#col"} {
		for {
			i := strings.Index(path, marker)
			if i < 0 || len(path) < i+len(marker)+2 {
				break
			}
			path = path[:i] + path[i+len(marker)+2:]
		}
	}
	return strings.TrimSuffix(path, `\kbd`)
}

func recoveryPathKey(path string) string {
	path = devicePathKey(path)
	if strings.HasPrefix(path, `\??\`) {
		path = `\\?\` + path[4:]
	}
	if i := strings.LastIndex(path, "#{"); i >= 0 && len(path)-i == 39 && strings.HasSuffix(path, "}") {
		path = strings.TrimSuffix(path[:i], `\kbd`)
	}
	return path
}

func recoveryPathMatches(devicePath, inputPath string) bool {
	key := recoveryPathKey(devicePath)
	return key != "" && key == recoveryPathKey(inputPath)
}

var recoveryVIDPID = regexp.MustCompile(`(?:^|[#\\])(vid_[0-9a-f]{4}&pid_[0-9a-f]{4})(?:[&#\\]|$)`)

func recoveryProduct(path string) string {
	m := recoveryVIDPID.FindStringSubmatch(strings.ToLower(path))
	if m == nil {
		return ""
	}
	return m[1]
}

// recoveryDevice finds a unique pending mouse. A known ContainerID mismatch
// rules out a device even when its model or normalized path matches.
func (e *Engine) recoveryDevice(path, containerID string) string {
	pathKey, product := recoveryPathKey(path), recoveryProduct(path)
	var id string
	var rank, productCount int
	for _, d := range e.state.Devices {
		if d.Brand == "moondrop" {
			continue
		}
		pending := e.recoveryTargets[d.ID]
		sameProduct := pending && product != "" && recoveryProduct(d.path) == product
		if sameProduct {
			productCount++
		}
		container := d.containerID()
		samePath := pathKey != "" && recoveryPathKey(d.path) == pathKey
		match := 0
		switch {
		case containerID != "" && container != "":
			if container == containerID {
				match = 3
				if samePath {
					match = 4 // Disambiguate multiple control devices in one container.
				}
			}
		case samePath:
			match = 2
		case sameProduct:
			match = 1
		}
		if match > rank {
			id, rank = "", match
			if pending {
				id = d.ID
			}
		} else if match != 0 && match == rank {
			id = ""
		}
	}
	if rank == 1 && productCount != 1 {
		return ""
	}
	return id
}

// NotifyMouseActivity is called only while recovery input is registered. It
// does no HID work; it queues one retry for the matching physical device.
func (e *Engine) NotifyMouseActivity(path, containerID string) bool {
	if path == "" || !e.recoveryPending.Load() {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.recoveryPending.Load() {
		return false
	}
	id := e.recoveryDevice(path, containerID)
	if id == "" {
		if !e.emptyFailedScan {
			return false
		}
		now := time.Now().UnixNano()
		if last := e.recoveryLastNano[""]; last != 0 && now-last < recoveryActivityCooldown.Nanoseconds() {
			return false
		}
		e.recoveryLastNano[""] = now
		e.scanRequested.Store(true)
		e.Wake()
		return true
	}
	now := time.Now().UnixNano()
	if last := e.recoveryLastNano[id]; last != 0 && now-last < recoveryActivityCooldown.Nanoseconds() {
		return false
	}
	if e.recoveryRequested == nil {
		e.recoveryRequested = map[string]bool{}
	}
	if e.recoveryRequested[id] {
		return false
	}
	e.recoveryLastNano[id] = now
	e.recoveryRequested[id] = true
	e.Wake()
	return true
}

// SetNotify is set before Run starts. Run calls fn after publishing each step.
// The callback should return quickly (for example, by posting a message).
func (e *Engine) SetNotify(fn func()) { e.changed = fn }
func (e *Engine) SetVisible(v bool) {
	changed := e.visible.Swap(v) != v
	if !v && e.foregroundActive.Swap(false) {
		changed = true
	}
	if !v {
		e.stopActiveBatteryWatches()
	}
	if !changed {
		return
	}
	// Let Run cancel its timer on hide without treating hide as a device event.
	select {
	case e.visibilityChanged <- struct{}{}:
	default:
	}
	if v {
		e.Wake()
	}
}

// SetForeground controls whether Mouse Hub is the active foreground window.
// Only while foreground is active may the engine poll battery levels, run the
// periodic MOONDROP headset refresh, or keep Rapoo WatchBattery listeners open.
func (e *Engine) SetForeground(fg bool) {
	if e.foregroundActive.Swap(fg) == fg {
		return
	}
	if !fg {
		e.stopActiveBatteryWatches()
	}
	select {
	case e.visibilityChanged <- struct{}{}:
	default:
	}
	if fg {
		e.Wake()
	}
}

func (e *Engine) stopActiveBatteryWatches() {
	e.mu.Lock()
	if e.reports != nil {
		e.reports.stopAll()
	}
	e.mu.Unlock()
}
func (e *Engine) DevicesChanged() {
	e.scanRequested.Store(true)
	e.Wake()
}

// DeviceRemoved retains the removed interface so a coalesced remove/arrival
// can verify just that receiver instead of invalidating every mouse's cache.
func (e *Engine) DeviceRemoved(path, containerID string) {
	e.mu.Lock()
	if e.reports != nil {
		e.reports.removed(path, containerID)
	}
	if path != "" {
		if e.removedPaths == nil {
			e.removedPaths = map[string]string{}
		}
		if e.removedPaths[path] == "" {
			e.removedPaths[path] = containerID
		}
	}
	e.scanRequested.Store(true)
	e.mu.Unlock()
	e.Wake()
}

// RefreshDevices updates observed device state without treating it as a reconnect.
func (e *Engine) RefreshDevices() {
	e.statusRefreshRequested.Store(true)
	e.Wake()
}

func NewEngine(path string, hw Hardware, fg func() (string, error), conflicts func() map[string]bool) (*Engine, error) {
	c, err := LoadConfig(path)
	if err != nil {
		return nil, err
	}
	e := &Engine{
		path: path, hw: hw, foreground: fg, conflicts: conflicts,
		engineApplyCache: engineApplyCache{
			last: map[string]applyCache{}, applyFailures: map[string]string{}, batteryAt: map[string]time.Time{},
		},
		engineRecovery: engineRecovery{
			recoveryTargets:  map[string]bool{},
			recoveryLastNano: map[string]int64{},
			headsetProbeAt:   map[string]time.Time{},
		},
		wake:              make(chan struct{}, 1),
		visibilityChanged: make(chan struct{}, 1),
		state:             State{Config: c, Devices: []Device{}, Events: []Event{}, Conflicts: map[string]bool{}},
	}
	e.publishLocked()
	return e, nil
}

// Snapshot returns a caller-owned copy of the last committed state without
// waiting for device I/O or for another engine operation to finish.
func (e *Engine) Snapshot() State {
	return cloneState(*e.published.Load())
}

// publishLocked detaches the committed state from the mutable working state.
// Call with mu held or while constructing the engine.
func (e *Engine) publishLocked() {
	s := cloneState(e.state)
	e.published.Store(&s)
}

func cloneState(s State) State {
	s.Config = Clone(s.Config)
	s.Devices = append([]Device{}, s.Devices...)
	for i := range s.Devices {
		d := &s.Devices[i]
		if d.Battery != nil {
			battery := *d.Battery
			d.Battery = &battery
		}
		if d.Charging != nil {
			charging := *d.Charging
			d.Charging = &charging
		}
		if d.Applied != nil {
			applied := *d.Applied
			d.Applied = &applied
		}
	}
	s.Events = append([]Event{}, s.Events...)
	conflicts := make(map[string]bool, len(s.Conflicts))
	for k, v := range s.Conflicts {
		conflicts[k] = v
	}
	s.Conflicts = conflicts
	return s
}
func (e *Engine) event(s string) {
	e.state.Events = append([]Event{{Time: time.Now().Format("15:04:05"), Message: s}}, e.state.Events...)
	if len(e.state.Events) > 80 {
		e.state.Events = e.state.Events[:80]
	}
}
func (e *Engine) Wake() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}
func (e *Engine) Update(c Config) error {
	return e.updateConfig(c, true)
}

// ReplaceConfig imports a full configuration without carrying over the previous settings.
func (e *Engine) ReplaceConfig(c Config) error {
	return e.updateConfig(c, false)
}

func (e *Engine) updateConfig(c Config, draft bool) error {
	c = Clone(c)
	if err := c.Validate(); err != nil {
		return err
	}
	e.io.Lock()
	defer e.io.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	if draft {
		carryRapooDefaults(c, e.state.Config)
	}
	if err := SaveConfig(e.path, c); err != nil {
		return err
	}
	for id := range e.state.Config.DeviceOpticalMod {
		if e.state.Config.DeviceOpticalMod[id] != c.DeviceOpticalMod[id] {
			delete(e.last, id)
		}
	}
	for id := range c.DeviceOpticalMod {
		if e.state.Config.DeviceOpticalMod[id] != c.DeviceOpticalMod[id] {
			delete(e.last, id)
		}
	}
	e.state.Config = c
	e.invalidateDriftLocked()
	e.configChanged = true
	e.event("配置已保存")
	e.publishLocked()
	e.Wake()
	return nil
}

func (e *Engine) invalidateDriftLocked() {
	for id, cached := range e.last {
		if cached.driftProfile != "" {
			delete(e.last, id)
		}
	}
}
func (e *Engine) Capture(profileID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.state.Config.Find(profileID); !ok {
		return fmt.Errorf("配置不存在")
	}
	e.captureProfile = profileID
	e.state.CaptureUntil = time.Now().Add(5 * time.Second).UnixMilli()
	e.publishLocked()
	e.Wake()
	return nil
}
func (e *Engine) CancelCapture() {
	e.mu.Lock()
	e.captureProfile = ""
	e.state.CaptureUntil = 0
	e.publishLocked()
	e.mu.Unlock()
}
func (e *Engine) Run(ctx context.Context) {
	e.run(ctx, visibleRefreshInterval)
}

func (e *Engine) hasHeadset() bool {
	for _, d := range e.published.Load().Devices {
		if d.Brand == "moondrop" {
			return true
		}
	}
	return false
}

func (e *Engine) run(ctx context.Context, refreshInterval time.Duration) {
	battery := e.listenBattery(ctx)
	defer e.stopBattery()
	var capture <-chan time.Time
	var captureTimer, refreshTimer *time.Timer
	var refresh <-chan time.Time
	stopRefresh := func() {
		if refreshTimer != nil {
			refreshTimer.Stop()
			refreshTimer, refresh = nil, nil
		}
	}
	defer stopRefresh()
	defer func() {
		if captureTimer != nil {
			captureTimer.Stop()
		}
	}()
	doStep, periodic := true, false
	for ctx.Err() == nil {
		if doStep && e.stepWithRefresh(false, periodic) {
			if e.changed != nil {
				e.changed()
			}
			e.mu.Lock()
			until := e.state.CaptureUntil
			e.mu.Unlock()
			if captureTimer != nil {
				captureTimer.Stop()
				captureTimer, capture = nil, nil
			}
			if until > 0 {
				captureTimer = time.NewTimer(max(time.Until(time.UnixMilli(until)), time.Millisecond))
				capture = captureTimer.C
			}
		}
		if !e.foregroundActive.Load() || !e.hasHeadset() {
			stopRefresh()
		} else if refreshTimer == nil {
			refreshTimer = time.NewTimer(refreshInterval)
			refresh = refreshTimer.C
		}
		doStep, periodic = true, false
		select {
		case <-ctx.Done():
			return
		case <-e.wake:
		case u := <-battery:
			if e.acceptBattery(u) && e.changed != nil {
				e.changed()
			}
			doStep = false
		case <-capture:
		case <-e.visibilityChanged:
			stopRefresh()
			if !e.foregroundActive.Load() {
				e.stopActiveBatteryWatches()
			}
			doStep = false
		case <-refresh:
			stopRefresh()
			periodic = true
		}
	}
}
func (e *Engine) Tick() {
	e.step(true)
}
func (e *Engine) step(force bool) {
	e.stepWithRefresh(force, false)
}

func (e *Engine) stepWithRefresh(force, periodic bool) bool {
	e.io.Lock()
	defer e.io.Unlock()
	// The timer may expire while deactivating/hiding the window or while waiting
	// for an in-flight operation. Do not turn that stale tick into a device probe.
	if periodic {
		if !e.foregroundActive.Load() || !e.hasHeadset() {
			return false
		}
		if e.hasScanned && !force && !e.scanRequested.Load() && !e.statusRefreshRequested.Load() {
			return e.refreshHeadsetsPeriodic()
		}
	}
	proc, fgErr := e.foreground()
	conflict := e.conflicts()
	e.mu.Lock()
	requested := e.scanRequested.Swap(false)
	removedPaths := e.removedPaths
	e.removedPaths = nil
	e.mu.Unlock()
	statusRefresh := e.statusRefreshRequested.Swap(false)
	firstScan := !e.hasScanned
	scanNow := force || firstScan || requested || statusRefresh
	var scanned []Device
	var scanErr error
	if scanNow {
		scanned, scanErr = e.hw.Discover()
		e.hasScanned = true
		e.scans.Add(1)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	// Without a scan, continue from the last observed devices, including
	// identity refreshes and failed reads. Activity retries only its target.
	recoveryActivity := e.recoveryRequested
	e.recoveryRequested = nil
	if scanNow {
		e.cachedError = scanErr
	} else if len(recoveryActivity) > 0 {
		e.cachedError = nil
	}
	previousDevices := e.state.Devices
	devices, discoverErr := scanned, e.cachedError
	if !scanNow {
		devices = append([]Device(nil), previousDevices...)
	}
	e.state.Foreground = proc
	rapooConflictChanged := e.state.Conflicts["rapoo"] != conflict["rapoo"]
	e.state.Conflicts = conflict
	e.state.Error = ""
	if discoverErr != nil {
		e.state.Error = "设备扫描未完成"
	}
	if e.captureProfile != "" && time.Now().UnixMilli() >= e.state.CaptureUntil {
		if fgErr != nil {
			e.event("捕获失败：无法读取前台程序")
		} else {
			next := Clone(e.state.Config)
			if err := next.BindScoped(proc, "", e.captureProfile); err != nil {
				e.event("捕获失败：" + err.Error())
			} else if err := next.Validate(); err != nil {
				e.event(err.Error())
			} else if err := SaveConfig(e.path, next); err != nil {
				e.event("保存失败：" + err.Error())
			} else {
				e.state.Config = next
				e.invalidateDriftLocked()
				e.configChanged = true
				e.event("已添加关联程序：" + proc)
			}
		}
		e.captureProfile = ""
		e.state.CaptureUntil = 0
	}

	previous := make(map[string]Device, len(previousDevices))
	for _, d := range previousDevices {
		previous[d.ID] = d
	}
	if discoverErr != nil {
		seen := map[string]bool{}
		for _, d := range devices {
			seen[d.ID] = true
		}
		for _, old := range previousDevices {
			if !seen[old.ID] {
				// A cached receiver is not evidence that its input interface is present.
				old.hid.r.ReportPath = ""
				if old.IdentityStatus != IdentityDisconnected && !identityAsleep(old) {
					old.IdentityStatus = IdentityCached
				}
				devices = append(devices, old)
			}
		}
	}
	nextTargets := make(map[string]bool, len(e.recoveryTargets))
	auto := e.state.Config.AutoEnabled
	reader, _ := e.hw.(settingsReader)
	optReader, _ := e.hw.(opticalSettingsReader)
	refresher, _ := e.hw.(identityRefresher)
	configChanged := e.configChanged
	e.configChanged = false

	present := make(map[string]bool, len(devices))
	for i := range devices {
		d := &devices[i]
		id := d.ID
		present[id] = true
		old, hadOld := previous[id]
		activity := recoveryActivity[id]
		headset := d.Brand == "moondrop"
		if !headset && activity && auto && !conflict[d.Brand] && d.IdentityStatus != IdentityCurrent && refresher != nil {
			*d = refresher.RefreshIdentity(*d)
		}
		inspected := headset && scanNow && i < len(scanned)
		if headset && !scanNow && !conflict[d.Brand] && refresher != nil &&
			(headsetOffline(*d) || (auto && e.recoveryTargets[id])) && time.Since(e.headsetProbeAt[id]) >= headsetRecoveryCooldown {
			probe := *d
			probe.Battery, probe.Charging, probe.Applied = nil, nil, nil
			*d = refresher.RefreshIdentity(probe)
			e.headsetProbeAt[id] = time.Now()
			inspected = true
		}
		if headset && scanNow && i < len(scanned) && headsetOffline(*d) {
			// Discover has already tried this receiver; an immediately queued
			// foreground event must not probe it again.
			e.headsetProbeAt[id] = time.Now()
		}
		headsetRecovered := inspected && !headsetOffline(*d) && hadOld && headsetOffline(old)
		headsetBecameAvailable := inspected && !headsetOffline(*d) && (!hadOld || headsetRecovered || e.recoveryTargets[id])
		if mergeMouseIdentity(d, old) {
			// A different mouse on the same receiver needs independent readback.
			delete(e.last, id)
			delete(e.batteryAt, id)
			delete(e.applyFailures, id)
			old.Battery, old.Charging, old.Applied = nil, nil, nil
		}
		// A headset inspection owns the current battery observation, even if
		// the firmware reports no valid reading. Do not mix it with old data.
		if headset && headsetOffline(*d) {
			d.Battery, d.Charging, old.Applied = nil, nil, nil
		} else if !inspected || conflict[d.Brand] {
			d.Battery, d.Charging = old.Battery, old.Charging
		}
		observed := d.Applied
		freshObservation := inspected && observed != nil
		d.Applied = old.Applied
		if conflict[d.Brand] {
			d.Status = "其他配置工具正在运行，已暂停设备通信"
			delete(e.last, id)
			delete(e.batteryAt, id)
			if headset && e.recoveryTargets[id] {
				nextTargets[id] = true
			}
			continue
		}
		if d.IdentityStatus == IdentityDisconnected || (identityAsleep(*d) && !activity) {
			d.Status = "离线"
			d.Applied = nil
			delete(e.last, id)
			if auto {
				nextTargets[id] = true
			}
			continue
		}
		p, kind := e.state.Config.Resolve(*d, proc)
		p = effectiveParameters(e.state.Config, *d, p)
		if fgErr != nil && hadOld {
			kind = old.Profile
		}
		if auto && e.recoveryTargets[id] && !scanNow && !activity && !headsetBecameAvailable &&
			(!headset || (!configChanged && old.Profile == kind)) {
			d.Status = old.Status
			nextTargets[id] = true
			continue
		}
		d.Profile = kind
		d.Status = "自动切换已暂停"
		markOffline := func() {
			e.markDeviceOffline(d)
			if auto {
				nextTargets[id] = true
			}
		}
		readObserved := func(actual Parameters) {
			confirmOnline(d, refresher != nil)
			d.Applied = &actual
			delete(nextTargets, id)
			delete(e.recoveryLastNano, id)
		}
		readSettings := func() (Parameters, error) {
			if freshObservation {
				return *observed, nil
			}
			if d.Brand == "rapoo" && optReader != nil {
				return optReader.ReadSettingsOpt(*d, e.state.Config.OpticalModEnabled(*d))
			}
			return reader.ReadSettings(*d)
		}
		if _, applied := e.last[id]; applied && auto && fgErr == nil {
			container := d.containerID()
			for path, removedContainer := range removedPaths {
				match := removedContainer == container
				if removedContainer == "" || container == "" {
					match = recoveryPathMatches(d.path, path)
				}
				if !match {
					continue
				}
				// A same-path reconnect may reset firmware, but identical
				// observed settings need no second Apply.
				delete(e.last, id)
				if freshObservation || reader != nil {
					actual, err := readSettings()
					if err != nil {
						if !headset || errors.Is(err, moondrop.ErrHeadsetOffline) {
							markOffline()
						}
					} else {
						readObserved(actual)
						if matchesParameters(d.Brand, actual, p) {
							e.last[id] = applyCache{want: p}
						}
					}
				}
				break
			}
			if d.Status == "离线" {
				continue
			}
		}
		pollBattery := false
		if e.foregroundActive.Load() {
			pollBattery = headsetRecovered && d.Battery == nil
			if !headset && (scanNow || activity) {
				pollBattery = statusRefresh || activity || time.Since(e.batteryAt[id]) >= time.Minute
			}
		}
		if pollBattery {
			if battery, charging := e.hw.Battery(*d); battery != nil {
				d.Battery, d.Charging = battery, charging
			}
			e.queries.Add(1)
			e.batteryAt[id] = time.Now()
		}
		initialized := false
		if d.Brand == "rapoo" && e.state.Config.needsRapooDefaults(*d) {
			if !scanNow && !activity && !configChanged {
				d.Status = old.Status
				continue
			}
			actual, err := e.initializeRapooProfiles(*d)
			if err != nil {
				d.Status = "等待读取初始设置：" + err.Error()
				if auto {
					nextTargets[id] = true
				}
				continue
			}
			initialized = true
			readObserved(actual)
			observed, freshObservation = d.Applied, true
			p, _ = e.state.Config.Resolve(*d, proc)
			p = effectiveParameters(e.state.Config, *d, p)
		}
		// A refresh alone observes. A simultaneous configuration, foreground,
		// or reconnect event may still require an automatic write.
		observeOnly := statusRefresh && !initialized && (reader != nil || freshObservation) && !activity && !headsetBecameAvailable &&
			!requested && !force && !firstScan && !configChanged && (!hadOld || old.Profile == kind || fgErr != nil)
		appliedNow := false
		applyFailed := false
		if auto && fgErr == nil && !observeOnly {
			cached, ok := e.last[id]
			if activity || headsetBecameAvailable || !ok || !sameParameters(d.Brand, cached.want, p) || (cached.driftProfile != "" && cached.driftProfile != kind) {
				e.writes.Add(1)
				var applyErr error
				if da, isDiff := e.hw.(diffApplier); isDiff && ok && cached.driftProfile == "" && !activity && !headsetBecameAvailable && !initialized && !force {
					prev := cached.want
					applyErr = da.ApplyDiff(*d, &prev, p)
				} else {
					applyErr = e.hw.Apply(*d, p)
				}
				if applyErr != nil {
					nextTargets[id] = true
					applyFailed = true
					failure := "应用失败：" + applyErr.Error()
					d.Status = failure
					d.Applied = nil
					delete(e.last, id)
					if headset {
						if errors.Is(applyErr, moondrop.ErrHeadsetOffline) {
							markOffline()
						} else {
							e.headsetProbeAt[id] = time.Now()
						}
					}
					if e.applyFailures[id] != failure {
						e.applyFailures[id] = failure
						e.event(d.Name + " · " + failure)
					}
				} else {
					e.last[id] = applyCache{want: p}
					readObserved(p)
					appliedNow = true
					d.Status = "已应用"
					delete(e.applyFailures, id)
					e.event(fmt.Sprintf("%s → %s · %s", d.Name, kind, settingsSummary(d.Brand, p)))
				}
			} else {
				d.Status = "已应用"
			}
		} else if auto && fgErr != nil {
			d.Status = "等待可识别的前台程序"
		}
		if d.Status == "离线" {
			continue
		}
		if !appliedNow && (freshObservation || (statusRefresh && reader != nil)) && !(headset && applyFailed) {
			actual, err := readSettings()
			if err != nil {
				if !headset || errors.Is(err, moondrop.ErrHeadsetOffline) {
					markOffline()
				} else {
					d.Applied = nil
					if observeOnly && auto && fgErr == nil {
						d.Status = "读取设置失败：" + err.Error()
					}
				}
			} else {
				if applyFailed {
					// Reading a responsive device does not resolve a failed write.
					confirmOnline(d, refresher != nil)
					d.Applied = &actual
					continue
				}
				readObserved(actual)
				if auto {
					if fgErr == nil {
						d.Status = "已应用"
					}
					cached, ok := e.last[id]
					if !ok && observeOnly && fgErr == nil {
						cached, ok = applyCache{want: p}, true
					}
					if ok {
						cached.driftProfile = ""
						if !matchesParameters(d.Brand, actual, cached.want) {
							cached.driftProfile = kind
						}
						e.last[id] = cached
					}
				}
			}
		}
		if identityAsleep(*d) {
			d.Status = "离线"
			if auto {
				nextTargets[id] = true
			}
		}
	}
	for id := range previous {
		if !present[id] {
			delete(e.last, id)
			delete(e.batteryAt, id)
			delete(e.recoveryLastNano, id)
			delete(e.headsetProbeAt, id)
			delete(e.applyFailures, id)
		}
	}
	e.state.Devices = devices
	rapooWatchBlocked := conflict["rapoo"] || !e.foregroundActive.Load()
	if e.reports != nil && (scanNow || rapooConflictChanged || e.reports.active == nil || e.reports.blocked != rapooWatchBlocked) {
		e.reports.reconcile(devices, present, rapooWatchBlocked)
	}
	e.recoveryTargets = nextTargets
	e.emptyFailedScan = discoverErr != nil && len(devices) == 0 && auto
	e.updateMouseRecoveryLocked()
	e.publishLocked()
	return true
}

// refreshHeadsetsPeriodic refreshes only MOONDROP headsets while Mouse Hub is
// in the foreground. It never runs Discover or touches any mouse device.
func (e *Engine) refreshHeadsetsPeriodic() bool {
	if !e.foregroundActive.Load() || !e.hasHeadset() {
		return false
	}
	refresher, ok := e.hw.(identityRefresher)
	if !ok {
		return false
	}
	conflict := e.conflicts()
	if !e.foregroundActive.Load() || conflict["moondrop"] {
		return false
	}
	type target struct {
		id  string
		dev Device
	}
	e.mu.Lock()
	var targets []target
	for i := range e.state.Devices {
		d := e.state.Devices[i]
		if d.Brand == "moondrop" {
			targets = append(targets, target{id: d.ID, dev: d})
		}
	}
	e.mu.Unlock()
	if len(targets) == 0 {
		return false
	}
	type result struct {
		id      string
		updated Device
	}
	results := make([]result, 0, len(targets))
	for _, tgt := range targets {
		if !e.foregroundActive.Load() {
			return false
		}
		probe := tgt.dev
		probe.Battery, probe.Charging, probe.Applied = nil, nil, nil
		results = append(results, result{id: tgt.id, updated: refresher.RefreshIdentity(probe)})
	}
	if !e.foregroundActive.Load() {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.foregroundActive.Load() || e.state.Conflicts["moondrop"] {
		return false
	}
	byID := make(map[string]Device, len(results))
	for _, r := range results {
		byID[r.id] = r.updated
	}
	auto := e.state.Config.AutoEnabled
	updatedAny := false
	needWake := false
	for i := range e.state.Devices {
		d := &e.state.Devices[i]
		if d.Brand != "moondrop" {
			continue
		}
		fresh, found := byID[d.ID]
		if !found {
			continue
		}
		old := *d
		updatedAny = true
		d.MousePID = fresh.MousePID
		d.MouseModel = fresh.MouseModel
		d.IdentityStatus = fresh.IdentityStatus
		d.IdentityCode = fresh.IdentityCode
		d.IdentitySource = fresh.IdentitySource
		d.Firmware = fresh.Firmware
		d.MicENCSupported = fresh.MicENCSupported
		d.MicGainSupported = fresh.MicGainSupported
		if headsetOffline(fresh) {
			e.headsetProbeAt[d.ID] = time.Now()
			e.markDeviceOffline(d)
			if auto {
				e.recoveryTargets[d.ID] = true
			}
			continue
		}
		d.Battery, d.Charging = fresh.Battery, fresh.Charging
		if fresh.Applied != nil {
			actual := *fresh.Applied
			confirmOnline(d, true)
			d.Applied = &actual
			if auto {
				if cached, ok := e.last[d.ID]; ok {
					cached.driftProfile = ""
					if !matchesParameters(d.Brand, actual, cached.want) {
						cached.driftProfile = d.Profile
					}
					e.last[d.ID] = cached
				}
			}
		} else {
			confirmOnline(d, true)
		}
		if headsetOffline(old) || (auto && e.recoveryTargets[d.ID]) {
			d.Status = "在线"
			e.headsetProbeAt[d.ID] = time.Now()
			needWake = true
		}
	}
	if !updatedAny {
		return false
	}
	e.updateMouseRecoveryLocked()
	e.publishLocked()
	if needWake {
		e.Wake()
	}
	return true
}

func headsetOffline(d Device) bool {
	return identityAsleep(d) || d.IdentityStatus == IdentityDisconnected
}

func (e *Engine) markDeviceOffline(d *Device) {
	d.Status = "离线"
	d.Applied = nil
	if d.MouseModel != "" {
		d.IdentityStatus = IdentityCached
	} else {
		d.IdentityStatus = IdentityUnavailable
	}
	delete(e.last, d.ID)
	if d.Brand == "moondrop" {
		d.Battery, d.Charging = nil, nil
		e.headsetProbeAt[d.ID] = time.Now()
	}
}

func (e *Engine) updateMouseRecoveryLocked() {
	pending := e.emptyFailedScan
	if !pending {
		for _, d := range e.state.Devices {
			if d.Brand != "moondrop" && e.recoveryTargets[d.ID] {
				pending = true
				break
			}
		}
	}
	e.recoveryPending.Store(pending)
}

func settingsSummary(brand string, p Parameters) string {
	if brand == "rapoo" {
		sleep := "休眠关闭"
		if p.Sleep != 0 {
			sleep = fmt.Sprintf("休眠 %d 分钟", p.Sleep/60)
		}
		parts := make([]string, 0, 3)
		if p.Poll != 0 {
			parts = append(parts, fmt.Sprintf("%d Hz", p.Poll))
		}
		if p.RapooOptical.Set && p.RapooOptical.KeyScanHz > 0 {
			parts = append(parts, fmt.Sprintf("扫描 %d Hz", p.RapooOptical.KeyScanHz))
		}
		parts = append(parts, sleep)
		return strings.Join(parts, " · ")
	}
	if brand != "moondrop" {
		return fmt.Sprintf("%d Hz", p.Poll)
	}
	enc, gain := "降噪关", "增益关"
	if p.MicENC {
		enc = "降噪开"
	}
	if p.MicGainEnabled {
		gain = fmt.Sprintf("增益 +%d dB", p.MicGain)
	}
	return enc + " · " + gain
}

func (e *Engine) ApplyManual(id, kind string) error {
	e.io.Lock()
	defer e.io.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range e.state.Devices {
		d := &e.state.Devices[i]
		if d.ID != id {
			continue
		}
		if e.conflicts()[d.Brand] {
			if d.Brand == "endgame" {
				return fmt.Errorf("请先退出 OP1w 4K v2 官方配置工具")
			}
			if d.Brand == "rapoo" {
				return fmt.Errorf("请先退出雷柏 A HUB 或 RAPOO AHUB 2.0")
			}
			return fmt.Errorf("请先退出旧版 %s AutoSwitch", d.Brand)
		}
		if _, ok := e.state.Config.Find(kind); !ok {
			return fmt.Errorf("配置不存在")
		}
		if e.state.Config.AutoEnabled {
			return fmt.Errorf("请先在我的配置中暂停自动切换")
		}
		defer e.publishLocked()
		if d.Brand == "rapoo" && e.state.Config.needsRapooDefaults(*d) {
			if _, err := e.initializeRapooProfiles(*d); err != nil {
				return fmt.Errorf("等待读取初始设置：%w", err)
			}
		}
		p, _ := e.state.Config.Find(kind)
		params := effectiveParameters(e.state.Config, *d, p.ForDevice(*d))
		if err := e.hw.Apply(*d, params); err != nil {
			delete(e.recoveryTargets, id)
			delete(e.recoveryLastNano, id)
			e.updateMouseRecoveryLocked()
			delete(e.last, id)
			d.Applied = nil
			d.Status = "应用失败：" + err.Error()
			if d.Brand == "moondrop" && errors.Is(err, moondrop.ErrHeadsetOffline) {
				e.markDeviceOffline(d)
			}
			return err
		}
		e.writes.Add(1)
		e.last[id] = applyCache{want: params}
		_, canRefresh := e.hw.(identityRefresher)
		confirmOnline(d, canRefresh)
		delete(e.applyFailures, id)
		d.Applied = &params
		d.Status = "手动应用成功"
		d.Profile = kind
		delete(e.recoveryTargets, id)
		delete(e.recoveryRequested, id)
		delete(e.recoveryLastNano, id)
		e.updateMouseRecoveryLocked()
		e.event(d.Name + " · 手动应用成功")
		return nil
	}
	return fmt.Errorf("设备已断开，请刷新后重试")
}
