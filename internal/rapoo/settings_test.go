package rapoo

import "testing"

func TestTuningSwitchPreservesOtherRateModesAndSensorBytes(t *testing.T) {
	var memory [0x1000]byte
	copy(memory[0xc80:], []byte{0x82, 3, 0x4a, 0x9c, 1, 0, 0xff, 0x3e, 0x60})
	copy(memory[0xcdc:], []byte{0, 1, 2, 4, 4, 5, 4, 0xb9})
	copy(memory[0xcc2:], []byte{0xff, 3, 0x71, 0x88})
	copy(memory[0xcd8:], []byte{1, 1, 0x6a, 0x5b})
	copy(memory[0x60:], []byte{0, 0x25, 0x16, 0x7d})
	command := func(request [33]byte) (reply [33]byte, err error) {
		offset := int(request[4]) | int(request[5])<<8
		size := int(request[3])
		if request[2] == 0xa5 {
			copy(memory[offset:offset+size], request[8:8+size])
		} else {
			copy(reply[4:], memory[offset:offset+size])
		}
		return reply, nil
	}
	m := modelFor(PID)
	base := memory
	if err := applySettings(m, vt3sLayout, command, Settings{Sleep: 120}); err != nil {
		t.Fatal(err)
	}
	base[0xcc2] = 2
	if memory != base {
		t.Fatal("sleep-only profile changed other hardware settings")
	}
	want := Settings{Poll: 8000, Mode: ModeTurbo, LOD: 20, MotionSyncSet: true, MotionSync: true, Sleep: 600,
		RFPower: RFPowerAdaptive, RadioProtocol: RadioProtocolInitial}
	if err := applySettings(m, vt3sLayout, command, want); err != nil {
		t.Fatal(err)
	}
	got, err := readSettings(m, vt3sLayout, command, nil)
	if err != nil || got != want {
		t.Fatalf("got %+v (%v), want %+v", got, err, want)
	}
	base[0xc80], base[0xc84], base[0xc85], base[0xcc2], base[0xce2] = 0x81, 11, 1, 10, 3
	base[0xcd8], base[0x60] = 0, 2
	if memory != base {
		t.Fatal("tuning changed a neighboring byte or an inactive rate slot")
	}
}

func TestVT2RTReadsAndUpdatesOnlyActiveBank(t *testing.T) {
	var memory [0x3000]byte
	memory[0x10c] = 1 // second bank, base 0xa00
	base := 0xa00
	copy(memory[base+0x280:], []byte{0x82, 0x06, 0xff, 0xff})
	copy(memory[base+0x284:], []byte{4, 0, 0xff, 0xff})
	copy(memory[base+0x2c2:], []byte{0xff, 3, 0, 0})
	copy(memory[base+0x2d8:], []byte{1, 1, 0, 0xff})
	copy(memory[base+0x2dc:], []byte{0, 0, 1, 4, 3, 5, 4, 0xff})
	copy(memory[0x60:], []byte{0, 0, 0, 0})
	// Official VT2 RT values captured from the receiver's active bank.
	memory[base+740], memory[base+744], memory[base+745] = 1, 1, 2
	memory[base+748], memory[base+752], memory[base+753] = 1, 3, 2
	memory[base+756], memory[base+757], memory[base+758] = 4, 4, 0
	memory[base+760], memory[base+761], memory[base+764], memory[base+765], memory[base+766] = 3, 3, 6, 6, 0
	memory[base+768], memory[base+769], memory[base+770] = 6, 6, 0
	command := func(request [33]byte) (reply [33]byte, err error) {
		offset := int(request[4]) | int(request[5])<<8
		size := int(request[3])
		if request[2] == 0xa5 {
			reply[4] = memory[offset] // ACK payload is not a status field.
			copy(memory[offset:offset+size], request[8:8+size])
		} else {
			copy(reply[4:], memory[offset:offset+size])
		}
		return reply, nil
	}
	m := modelFor(PIDVT2RT)
	l, err := layoutFor(m, command)
	if err != nil {
		t.Fatal(err)
	}
	bankBefore := [0x400]byte{}
	copy(bankBefore[:], memory[0x600:0xa00])
	got, err := readSettings(m, l, command, nil)
	rt := RTSettings{Set: true, TriggerTravelLeft: 1, TriggerTravelRight: 3, RTLeft: true, RTRight: true,
		RTLevelLeft: 2, RTLevelRight: 2, FeedbackType: 0, VibrationPressLeft: 4, VibrationReleaseLeft: 4,
		VibrationPressRight: 3, VibrationReleaseRight: 3, BeepPressLeft: 6, BeepReleaseLeft: 6, BeepVolumeLeft: 0,
		BeepPressRight: 6, BeepReleaseRight: 6, BeepVolumeRight: 0}
	want := Settings{Poll: 4000, Mode: ModeFrenzy, LOD: 10, MotionSyncSet: true, MotionSync: false, Sleep: 0,
		RFPower: RFPowerFull, RadioProtocol: RadioProtocolTurbo, RT: rt}
	if err != nil || got != want {
		t.Fatalf("got %+v (%v), want %+v", got, err, want)
	}
	updateRT := RTSettings{Set: true, TriggerTravelLeft: 10, TriggerTravelRight: 4, RTLeft: false, RTRight: true,
		RTLevelLeft: 1, RTLevelRight: 9, FeedbackType: 2, VibrationPressLeft: 0, VibrationReleaseLeft: 0,
		VibrationPressRight: 10, VibrationReleaseRight: 10, BeepPressLeft: 1, BeepReleaseLeft: 1, BeepVolumeLeft: 100,
		BeepPressRight: 9, BeepReleaseRight: 9, BeepVolumeRight: 50}
	update := Settings{Poll: 1000, Mode: ModeBalanced, LOD: 17, MotionSyncSet: true, MotionSync: true,
		Sleep: 600, RFPower: RFPowerAdaptive, RadioProtocol: RadioProtocolInitial, RT: updateRT}
	if err := applySettings(m, l, command, update); err != nil {
		t.Fatal(err)
	}
	got, err = readSettings(m, l, command, nil)
	if err != nil || got != update {
		t.Fatalf("updated got %+v (%v), want %+v", got, err, update)
	}
	if memory[0x10c] != 1 || string(memory[base+0x280:base+0x284]) != string([]byte{1, 6, 0xff, 0xff}) ||
		string(memory[base+0x284:base+0x288]) != string([]byte{11, 1, 0xff, 0xff}) ||
		string(memory[base+0x2c2:base+0x2c6]) != string([]byte{10, 3, 0, 0}) ||
		string(memory[base+0x2d8:base+0x2dc]) != string([]byte{0, 1, 0, 0xff}) ||
		string(memory[base+0x2dc:base+0x2e4]) != string([]byte{0, 0, 1, 1, 3, 5, 4, 0xff}) ||
		string(memory[0x60:0x64]) != string([]byte{2, 0, 0, 0}) {
		t.Fatalf("active bank changed unexpectedly: %x", memory[base:base+0x2e4])
	}
	for offset, value := range map[int]byte{
		740: 0, 744: 10, 745: 1, 748: 1, 752: 4, 753: 9, 756: 0, 757: 0, 758: 2,
		760: 10, 761: 10, 764: 1, 765: 1, 766: 100, 768: 9, 769: 9, 770: 50,
	} {
		if got := memory[base+offset]; got != value {
			t.Errorf("RT byte 0x%x = %d, want %d", offset, got, value)
		}
	}
	if string(memory[0x600:0xa00]) != string(bankBefore[:]) {
		t.Fatal("inactive bank was modified")
	}
}

func TestRTValidationAndModelSupport(t *testing.T) {
	valid := RTSettings{Set: true, TriggerTravelLeft: 1, TriggerTravelRight: 10, RTLeft: true, RTRight: false,
		RTLevelLeft: 1, RTLevelRight: 10, FeedbackType: 2, VibrationPressLeft: 0, VibrationReleaseLeft: 10,
		VibrationPressRight: 10, VibrationReleaseRight: 0, BeepPressLeft: 1, BeepReleaseLeft: 10, BeepVolumeLeft: 0,
		BeepPressRight: 10, BeepReleaseRight: 1, BeepVolumeRight: 100}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid RT rejected: %v", err)
	}
	for name, mutate := range map[string]func(*RTSettings){
		"left travel low": func(r *RTSettings) { r.TriggerTravelLeft = 0 }, "right travel high": func(r *RTSettings) { r.TriggerTravelRight = 11 },
		"left rt low": func(r *RTSettings) { r.RTLevelLeft = 0 }, "right rt high": func(r *RTSettings) { r.RTLevelRight = 11 },
		"feedback high": func(r *RTSettings) { r.FeedbackType = 3 }, "vibration low": func(r *RTSettings) { r.VibrationPressLeft = -1 },
		"vibration high": func(r *RTSettings) { r.VibrationReleaseRight = 11 }, "sound low": func(r *RTSettings) { r.BeepPressLeft = 0 },
		"sound high": func(r *RTSettings) { r.BeepReleaseRight = 11 }, "volume low": func(r *RTSettings) { r.BeepVolumeLeft = -1 },
		"volume high": func(r *RTSettings) { r.BeepVolumeRight = 101 },
	} {
		invalid := valid
		mutate(&invalid)
		if err := invalid.Validate(); err == nil {
			t.Errorf("%s: accepted %+v", name, invalid)
		}
		if err := (Settings{Sleep: 120, RT: invalid}).ValidateAny(); err == nil {
			t.Errorf("%s: shared profile validation accepted invalid RT", name)
		}
	}
	if err := (Settings{RT: valid}).Validate(); err == nil {
		t.Fatal("VT3s accepted RT settings")
	}
	if err := (Settings{RT: valid}).ValidateFor(PIDVT2RT); err != nil {
		t.Fatalf("VT2 RT rejected RT settings: %v", err)
	}
	if err := (Settings{RT: valid}).ValidateAny(); err != nil {
		t.Fatalf("shared profile validation rejected RT settings: %v", err)
	}
}

func TestVT2RTLODValidation(t *testing.T) {
	for _, lod := range []int{7, 12, 17} {
		if err := (Settings{LOD: lod}).ValidateFor(PIDVT2RT); err != nil {
			t.Errorf("VT2 RT rejected LOD %d: %v", lod, err)
		}
	}
	for _, lod := range []int{6, 18, 20} {
		if err := (Settings{LOD: lod}).ValidateFor(PIDVT2RT); err == nil {
			t.Errorf("VT2 RT accepted LOD %d", lod)
		}
	}
	if err := (Settings{LOD: 7}).Validate(); err == nil {
		t.Error("VT3s accepted VT2 RT LOD")
	}
	if err := (Settings{LOD: 20}).ValidateAny(); err != nil {
		t.Errorf("shared profile validation rejected a supported LOD: %v", err)
	}
}

func TestTuningRejectsModeOutsideRateGroup(t *testing.T) {
	for _, s := range []Settings{
		{Poll: 4000, Mode: ModeBalanced}, {Poll: 250, Mode: ModeFrenzy}, {Poll: 500, Mode: ModeTurbo},
		{Poll: 1000, Mode: ModeOffice}, {Mode: ModeTurbo}, {Poll: 1600}, {LOD: 21}, {LOD: 9},
		{RFPower: "other"}, {RadioProtocol: "other"},
	} {
		if err := s.Validate(); err == nil {
			t.Errorf("accepted %+v", s)
		}
	}
}

func TestVerificationRestoresInactiveModesAndGuardsSlot(t *testing.T) {
	sim := newOpticalSim(1)
	m := modelFor(PID)
	l, err := layoutFor(m, sim.command)
	if err != nil {
		t.Fatal(err)
	}
	var modes ModeBank
	base, err := readSettings(m, l, sim.command, &modes)
	if err != nil {
		t.Fatal(err)
	}
	before := sim.mem
	trial := base
	trial.Poll, trial.Mode = 8000, ModeTurbo
	if err := applyVerification(m, sim.command, trial, 1, nil); err != nil {
		t.Fatal(err)
	}
	if err := applyVerification(m, sim.command, base, 1, &modes); err != nil {
		t.Fatal(err)
	}
	if sim.mem != before {
		t.Fatal("incomplete bank restoration")
	}
	sim.resetLog()
	sim.mem[0x10c] = 2
	if err := applyVerification(m, sim.command, base, 1, &modes); err == nil || len(sim.writes) != 0 {
		t.Fatal("wrote to another slot")
	}
}
