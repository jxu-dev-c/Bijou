// Package profile locates the shared desktop and TV settings directory.
package profile

import (
	"os"
	"path/filepath"
)

// Dir uses Bijou for new profiles. Existing installations must keep their
// sessions, history and settings without moving or copying private files.
func Dir(root string) string {
	current := filepath.Join(root, "Bijou")
	// A log or an empty directory can be created before the settings load.
	if !populated(current) {
		legacy := filepath.Join(root, "Douyin")
		if populated(legacy) {
			return legacy
		}
	}
	return current
}

func populated(dir string) bool {
	for _, file := range []string{"settings.json", "hub.json", "bilibili-session.json", "bilibili-device.json", "youtube-session.json", "webdav.json"} {
		if _, err := os.Stat(filepath.Join(dir, file)); !os.IsNotExist(err) {
			return true
		}
	}
	return false
}
