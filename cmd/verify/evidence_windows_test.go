package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mousehub/internal/hub"
	"mousehub/internal/rapoo"
)

func TestWriteEvidenceCreatesParents(t *testing.T) {
	output := filepath.Join(t.TempDir(), "research", "nested", "baseline.json")
	if err := writeEvidence(output, []result{{Name: "Receiver"}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	var got []result
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "Receiver" {
		t.Fatalf("unexpected evidence: %s", b)
	}
}

func TestWriteEvidenceReportsFilesystemFailures(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		output, operation string
	}{
		{filepath.Join(file, "baseline.json"), "create verification output directory"},
		{root, "write verification output"},
	} {
		err := writeEvidence(tc.output, []result{})
		if err == nil || !strings.Contains(err.Error(), tc.operation) {
			t.Errorf("writeEvidence(%q) = %v; want %q error", tc.output, err, tc.operation)
		}
	}
}

func TestWriteMatrixAndRecoveryEvidence(t *testing.T) {
	for _, brand := range []string{"moondrop", "unknown"} {
		for _, exhaustive := range []bool{false, true} {
			if len(writeCases(hub.Device{Brand: brand}, hub.Parameters{}, exhaustive)) != 0 {
				t.Fatalf("unexpected %s write matrix", brand)
			}
		}
	}
	d := hub.Device{ID: "receiver", Brand: "rapoo", Name: "VT3s", IdentityStatus: hub.IdentityCurrent, MousePID: rapoo.PID, IdentityCode: "PID 0x1411"}
	slot := byte(0)
	r := result{Name: d.Name, DeviceID: d.ID, Brand: d.Brand, MousePID: d.MousePID, IdentityCode: d.IdentityCode,
		ActiveBank: &slot, ModeBank: []byte{0, 1, 2, 4, 4, 5, 4, 0xb9},
		Baseline: &hub.Parameters{Poll: 1000, Mode: rapoo.ModeCompetitive, MotionSyncSet: true, LOD: 10, Sleep: 120,
			RFPower: rapoo.RFPowerAdaptive, RadioProtocol: rapoo.RadioProtocolTurbo}}
	output := filepath.Join(t.TempDir(), "baseline.json")
	if err := writeEvidence(output, nil); err != nil {
		t.Fatal(err)
	}
	if err := writeEvidence(output, []result{r}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	var records []hub.VerificationRecord
	if err := json.Unmarshal(b, &records); err != nil {
		t.Fatal(err)
	}
	got := records[0]
	other := d
	other.ID = "different-receiver"
	match, err := got.Match([]hub.Device{other, d})
	if err != nil || match.ID != d.ID {
		t.Fatalf("matched %q: %v", match.ID, err)
	}
	if err := got.ValidateForWrite(match); err != nil {
		t.Fatal(err)
	}
	if *got.ActiveBank != 0 || string(got.ModeBank) != string(r.ModeBank) || *got.Baseline != *r.Baseline {
		t.Fatal("incomplete recovery record")
	}
	if _, err := got.Match([]hub.Device{other}); err == nil {
		t.Fatal("matched by name")
	}
	if _, err := got.Match([]hub.Device{d, d}); err == nil {
		t.Fatal("ambiguous receiver accepted")
	}
	other = d
	other.MousePID = rapoo.PIDVT2RT
	if _, err := got.Match([]hub.Device{other}); err == nil {
		t.Fatal("native identity mismatch accepted")
	}
	got.ModeBank = got.ModeBank[:7]
	if got.ValidateForWrite(d) == nil {
		t.Fatal("truncated mode bank accepted")
	}
}
