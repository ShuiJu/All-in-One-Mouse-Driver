package platform

import (
	"syscall"
	"testing"
)

func TestInterfaceInstanceID(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{`\\?\HID#VID_3367&PID_1970&MI_00#7&363a7acf&0&0000#{378de44c-56ef-11d1-bc8c-00a0c91405dd}`, `HID\VID_3367&PID_1970&MI_00\7&363a7acf&0&0000`},
		{`\??\hid#vid_3367&pid_1970&mi_01&col02#7&1e76ee8a&0&0001#{4d1e55b2-f16f-11cf-88cb-001111000030}`, `hid\vid_3367&pid_1970&mi_01&col02\7&1e76ee8a&0&0001`},
		{`\\?\hid#vid_3367&pid_1970&mi_01&col02#7&1e76ee8a&0&0001#{4d1e55b2-f16f-11cf-88cb-001111000030}\kbd`, `hid\vid_3367&pid_1970&mi_01&col02\7&1e76ee8a&0&0001`},
		{`\\?\hid#vid_3367&pid_1970#instance`, ""},
		{`\\?\hid#vid_3367&pid_1970#instance#{malformed}`, ""},
		{`\\?\hid#vid_3367&pid_1970#{378de44c-56ef-11d1-bc8c-00a0c91405dd}`, ""},
		{"", ""},
	} {
		if got := interfaceInstanceID(tc.path); got != tc.want {
			t.Errorf("interfaceInstanceID(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

func TestFormatContainerID(t *testing.T) {
	id := syscall.GUID{Data1: 0x5cb6a6b9, Data2: 0xec8f, Data3: 0x11f1, Data4: [8]byte{0xab, 0xa5, 0x80, 0x13, 0x16, 0x3c, 0x4a, 0xe1}}
	const want = "5cb6a6b9-ec8f-11f1-aba5-8013163c4ae1"
	if got := formatContainerID(id, devpropTypeGUID, 16); got != want {
		t.Errorf("ContainerID = %q, want %q", got, want)
	}
	if formatContainerID(id, 0, 16) != "" || formatContainerID(id, devpropTypeGUID, 15) != "" || formatContainerID(syscall.GUID{}, devpropTypeGUID, 16) != "" {
		t.Fatal("invalid ContainerID accepted")
	}
}
