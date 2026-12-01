package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"mousehub/internal/hub"
)

func scopedProgramsFixture() *nativeUI {
	u := uiFixture("profiles", "endgame")
	u.config.Bindings = []hub.Binding{
		{Process: "cs2.exe", Brand: "lamzu", ProfileID: "game"},
		{Process: "cs2.exe", Brand: "vaxee", ProfileID: "daily"},
		{Process: "cs2.exe", ProfileID: "game"},
	}
	u.state.Config = hub.Clone(u.config)
	return u
}

func TestNativeProfilesSameProcessBrandBadges(t *testing.T) {
	u := scopedProgramsFixture()
	u.config.Bindings = append(u.config.Bindings, hub.Binding{Process: "cs2.exe", Brand: "endgame", ProfileID: "game"})
	u.layout()
	for i, tc := range []struct{ scope, badge string }{
		{"lamzu", "LAMZU"}, {"vaxee", "VAXEE"}, {"", ""}, {"endgame", "Endgame Gear"},
	} {
		if got := u.text.programs[i].brand; got != tc.badge {
			t.Errorf("cs2.exe scope %q displays %q, want %q", tc.scope, got, tc.badge)
		}
		id := "program-card:cs2.exe:" + tc.scope
		h := u.hitAt(hitCenter(t, u, id))
		if h == nil || h.id != id || h.process != "cs2.exe" || h.brand != tc.scope {
			t.Errorf("cs2.exe scope %q got hit %+v", tc.scope, h)
		}
	}
}

func TestNativeProfilesScopedProgramActions(t *testing.T) {
	for _, action := range []string{"click", "drag", "delete"} {
		t.Run(action, func(t *testing.T) {
			u := scopedProgramsFixture()
			e, err := hub.NewEngine(filepath.Join(t.TempDir(), "config.json"), readOnlyHardware{}, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			u.engine, u.results = e, make(chan uiWorkResult, 1)
			u.layout()

			want := slices.Clone(u.config.Bindings)
			switch action {
			case "click":
				p := hitCenter(t, u, "program-card:cs2.exe:lamzu")
				u.pressAt(p)
				u.mouseUp(p)
				want[0].ProfileID = "daily"
			case "drag":
				// The overlapping delete control must still accept a drop on
				// its underlying program card without acting as a delete.
				start := hitCenter(t, u, "profile-card:game")
				end := hitCenter(t, u, "delete:program-card:cs2.exe:vaxee")
				u.pressAt(start)
				u.dragTo(end)
				if u.dropProcess != "cs2.exe" || u.dropBrand != "vaxee" {
					t.Fatalf("drag highlighted scope (%q, %q)", u.dropProcess, u.dropBrand)
				}
				u.mouseUp(end)
				want[1].ProfileID = "game"
			case "delete":
				p := hitCenter(t, u, "delete:program-card:cs2.exe:lamzu")
				u.pressAt(p)
				u.mouseUp(p)
				want = want[1:]
			}

			select {
			case r := <-u.results:
				if r.failed {
					t.Fatal(r.note)
				}
				if got := e.Snapshot().Config.Bindings; !slices.Equal(got, want) {
					t.Fatalf("saved bindings = %+v; want %+v", got, want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("program action did not save")
			}
		})
	}
}

func TestNativeProfilesPagersAppearOnlyWithOverflow(t *testing.T) {
	u := scopedProgramsFixture()
	for i := 2; i < 6; i++ {
		p := u.config.Profiles[0]
		p.ID = fmt.Sprintf("profile-%d", i)
		u.config.Profiles = append(u.config.Profiles, p)
	}
	for i := 3; i < 9; i++ {
		u.config.Bindings = append(u.config.Bindings, hub.Binding{Process: fmt.Sprintf("program-%d.exe", i)})
	}
	u.layout()
	hitCenter(t, u, "profiles-page-next")
	hitCenter(t, u, "programs-page-next")

	u.config.Profiles = u.config.Profiles[:5]
	u.config.Bindings = u.config.Bindings[:8]
	u.profilePage, u.programPage = 1, 1
	u.layout()
	if u.text.profilePages != "" || u.text.programPages != "" {
		t.Fatalf("single-page layout retained pager labels: %q, %q", u.text.profilePages, u.text.programPages)
	}
	for _, h := range u.hits {
		switch h.id {
		case "profiles-page-prev", "profiles-page-next", "programs-page-prev", "programs-page-next":
			t.Errorf("single-page layout offers %s", h.id)
		}
	}
	hitCenter(t, u, "profile-card:daily")
	hitCenter(t, u, "program-card:cs2.exe:lamzu")
}
