package hub

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
)

var ErrConfigConflict = errors.New("配置已在其他操作中更改，请重置草稿后重新编辑")

// Merge only the changes made since base. Presence is significant: removing
// an override or a binding is different from setting a zero value.
func mergeMap[K comparable, V any](base, current, draft map[K]V, combine func(K, V, V, V) (V, error)) error {
	apply := func(k K) error {
		b, had := base[k]
		c, live := current[k]
		d, edited := draft[k]
		switch {
		case had == live && reflect.DeepEqual(b, c):
			// Only the draft changed.
		case had == edited && reflect.DeepEqual(b, d):
			if live {
				draft[k] = c
			} else {
				delete(draft, k)
			}
		case live == edited && reflect.DeepEqual(c, d):
		case live && edited && combine != nil:
			v, err := combine(k, b, c, d)
			if err != nil {
				return err
			}
			draft[k] = v
		default:
			return fmt.Errorf("%w (%v)", ErrConfigConflict, k)
		}
		return nil
	}
	for k := range base {
		if err := apply(k); err != nil {
			return err
		}
	}
	for k := range current {
		if _, ok := base[k]; !ok {
			if err := apply(k); err != nil {
				return err
			}
		}
	}
	return nil
}

// Keep the committed order (including imports), then append draft additions.
func mergeRows[T any](base, current, draft []T, key func(T) string, combine func(string, T, T, T) (T, error)) ([]T, error) {
	index := func(rows []T) map[string]T {
		out := make(map[string]T, len(rows))
		for _, row := range rows {
			out[key(row)] = row
		}
		return out
	}
	rows := index(draft)
	if err := mergeMap(index(base), index(current), rows, combine); err != nil {
		return nil, err
	}
	result := make([]T, 0, len(rows))
	for _, list := range [][]T{current, draft} {
		for _, row := range list {
			k := key(row)
			if value, ok := rows[k]; ok {
				result = append(result, value)
				delete(rows, k)
			}
		}
	}
	return result, nil
}

func mergeField[T comparable](base, current T, draft *T) bool {
	if *draft == base {
		*draft = current
	}
	return current == base || current == *draft
}

func mergeProfile(id string, base, current, draft Profile) (Profile, error) {
	if base.ID == "" || !mergeField(base.Name, current.Name, &draft.Name) {
		return Profile{}, fmt.Errorf("%w (%s)", ErrConfigConflict, id)
	}
	if len(current.RapooInherit) > 0 && draft.RapooInherit == nil {
		draft.RapooInherit = map[string]bool{}
	}
	if err := mergeMap(base.RapooInherit, current.RapooInherit, draft.RapooInherit, nil); err != nil {
		return Profile{}, err
	}
	// A new device override starts as a copy of the inherited parameters.
	// Do not let that stale copy hide newer edits to the brand defaults.
	for scope, d := range draft.Settings {
		brand, _, scoped := strings.Cut(scope, ":")
		if scoped && base.Settings[scope] == nil && current.Settings[scope] == nil {
			b, c := base.Settings[brand], current.Settings[brand]
			if b != nil && c != nil && !mergeParameters(*b, *c, d) {
				return Profile{}, fmt.Errorf("%w (%s / %s)", ErrConfigConflict, id, scope)
			}
		}
	}
	err := mergeMap(base.Settings, current.Settings, draft.Settings, func(scope string, b, c, d *Parameters) (*Parameters, error) {
		// Two editors can independently materialize a device override
		// (including the engine's first Rapoo observation).
		if b == nil {
			brand, _, _ := strings.Cut(scope, ":")
			b = base.Settings[brand]
		}
		if b == nil || !mergeParameters(*b, *c, d) {
			return nil, fmt.Errorf("%w (%s / %s)", ErrConfigConflict, id, scope)
		}
		return d, nil
	})
	return draft, err
}

// The two optional Rapoo pages consist solely of comparable scalar fields.
// An add/remove competes with any independent edit. Within an existing page,
// independent controls (e.g. left and right trigger travel) can merge.
func mergePage[T comparable](base, current T, draft *T, allSet bool) bool {
	if mergeField(base, current, draft) {
		return true
	}
	if !allSet {
		return false
	}
	b, c, d := reflect.ValueOf(base), reflect.ValueOf(current), reflect.ValueOf(draft).Elem()
	for i := range d.NumField() {
		if d.Field(i).Equal(b.Field(i)) {
			d.Field(i).Set(c.Field(i))
		} else if !c.Field(i).Equal(b.Field(i)) && !c.Field(i).Equal(d.Field(i)) {
			return false
		}
	}
	return true
}

func mergeParameters(b, c Parameters, d *Parameters) bool {
	// An explicit off and an omitted value are distinct. Treat the presence
	// flag and its value as one setting.
	type motion struct{ set, enabled bool }
	m := motion{d.MotionSyncSet, d.MotionSync}
	if !mergeField(motion{b.MotionSyncSet, b.MotionSync}, motion{c.MotionSyncSet, c.MotionSync}, &m) {
		return false
	}
	d.MotionSyncSet, d.MotionSync = m.set, m.enabled
	return mergeField(b.Mode, c.Mode, &d.Mode) && mergeField(b.Poll, c.Poll, &d.Poll) &&
		mergeField(b.Sleep, c.Sleep, &d.Sleep) && mergeField(b.Trajectory, c.Trajectory, &d.Trajectory) &&
		mergeField(b.LOD, c.LOD, &d.LOD) && mergeField(b.PowerSaving, c.PowerSaving, &d.PowerSaving) &&
		mergeField(b.DeepSleep, c.DeepSleep, &d.DeepSleep) && mergeField(b.MicENC, c.MicENC, &d.MicENC) &&
		mergeField(b.MicGainEnabled, c.MicGainEnabled, &d.MicGainEnabled) && mergeField(b.MicGain, c.MicGain, &d.MicGain) &&
		mergeField(b.RFPower, c.RFPower, &d.RFPower) && mergeField(b.RadioProtocol, c.RadioProtocol, &d.RadioProtocol) &&
		mergePage(b.RapooRT, c.RapooRT, &d.RapooRT, b.RapooRT.Set && c.RapooRT.Set && d.RapooRT.Set) &&
		mergePage(b.RapooOptical, c.RapooOptical, &d.RapooOptical, b.RapooOptical.Set && c.RapooOptical.Set && d.RapooOptical.Set)
}

func mergeConfig(base, current, draft Config) (Config, error) {
	if !mergeField(base.Active, current.Active, &draft.Active) ||
		!mergeField(base.AutoEnabled, current.AutoEnabled, &draft.AutoEnabled) ||
		!mergeField(base.IntervalMS, current.IntervalMS, &draft.IntervalMS) {
		return Config{}, ErrConfigConflict
	}
	if err := mergeMap(base.DeviceNames, current.DeviceNames, draft.DeviceNames, nil); err != nil {
		return Config{}, err
	}
	if err := mergeMap(base.DeviceOpticalMod, current.DeviceOpticalMod, draft.DeviceOpticalMod, nil); err != nil {
		return Config{}, err
	}
	var err error
	draft.Profiles, err = mergeRows(base.Profiles, current.Profiles, draft.Profiles, func(p Profile) string { return p.ID }, mergeProfile)
	if err != nil {
		return Config{}, err
	}
	draft.Bindings, err = mergeRows(base.Bindings, current.Bindings, draft.Bindings, Binding.key, nil)
	if err != nil {
		return Config{}, err
	}
	// Some entries may still point into current. Detach before normalization
	// and reject cross-field conflicts such as a newly bound deleted profile.
	out := Clone(draft)
	if err := out.Validate(); err != nil {
		return Config{}, fmt.Errorf("%w (%v)", ErrConfigConflict, err)
	}
	return out, nil
}
