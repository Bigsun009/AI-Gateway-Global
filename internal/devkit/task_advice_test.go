package devkit

import (
	"context"
	"slices"
	"testing"
)

func TestComposeTaskAdvice(t *testing.T) {
	r, e := CompareRegistry("", nil)
	if e != nil {
		t.Fatal(e)
	}
	getIDs := func(a TaskStackAdvice) []string {
		var ids []string
		for _, p := range a.Profiles {
			ids = append(ids, p.ID)
		}
		return ids
	}
	d := ComposeTaskAdvice(r, TaskAdviceInput{Desktop: true})
	if !slices.Equal(getIDs(d), []string{"go-desktop"}) || d.InventoryState != "unavailable" {
		t.Fatal(d)
	}
	hybrid := TaskAdviceInput{Choices: []TaskPreference{{"language", "go", ""}, {"gui", "gio", "fairy"}, {"compute", "rust", ""}, {"storage", "sqlite", "go-pebble"}}, Desktop: true, MentionProfiles: []string{"go-gui", "go-indexed", "go-gui-gio"}}
	a := ComposeTaskAdvice(r, hybrid)
	if !slices.Equal(getIDs(a), []string{"go-graphics", "go-sql", "rust-native"}) || !slices.Equal(a.MentionedProfiles, []string{"go-graphics"}) || len(a.Choices) != 4 {
		t.Fatal(a)
	}
	for _, p := range a.Profiles {
		for _, id := range append(append([]string(nil), p.Required...), p.Optional...) {
			if id == "fairy" || id == "go-pebble" || id == "go-bbolt" || id == "rust-redb" {
				t.Fatal("overridden option", p.ID, id)
			}
		}
	}
	// Composition did not mutate the source catalogue.
	orig, e := SelectRegistryProfile(r, "go-graphics")
	if e != nil || !slices.Contains(orig.Profile.Optional, "go-bbolt") {
		t.Fatal(orig, e)
	}
	x := ComposeTaskAdvice(r, TaskAdviceInput{Desktop: true, Ambiguous: true})
	if x.State != "clarification_needed" || len(x.Profiles) != 0 {
		t.Fatal(x)
	}
	y := ComposeTaskAdvice(r, TaskAdviceInput{})
	if y.State != "no_task_selection" || len(y.Profiles) != 0 {
		t.Fatal(y)
	}
	p, e := QueryContextualProfile(context.Background(), "go-desktop", hybrid)
	if e != nil || !slices.Contains(p.ProfileConflicts, "fairy") || p.Profile.ID != "go-desktop" {
		t.Fatal(p, e)
	}
	if _, e = QueryContextualProfile(context.Background(), "../../secret", hybrid); e == nil {
		t.Fatal("unknown profile accepted")
	}
}
