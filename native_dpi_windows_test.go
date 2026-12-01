package main

import "testing"

func TestFitStartupWindow(t *testing.T) {
	desktop := rect{0, 0, 3840, 2120}
	frame96 := rect{-8, -31, 8, 8}
	frame144 := rect{-12, -46, 12, 12}
	frame192 := rect{-16, -61, 16, 16}
	for _, tc := range []struct {
		name        string
		dpi         int32
		work, frame rect
		want        rect
	}{
		{"100%", 96, desktop, frame96, rect{1272, 640, 2568, 1479}},
		{"125%", 120, desktop, rect{-10, -38, 10, 10}, rect{1110, 536, 2730, 1584}},
		{"150%", 144, desktop, frame144, rect{948, 431, 2892, 1689}},
		{"200%", 192, desktop, frame192, rect{624, 221, 3216, 1898}},
		// These offset work areas limit different axes. Both leave at least
		// 40 pixels per edge and retain an exact 16:10 client area.
		{"width-limited", 192, rect{120, -30, 1395, 1020}, frame192, rect{165, 96, 1349, 893}},
		{"height-limited", 144, rect{-640, 60, 1060, 883}, frame144, rect{-346, 102, 766, 840}},
		{"room for a client but not full margins", 96, rect{10, 20, 120, 125}, frame96, rect{49, 48, 81, 97}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := fitStartupWindow(tc.work, tc.frame, tc.dpi)
			if !ok || got != tc.want {
				t.Errorf("window bounds = %+v (fits: %t), want %+v", got, ok, tc.want)
			}
		})
	}
}

func TestFitStartupWindowCannotFitFrame(t *testing.T) {
	if bounds, ok := fitStartupWindow(rect{0, 0, 80, 32}, rect{-8, -31, 8, 8}, 96); ok {
		t.Errorf("window bounds %+v unexpectedly fit in a work area shorter than the frame", bounds)
	}
}
