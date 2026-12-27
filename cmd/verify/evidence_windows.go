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
	if err := replaceEvidence(output, b); err != nil {
		return fmt.Errorf("write verification output %q: %w", output, err)
	}
	return nil
}

func replaceEvidence(output string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(output), ".mousehub-evidence-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), output)
}
