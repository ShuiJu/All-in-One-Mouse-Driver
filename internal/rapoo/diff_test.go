package rapoo

import "testing"

func TestVT2RTApplySettingsDiffSkipsUnchangedRTAndFields(t *testing.T) {
	var memory [0x3000]byte
	memory[0x10c] = 1
	base := 0xa00
	copy(memory[base+0x280:], []byte{0x01, 0x06, 0xff, 0xff})
	copy(memory[base+0x284:], []byte{4, 0, 0xff, 0xff})
	copy(memory[base+0x2c2:], []byte{2, 3, 0, 0})
	copy(memory[base+0x2d8:], []byte{0, 1, 0, 0xff})
	copy(memory[base+0x2dc:], []byte{0, 0, 1, 1, 3, 3, 4, 0xff})
	copy(memory[0x60:], []byte{0, 0, 0, 0})
	memory[base+740], memory[base+744], memory[base+745] = 1, 1, 2
	memory[base+748], memory[base+752], memory[base+753] = 1, 3, 2
	memory[base+756], memory[base+757], memory[base+758] = 4, 4, 0
	memory[base+760], memory[base+761], memory[base+764], memory[base+765], memory[base+766] = 3, 3, 6, 6, 0
	memory[base+768], memory[base+769], memory[base+770] = 6, 6, 0

	var reads, writes []int
	command := func(request [33]byte) (reply [33]byte, err error) {
		offset := int(request[4]) | int(request[5])<<8
		size := int(request[3])
		if request[2] == 0xa5 {
			writes = append(writes, offset)
			copy(memory[offset:offset+size], request[8:8+size])
		} else {
			reads = append(reads, offset)
			copy(reply[4:], memory[offset:offset+size])
		}
		return reply, nil
	}
	resetLog := func() { reads, writes = nil, nil }
	isRTOffset := func(off int) bool { return off >= base+740 && off <= base+770 }

	m := modelFor(PIDVT2RT)
	l, err := layoutFor(m, command)
	if err != nil {
		t.Fatal(err)
	}
	rt := RTSettings{
		Set: true, TriggerTravelLeft: 1, TriggerTravelRight: 3, RTLeft: true, RTRight: true,
		RTLevelLeft: 2, RTLevelRight: 2, FeedbackType: 0, VibrationPressLeft: 4, VibrationReleaseLeft: 4,
		VibrationPressRight: 3, VibrationReleaseRight: 3, BeepPressLeft: 6, BeepReleaseLeft: 6, BeepVolumeLeft: 0,
		BeepPressRight: 6, BeepReleaseRight: 6, BeepVolumeRight: 0,
	}
	daily := Settings{
		Poll: 1000, Mode: ModeBalanced, LOD: 10, MotionSyncSet: true, MotionSync: false,
		Sleep: 120, RFPower: RFPowerAdaptive, RadioProtocol: RadioProtocolTurbo, RT: rt,
	}
	game := daily
	game.Poll, game.Mode, game.Sleep = 4000, ModeFrenzy, 600

	// 1. Switch Poll/Mode/Sleep only with baseline: zero RT reads/writes and far fewer transactions.
	resetLog()
	if err := applySettingsDiff(m, l, command, &daily, game); err != nil {
		t.Fatal(err)
	}
	diffTx := len(reads) + len(writes)
	for _, off := range append(reads, writes...) {
		if isRTOffset(off) {
			t.Fatalf("RT block 0x%x touched when RT was unchanged", off)
		}
	}
	if len(writes) != 3 { // modes, poll, sleep
		t.Fatalf("expected 3 writes (modes/poll/sleep), got %d: %x", len(writes), writes)
	}
	// Baseline with nil must read all 17 RT blocks.
	resetLog()
	if err := applySettingsDiff(m, l, command, nil, game); err != nil {
		t.Fatal(err)
	}
	fullTx := len(reads) + len(writes)
	rtReads := 0
	for _, off := range reads {
		if isRTOffset(off) {
			rtReads++
		}
	}
	if rtReads != 17 {
		t.Fatalf("full apply read %d RT blocks, want 17", rtReads)
	}
	if diffTx >= fullTx/2 {
		t.Fatalf("diff apply did not significantly reduce HID transactions: diff=%d full=%d", diffTx, fullTx)
	}

	// 2. Identical prev == next performs zero transactions.
	resetLog()
	if err := applySettingsDiff(m, l, command, &game, game); err != nil {
		t.Fatal(err)
	}
	if len(reads) != 0 || len(writes) != 0 {
		t.Fatalf("identical settings performed I/O: reads=%d writes=%d", len(reads), len(writes))
	}

	// 3. Changing one RT field touches only that single address.
	gameVol := game
	gameVol.RT.BeepVolumeLeft = 50
	resetLog()
	if err := applySettingsDiff(m, l, command, &game, gameVol); err != nil {
		t.Fatal(err)
	}
	if len(writes) != 1 || writes[0] != base+766 || len(reads) != 2 || reads[0] != base+766 || reads[1] != base+766 {
		t.Fatalf("single RT field update touched unexpected addresses: reads=%x writes=%x", reads, writes)
	}

	// 4. Changing Poll while keeping the same Mode name must still check the new rate's mode slot.
	sameModeRateA := gameVol
	sameModeRateA.Poll, sameModeRateA.Mode = 1000, ModeFire
	sameModeRateB := sameModeRateA
	sameModeRateB.Poll = 2000
	memory[base+0x2dc+rateIndex(2000)] = 4 // different mode currently in 2000 Hz slot
	resetLog()
	if err := applySettingsDiff(m, l, command, &sameModeRateA, sameModeRateB); err != nil {
		t.Fatal(err)
	}
	if memory[base+0x2dc+rateIndex(2000)] != 2 { // ModeFire index == 2
		t.Fatalf("2000 Hz mode slot was not updated when Poll changed with same Mode name: %d", memory[base+0x2dc+rateIndex(2000)])
	}
}
