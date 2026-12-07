package main

import (
	"testing"

	"mousehub/internal/hub"
)

func TestMoondropAssetSelection(t *testing.T) {
	for _, model := range []string{"MOONDROP GM01", "MOONDROP GM01 Pro"} {
		d := hub.Device{Brand: "moondrop", MouseModel: model, IdentityStatus: hub.IdentityCurrent}
		if key := mouseAssetKey(&d); key != "moondrop-gm01" {
			t.Errorf("online %s selected %q", model, key)
		}
		d.Status = "离线"
		if key := mouseAssetKey(&d); key != "" {
			t.Errorf("offline status selected %q", key)
		}
		d.Status = ""
		for _, status := range []string{hub.IdentityUnavailable, hub.IdentityCached, hub.IdentityDisconnected} {
			d.IdentityStatus = status
			if key := mouseAssetKey(&d); key != "" {
				t.Errorf("identity %q selected %q", status, key)
			}
		}
	}
}

func TestEmbeddedMoondropAssetAlpha(t *testing.T) {
	b, err := loadPNGAsset("moondrop-gm01")
	if err != nil {
		t.Fatal(err)
	}
	if b.w != 445 || b.h != 520 {
		t.Fatalf("asset dimensions: %d×%d", b.w, b.h)
	}
	for _, p := range [][2]int{{0, 0}, {b.w - 1, b.h - 1}, {b.w * 3 / 5, b.h / 3}} {
		if a := b.bgra[(p[1]*b.w+p[0])*4+3]; a != 0 {
			t.Errorf("background sample %v has alpha %d", p, a)
		}
	}
	var opaque, antialiased bool
	for i := 3; i < len(b.bgra); i += 4 {
		a := b.bgra[i]
		opaque = opaque || a == 255
		antialiased = antialiased || (a > 0 && a < 255)
	}
	if !opaque || !antialiased {
		t.Fatal("expected opaque subject and antialiased edges")
	}
}
