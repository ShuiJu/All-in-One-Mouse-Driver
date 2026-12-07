package main

import (
	"regexp"
	"testing"
)

func TestAppVersion(t *testing.T) {
	if !regexp.MustCompile(`^V(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`).MatchString(appVersion) {
		t.Errorf("appVersion %q must use the VMAJOR.MINOR.PATCH format", appVersion)
	}
	if appVersion != "V0.2.3" {
		t.Errorf("appVersion = %q, want V0.2.3", appVersion)
	}
}
