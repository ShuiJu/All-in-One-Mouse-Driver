package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"mousehub/internal/endgame"
)

func TestReadbackPreservesDevicesWithIdenticalOrEmptyModels(t *testing.T) {
	want := []deviceReadback{
		{Brand: "endgame", Path: "op-a", Model: "OP1w 4K v2", Settings: &endgame.Settings{Poll: 1000}},
		{Brand: "endgame", Path: "op-b", Model: "OP1w 4K v2", Error: "read failed"},
		{Brand: "lamzu", Path: "lamzu-a", Pages: map[string]string{"80": "0102"}},
		{Brand: "lamzu", Path: "lamzu-b", Pages: map[string]string{"80": "query send failed"}},
		{Brand: "vaxee", Path: "vaxee-a", Model: "XE", Pages: map[string]string{"07": "0304"}},
		{Brand: "vaxee", Path: "vaxee-b", Model: "XE", Pages: map[string]string{"07": "0506"}},
		{Brand: "vaxee", Path: "vaxee-c", Error: "identity unavailable", Pages: map[string]string{"07": "timeout"}},
		{Brand: "vaxee", Path: "vaxee-d", Error: "identity unavailable", Pages: map[string]string{"07": "0708"}},
	}
	encode := func(devices []deviceReadback) []byte {
		t.Helper()
		r := report{Devices: devices}
		r.sortDevices()
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	forward := encode(slices.Clone(want))
	reversed := slices.Clone(want)
	slices.Reverse(reversed)
	if got := encode(reversed); !bytes.Equal(got, forward) {
		t.Fatalf("enumeration changed output:\n%s\n%s", forward, got)
	}
	var got report
	if err := json.Unmarshal(forward, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Devices, want) {
		t.Fatalf("readback entries or data missing: %s", forward)
	}
}
