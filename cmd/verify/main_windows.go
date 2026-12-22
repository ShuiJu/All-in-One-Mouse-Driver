package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"mousehub/internal/hub"
	"mousehub/internal/platform"
	"mousehub/internal/rapoo"
)

type result struct {
	Name     string
	Baseline *hub.Parameters
	Steps    []string
	Error    string
	Restored bool
}

func rapooCases(exhaustive bool, pid uint16) []hub.Parameters {
	minLOD := rapoo.MinLOD(pid)
	maxLOD := minLOD + 10
	cases := []hub.Parameters{
		{Poll: 125, Mode: rapoo.ModeOffice, LOD: maxLOD, MotionSyncSet: true, MotionSync: true, Sleep: 120, RFPower: rapoo.RFPowerAdaptive, RadioProtocol: rapoo.RadioProtocolInitial},
		{Poll: 250, Mode: rapoo.ModeBalanced, LOD: minLOD, MotionSyncSet: true, Sleep: 600, RadioProtocol: rapoo.RadioProtocolTurbo},
		{Poll: 500, Mode: rapoo.ModeFire, LOD: minLOD + 5, Sleep: 7200, RFPower: rapoo.RFPowerFull},
		{Poll: 1000, Mode: rapoo.ModeFrenzy, RadioProtocol: rapoo.RadioProtocolInitial},
		{Poll: 2000, Mode: rapoo.ModeCompetitive},
		{Poll: 4000, Mode: rapoo.ModeTurbo},
		{Poll: 8000, Mode: rapoo.ModeFrenzy},
	}
	if exhaustive {
		for _, rate := range []int{125, 250, 500, 1000, 2000, 4000, 8000} {
			for _, mode := range []string{rapoo.ModeOffice, rapoo.ModeBalanced, rapoo.ModeFire, rapoo.ModeTurbo, rapoo.ModeCompetitive, rapoo.ModeFrenzy} {
				if rapoo.SupportsMode(rate, mode) {
					cases = append(cases, hub.Parameters{Poll: rate, Mode: mode})
				}
			}
		}
		for lod := minLOD + 1; lod < maxLOD; lod++ {
			cases = append(cases, hub.Parameters{LOD: lod})
		}
		for minutes := 3; minutes < 120; minutes++ {
			if minutes != 10 {
				cases = append(cases, hub.Parameters{Sleep: minutes * 60})
			}
		}
	}
	return cases
}

func main() {
	os.Exit(run())
}

func run() int {
	write := flag.Bool("write", false, "Apply test profiles and restore hardware settings")
	exhaustive := flag.Bool("exhaustive", false, "Test every offered mode/rate/sync/trajectory combination")
	output := flag.String("out", "research/hardware-verification.json", "Evidence output file")
	brand := flag.String("brand", "", "Limit verification to one brand (lamzu/vaxee/endgame/rapoo)")
	flag.Parse()
	for name := range platform.LegacyProcesses() {
		if *brand == "" || *brand == name {
			fmt.Printf("Exit the %s configuration tool before testing\n", name)
			return 1
		}
	}
	hw := hub.WindowsHardware{}
	devices, err := hw.Discover()
	if err != nil {
		fmt.Println(err)
	}
	if *brand != "" {
		selected := devices[:0]
		for _, d := range devices {
			if d.Brand == *brand {
				selected = append(selected, d)
			}
		}
		devices = selected
	}
	results := []result{}
	ok := len(devices) > 0
	outputFailed := false
	save := func() bool {
		if err := writeEvidence(*output, results); err != nil {
			fmt.Fprintln(os.Stderr, err)
			outputFailed = true
			return false
		}
		return true
	}
	if len(devices) == 0 && !save() {
		return 1
	}
	for _, d := range devices {
		r := result{Name: d.Name}
		base, err := hw.ReadSettings(d)
		if err != nil {
			r.Error = "baseline unavailable: " + err.Error()
			results = append(results, r)
			if !save() {
				return 1
			}
			ok = false
			continue
		}
		r.Baseline = &base
		if !*write {
			r.Steps = append(r.Steps, "read-only baseline captured")
			results = append(results, r)
			if !save() {
				return 1
			}
			continue
		}
		if d.Brand == "vaxee" && base.Poll == 500 {
			r.Error = "500 Hz baseline cannot yet be restored by the supported writer"
			results = append(results, r)
			if !save() {
				return 1
			}
			ok = false
			continue
		}
		// Persist baseline before the first write, then restore even after a failure.
		results = append(results, r)
		if !save() {
			return 1
		}
		index := len(results) - 1
		var restoreModes func() error
		if d.Brand == "rapoo" {
			restoreModes, err = hw.PreserveRapooModes(d)
			if err != nil {
				results[index].Error = "mode bank unavailable: " + err.Error()
				ok = false
				if !save() {
					return 1
				}
				continue
			}
		}
		func() {
			defer func() {
				restoreErr := hw.Apply(d, base)
				if restoreModes != nil {
					restoreErr = errors.Join(restoreErr, restoreModes())
					actual, err := hw.ReadSettings(d)
					restoreErr = errors.Join(restoreErr, err)
					if err == nil && actual != base {
						restoreErr = errors.Join(restoreErr, fmt.Errorf("readback %+v, want %+v", actual, base))
					}
				}
				results[index].Restored = restoreErr == nil
				if restoreErr != nil {
					results[index].Error += " RESTORE FAILED: " + restoreErr.Error()
					ok = false
				}
				save()
			}()
			cases := []hub.Parameters{{Mode: "standard", Poll: 1000, Trajectory: "smooth"}, {Mode: "standard", Poll: 1000, MotionSync: true, Trajectory: "stable"}, {Mode: "competitive", Poll: 2000, Trajectory: "smooth"}, {Mode: "competitive", Poll: 4000, MotionSync: true, Trajectory: "stable"}}
			if d.Brand == "lamzu" {
				cases = []hub.Parameters{{Mode: "office", Poll: 1000, Sleep: 30}, {Mode: "speed", Poll: 2000, MotionSync: true, Sleep: 60}, {Mode: "20000fps", Poll: 4000, Sleep: 300}, {Mode: "20000fps", Poll: 8000, MotionSync: true, Sleep: 600}}
			}
			if d.Brand == "endgame" {
				cases = []hub.Parameters{
					{Mode: "standard", Poll: 1000, LOD: base.LOD, PowerSaving: 1, DeepSleep: 2},
					{Mode: "competitive", Poll: 4000, LOD: base.LOD, DeepSleep: 3},
					{Mode: "standard", Poll: 2000, LOD: base.LOD, MotionSync: true, DeepSleep: 120},
				}
			}
			if *exhaustive {
				cases = nil
				if d.Brand == "lamzu" {
					for _, mode := range []string{"office", "speed", "20000fps"} {
						for _, poll := range []int{1000, 2000, 4000, 8000} {
							for _, ms := range []bool{false, true} {
								cases = append(cases, hub.Parameters{Mode: mode, Poll: poll, MotionSync: ms, Sleep: 600})
							}
						}
					}
					cases = append(cases, hub.Parameters{Mode: "office", Poll: 1000, Sleep: 1800})
				} else if d.Brand == "endgame" {
					lods := []int{7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17}
					if d.GlassMode {
						lods = []int{10, 20}
					}
					for _, lod := range lods {
						for _, poll := range []int{125, 1000, 2000, 4000} {
							for _, mode := range []string{"standard", "competitive"} {
								for _, ms := range []bool{false, true} {
									cases = append(cases, hub.Parameters{Mode: mode, Poll: poll, LOD: lod, MotionSync: ms, DeepSleep: 3})
								}
							}
						}
					}
					cases = append(cases, hub.Parameters{Mode: "standard", Poll: 1000, LOD: base.LOD, PowerSaving: 120, DeepSleep: 0})
				} else {
					for _, mode := range []string{"standard", "competitive"} {
						for _, poll := range []int{1000, 2000, 4000} {
							if mode == "standard" && poll > 1000 {
								continue
							}
							for _, ms := range []bool{false, true} {
								for _, traj := range []string{"smooth", "stable"} {
									cases = append(cases, hub.Parameters{Mode: mode, Poll: poll, MotionSync: ms, Trajectory: traj})
								}
							}
						}
					}
				}
			}
			if d.Brand == "rapoo" {
				cases = rapooCases(*exhaustive, d.MousePID)
			}
			if d.Brand == "lamzu" && d.TrajectorySupported {
				withTrajectory := make([]hub.Parameters, 0, len(cases)*2)
				for _, p := range cases {
					for _, trajectory := range []string{"smooth", "stable"} {
						p.Trajectory = trajectory
						withTrajectory = append(withTrajectory, p)
					}
				}
				cases = withTrajectory
			}
			wantRF, wantProtocol := base.RFPower, base.RadioProtocol
			for _, p := range cases {
				if err := hw.Apply(d, p); err != nil {
					results[index].Error = err.Error()
					ok = false
					return
				}
				if d.Brand == "rapoo" {
					if p.RFPower != "" {
						wantRF = p.RFPower
					}
					if p.RadioProtocol != "" {
						wantProtocol = p.RadioProtocol
					}
					a, err := hw.ReadSettings(d)
					if err != nil || a.Sleep != p.Sleep || a.RFPower != wantRF || a.RadioProtocol != wantProtocol || (p.Poll != 0 && a.Poll != p.Poll) ||
						(p.Mode != "" && a.Mode != p.Mode) || (p.LOD != 0 && a.LOD != p.LOD) || (p.MotionSyncSet && a.MotionSync != p.MotionSync) {
						results[index].Error = fmt.Sprintf("readback %+v (%v), want %+v", a, err, p)
						ok = false
						return
					}
				}
				results[index].Steps = append(results[index].Steps, fmt.Sprintf("PASS write + readback %+v", p))
				if !save() {
					return
				}
				time.Sleep(100 * time.Millisecond)
			}
		}()
		if outputFailed {
			return 1
		}
	}
	b, _ := json.MarshalIndent(results, "", "  ")
	fmt.Println(string(b))
	if !ok {
		return 1
	}
	return 0
}
