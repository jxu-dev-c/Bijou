package profile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUpgradePreservesTheExistingProfile(t *testing.T) {
	root := t.TempDir()
	current := filepath.Join(root, "Bijou")
	legacy := filepath.Join(root, "Douyin")
	if got := Dir(root); got != current {
		t.Fatalf("new installation: %q", got)
	}
	for _, dir := range []string{current, legacy} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	put := func(dir, file string) {
		if err := os.WriteFile(filepath.Join(dir, file), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(current, "app.log")
	put(legacy, "hub.json")
	if got := Dir(root); got != legacy {
		t.Fatalf("existing history: %q", got)
	}
	put(current, "settings.json")
	if got := Dir(root); got != current {
		t.Fatalf("explicit new profile: %q", got)
	}
	if _, err := os.Stat(filepath.Join(legacy, "hub.json")); err != nil {
		t.Fatal(err)
	}
}
