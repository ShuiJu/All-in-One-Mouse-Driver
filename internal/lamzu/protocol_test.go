package lamzu

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"mousehub/internal/platform"
)

func TestInvalidPollingRejected(t *testing.T) {
	if _, err := pollingToYY(125); err == nil {
		t.Fatal("invalid polling accepted")
	}
}
func TestIncaPerfCommandOrder(t *testing.T) {
	tests := []struct {
		name string
		mode PerfMode
		want []incaPerfCommand
	}{
		{
			name: "office",
			mode: PerfOffice,
			want: []incaPerfCommand{{cmd: 0x0B, val: 0x00}, {cmd: 0x13, val: 0x00}},
		},
		{
			name: "speed",
			mode: PerfSpeed,
			want: []incaPerfCommand{{cmd: 0x0B, val: 0x00}, {cmd: 0x13, val: 0x00}, {cmd: 0x0B, val: 0x01}},
		},
		{
			name: "high performance",
			mode: Perf20000FPS,
			want: []incaPerfCommand{{cmd: 0x0B, val: 0x00}, {cmd: 0x13, val: 0x00}, {cmd: 0x13, val: 0x01}, {cmd: 0x0B, val: 0x01}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commands, count, err := incaPerfCommands(tt.mode)
			if err != nil {
				t.Fatal(err)
			}
			if count != len(tt.want) {
				t.Fatalf("count=%d, want %d", count, len(tt.want))
			}
			for i, want := range tt.want {
				if commands[i] != want {
					t.Fatalf("command %d=%+v, want %+v", i, commands[i], want)
				}
			}
		})
	}
}

func TestLamzuControlDeviceWhitelist(t *testing.T) {
	dev := LamzuDeviceInfo{VID: 0x37b0, PID: 0x0010, Path: `\\?\HID#VID_37B0&PID_0010&MI_02#control`}
	if !IsControlDevice(dev) {
		t.Fatal("receiver control interface was rejected")
	}
	dev.Path = `\\?\hid#vid_37b0&pid_0010&mi_02&col01#control`
	if !IsControlDevice(dev) {
		t.Fatal("mi_02 HID collection was rejected")
	}
	for _, test := range []struct {
		name string
		vid  uint16
		pid  uint16
		path string
	}{
		{"different vendor", 0x3057, 0x0010, `\\?\hid#vid_3057&pid_0010&mi_02#control`},
		{"PARO wired mouse", 0x37b0, 0x0007, `\\?\hid#vid_37b0&pid_0007&mi_02#control`},
		{"INCA wired mouse", 0x37b0, 0x0009, `\\?\hid#vid_37b0&pid_0009&mi_02#control`},
		{"PARO bootloader", 0x37b0, 0x0008, `\\?\hid#vid_37b0&pid_0008&mi_02#control`},
		{"INCA bootloader", 0x37b0, 0x000a, `\\?\hid#vid_37b0&pid_000a&mi_02#control`},
		{"unknown mouse", 0x37b0, 0x0011, `\\?\hid#vid_37b0&pid_0011&mi_02#control`},
		{"input interface", 0x37b0, 0x0010, `\\?\hid#vid_37b0&pid_0010&mi_00#input`},
		{"keyboard collection", 0x37b0, 0x0010, `\\?\hid#vid_37b0&pid_0010&mi_02#control\kbd`},
		{"interface prefix", 0x37b0, 0x0010, `\\?\hid#vid_37b0&pid_0010&mi_020#input`},
		{"interface text in instance", 0x37b0, 0x0010, `\\?\hid#vid_37b0&pid_0010&mi_00#mi_02`},
		{"fake interface field in instance", 0x37b0, 0x0010, `\\?\hid#vid_37b0&pid_0010&mi_00#instance&mi_02#control`},
		{"empty path", 0x37b0, 0x0010, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			dev := LamzuDeviceInfo{VID: test.vid, PID: test.pid, Path: test.path}
			if IsControlDevice(dev) {
				t.Fatal("unsupported device or interface accepted for control")
			}
		})
	}
}

type featureWire struct {
	t             *testing.T
	length, reads int
	pending       bool
	lod           byte
}

func (w *featureWire) Set(b []byte) error {
	if w.lod != 0 {
		if len(b) != w.length || b[0] != 0 || !bytes.Equal(b[len(b)-64:len(b)-56], []byte{0, 0, 2, 2, 1, 0x88, 1, 0}) {
			w.t.Fatalf("LOD request: %x", b)
		}
		return nil
	}
	if len(b) != w.length || !bytes.Equal(b[len(b)-64:len(b)-55], []byte{0, 0, 2, 3, 0, 0x87, 1, 0, 0}) || b[0] != 0 {
		w.t.Fatalf("sleep request: %x", b)
	}
	return nil
}

func (w *featureWire) Get(b []byte) error {
	w.reads++
	if len(b) != w.length || b[0] != 0 || b[len(b)-1] != 0 {
		w.t.Fatal("stale feature buffer")
	}
	p := b[len(b)-64:]
	if w.pending || w.reads == 1 {
		p[0], p[63] = 0xa0, 0xff
	} else if w.lod != 0 {
		copy(p, []byte{0xa1, 0, 2, 2, 1, 0x88, 1, w.lod})
	} else {
		copy(p, []byte{0xa1, 0, 2, 3, 0, 0x87, 1, 0x02, 0x58})
	}
	return nil
}

func TestLODFeatureReports(t *testing.T) {
	for tenths, raw := range map[int]byte{7: 0x87, 10: 1, 20: 2} {
		if v, err := EncodeLOD(tenths); err != nil || v != raw {
			t.Fatalf("encode %d: %02x, %v", tenths, v, err)
		}
		for _, n := range []int{64, 65} {
			wire := &featureWire{t: t, length: n, lod: raw}
			buf := make([]byte, n)
			reply, err := querySetting(wire, 0x88, buf, func(time.Duration) {})
			if err != nil || wire.reads != 2 || len(reply) != 64 {
				t.Fatalf("LOD query: %x, %v", reply, err)
			}
			if got, err := ParseLODReply(buf); err != nil || got != tenths {
				t.Fatalf("decode %02x: %d, %v", raw, got, err)
			}
		}
	}
	buf := make([]byte, 65)
	copy(buf[1:], []byte{0xa1, 0, 2, 2, 1, 0x88, 1, 0x87})
	for i := range 9 {
		bad := bytes.Clone(buf)
		bad[i] ^= 1
		if _, err := ParseLODReply(bad); platform.HIDKind(err) != platform.HIDProtocol {
			t.Fatalf("accepted corrupt byte %d", i)
		}
	}
	if _, err := ParseLODReply(buf[1:64]); err == nil {
		t.Fatal("accepted short report")
	}
}

type lodWire struct {
	commands     []byte
	raw, written byte
}

func (w *lodWire) Set(b []byte) error {
	p := b[len(b)-64:]
	w.commands = append(w.commands, p[5])
	if p[5] == 8 {
		if b[0] != 0 || !bytes.Equal(p[:7], []byte{0, 0, 2, 2, 1, 8, 1}) || !bytes.Equal(p[8:], make([]byte, 56)) {
			return platform.HIDInvalid.Errorf("bad LOD write: %x", b)
		}
		w.written = p[7]
	}
	return nil
}

func (w *lodWire) Get(b []byte) error {
	if w.commands[len(w.commands)-1] == 0x9e {
		copy(b[len(b)-64:], trajectoryReply(TrajStable))
		return nil
	}
	copy(b[len(b)-64:], []byte{0xa1, 0, 2, 2, 1, 0x88, 1, w.raw})
	return nil
}

func TestLODAndTrajectoryApplyOrder(t *testing.T) {
	mode := TrajSmooth
	apply := func(w *lodWire) error {
		return applyLamzuSetting(w, make([]byte, 64), func(time.Duration) {}, Perf20000FPS, Poll8000, true, 600, &mode, 7)
	}
	w := &lodWire{}
	if err := apply(w); platform.HIDKind(err) != platform.HIDProtocol || !bytes.Equal(w.commands, []byte{0x9e, 0x88}) {
		t.Fatalf("invalid LOD allowed a partial write: %x, %v", w.commands, err)
	}
	w = &lodWire{raw: 1}
	want := []byte{0x9e, 0x88, 0, 9, 0x0b, 0x13, 0x13, 0x0b, 7, 8, 0x1e, 0x9e}
	// The wire keeps reporting stable, so the final trajectory check must fail.
	if err := apply(w); platform.HIDKind(err) != platform.HIDVerification || !bytes.Equal(w.commands, want) || w.written != 0x87 {
		t.Fatalf("combined apply: %x, wrote %02x, %v", w.commands, w.written, err)
	}
}

func TestLODPreflightAndPreservation(t *testing.T) {
	apply := func(w *lodWire, lod int) error {
		return applyLamzuSetting(w, make([]byte, 65), func(time.Duration) {}, PerfOffice, Poll1000, false, 30, nil, lod)
	}
	w := &lodWire{}
	if err := apply(w, 11); err == nil || len(w.commands) != 0 {
		t.Fatalf("invalid LOD reached the wire: %x, %v", w.commands, err)
	}
	for _, raw := range []byte{0, 7, 0x81, 0x82, 0x15} {
		w = &lodWire{raw: raw}
		if err := apply(w, 7); platform.HIDKind(err) != platform.HIDProtocol || !bytes.Equal(w.commands, []byte{0x88}) {
			t.Fatalf("bad preflight %02x: %x, %v", raw, w.commands, err)
		}
	}
	for lod, want := range map[int]byte{0: 0, 7: 0x87, 10: 0, 20: 2} {
		w = &lodWire{raw: 1}
		if err := apply(w, lod); err != nil || w.written != want || slices.Contains(w.commands, 8) != (want != 0) ||
			(w.commands[0] == 0x88) != (lod != 0) {
			t.Fatalf("LOD %d: commands %x, wrote %02x, %v", lod, w.commands, w.written, err)
		}
	}
}

func TestFeatureLengthAndPendingReply(t *testing.T) {
	dev := LamzuDeviceInfo{VID: 0x37b0, PID: 0x0010, Path: `\\?\hid#vid_37b0&pid_0010&mi_02#control`}
	for _, size := range []uint16{0, 10, 63, 64, 65, 66} {
		dev.FeatureLen = size
		n, err := dev.reportLength()
		if size != 64 && size != 65 {
			if platform.HIDKind(err) != platform.HIDInvalid {
				t.Fatalf("accepted length %d", size)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		wire := &featureWire{t: t, length: n}
		pause := func(d time.Duration) {
			if d != 20*time.Millisecond {
				t.Fatal(d)
			}
		}
		b, err := querySetting(wire, 0x87, make([]byte, n), pause)
		if err != nil || wire.reads != 2 || len(b) != 64 || b[7] != 2 || b[8] != 0x58 {
			t.Fatalf("reply %x: %v", b, err)
		}
		wire.pending = true
		if _, err := querySetting(wire, 0x87, make([]byte, n), pause); platform.HIDKind(err) != platform.HIDTimeout {
			t.Fatalf("pending: %v", err)
		}
	}
}
