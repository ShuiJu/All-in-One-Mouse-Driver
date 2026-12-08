package hub

import (
	"slices"
	"testing"

	"mousehub/internal/endgame"
)

const (
	op1ControlA   = `\\?\hid#vid_3367&pid_1970&mi_01&col02#7&1e76ee8a&0&0001#{4d1e55b2-f16f-11cf-88cb-001111000030}`
	op1InputA     = `\\?\HID#VID_3367&PID_1970&MI_00#7&363a7acf&0&0000#{378de44c-56ef-11d1-bc8c-00a0c91405dd}`
	op1ControlB   = `\\?\hid#vid_3367&pid_1970&mi_01&col02#7&1e76ee8b&0&0001#{4d1e55b2-f16f-11cf-88cb-001111000030}`
	op1InputB     = `\\?\HID#VID_3367&PID_1970&MI_00#7&363a7ac0&0&0000#{378de44c-56ef-11d1-bc8c-00a0c91405dd}`
	op1ContainerA = "5cb6a6b9-ec8f-11f1-aba5-8013163c4ae1"
	op1ContainerB = "5cb6a6ba-ec8f-11f1-aba5-8013163c4ae1"
)

func op1Receiver(id, path, container string) Device {
	return Device{ID: id, Brand: "endgame", path: path, IdentityStatus: IdentityCurrent,
		hid: deviceHandles{e: endgame.DeviceInfo{ContainerID: container}}}
}

func TestCompositeReceiverRecovery(t *testing.T) {
	a := op1Receiver("a", op1ControlA, op1ContainerA)
	b := op1Receiver("b", op1ControlB, op1ContainerB)
	aNoID := op1Receiver("a", op1ControlA, "")
	bNoID := op1Receiver("b", op1ControlB, "")
	for _, tc := range []struct {
		name                  string
		devices               []Device
		pending               []string
		path, container, want string
	}{
		{"receiver A", []Device{b, a}, []string{"a", "b"}, op1InputA, op1ContainerA, "a"},
		{"receiver B", []Device{a, b}, []string{"a", "b"}, op1InputB, op1ContainerB, "b"},
		{"container outranks same path", []Device{bNoID, a}, []string{"a", "b"}, op1ControlB, op1ContainerA, "a"},
		{"unrelated known container", []Device{a}, []string{"a"}, op1InputB, op1ContainerB, ""},
		{"conflicting container even with same path", []Device{a}, []string{"a"}, op1ControlA, op1ContainerB, ""},
		{"nonpending receiver cannot wake peer", []Device{a, bNoID}, []string{"b"}, op1InputA, op1ContainerA, ""},
		{"single fallback", []Device{aNoID}, []string{"a"}, op1InputA, "", "a"},
		{"single fallback missing input ID", []Device{a}, []string{"a"}, op1InputA, "", "a"},
		{"ambiguous fallback", []Device{aNoID, bNoID}, []string{"a", "b"}, op1InputA, "", ""},
		{"normalized path beats ambiguous fallback", []Device{aNoID, bNoID}, []string{"a", "b"}, op1ControlA, "", "a"},
		{"different product", []Device{aNoID}, []string{"a"}, `\\?\hid#vid_3367&pid_1984#other`, "", ""},
		{"headset excluded from fallback", []Device{aNoID, {ID: "headset", Brand: "moondrop", path: op1ControlB}}, []string{"a", "headset"}, op1InputA, "", "a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _, _, _ := setup(t)
			e.state.Devices = tc.devices
			for _, id := range tc.pending {
				e.recoveryTargets[id] = true
			}
			e.recoveryPending.Store(true)
			if got := e.NotifyMouseActivity(tc.path, tc.container); got != (tc.want != "") {
				t.Fatalf("accepted = %v, queued %v; want %q", got, e.recoveryRequested, tc.want)
			}
			if tc.want != "" && (len(e.recoveryRequested) != 1 || !e.recoveryRequested[tc.want]) {
				t.Fatalf("queued %v; want only %s", e.recoveryRequested, tc.want)
			}
		})
	}
}

func TestRecoveryPathClassGUIDIsNotPartOfDevicePath(t *testing.T) {
	const sameNode = `\??\HID#VID_3367&PID_1970&MI_00#7&1e76ee8a&0&0001#{378de44c-56ef-11d1-bc8c-00a0c91405dd}\kbd`
	if !recoveryPathMatches(op1ControlA, sameNode) {
		t.Fatal("same instance with different class GUID did not match")
	}
	if recoveryPathMatches(op1ControlA, op1InputA) {
		t.Fatal("path-only match discarded distinct instance hashes")
	}
}

func TestCompositeReceiverRemovalOnlyChecksMatchingReceiver(t *testing.T) {
	e, base, _, _ := setup(t)
	base.devices = []Device{op1Receiver("a", op1ControlA, op1ContainerA), op1Receiver("b", op1ControlB, op1ContainerB)}
	e.step(false)
	hw := &stateRefreshHardware{fakeHardware: base, settings: map[string]Parameters{}}
	for _, d := range e.Snapshot().Devices {
		if d.Applied == nil {
			t.Fatalf("receiver %s not configured", d.ID)
		}
		hw.settings[d.ID] = *d.Applied
	}
	e.hw = hw
	e.DeviceRemoved(op1InputA, "") // Same VID/PID must not invalidate either device.
	e.step(false)
	if len(hw.reads) != 0 {
		t.Fatalf("removal used VID/PID fallback: %v", hw.reads)
	}
	e.DeviceRemoved(op1InputA, op1ContainerA)
	e.DevicesChanged()
	e.step(false)
	if !slices.Equal(hw.reads, []string{"a"}) || !slices.Equal(base.writes, []string{"a", "b"}) {
		t.Fatalf("removal touched peer or rewrote settings: reads=%v writes=%v", hw.reads, base.writes)
	}
}
