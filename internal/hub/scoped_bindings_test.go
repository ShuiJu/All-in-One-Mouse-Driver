package hub

import (
	"slices"
	"testing"
)

func TestBindScopedPreservesOtherAssociations(t *testing.T) {
	c := DefaultConfig()
	for _, b := range []Binding{
		{Process: "cs2.exe", Brand: "lamzu", ProfileID: "game"},
		{Process: "cs2.exe", Brand: "vaxee", ProfileID: "daily"},
		{Process: "cs2.exe", ProfileID: "game"},
	} {
		if err := c.BindScoped(b.Process, b.Brand, b.ProfileID); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.BindScoped(`C:\Games\CS2.EXE`, "vaxee", ""); err != nil {
		t.Fatal(err)
	}
	if err := c.BindScoped("cs2.exe", "", "daily"); err != nil {
		t.Fatal(err)
	}
	want := []Binding{
		{Process: "cs2.exe", Brand: "lamzu", ProfileID: "game"},
		{Process: "cs2.exe", Brand: "vaxee"},
		{Process: "cs2.exe", ProfileID: "daily"},
	}
	if !slices.Equal(c.Bindings, want) {
		t.Fatalf("bindings = %+v, want %+v", c.Bindings, want)
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestBindScopedRejectsInvalidAssociationsWithoutMutation(t *testing.T) {
	c := DefaultConfig()
	if err := c.BindScoped("cs2.exe", "lamzu", "game"); err != nil {
		t.Fatal(err)
	}
	original := slices.Clone(c.Bindings)
	for _, b := range []Binding{
		{Process: "cs2.exe", Brand: "lamzu", ProfileID: "missing"},
		{Process: "cs2.exe", Brand: "unknown", ProfileID: "daily"},
		{Process: "cs2.txt", Brand: "lamzu", ProfileID: "daily"},
	} {
		if err := c.BindScoped(b.Process, b.Brand, b.ProfileID); err == nil {
			t.Errorf("accepted invalid association %+v", b)
		}
	}
	if !slices.Equal(c.Bindings, original) {
		t.Fatalf("invalid association modified bindings: %+v", c.Bindings)
	}
}
