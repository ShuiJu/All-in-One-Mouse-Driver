package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
