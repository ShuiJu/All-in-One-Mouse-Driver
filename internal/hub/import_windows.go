package hub

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"mousehub/internal/lamzu"
	"mousehub/internal/vaxee"
)

var legacyImportSequence atomic.Uint64

func (e *Engine) ImportLegacy(brand, path string) error {
	snapshot := e.Snapshot()
	incoming, err := LegacySource(snapshot.Config, brand, path)
	if err != nil {
		return err
	}
	c := Clone(snapshot.Config)
	c.Active = incoming.Active
	c.Profiles = append(c.Profiles, incoming.Profiles...)
	for _, b := range incoming.Bindings {
		if err := c.BindScoped(b.Process, b.Brand, b.ProfileID); err != nil {
			return err
		}
	}
	return e.updateConfig(c, &snapshot, true)
}

// LegacySource converts a file without committing it. Only the two converted
// profiles and their scoped associations belong to the external source.
func LegacySource(c Config, brand, path string) (Config, error) {
	var imported legacyBrand
	if brand == "lamzu" {
		old, err := lamzu.LoadLegacy(path)
		if err != nil {
			return Config{}, err
		}
		convert := func(m lamzu.PerfMode, poll lamzu.PollingRate, ms bool, sleep int) Parameters {
			mode := "office"
			if m == lamzu.PerfSpeed {
				mode = "speed"
			}
			if m == lamzu.Perf20000FPS {
				mode = "20000fps"
			}
			return Parameters{Mode: mode, Poll: int(poll), MotionSync: ms, Sleep: sleep}
		}
		imported = legacyBrand{Default: convert(old.DefaultMode, old.DefaultPoll, old.DefaultMotionSync, old.DefaultSleepSec), Game: convert(old.HitMode, old.HitPoll, old.HitMotionSync, old.HitSleepSec), Processes: old.Whitelist}
	} else if brand == "vaxee" {
		old, err := vaxee.LoadLegacy(path)
		if err != nil {
			return Config{}, err
		}
		convert := func(m vaxee.PerfMode, poll vaxee.PollingRate, t vaxee.TrajectoryMode) Parameters {
			mode := "standard"
			if m == vaxee.PerfCompetitiveMSOff || m == vaxee.PerfCompetitiveMSOn {
				mode = "competitive"
			}
			traj := "stable"
			if t == vaxee.TrajSmoothSensitive {
				traj = "smooth"
			}
			return Parameters{Mode: mode, Poll: int(poll), MotionSync: m == vaxee.PerfStandardMSOn || m == vaxee.PerfCompetitiveMSOn, Trajectory: traj}
		}
		imported = legacyBrand{Default: convert(old.DefaultMode, old.DefaultPoll, old.DefaultTraj), Game: convert(old.HitMode, old.HitPoll, old.HitTraj), Processes: old.Whitelist}
	} else {
		return Config{}, fmt.Errorf("未知品牌")
	}
	base := c.Current()
	tmp := Clone(Config{Profiles: []Profile{base, base}})
	now := time.Now().UnixNano()
	var id string
	for {
		id = fmt.Sprintf("import-%s-%d-%d", brand, now, legacyImportSequence.Add(1))
		_, dailyExists := c.Find(id + "-daily")
		_, gameExists := c.Find(id + "-game")
		if !dailyExists && !gameExists {
			break
		}
	}
	dailyName, gameName := brand+" 日常", brand+" 游戏"
	names := make(map[string]bool, len(c.Profiles))
	for _, p := range c.Profiles {
		names[p.Name] = true
	}
	for n := 2; names[dailyName] || names[gameName]; n++ {
		dailyName = fmt.Sprintf("%s 日常 (%d)", brand, n)
		gameName = fmt.Sprintf("%s 游戏 (%d)", brand, n)
	}
	// Only other brands inherit the fallback's per-device settings. A
	// same-brand override would mask the imported defaults on that receiver.
	for _, profile := range tmp.Profiles {
		for key := range profile.Settings {
			if strings.HasPrefix(key, brand+":") {
				delete(profile.Settings, key)
			}
		}
	}
	daily, game := tmp.Profiles[0], tmp.Profiles[1]
	daily.ID = id + "-daily"
	daily.Name = dailyName
	daily.Settings[brand] = &imported.Default
	game.ID = id + "-game"
	game.Name = gameName
	game.Settings[brand] = &imported.Game
	out := Config{Version: 2, Active: daily.ID, AutoEnabled: c.AutoEnabled, IntervalMS: c.IntervalMS, Profiles: []Profile{daily, game}}
	for _, proc := range imported.Processes {
		if err := out.BindScoped(proc, brand, game.ID); err != nil {
			return Config{}, err
		}
	}
	return out, out.Validate()
}
