package platform

import (
	"syscall"
	"testing"
)

func TestLegacyProcessBrand(t *testing.T) {
	cases := map[string]string{
		"LAMZU-AutoSwitch.exe":                                 "lamzu",
		"vaxee-autoswitch.exe":                                 "vaxee",
		"Endgame_Gear_OP1w_4k_v2_Configuration_Tool_v1_02.exe": "endgame",
		"Endgame_Gear_OP1w_4k_v2_Configuration_Tool.exe":       "endgame",
		"Endgame Gear OP1w 4k v2 Configuration Tool.exe":       "endgame",
		"A HUB.exe":                 "rapoo",
		"RAPOO AHUB 2.0.exe":        "rapoo",
		"rapoo ahub 2.0.EXE":        "rapoo",
		"RAPOO AHUB 2.0 Helper.exe": "",
		"notepad.exe":               "",
	}
	for process, want := range cases {
		if got := legacyProcessBrand(process); got != want {
			t.Errorf("legacyProcessBrand(%q) = %q, want %q", process, got, want)
		}
	}
}

func TestProcessEnumerationFailureBlocksTools(t *testing.T) {
	ok := func(syscall.Handle, *syscall.ProcessEntry32) error { return nil }
	end := func(syscall.Handle, *syscall.ProcessEntry32) error { return syscall.ERROR_NO_MORE_FILES }
	fail := func(syscall.Handle, *syscall.ProcessEntry32) error { return syscall.ERROR_ACCESS_DENIED }
	if len(scanProcesses(0, ok, end)) != 0 || len(scanProcesses(0, end, fail)) != 0 {
		t.Fatal("normal enumeration completion reported a conflict")
	}
	for _, got := range []map[string]bool{scanProcesses(0, fail, end), scanProcesses(0, ok, fail)} {
		if !got["lamzu"] || !got["vaxee"] || !got["endgame"] || !got["rapoo"] {
			t.Fatalf("partial enumeration granted communication: %v", got)
		}
	}
}
