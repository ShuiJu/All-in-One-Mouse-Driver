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

type manualSaveHardware struct {
	device hub.Device
	writes int
}

func (hw *manualSaveHardware) Discover(map[string]bool) ([]hub.Device, error) {
	return []hub.Device{hw.device}, nil
}

func (hw *manualSaveHardware) Battery(hub.Device) (*int, *bool) {
	return hw.device.Battery, hw.device.Charging
}

func (hw *manualSaveHardware) Apply(_ hub.Device, p hub.Parameters) error {
	hw.writes++
	hw.device.Applied = &p
	return nil
}

func TestManualSaveIntent(t *testing.T) {
	u := uiFixture("profiles", "endgame")
	hw := &manualSaveHardware{device: u.state.Devices[0]}
	e, err := hub.NewEngine(filepath.Join(t.TempDir(), "config.json"), hw,
		func() (string, error) { return "notepad.exe", nil }, func() map[string]bool { return nil })
	if err != nil {
		t.Fatal(err)
	}
	u.engine, u.results = e, make(chan uiWorkResult, 1)
	u.layout()
	wait := func(want int) {
		t.Helper()
		select {
		case r := <-u.results:
			if r.failed || hw.writes != want {
				t.Fatalf("result %+v, writes %d, want %d", r, hw.writes, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("save did not complete")
		}
		u.busy = false
		u.state = e.Snapshot()
		u.loadDraft()
	}
	u.commitProfileEdit(func() { u.config.AutoEnabled = false })
	wait(0)
	e.Tick()
	u.bindProgram("cs2.exe", "", "game")
	wait(0)
	u.save()
	wait(0)
	u.view, u.editingProfile = "parameters", "game"
	u.layout()
	u.save()
	wait(1)
	e.Tick()
	u.editingProfile = "daily"
	if got := u.committedProfileName(e.Snapshot()); got != "游戏配置" {
		t.Fatalf("manual profile replaced: %s", got)
	}
}

func TestDirtyUIRetainsOriginalRevisionAcrossEngineUpdate(t *testing.T) {
	e, err := hub.NewEngine(filepath.Join(t.TempDir(), "config.json"), readOnlyHardware{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	u := uiFixture("profiles", "endgame")
	u.engine, u.visible = e, true
	u.state = e.Snapshot()
	u.loadDraft()
	u.config.Profiles[0].Name = "Work"
	u.dirty = true
	other := e.Snapshot().Config
	if err := other.BindScoped("late.exe", "", "game"); err != nil {
		t.Fatal(err)
	}
	if err := e.Update(other); err != nil {
		t.Fatal(err)
	}
	u.onEngineUpdate()
	base, draft := u.draftSave()
	if err := e.UpdateIfRevision(base, draft); err != nil {
		t.Fatal(err)
	}
	got := e.Snapshot().Config
	if got.Profiles[0].Name != "Work" || len(got.Bindings) != 1 || got.Bindings[0].Process != "late.exe" {
		t.Fatal("UI lost draft or independent engine commit")
	}
}
