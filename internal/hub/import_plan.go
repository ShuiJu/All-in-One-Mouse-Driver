package hub

import (
	"fmt"
	"slices"
	"strings"

	"mousehub/internal/rapoo"
)

type ImportMode uint8

const (
	ImportReplace ImportMode = iota
	ImportProfiles
	ImportBindings
)

type ImportOptions struct {
	Mode          ImportMode
	Selected      map[string]bool // profile IDs, never display names
	MissingTarget string          // optional local profile for orphaned bindings
}

type ImportPlan struct {
	Added, Replaced, Removed                           int
	BindingsAdded, Conflicts, Missing, BindingsRemoved int
	Overrides, OverridesRemoved                        int
	OldDefault, NewDefault                             string
	DefaultChanged                                     bool
	OpticalEnabled, OpticalDisabled                    int
	revision                                           uint64
	result                                             Config
	confirmOptical                                     bool
}

func (p ImportPlan) NeedsConfirmation() bool { return p.confirmOptical }

// Return distinct effective settings only when the user opens the confirmation.
// Device management is shared across profiles, even those without overrides.
func (p ImportPlan) OpticalSettings() []rapoo.OpticalSettings {
	var options []rapoo.OpticalSettings
	seen := map[rapoo.OpticalSettings]bool{}
	for _, profile := range p.result.Profiles {
		for id, on := range p.result.DeviceOpticalMod {
			if !on {
				continue
			}
			o := EffectiveOptical(profile.ForDevice(Device{ID: id, Brand: "rapoo"}).RapooOptical)
			if !seen[o] {
				options = append(options, o)
				seen[o] = true
			}
		}
	}
	slices.SortFunc(options, func(a, b rapoo.OpticalSettings) int {
		if a.KeyScanHz != b.KeyScanHz {
			return a.KeyScanHz - b.KeyScanHz
		}
		if a.DisableReleaseFloor != b.DisableReleaseFloor {
			if a.DisableReleaseFloor {
				return 1
			}
			return -1
		}
		return a.ReleaseDebounceMS - b.ReleaseDebounceMS
	})
	return options
}

// PlanImport owns both inputs after cloning. Neither preview nor cancellation
// can mutate the open draft, committed state or its recovery copy.
func PlanImport(base State, source Config, opt ImportOptions) (ImportPlan, error) {
	src := Clone(source)
	if err := src.Validate(); err != nil {
		return ImportPlan{}, err
	}
	c := Clone(base.Config)
	p := ImportPlan{revision: base.ConfigRevision}
	oldBindings := make(map[string]string, len(c.Bindings))
	for _, b := range c.Bindings {
		oldBindings[b.key()] = b.ProfileID
	}
	switch opt.Mode {
	case ImportReplace:
		c = src
	case ImportProfiles, ImportBindings:
	default:
		return p, fmt.Errorf("请选择导入方式")
	}
	if opt.Mode != ImportBindings {
		for _, profile := range src.Profiles {
			if opt.Mode == ImportProfiles && !opt.Selected[profile.ID] {
				continue
			}
			if _, exists := base.Config.Find(profile.ID); exists {
				p.Replaced++
			} else {
				p.Added++
			}
			for key := range profile.Settings {
				if strings.Contains(key, ":") {
					p.Overrides++
				}
			}
			if opt.Mode == ImportProfiles {
				i := 0
				for i < len(c.Profiles) && c.Profiles[i].ID != profile.ID {
					i++
				}
				if i == len(c.Profiles) {
					c.Profiles = append(c.Profiles, profile)
				} else {
					c.Profiles[i] = profile
				}
			}
		}
		for _, old := range base.Config.Profiles {
			profile, ok := c.Find(old.ID)
			if !ok {
				p.Removed++
			}
			for key := range old.Settings {
				if strings.Contains(key, ":") && profile.Settings[key] == nil {
					p.OverridesRemoved++
				}
			}
		}
		for _, on := range c.DeviceOpticalMod {
			if on {
				p.OpticalEnabled++
			}
		}
		for id, on := range base.Config.DeviceOpticalMod {
			if on && !c.DeviceOpticalMod[id] {
				p.OpticalDisabled++
			}
		}
		// Importing profiles can change live optical settings on a receiver
		// already managed locally, even without importing its opt-in flag.
		p.confirmOptical = p.OpticalEnabled > 0 && p.Added+p.Replaced > 0
	}
	if opt.Mode != ImportProfiles {
		for _, b := range src.Bindings {
			key := b.key()
			old, exists := oldBindings[key]
			delete(oldBindings, key)
			if exists {
				if old != b.ProfileID {
					p.Conflicts++
				}
				continue
			}
			if opt.Mode == ImportBindings {
				if _, ok := c.Find(b.ProfileID); !ok && b.ProfileID != "" {
					if opt.MissingTarget == "" {
						p.Missing++
						continue
					}
					b.ProfileID = opt.MissingTarget
				}
				c.Bindings = append(c.Bindings, b)
			}
			p.BindingsAdded++
		}
		if opt.Mode == ImportReplace {
			p.BindingsRemoved = len(oldBindings)
		}
	}
	if err := c.Validate(); err != nil {
		return ImportPlan{}, err
	}
	p.OldDefault, p.NewDefault = base.Config.Current().Name, c.Current().Name
	p.DefaultChanged = c.Active != base.Config.Active || p.OldDefault != p.NewDefault
	p.result = c
	return p, nil
}

func (e *Engine) CommitImport(plan ImportPlan, confirmed bool) error {
	if plan.confirmOptical && !confirmed {
		return fmt.Errorf("请先确认光微动设置")
	}
	return e.updateConfig(plan.result, &State{ConfigRevision: plan.revision}, true)
}
