package hub

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mousehub/internal/moondrop"
	"mousehub/internal/platform"
	"mousehub/internal/rapoo"
)

type Event struct {
	deviceID, outcome string
	Time              string `json:"time"`
	Message           string `json:"message"`
}
type State struct {
	ConfigRevision uint64          `json:"configRevision"`
	Config         Config          `json:"config"`
	Devices        []Device        `json:"devices"`
	Foreground     string          `json:"foreground"`
	RefreshingID   string          `json:"refreshingID,omitempty"`
	Conflicts      map[string]bool `json:"conflicts"`
	Events         []Event         `json:"events"`
	Error          string          `json:"error"`
	CaptureUntil   int64           `json:"captureUntil"`
}
type Engine struct {
	mu                        sync.Mutex // Protects working state and the recovery queue.
	io                        sync.Mutex // Serializes hardware and config operations.
	path                      string
	state                     State
	published                 atomic.Pointer[State] // Immutable, independent of mu and io.
	publishedConfigRevision   uint64
	publishedConfig           Config
	hw                        Hardware
	foreground                func() (string, error)
	conflicts                 func() map[string]bool
	wake                      chan struct{}
	visible, foregroundActive bool          // guarded by mu
	activation                atomic.Uint64 // odd iff visible and foreground, even while inactive
	refreshGeneration         uint64
	selectedDevice            string // guarded by mu, does not schedule work
	foregroundEvent           atomic.Uint64
	visibilityChanged         chan struct{}
	changed                   func()
	// An empty profile means no foreground capture is armed; guarded by mu.
	captureProfile  string
	captureRevision uint64
	engineApplyCache
	engineRecovery
	engineDiscovery
	engineMetrics
}

type engineApplyCache struct {
	last           map[string]applyCache
	applyFailures  map[string]string
	configChanged  bool
	batteryAt      map[string]time.Time
	headsetProbeAt map[string]time.Time
}

type engineRecovery struct {
	recoveryPending    atomic.Bool
	recoveryTargets    map[string]bool
	recoveryRequested  map[string]bool
	recoveryLastNano   map[string]int64
	emptyFailedScan    bool
	recoveryGeneration atomic.Uint64
}

type engineDiscovery struct {
	scanRequested atomic.Bool
	sessionSeq    uint64
	sessions      map[string]deviceSession
	reports       *batteryReports // Only while Run is active; guarded by mu.
	hasScanned    bool            // Guarded by io.
	cachedError   error
}

type engineMetrics struct {
	scans               atomic.Uint64
	writes              atomic.Uint64
	attempts, successes atomic.Uint64
	queries             atomic.Uint64
}

type applyCache struct {
	want       Parameters
	generation uint64
	activeBank *byte // nil without a Rapoo layout observation. Bank zero is valid.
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

type rapooBankReader interface {
	ReadRapooSettings(Device, bool) (Parameters, byte, error)
}

type rapooApplier interface {
	ApplyRapoo(Device, *rapoo.Baseline, Parameters) (byte, error)
}

func requiresScanTransition(d Device, p Parameters) bool {
	return d.Brand == "rapoo" && p.RapooOptical.Set && p.RapooOptical.KeyScanHz > 1000
}

func (w *engineWork) apply(d Device, p Parameters, allowDiff bool) (applyCache, error) {
	w.engine.attempts.Add(1)
	next, err := w.applySettings(d, p, allowDiff)
	if err == nil {
		w.engine.successes.Add(1)
	}
	return next, err
}

func (w *engineWork) applySettings(d Device, p Parameters, allowDiff bool) (applyCache, error) {
	session := w.sessions[d.ID]
	next := applyCache{want: p, generation: session.generation}
	hw, ok := w.engine.hw.(rapooApplier)
	if d.Brand != "rapoo" || !ok {
		return next, w.engine.hw.Apply(d, p)
	}
	var prev *rapoo.Baseline
	c := w.last[d.ID]
	if allowDiff && !session.retired && c.generation == session.generation && c.activeBank != nil && c.driftProfile == "" {
		prev = &rapoo.Baseline{ActiveBank: *c.activeBank, Settings: rapooSettings(c.want)}
	}
	slot, err := hw.ApplyRapoo(d, prev, p)
	next.activeBank = &slot
	return next, err
}

type Counters struct {
	// Writes preserves legacy automatic-attempt and manual-success accounting.
	DeviceScans, Writes, BatteryQueries            uint64
	ApplyAttempts, ApplySuccesses, HIDTransactions uint64
}

func (e *Engine) Counters() Counters {
	c := Counters{DeviceScans: e.scans.Load(), Writes: e.writes.Load(), BatteryQueries: e.queries.Load(),
		ApplySuccesses: e.successes.Load(), ApplyAttempts: e.attempts.Load()}
	if h, ok := e.hw.(interface{ HIDTransactions() uint64 }); ok {
		c.HIDTransactions = h.HIDTransactions()
	}
	return c
}

// NeedsRecovery reports whether the UI should listen for raw mouse input.
// Wireless headsets recover on engine events, not mouse activity.
func (e *Engine) NeedsRecovery() bool { return e.recoveryPending.Load() }

const (
	RecoveryActivityCooldown = 2 * time.Second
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

// RecoveryGeneration invalidates both positive and negative Raw Input matches.
func (e *Engine) RecoveryGeneration() uint64 { return e.recoveryGeneration.Load() }

// ResolveRecovery runs path and product matching once per handle and generation.
// An empty ID with a positive match denotes recovery after an empty failed scan.
func (e *Engine) ResolveRecovery(path, containerID string) (string, bool) {
	if path == "" || !e.NeedsRecovery() {
		return "", false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	id := e.recoveryDevice(path, containerID)
	return id, id != "" || e.emptyFailedScan
}

// NotifyMouseActivity queues one retry for the matching physical device.
func (e *Engine) NotifyMouseActivity(path, containerID string) bool {
	if path == "" || !e.NeedsRecovery() {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.queueRecoveryLocked(e.recoveryDevice(path, containerID))
}

func (e *Engine) NotifyRecovery(id string, generation uint64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return generation == e.RecoveryGeneration() && e.queueRecoveryLocked(id)
}

func (e *Engine) queueRecoveryLocked(id string) bool {
	if !e.NeedsRecovery() ||
		(id == "" && !e.emptyFailedScan) || (id != "" && !e.recoveryTargets[id]) || e.recoveryRequested[id] {
		return false
	}
	now := time.Now().UnixNano()
	if last := e.recoveryLastNano[id]; last != 0 && now-last < RecoveryActivityCooldown.Nanoseconds() {
		return false
	}
	e.recoveryLastNano[id] = now
	if id == "" {
		e.scanRequested.Store(true)
	} else {
		if e.recoveryRequested == nil {
			e.recoveryRequested = map[string]bool{}
		}
		e.recoveryRequested[id] = true
	}
	e.Wake()
	return true
}

// SetNotify is set before Run starts. Run calls fn after publishing each step.
// The callback should return quickly (for example, by posting a message).
func (e *Engine) SetNotify(fn func()) { e.changed = fn }

func (e *Engine) SetSelectedDevice(id string) {
	e.mu.Lock()
	e.selectedDevice = id
	e.mu.Unlock()
}

func (e *Engine) SetVisible(v bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.visible = v
	if !v {
		e.setForegroundLocked(false)
	}
}

func (e *Engine) SetForeground(fg bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.setForegroundLocked(fg && e.visible)
}

func (e *Engine) setForegroundLocked(active bool) {
	if e.foregroundActive == active {
		return
	}
	e.foregroundActive = active
	gen := e.activation.Add(1)
	if active {
		// show and WM_ACTIVATEAPP can describe the very same activation.
		e.refreshGeneration = gen
		e.Wake()
	} else {
		e.refreshGeneration = 0
		if e.published.Load().RefreshingID != "" {
			e.publishLocked()
		}
		if e.reports != nil {
			e.reports.stopAll()
		}
	}
	select {
	case e.visibilityChanged <- struct{}{}:
	default:
	}
}

func (e *Engine) eligible(gen uint64) bool {
	return gen&1 != 0 && e.activation.Load() == gen
}

// RefreshDevices updates observed state in this activation only.
func (e *Engine) RefreshDevices() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if gen := e.activation.Load(); e.eligible(gen) {
		e.refreshGeneration = gen
		e.Wake()
	}
}

func (e *Engine) DevicesChanged() {
	e.recoveryGeneration.Add(1)
	e.scanRequested.Store(true)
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
			last: map[string]applyCache{}, applyFailures: map[string]string{}, batteryAt: map[string]time.Time{}, headsetProbeAt: map[string]time.Time{},
		},
		engineRecovery: engineRecovery{
			recoveryTargets:  map[string]bool{},
			recoveryLastNano: map[string]int64{},
		},
		engineDiscovery:   engineDiscovery{sessions: map[string]deviceSession{}},
		wake:              make(chan struct{}, 1),
		visibilityChanged: make(chan struct{}, 1),
		state:             State{ConfigRevision: 1, Config: c, Devices: []Device{}, Events: []Event{}, Conflicts: map[string]bool{}},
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
	if e.publishedConfigRevision != e.state.ConfigRevision {
		e.publishedConfig = Clone(e.state.Config)
		e.publishedConfigRevision = e.state.ConfigRevision
	}
	s := cloneStateWithConfig(e.state, e.publishedConfig)
	e.published.Store(&s)
}

func cloneState(s State) State {
	return cloneStateWithConfig(s, Clone(s.Config))
}

func cloneStateWithConfig(s State, config Config) State {
	s.Config = config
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
	e.recordEvent("", "", s)
}

func (e *Engine) recordEvent(id, outcome, s string) {
	e.state.Events = append([]Event{{Time: time.Now().Format("15:04:05"), Message: s, deviceID: id, outcome: outcome}}, e.state.Events...)
	if len(e.state.Events) > 80 {
		e.state.Events = e.state.Events[:80]
	}
}
func (e *Engine) Wake() {
	if e.activation.Load()&1 != 0 {
		e.foregroundEvent.Add(1)
	}
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// Update is for callers with a current configuration. Long-lived drafts use
// UpdateIfRevision with the immutable snapshot they were cloned from.
func (e *Engine) Update(c Config) error {
	return e.updateConfig(c, nil, false)
}

func (e *Engine) UpdateIfRevision(base State, c Config) error {
	return e.updateConfig(c, &base, false)
}

// ReplaceConfig deliberately replaces all settings, preserving the previous
// on-disk configuration for recovery.
func (e *Engine) ReplaceConfig(c Config) error {
	plan, err := PlanImport(e.Snapshot(), c, ImportOptions{Mode: ImportReplace})
	if err != nil {
		return err
	}
	return e.CommitImport(plan, false)
}

func (e *Engine) updateConfig(c Config, base *State, backup bool) error {
	c = Clone(c)
	if err := c.Validate(); err != nil {
		return err
	}
	e.io.Lock()
	defer e.io.Unlock()
	e.mu.Lock()
	current, revision := e.state.Config, e.state.ConfigRevision // io excludes writers.
	e.mu.Unlock()
	if base != nil && base.ConfigRevision != revision {
		// An import must commit precisely the previewed result. Never rebase it.
		if backup || base.ConfigRevision == 0 || base.ConfigRevision > revision {
			return ErrConfigConflict
		}
		var err error
		c, err = mergeConfig(base.Config, current, c)
		if err != nil {
			return err
		}
	} else if base == nil && !backup {
		carryRapooDefaults(c, current)
	}
	if backup {
		if err := backupConfig(e.path); err != nil {
			return err
		}
	}
	if err := SaveConfig(e.path, c); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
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
	e.state.ConfigRevision++
	e.invalidateDrift()
	e.configChanged = true
	e.event("配置已保存")
	e.publishLocked()
	e.Wake()
	return nil
}

func (e *engineApplyCache) invalidateDrift() {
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
	e.captureRevision++
	e.captureProfile = profileID
	e.state.CaptureUntil = time.Now().Add(5 * time.Second).UnixMilli()
	e.publishLocked()
	e.Wake()
	return nil
}
func (e *Engine) CancelCapture() {
	e.mu.Lock()
	e.captureRevision++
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
	var timerGeneration uint64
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
	doStep, periodic := true, uint64(0)
	for ctx.Err() == nil {
		if doStep && e.stepContext(ctx, false, periodic) {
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
		if gen := e.activation.Load(); !e.eligible(gen) || !e.hasHeadset() {
			stopRefresh()
		} else if refreshTimer == nil || gen != timerGeneration {
			stopRefresh()
			timerGeneration = gen
			refreshTimer = time.NewTimer(refreshInterval)
			refresh = refreshTimer.C
		}
		doStep, periodic = true, 0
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
			doStep = false
		case <-refresh:
			stopRefresh()
			periodic = timerGeneration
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
	var timer uint64
	if periodic {
		timer = e.activation.Load()
		if !e.eligible(timer) {
			return false
		}
	}
	return e.stepContext(context.Background(), force, timer)
}

func (e *Engine) stepContext(ctx context.Context, force bool, timer uint64) bool {
	e.io.Lock()
	defer e.io.Unlock()
	if ctx.Err() != nil {
		return false
	}
	var preflightProc string
	var preflightErr error
	var preflightConflict map[string]bool
	preflight := false
	if !force && timer == 0 {
		e.mu.Lock()
		idle := e.captureProfile == "" && e.hasScanned && e.refreshGeneration == 0 && !e.scanRequested.Load() && len(e.recoveryRequested) == 0 && len(e.recoveryTargets) == 0 && !e.configChanged
		oldProc := e.state.Foreground
		oldConflicts := e.state.Conflicts
		e.mu.Unlock()
		if idle {
			preflightProc, preflightErr = e.foreground()
			preflightConflict = e.conflicts()
			e.mu.Lock()
			unchanged := e.captureProfile == "" && preflightErr == nil && preflightProc == oldProc && maps.Equal(preflightConflict, oldConflicts) &&
				e.hasScanned && e.refreshGeneration == 0 && !e.scanRequested.Load() && len(e.recoveryRequested) == 0 && len(e.recoveryTargets) == 0 && !e.configChanged
			e.mu.Unlock()
			if unchanged {
				return true
			}
			preflight = true
		}
	}

	e.mu.Lock()
	if timer != 0 {
		if !e.eligible(timer) || !e.hasHeadset() {
			e.mu.Unlock()
			return false
		}
		if e.hasScanned && !force && !e.scanRequested.Load() && e.refreshGeneration == 0 {
			w := e.snapshotLocked()
			e.mu.Unlock()
			return w.refreshHeadsetsPeriodic(ctx)
		}
	}
	w := e.snapshotLocked()
	requested := e.scanRequested.Swap(false)
	selected := e.selectedDevice
	refresh := e.refreshGeneration
	e.refreshGeneration = 0
	retries := e.recoveryRequested
	e.recoveryRequested = nil
	e.mu.Unlock()

	conflict := preflightConflict
	if !preflight {
		conflict = e.conflicts()
	}
	for brand, blocked := range w.state.Conflicts {
		if blocked && !conflict[brand] && brand != "moondrop" {
			requested = true
		}
	}
	firstScan := !e.hasScanned
	required := force || firstScan || requested
	statusRefresh := refresh == w.activation && w.active()
	scanNow := required || statusRefresh
	discovery, deferred := e.hw.(foregroundDiscovery)
	observing := func() bool { return ctx.Err() == nil && w.observing() }
	if d := w.state.device(selected); statusRefresh && d != nil && !conflict[d.Brand] {
		w.publishProgress(nil, selected)
	}
	var scanned []Device
	if scanNow && ctx.Err() == nil {
		var err error
		if deferred {
			scanned, err = discovery.discoverForEngine(conflict, observing, required)
		} else {
			scanned, err = e.hw.Discover(conflict)
		}
		e.scans.Add(1)
		if required || observing() {
			e.cachedError, e.hasScanned = err, true
		} else {
			scanNow = false
		}
	}
	if ctx.Err() != nil {
		return false
	}
	if !scanNow && len(retries) > 0 {
		e.cachedError = nil
	}
	previousDevices := w.state.Devices
	devices, discoverErr := scanned, e.cachedError
	if !scanNow {
		devices = append([]Device(nil), previousDevices...)
	}
	// Sample after discovery. A capture deadline can pass while HID is busy.
	proc, fgErr := preflightProc, preflightErr
	if !preflight || scanNow || w.state.CaptureUntil != 0 {
		proc, fgErr = e.foreground()
	}
	w.state.Foreground, w.state.Conflicts = proc, conflict
	w.state.Error = ""
	if discoverErr != nil {
		w.state.Error = "设备扫描未完成"
	}
	w.finishCapture(proc, fgErr)
	statusRefresh = statusRefresh && observing()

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
	nextTargets := make(map[string]bool, len(w.recoveryTargets))
	auto := w.state.Config.AutoEnabled
	// A read-only source can show the resolved target and actual settings
	// without attempting to push that target on every automatic switch.
	source, ok := e.hw.(interface{ ReadOnly() bool })
	readOnly := ok && source.ReadOnly()
	reader, _ := e.hw.(settingsReader)
	optReader, _ := e.hw.(opticalSettingsReader)
	bankReader, _ := e.hw.(rapooBankReader)
	refresher, _ := e.hw.(identityRefresher)
	configChanged := w.configChanged
	w.configChanged = false

	first := 0
	if statusRefresh {
		for i := range devices {
			if devices[i].ID == selected {
				first = i
				break
			}
		}
	}
	var completed *Device
	for step := range devices {
		i := step
		if step == 0 {
			i = first
		} else if step <= first {
			i--
		}
		if ctx.Err() != nil {
			return false
		}
		d := &devices[i]
		id := d.ID
		if !w.current(id) {
			continue
		}
		old, hadOld := previous[id]
		// With no selection yet, publish the first inventory as one complete
		// topology, including the battery listener registrations.
		if statusRefresh && selected != "" && observing() {
			pending := id
			if conflict[d.Brand] {
				pending = ""
			}
			w.publishProgress(completed, pending)
			completed = d
		}
		if scanNow && !required && !observing() && !configChanged && !retries[id] && hadOld {
			// A new activation or process event owns the remaining probes.
			*d = old
			if w.recoveryTargets[id] {
				nextTargets[id] = true
			}
			continue
		}
		// Receivers retained after a partial scan carry no new observations.
		inspected := scanNow && i < len(scanned)
		if deferred && inspected {
			switch {
			case !required && !observing():
				inspected = false
				if hadOld {
					*d = old
				} else {
					d.IdentityStatus = IdentityUnavailable
				}
			case d.Brand == "moondrop" && !conflict[d.Brand]:
				*d = discovery.observeHeadset(*d, observing)
			default:
				*d = inspectDevice(*d, false, conflict)
			}
		}
		if hadOld && (!strings.EqualFold(old.path, d.path) || old.containerID() != d.containerID()) {
			_, confirmed := w.last[id]
			w.sessions[id] = deviceSession{recheck: confirmed}
			w.forget(id)
			old, hadOld = Device{}, false
		}
		activity := retries[id] && w.recoveryTargets[id]
		headset := d.Brand == "moondrop"
		if !headset && activity && auto && !conflict[d.Brand] && d.IdentityStatus != IdentityCurrent && refresher != nil {
			*d = refresher.RefreshIdentity(*d)
		}
		if headset && !scanNow && !conflict[d.Brand] && refresher != nil &&
			(identityOffline(*d) || (auto && w.recoveryTargets[id])) && time.Since(w.headsetProbeAt[id]) >= headsetRecoveryCooldown {
			probe := *d
			probe.Battery, probe.Charging, probe.Applied = nil, nil, nil
			*d = w.refreshHeadset(refresher, probe)
			w.headsetProbeAt[id] = time.Now()
			inspected = true
		} else if headset && inspected && identityOffline(*d) {
			// Discover has already tried this receiver; an immediately queued
			// foreground event must not probe it again.
			w.headsetProbeAt[id] = time.Now()
		}
		headsetOnline := headset && inspected && !identityOffline(*d)
		headsetRecovered := headsetOnline && hadOld && identityOffline(old)
		headsetBecameAvailable := headsetOnline && (!hadOld || headsetRecovered || w.recoveryTargets[id])
		if mergeMouseIdentity(d, old) {
			// A different mouse on the same receiver needs independent readback.
			w.forget(id)
			delete(w.sessions, id)
			old, hadOld = Device{}, false
		}
		// Foreground eligibility gates I/O. A completed inspection remains
		// authoritative even if the window has since lost focus.
		if headsetOnline && d.linkOnly {
			d.Firmware, d.MicENCSupported, d.MicGainSupported = old.Firmware, old.MicENCSupported, old.MicGainSupported
		}
		// Mouse settings and battery are independent, including on Endgame.
		// A full headset inspection can legitimately report no battery.
		batteryObserved := inspected && d.Battery != nil
		if headset && identityOffline(*d) {
			d.Battery, d.Charging, old.Applied = nil, nil, nil
		} else if conflict[d.Brand] || (headset && d.linkOnly) || (!headset && !batteryObserved) {
			d.Battery, d.Charging = old.Battery, old.Charging
		}
		var observed *Parameters
		if inspected {
			observed = d.Applied
			if d.observationValid {
				observed = &d.observation
			}
		}
		d.observationValid = false
		d.Applied = old.Applied
		d.lastResult = old.lastResult
		if !auto {
			d.manualTarget = old.manualTarget
		} else {
			d.manualTarget = ""
		}
		d.Profile, d.ResolvedProfile = "", ""
		if old.Applied != nil {
			d.Profile = old.Profile
		}
		if conflict[d.Brand] {
			d.Status = "其他配置工具正在运行，已暂停设备通信"
			delete(w.last, id)
			delete(w.batteryAt, id)
			if headset && w.recoveryTargets[id] {
				nextTargets[id] = true
			}
			continue
		}
		if d.IdentityStatus == IdentityInvalid {
			d.Status, d.Applied, d.Profile = d.IdentitySource, nil, ""
			delete(w.last, id)
			continue
		}
		if identityOffline(*d) {
			d.Status = "离线"
			d.Applied, d.Profile = nil, ""
			delete(w.last, id)
			if auto {
				nextTargets[id] = true
			}
			continue
		}
		p, kind := w.state.Config.Resolve(*d, proc)
		p = effectiveParameters(w.state.Config, *d, p)
		if fgErr != nil && hadOld {
			kind = old.ResolvedProfile
		}
		d.ResolvedProfile = kind
		if auto && w.recoveryTargets[id] && !scanNow && !activity && !headsetBecameAvailable &&
			(!headset || (!configChanged && old.ResolvedProfile == kind)) {
			d.Status = old.Status
			nextTargets[id] = true
			continue
		}
		d.Status = "自动切换已暂停"
		markOffline := func() {
			w.markDeviceOffline(d)
			if auto {
				nextTargets[id] = true
			}
		}
		readObserved := func(actual Parameters) {
			d.lastResult = "已读回设置"
			d.Applied = &actual
			if d.Profile != "" {
				profile, ok := w.state.Config.Find(d.Profile)
				if !ok || !matchesParameters(d.Brand, actual, effectiveParameters(w.state.Config, *d, profile.ForDevice(*d))) {
					d.Profile = ""
				}
			}
			delete(nextTargets, id)
		}
		var observedBank *byte
		readSettings := func() (Parameters, error) {
			if observed != nil {
				actual := *observed
				observed = nil
				return actual, nil
			}
			actual, bank, err := w.readSettings(*d)
			observedBank = bank
			return actual, err
		}
		readFailed := func(err error) {
			d.lastResult = "读取失败"
			if !retryableHardwareError(err) || (headset && !errors.Is(err, moondrop.ErrHeadsetOffline)) {
				d.Applied, d.Profile = nil, ""
				d.Status = "读取设置失败：" + err.Error()
				// A failed optional observation must not force a write on the
				// next unrelated wake, or authorize a diff from uncertain data.
				if cached, ok := w.last[id]; ok {
					cached.driftProfile = kind
					w.last[id] = cached
				}
				return
			}
			markOffline()
		}
		session := w.sessions[id]
		if cached, ok := w.last[id]; ok && cached.generation != session.generation {
			delete(w.last, id)
		}
		recheck := session.recheck && auto && fgErr == nil
		if recheck {
			session.recheck = false
			w.sessions[id] = session
			// Only a fresh observation of this session may avoid a full apply.
			if (observed != nil || reader != nil || (d.Brand == "rapoo" && (bankReader != nil || optReader != nil))) && w.current(id) {
				actual, err := readSettings()
				if err != nil {
					if !headset || !retryableHardwareError(err) || errors.Is(err, moondrop.ErrHeadsetOffline) {
						readFailed(err)
						continue
					}
				} else {
					readObserved(actual)
					// A reset can clamp the live scan rate to 1 kHz without
					// changing the stored byte. Only full apply can re-arm it.
					if matchesParameters(d.Brand, actual, p) && !requiresScanTransition(*d, p) {
						w.last[id] = applyCache{want: p, generation: session.generation, activeBank: observedBank}
						headsetBecameAvailable = false
					}
				}
			}
		}
		pollBattery := false
		if observing() {
			pollBattery = headsetRecovered && d.Battery == nil
			if !headset && !batteryObserved && (scanNow || activity) {
				pollBattery = statusRefresh || activity || time.Since(w.batteryAt[id]) >= time.Minute
			}
		}
		if pollBattery && w.current(id) && observing() {
			if battery, charging := e.hw.Battery(*d); battery != nil && observing() {
				d.Battery, d.Charging = battery, charging
			}
			e.queries.Add(1)
			if observing() {
				w.batteryAt[id] = time.Now()
			}
		}
		if !w.current(id) {
			continue
		}
		initialized := false
		if d.Brand == "rapoo" && w.state.Config.needsRapooDefaults(*d) {
			if !scanNow && !activity && !configChanged {
				d.Status = old.Status
				continue
			}
			actual, err := w.initializeRapooProfiles(*d)
			if err != nil {
				d.lastResult = "读取失败"
				d.Status = "等待读取初始设置：" + err.Error()
				if auto && retryableHardwareError(err) {
					nextTargets[id] = true
				}
				continue
			}
			initialized = true
			readObserved(actual)
			observed = nil
			p, _ = w.state.Config.Resolve(*d, proc)
			p = effectiveParameters(w.state.Config, *d, p)
		}
		if readOnly {
			if observed != nil {
				d.Applied = observed
			}
			if d.Applied != nil {
				w.recordObservation(d, observedBank)
				if !hadOld {
					w.deviceEvent(id, d.lastResult, d.Name+" · "+d.lastResult)
				}
			}
			continue
		}
		// A refresh alone observes. A simultaneous configuration, foreground,
		// or reconnect event may still require an automatic write.
		observeOnly := statusRefresh && !recheck && !initialized && (reader != nil || observed != nil) && !activity && !headsetBecameAvailable &&
			!requested && !force && !firstScan && !configChanged && (!hadOld || old.ResolvedProfile == kind || fgErr != nil)
		appliedNow := false
		applyFailed := false
		if ctx.Err() != nil {
			return false
		}
		if !w.current(id) {
			continue
		}
		if auto && fgErr == nil && !observeOnly {
			cached, ok := w.last[id]
			if activity || headsetBecameAvailable || !ok || !sameParameters(d.Brand, cached.want, p) || (cached.driftProfile != "" && cached.driftProfile != kind) {
				e.writes.Add(1)
				confirmed, applyErr := w.apply(*d, p, ok && !activity && !headsetBecameAvailable && !initialized && !force)
				if applyErr != nil {
					if retryableHardwareError(applyErr) {
						nextTargets[id] = true
					}
					applyFailed = true
					observed = nil // Pre-write settings cannot confirm a failed write.
					d.lastResult = applyFailureResult(applyErr)
					failure := "应用失败：" + applyErr.Error()
					d.Status = failure
					d.Applied, d.Profile = nil, ""
					delete(w.last, id)
					if headset {
						if errors.Is(applyErr, moondrop.ErrHeadsetOffline) {
							markOffline()
						} else {
							w.headsetProbeAt[id] = time.Now()
						}
					}
					if w.applyFailures[id] != failure {
						w.applyFailures[id] = failure
						w.deviceEvent(id, d.lastResult, d.Name+" · "+d.lastResult)
					}
				} else {
					w.last[id] = confirmed
					readObserved(p)
					appliedNow = true
					d.Profile = kind
					d.Status = "已应用"
					delete(w.applyFailures, id)
					d.lastResult = "应用成功"
					w.deviceEvent(id, d.lastResult, fmt.Sprintf("%s → %s · %s", d.Name, kind, settingsSummary(d.Brand, p)))
				}
			} else if cached.driftProfile == "" {
				d.Profile = kind
				d.Status = "已应用"
			} else {
				d.Status = "设备设置与配置不同"
			}
		} else if auto && fgErr != nil {
			d.Status = "等待可识别的前台程序"
		}
		if d.Status == "离线" {
			continue
		}
		// Consume inline settings even on a background scan. Any additional
		// settings I/O still belongs to the current foreground activation.
		inline := observed != nil
		if !appliedNow && (inline || (statusRefresh && reader != nil && !initialized && !recheck && observing())) &&
			(!applyFailed || (!headset && nextTargets[id])) && w.current(id) {
			actual, err := readSettings()
			if !inline && !observing() {
				continue
			}
			if err != nil {
				readFailed(err)
			} else {
				if applyFailed {
					// Reading a responsive device does not resolve a failed write.
					d.Applied = &actual
					continue
				}
				readObserved(actual)
				if auto {
					if fgErr == nil {
						if matchesParameters(d.Brand, actual, p) {
							d.Profile, d.Status = kind, "已应用"
						} else {
							d.Profile, d.Status = "", "设备设置与配置不同"
						}
					}
					w.observeCache(d, p, kind, observedBank, observeOnly && fgErr == nil)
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
	w.state.Devices, w.recoveryTargets = devices, nextTargets
	e.mu.Lock()
	w.commitLocked(scanNow, discoverErr)
	e.mu.Unlock()
	return true
}

// refreshHeadsetsPeriodic refreshes only MOONDROP headsets while Mouse Hub is
// in the foreground. It never runs Discover or touches any mouse device.
func (w *engineWork) refreshHeadsetsPeriodic(ctx context.Context) bool {
	e := w.engine
	refresher, ok := e.hw.(identityRefresher)
	if !ok || !w.observing() || w.state.Conflicts["moondrop"] || e.conflicts()["moondrop"] {
		return false
	}
	auto := w.state.Config.AutoEnabled
	updatedAny, needWake := false, false
	for i := range w.state.Devices {
		d := &w.state.Devices[i]
		if d.Brand != "moondrop" || !w.current(d.ID) {
			continue
		}
		if ctx.Err() != nil || !w.observing() {
			return false
		}
		probe := *d
		probe.Battery, probe.Charging, probe.Applied = nil, nil, nil
		fresh := w.refreshHeadset(refresher, probe)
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
		if fresh.IdentityStatus == IdentityInvalid {
			d.Status, d.Applied, d.Profile = fresh.IdentitySource, nil, ""
			delete(w.last, d.ID)
			delete(w.recoveryTargets, d.ID)
			continue
		}
		if identityOffline(fresh) {
			w.headsetProbeAt[d.ID] = time.Now()
			w.markDeviceOffline(d)
			if auto {
				w.recoveryTargets[d.ID] = true
			}
			continue
		}
		d.Battery, d.Charging = fresh.Battery, fresh.Charging
		if fresh.Applied != nil {
			d.lastResult = "已读回设置"
			actual := *fresh.Applied
			d.Applied = &actual
			if auto {
				if cached, ok := w.last[d.ID]; ok {
					cached.driftProfile = ""
					if !matchesParameters(d.Brand, actual, cached.want) {
						cached.driftProfile = d.ResolvedProfile
					}
					w.last[d.ID] = cached
				}
			}
		}
		if identityOffline(old) || (auto && w.recoveryTargets[d.ID]) {
			d.Status = "在线"
			w.headsetProbeAt[d.ID] = time.Now()
			delete(w.recoveryTargets, d.ID)
			needWake = true
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !updatedAny || !w.observing() || ctx.Err() != nil || e.sessionSeq != w.revision {
		return false
	}
	w.commitLocked(false, e.cachedError)
	if needWake {
		e.Wake()
	}
	return true
}

func (w *engineApplyCache) markDeviceOffline(d *Device) {
	d.Status = "离线"
	d.Applied, d.Profile = nil, ""
	if d.MouseModel != "" {
		d.IdentityStatus = IdentityCached
	} else {
		d.IdentityStatus = IdentityUnavailable
	}
	delete(w.last, d.ID)
	if d.Brand == "moondrop" {
		d.Battery, d.Charging = nil, nil
		w.headsetProbeAt[d.ID] = time.Now()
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

func (s *State) device(id string) *Device {
	for i := range s.Devices {
		if s.Devices[i].ID == id {
			return &s.Devices[i]
		}
	}
	return nil
}

func (e *Engine) ApplyManual(id, kind string) error {
	return e.applyProfile(id, kind, false)
}

// Reapply uses only committed configuration and never changes the automatic
// switching policy. A queued click cannot outlive the foreground activation.
func (e *Engine) Reapply(id string) error {
	return e.applyProfile(id, "", true)
}

func (e *Engine) applyProfile(id, kind string, resolved bool) error {
	gen := e.activation.Load()
	e.io.Lock()
	defer e.io.Unlock()
	e.mu.Lock()
	w := e.snapshotLocked()
	e.mu.Unlock()
	d := w.state.device(id)
	if d == nil {
		return errSessionChanged
	}
	if resolved {
		if !e.eligible(gen) || !d.HasObservation() {
			return fmt.Errorf("请在前台刷新设备后重试")
		}
		_, kind = w.state.Config.Target(*d, w.state.Foreground)
	}
	if d.IdentityStatus == IdentityInvalid {
		return platform.HIDProtocol.Errorf("%s", d.IdentitySource)
	}
	if identityOffline(*d) {
		return platform.HIDTransport.Errorf("设备离线，无法应用配置")
	}
	if e.conflicts()[d.Brand] {
		switch d.Brand {
		case "endgame":
			return platform.HIDConflict.Errorf("请先退出 OP1w 4K v2 官方配置工具")
		case "rapoo":
			return platform.HIDConflict.Errorf("请先退出雷柏 A HUB 或 RAPOO AHUB 2.0")
		default:
			return platform.HIDConflict.Errorf("请先退出旧版 %s AutoSwitch", d.Brand)
		}
	}
	if _, ok := w.state.Config.Find(kind); !ok {
		return fmt.Errorf("配置不存在")
	}
	if !resolved && w.state.Config.AutoEnabled {
		return fmt.Errorf("请先在我的配置中暂停自动切换")
	}
	if !w.current(id) {
		return errSessionChanged
	}
	if d.Brand == "rapoo" && w.state.Config.needsRapooDefaults(*d) {
		if _, err := w.initializeRapooProfiles(*d); err != nil {
			return fmt.Errorf("等待读取初始设置：%w", err)
		}
	}
	p, _ := w.state.Config.Find(kind)
	params := effectiveParameters(w.state.Config, *d, p.ForDevice(*d))
	if resolved && (!e.eligible(gen) || !w.observing()) {
		return fmt.Errorf("前台程序已变化，请重试")
	}
	err := errSessionChanged
	var confirmed applyCache
	if w.current(id) {
		confirmed, err = w.apply(*d, params, false)
		if err == nil {
			e.writes.Add(1)
		}
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.publishLocked()
	e.state.Config, e.state.ConfigRevision = w.state.Config, w.state.ConfigRevision
	// A concurrent removal may have shifted indices. Merge only the selected
	// receiver so passive battery reports and UI events survive.
	live := e.state.device(id)
	if live == nil || !w.currentLocked(id) {
		return errSessionChanged
	}
	if !w.state.Config.AutoEnabled {
		live.manualTarget = kind
	}
	live.recovering = false
	if e.recoveryTargets[id] {
		delete(e.recoveryTargets, id)
		e.recoveryGeneration.Add(1)
		e.updateMouseRecoveryLocked()
	}
	if !e.recoveryRequested[id] {
		delete(e.recoveryLastNano, id)
	}
	if err != nil {
		delete(e.last, id)
		live.Applied, live.Profile = nil, ""
		live.lastResult = applyFailureResult(err)
		e.recordEvent(id, live.lastResult, live.Name+" · "+live.lastResult)
		live.Status = "应用失败：" + err.Error()
		if live.Brand == "moondrop" && errors.Is(err, moondrop.ErrHeadsetOffline) {
			e.markDeviceOffline(live)
		}
		return err
	}
	session := e.sessions[id]
	session.recheck = false
	e.sessions[id] = session
	e.last[id] = confirmed
	delete(e.applyFailures, id)
	live.Applied, live.Profile = &params, kind
	live.Status = "手动应用成功"
	live.lastResult = "手动应用成功"
	e.recordEvent(id, live.lastResult, live.Name+" · 手动应用成功")
	return nil
}
