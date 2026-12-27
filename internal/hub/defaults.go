package hub

import "mousehub/internal/rapoo"

// The optical policy is used only after the receiver has been opted in.
// A zero debounce value leaves the stored delay unchanged.
func EffectiveOptical(o rapoo.OpticalSettings) rapoo.OpticalSettings {
	if o.Set {
		return o
	}
	return rapoo.OpticalSettings{Set: true, KeyScanHz: 8000, DisableReleaseFloor: true}
}

func defaultMoondropParameters() *Parameters {
	return &Parameters{MicGainEnabled: true, MicGain: 15, MicENC: false}
}
