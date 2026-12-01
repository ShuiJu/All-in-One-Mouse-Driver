package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

func writeEvidence(output string, results []result) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return fmt.Errorf("encode verification evidence: %w", err)
	}
	dir := filepath.Dir(output)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create verification output directory %q: %w", dir, err)
	}
	if err := os.WriteFile(output, b, 0600); err != nil {
		return fmt.Errorf("write verification output %q: %w", output, err)
	}
	return nil
}
