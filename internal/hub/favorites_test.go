package hub

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFavoritesPersistAcrossSources(t *testing.T) {
	path := filepath.Join(t.TempDir(), "favorites.json")
	var f Favorites
	if err := f.Open(path); err != nil {
		t.Fatal(err)
	}
	b := Item{Source: Bili, ID: "same", Ref: 42, Title: "First", Duration: time.Minute}
	y := Item{Source: YouTube, ID: "same", Title: "Second"}
	for _, item := range []Item{b, y, b} {
		if err := f.Set(item, true); err != nil {
			t.Fatal(err)
		}
	}
	before, err := f.List()
	if err != nil || len(before) != 2 || before[0].Item != y || before[1].Item != b || before[1].SavedAt.IsZero() {
		t.Fatalf("favorites: %+v %v", before, err)
	}
	if err := f.Set(b, false); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(b, false); err != nil {
		t.Fatal(err)
	}
	var reopened Favorites
	if err := reopened.Open(path); err != nil {
		t.Fatal(err)
	}
	got, err := reopened.List()
	if err != nil || len(got) != 1 || got[0] != before[0] || !reopened.Has(YouTube, "same") || reopened.Has(Bili, "same") || before[1].Item != b {
		t.Fatalf("after reopening: %+v %v", got, err)
	}
}

func TestFavoritesRejectBadWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "favorites.json")
	var f Favorites
	if err := f.Open(path); err != nil {
		t.Fatal(err)
	}
	for _, item := range []Item{{Source: Bili}, {Source: "old", ID: "abc"}} {
		if err := f.Set(item, true); err == nil {
			t.Errorf("accepted %+v", item)
		}
	}
	it := Item{Source: YouTube, ID: "abc"}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(it, true); err == nil || f.Has(it.Source, it.ID) {
		t.Fatal("published a failed write")
	}
	bad := filepath.Join(t.TempDir(), "favorites.json")
	if err := os.WriteFile(bad, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	var damaged Favorites
	if damaged.Open(bad) == nil || damaged.Set(it, true) == nil {
		t.Fatal("overwrote damaged file")
	}
}
