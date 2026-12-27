package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"mousehub/internal/hub"
	"mousehub/internal/platform"
)

func main() {
	all := flag.Bool("all", false, "Restore all saved baselines")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "Provide a saved verification file")
		os.Exit(1)
	}
	if err := restore(flag.Arg(0), *all); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func restore(path string, all bool) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var results []hub.VerificationRecord
	if err := json.Unmarshal(b, &results); err != nil {
		return err
	}
	hw := hub.WindowsHardware{}
	conflicts := platform.LegacyProcesses()
	ds, err := hw.Discover(conflicts)
	if err != nil {
		return err
	}
	// Resolve every target before changing the first one.
	targets := make(map[string]hub.Device)
	for _, r := range results {
		if (r.Restored && !all) || r.Baseline == nil {
			continue
		}
		if conflicts[r.Brand] {
			return fmt.Errorf("configuration tool active for %s", r.Brand)
		}
		d, err := r.Match(ds)
		if err != nil {
			return err
		}
		if _, duplicate := targets[d.ID]; duplicate {
			return fmt.Errorf("multiple baselines for %s", d.ID)
		}
		if err := r.ValidateForWrite(d); err != nil {
			return err
		}
		targets[d.ID] = d
	}
	for _, r := range results {
		if (r.Restored && !all) || r.Baseline == nil {
			continue
		}
		if err := hw.ApplyVerification(targets[r.DeviceID], r, nil); err != nil {
			return fmt.Errorf("restore failed for %s: %w", r.DeviceID, err)
		}
		fmt.Println("RESTORED + READBACK VERIFIED", r.Name, r.DeviceID)
	}
	return nil
}
