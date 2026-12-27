package rapoo

import "fmt"

// ReadVerificationBaseline captures the active slot and all per-rate modes
// together. A slot change during the read invalidates the entire baseline.
func ReadVerificationBaseline(d DeviceInfo) (s Settings, slot byte, modes ModeBank, err error) {
	m := modelFor(d.PID)
	err = withDevice(d, func(command exchange) error {
		l, err := layoutFor(m, command)
		if err != nil {
			return err
		}
		slot = l.slot
		s, err = readSettings(m, l, command, &modes)
		if err != nil {
			return err
		}
		return checkSlot(command, slot)
	})
	return
}

func checkSlot(command exchange, slot byte) error {
	active, err := activeBankBlock.read(command)
	if err != nil {
		return err
	}
	if active[0] != slot {
		return fmt.Errorf("Rapoo active slot changed from %d to %d", slot, active[0])
	}
	return nil
}

// ApplyVerification never switches onboard slots. Only restoration supplies
// the full original mode bank, including the inactive polling rates.
func ApplyVerification(d DeviceInfo, s Settings, slot byte, restore *ModeBank) error {
	if err := s.ValidateFor(d.PID); err != nil {
		return err
	}
	if s.Optical.Set {
		return fmt.Errorf("optical writes are outside the verification matrix")
	}
	return withDevice(d, func(command exchange) error {
		return applyVerification(modelFor(d.PID), command, s, slot, restore)
	})
}

func applyVerification(m modelKind, command exchange, s Settings, slot byte, restore *ModeBank) error {
	l, err := layoutFor(m, command)
	if err != nil {
		return err
	}
	if l.slot != slot {
		return fmt.Errorf("Rapoo active slot %d does not match baseline slot %d", l.slot, slot)
	}
	guarded := func(req [reportSize]byte) ([reportSize]byte, error) {
		if req[2] == 0xa5 {
			if err := checkSlot(command, slot); err != nil {
				return [reportSize]byte{}, err
			}
		}
		return command(req)
	}
	if err := applySettings(m, l, guarded, s); err != nil {
		return err
	}
	if restore != nil {
		current, err := l.modes.read(command)
		if err != nil {
			return err
		}
		if current != *restore {
			if err := l.modes.write(guarded, m.display, *restore); err != nil {
				return err
			}
		}
		actual, err := readSettings(m, l, command, nil)
		if err != nil {
			return err
		}
		if actual != s {
			return fmt.Errorf("Rapoo restored settings mismatch: got %+v, want %+v", actual, s)
		}
	}
	return checkSlot(command, slot)
}
