package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"mousehub/internal/endgame"
	"mousehub/internal/lamzu"
	"mousehub/internal/moondrop"
	"mousehub/internal/platform"
	"mousehub/internal/rapoo"
	"mousehub/internal/vaxee"
)

func main() {
	if conflicts := platform.LegacyProcesses(); len(conflicts) > 0 {
		fmt.Fprintln(os.Stderr, "Close conflicting configuration tools before readback:", conflicts)
		os.Exit(1)
	}
	out := report{Devices: []deviceReadback{}}
	ls, err := lamzu.EnumerateLamzuDevices()
	out.addDiscoveryError("lamzu", err)
	seen := map[string]bool{}
	for _, d := range ls {
		path := strings.ToLower(d.Path)
		if !lamzu.IsControlDevice(d) || seen[path] {
			continue
		}
		seen[path] = true
		identity, err := lamzu.ReadIdentity(d)
		entry := deviceReadback{Brand: "lamzu", Path: d.Path, Model: identity.Model}
		if err != nil {
			entry.Error = err.Error()
		}
		pages := map[string]string{}
		commands := []byte{0x80, 0x89, 0x8b, 0x93, 0x87}
		if lamzu.SupportsLOD(identity.MousePID) {
			commands = append(commands, 0x88)
		}
		for _, cmd := range commands {
			b, err := lamzu.QuerySetting(d, cmd)
			if err != nil {
				pages[fmt.Sprintf("%02x", cmd)] = err.Error()
			} else {
				pages[fmt.Sprintf("%02x", cmd)] = fmt.Sprintf("%x", b[:min(12, len(b))])
			}
		}
		entry.Pages = pages
		out.Devices = append(out.Devices, entry)
	}
	vs, err := vaxee.EnumerateVaxeeDevices()
	out.addDiscoveryError("vaxee", err)
	if len(vs) > 0 {
		vs, err = vaxee.SelectAllVaxeeControlPathsFrom(vs)
		out.addDiscoveryError("vaxee", err)
	}
	for _, d := range vs {
		identity, err := vaxee.ReadIdentity(d)
		entry := deviceReadback{Brand: "vaxee", Path: d.Path, Model: identity.Model}
		if err != nil {
			entry.Error = err.Error()
		}
		pages := map[string]string{}
		for _, cmd := range []byte{0x07, 0x08, 0x13} {
			b, err := vaxee.QuerySetting(d, cmd)
			if err != nil {
				pages[fmt.Sprintf("%02x", cmd)] = err.Error()
			} else {
				pages[fmt.Sprintf("%02x", cmd)] = fmt.Sprintf("%x", b[:min(12, len(b))])
			}
		}
		entry.Pages = pages
		out.Devices = append(out.Devices, entry)
	}
	es, err := endgame.EnumerateDevices()
	out.addDiscoveryError("endgame", err)
	for _, d := range es {
		entry := deviceReadback{Brand: "endgame", Path: d.Path, Model: "OP1w 4K v2"}
		s, err := endgame.ReadSettings(d)
		if err != nil {
			entry.Error = err.Error()
		} else {
			entry.Settings = &s
			entry.MousePID = endgame.WiredPID // ReadSettings validates the attached mouse's PID.
			if battery, _, ok := endgame.ReadBattery(d); ok {
				entry.Battery = &battery
			} else {
				entry.Error = "未收到有效 OP1w 4K v2 电量回复"
			}
		}
		out.Devices = append(out.Devices, entry)
	}
	ms, err := moondrop.Enumerate()
	out.addDiscoveryError("moondrop", err)
	for _, d := range ms {
		s, err := moondrop.Inspect(d)
		out.Devices = append(out.Devices, moondropReadback(d, s, err))
	}
	rs, err := rapoo.Enumerate()
	out.addDiscoveryError("rapoo", err)
	for _, d := range rs {
		entry := deviceReadback{Brand: "rapoo", Path: d.Path, Model: rapoo.ModelForPID(d.PID), MousePID: d.PID}
		settings, err := rapoo.ReadSettings(d)
		if err != nil {
			entry.Error = err.Error()
		} else {
			entry.Rapoo = &settings
		}
		if battery, charging, err := rapoo.ReadBattery(d); err == nil {
			entry.Battery, entry.Charging = &battery, charging
		} else if entry.Error == "" {
			entry.Error = err.Error()
		}
		out.Devices = append(out.Devices, entry)
	}
	out.sortDevices()
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
