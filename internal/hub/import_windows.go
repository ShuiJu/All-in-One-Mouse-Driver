package hub

import (
	"fmt"
	"sync/atomic"
	"time"

	"mousehub/internal/lamzu"
	"mousehub/internal/vaxee"
)

var legacyImportSequence atomic.Uint64

func (e *Engine) ImportLegacy(brand, path string) error {
	c := e.Snapshot().Config
	var imported legacyBrand
	if brand == "lamzu" {
		old, err := lamzu.LoadLegacy(path)
		if err != nil {
			return err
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
			return err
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
		return fmt.Errorf("未知品牌")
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
	daily, game := tmp.Profiles[0], tmp.Profiles[1]
	daily.ID = id + "-daily"
	daily.Name = dailyName
	daily.Settings[brand] = &imported.Default
	game.ID = id + "-game"
	game.Name = gameName
	game.Settings[brand] = &imported.Game
	c.Profiles = append(c.Profiles, daily, game)
	c.Active = daily.ID
	for _, proc := range imported.Processes {
		proc = NormalizeProcess(proc)
		kept := []Binding{}
		for _, b := range c.Bindings {
			if b.Process != proc || b.Brand != brand {
				kept = append(kept, b)
			}
		}
		c.Bindings = append(kept, Binding{Process: proc, ProfileID: game.ID, Brand: brand})
	}
	return e.Update(c)
}
