package main

import (
	"cmp"
	"slices"
	"strings"

	"mousehub/internal/endgame"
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
	Error    string            `json:"error,omitempty"`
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
