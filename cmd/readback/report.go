package main

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"mousehub/internal/endgame"
	"mousehub/internal/moondrop"
	"mousehub/internal/rapoo"
)

type report struct {
	Devices         []deviceReadback  `json:"devices"`
	DiscoveryErrors map[string]string `json:"discoveryErrors,omitempty"`
}

type deviceReadback struct {
	Brand    string            `json:"brand"`
	Path     string            `json:"path"`
	Model    string            `json:"model"`
	Pages    map[string]string `json:"pages,omitempty"`
	Settings *endgame.Settings `json:"settings,omitempty"`
	MousePID uint16            `json:"mousePID,omitempty"`
	Battery  *int              `json:"battery,omitempty"`
	Charging *bool             `json:"charging,omitempty"`
	Error    string            `json:"error,omitempty"`
	Headset  *headsetReadback  `json:"headset,omitempty"`
	Rapoo    *rapoo.Settings   `json:"rapoo,omitempty"`
}

type headsetReadback struct {
	Online   bool   `json:"online"`
	Firmware string `json:"firmware,omitempty"`
	Battery  *int   `json:"battery,omitempty"`
	ENC      *bool  `json:"micEnc,omitempty"`
	GainOn   *bool  `json:"micGainEnabled,omitempty"`
	Gain     *int   `json:"micGain,omitempty"` // dB
}

func moondropReadback(d moondrop.DeviceInfo, s moondrop.Snapshot, err error) deviceReadback {
	entry := deviceReadback{Brand: "moondrop", Path: d.Path, Model: d.Model()}
	if err != nil && !errors.Is(err, moondrop.ErrHeadsetOffline) {
		entry.Error = err.Error()
	}
	if !s.Online && entry.Error != "" {
		return entry // Link status is unknown, not explicitly offline.
	}
	entry.Headset = &headsetReadback{Online: s.Online}
	if s.Online {
		entry.Headset.Firmware, entry.Headset.Battery = s.Firmware, s.Battery
		if s.ENCSupported {
			entry.Headset.ENC = &s.MicENC
		}
		if s.GainSupported {
			entry.Headset.GainOn, entry.Headset.Gain = &s.MicGainEnabled, &s.MicGain
		}
	}
	return entry
}

func (r *report) addDiscoveryError(brand string, err error) {
	if err == nil {
		return
	}
	if r.DiscoveryErrors == nil {
		r.DiscoveryErrors = make(map[string]string)
	}
	r.DiscoveryErrors[brand] = err.Error()
}

func (r *report) sortDevices() {
	// The selected control path distinguishes identical models and stays the
	// same when a receiver stops reporting its mouse's identity.
	slices.SortFunc(r.Devices, func(a, b deviceReadback) int {
		return cmp.Or(cmp.Compare(a.Brand, b.Brand),
			cmp.Compare(strings.ToLower(a.Path), strings.ToLower(b.Path)),
			cmp.Compare(a.Path, b.Path))
	})
}
