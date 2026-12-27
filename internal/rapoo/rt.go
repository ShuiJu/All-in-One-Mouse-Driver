package rapoo

import (
	"mousehub/internal/platform"
)

// RTSettings is the VT2 RT rapid-trigger and tactile/sound configuration.
// Set distinguishes an observed or explicitly configured page from legacy
// profiles that predate these fields.
type RTSettings struct {
	Set bool `json:"set,omitempty"`

	TriggerTravelLeft  int `json:"triggerTravelLeft"`
	TriggerTravelRight int `json:"triggerTravelRight"`

	RTLeft       bool `json:"rtLeft"`
	RTRight      bool `json:"rtRight"`
	RTLevelLeft  int  `json:"rtLevelLeft"`
	RTLevelRight int  `json:"rtLevelRight"`

	FeedbackType          int `json:"feedbackType"`
	VibrationPressLeft    int `json:"vibrationPressLeft"`
	VibrationReleaseLeft  int `json:"vibrationReleaseLeft"`
	VibrationPressRight   int `json:"vibrationPressRight"`
	VibrationReleaseRight int `json:"vibrationReleaseRight"`

	BeepPressLeft    int `json:"beepPressLeft"`
	BeepReleaseLeft  int `json:"beepReleaseLeft"`
	BeepVolumeLeft   int `json:"beepVolumeLeft"`
	BeepPressRight   int `json:"beepPressRight"`
	BeepReleaseRight int `json:"beepReleaseRight"`
	BeepVolumeRight  int `json:"beepVolumeRight"`
}

// IsZero lets Parameters omit the entire object for legacy/non-VT2RT settings.
func (r RTSettings) IsZero() bool { return !r.Set }

func checkLevel(name string, value, minValue, maxValue int) error {
	if value < minValue || value > maxValue {
		return platform.HIDInvalid.Errorf("%s须为 %d–%d", name, minValue, maxValue)
	}
	return nil
}

func (r RTSettings) Validate() error {
	if !r.Set {
		return nil
	}
	for _, item := range []struct {
		name     string
		value    int
		min, max int
	}{
		{"左键触发行程", r.TriggerTravelLeft, 1, 10},
		{"右键触发行程", r.TriggerTravelRight, 1, 10},
		{"左键 RT 行程", r.RTLevelLeft, 1, 10},
		{"右键 RT 行程", r.RTLevelRight, 1, 10},
		{"振动反馈类型", r.FeedbackType, 0, 2},
		{"左键点击反馈", r.VibrationPressLeft, 0, 10},
		{"左键点击反馈释放", r.VibrationReleaseLeft, 0, 10},
		{"右键点击反馈", r.VibrationPressRight, 0, 10},
		{"右键点击反馈释放", r.VibrationReleaseRight, 0, 10},
		{"左键音效", r.BeepPressLeft, 1, 10},
		{"左键音效释放", r.BeepReleaseLeft, 1, 10},
		{"左键音量", r.BeepVolumeLeft, 0, 100},
		{"右键音效", r.BeepPressRight, 1, 10},
		{"右键音效释放", r.BeepReleaseRight, 1, 10},
		{"右键音量", r.BeepVolumeRight, 0, 100},
	} {
		if err := checkLevel(item.name, item.value, item.min, item.max); err != nil {
			return err
		}
	}
	return nil
}

func readRT(display string, l *rtLayout, command exchange) (RTSettings, error) {
	r := RTSettings{Set: true}
	for _, item := range []struct {
		block block
		value *int
	}{
		{l.leftTravel, &r.TriggerTravelLeft}, {l.rightTravel, &r.TriggerTravelRight},
		{l.leftRTLevel, &r.RTLevelLeft}, {l.rightRTLevel, &r.RTLevelRight},
		{l.feedbackType, &r.FeedbackType},
		{l.leftVibrationPress, &r.VibrationPressLeft}, {l.leftVibrationRelease, &r.VibrationReleaseLeft},
		{l.rightVibrationPress, &r.VibrationPressRight}, {l.rightVibrationRelease, &r.VibrationReleaseRight},
		{l.leftBeepPress, &r.BeepPressLeft}, {l.leftBeepRelease, &r.BeepReleaseLeft}, {l.leftBeepVolume, &r.BeepVolumeLeft},
		{l.rightBeepPress, &r.BeepPressRight}, {l.rightBeepRelease, &r.BeepReleaseRight}, {l.rightBeepVolume, &r.BeepVolumeRight},
	} {
		data, err := item.block.read(command)
		if err != nil {
			return RTSettings{}, err
		}
		*item.value = int(data[0])
	}
	for _, item := range []struct {
		block block
		value *bool
	}{{l.leftRT, &r.RTLeft}, {l.rightRT, &r.RTRight}} {
		data, err := item.block.read(command)
		if err != nil {
			return RTSettings{}, err
		}
		if data[0] > 1 {
			return RTSettings{}, platform.HIDProtocol.Errorf("%s 返回未知 RT 开关 0x%02X", display, data[0])
		}
		*item.value = data[0] == 1
	}
	if err := r.Validate(); err != nil {
		return RTSettings{}, platform.HIDProtocol.Errorf("%s 返回无效按键触发设置：%w", display, err)
	}
	return r, nil
}

func applyRTDiff(display string, l *rtLayout, command exchange, prev *RTSettings, r RTSettings) error {
	if err := r.Validate(); err != nil {
		return platform.HIDInvalid.Errorf("%s %w", display, err)
	}
	hasPrev := prev != nil && prev.Set
	if hasPrev && *prev == r {
		return nil
	}
	var old RTSettings
	if hasPrev {
		old = *prev
	}
	write := func(b block, value int) error { return b.update(command, display, 0, byte(value)) }
	for _, item := range []struct {
		block block
		value int
		prev  int
	}{
		{l.feedbackType, r.FeedbackType, old.FeedbackType},
		{l.leftTravel, r.TriggerTravelLeft, old.TriggerTravelLeft}, {l.rightTravel, r.TriggerTravelRight, old.TriggerTravelRight},
		{l.leftRTLevel, r.RTLevelLeft, old.RTLevelLeft}, {l.rightRTLevel, r.RTLevelRight, old.RTLevelRight},
		{l.leftVibrationPress, r.VibrationPressLeft, old.VibrationPressLeft}, {l.leftVibrationRelease, r.VibrationReleaseLeft, old.VibrationReleaseLeft},
		{l.rightVibrationPress, r.VibrationPressRight, old.VibrationPressRight}, {l.rightVibrationRelease, r.VibrationReleaseRight, old.VibrationReleaseRight},
		{l.leftBeepPress, r.BeepPressLeft, old.BeepPressLeft}, {l.leftBeepRelease, r.BeepReleaseLeft, old.BeepReleaseLeft}, {l.leftBeepVolume, r.BeepVolumeLeft, old.BeepVolumeLeft},
		{l.rightBeepPress, r.BeepPressRight, old.BeepPressRight}, {l.rightBeepRelease, r.BeepReleaseRight, old.BeepReleaseRight}, {l.rightBeepVolume, r.BeepVolumeRight, old.BeepVolumeRight},
	} {
		if hasPrev && item.prev == item.value {
			continue
		}
		if err := write(item.block, item.value); err != nil {
			return err
		}
	}
	// Switches are applied last, matching the official SDK order.
	for _, item := range []struct {
		block block
		value bool
		prev  bool
	}{{l.leftRT, r.RTLeft, old.RTLeft}, {l.rightRT, r.RTRight, old.RTRight}} {
		if hasPrev && item.prev == item.value {
			continue
		}
		value := 0
		if item.value {
			value = 1
		}
		if err := write(item.block, value); err != nil {
			return err
		}
	}
	return nil
}
