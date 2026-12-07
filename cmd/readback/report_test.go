package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"mousehub/internal/endgame"
	"mousehub/internal/moondrop"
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

func TestMoondropReadbackJSON(t *testing.T) {
	d := moondrop.DeviceInfo{PID: moondrop.GM01ProPID, Path: "receiver"}
	z := 0
	for _, tt := range []struct {
		name string
		snap moondrop.Snapshot
		err  error
		want string
	}{
		{"offline", moondrop.Snapshot{}, moondrop.ErrHeadsetOffline, `{"brand":"moondrop","path":"receiver","model":"MOONDROP GM01 Pro","headset":{"online":false}}`},
		{"old firmware", moondrop.Snapshot{Online: true, Firmware: "1.4.3", Battery: &z}, nil, `{"brand":"moondrop","path":"receiver","model":"MOONDROP GM01 Pro","headset":{"online":true,"firmware":"1.4.3","battery":0}}`},
		{"controls disabled", moondrop.Snapshot{Online: true, Settings: moondrop.Settings{ENCSupported: true, GainSupported: true}}, nil, `{"brand":"moondrop","path":"receiver","model":"MOONDROP GM01 Pro","headset":{"online":true,"micEnc":false,"micGainEnabled":false,"micGain":0}}`},
		{"controls enabled at maximum gain", moondrop.Snapshot{Online: true, Settings: moondrop.Settings{ENCSupported: true, GainSupported: true, MicENC: true, MicGainEnabled: true, MicGain: 15}}, nil, `{"brand":"moondrop","path":"receiver","model":"MOONDROP GM01 Pro","headset":{"online":true,"micEnc":true,"micGainEnabled":true,"micGain":15}}`},
		{"I/O error", moondrop.Snapshot{}, errors.New("access denied"), `{"brand":"moondrop","path":"receiver","model":"MOONDROP GM01 Pro","error":"access denied"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(moondropReadback(d, tt.snap, tt.err))
			if err != nil || string(got) != tt.want {
				t.Fatalf("got %s (%v), want %s", got, err, tt.want)
			}
		})
	}
}
