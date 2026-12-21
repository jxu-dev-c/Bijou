package hub

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"time"
)

// Favorite keeps the video metadata available offline. Saving a video is
// independent of watching it, clearing history, or signing out of a site.
type Favorite struct {
	Item
	SavedAt time.Time `json:"savedAt"`
}

// Favorites is a local table keyed by Item.Key, in newest-first order.
// The zero value is an in-memory table. Published snapshots are immutable.
type Favorites struct {
	mu      sync.RWMutex
	path    string
	rows    []Favorite
	keys    map[string]bool
	loadErr error
}

// Open loads the table once at startup. Never overwrite an unreadable file.
func (f *Favorites) Open(path string) error {
	f.path = path
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var rows []Favorite
	if err == nil {
		err = json.Unmarshal(data, &rows)
	}
	f.keys = make(map[string]bool, len(rows))
	if err == nil {
		for _, row := range rows {
			if !row.Source.Supported() || strings.TrimSpace(row.ID) == "" || f.keys[row.Key()] {
				err = errors.New("invalid favorite")
				break
			}
			f.keys[row.Key()] = true
		}
	}
	f.loadErr = err
	if err == nil {
		f.rows = rows
	}
	return err
}

func (f *Favorites) Has(src Source, id string) bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.loadErr == nil && f.keys[Item{Source: src, ID: id}.Key()]
}

// List returns a read-only snapshot. A concurrent Set never changes it.
func (f *Favorites) List() ([]Favorite, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.rows, f.loadErr
}

// Set is idempotent. Publish a change only after the atomic write succeeds.
func (f *Favorites) Set(it Item, on bool) error {
	if !it.Source.Supported() || strings.TrimSpace(it.ID) == "" {
		return errors.New("invalid favorite")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	key := it.Key()
	if f.loadErr != nil || f.keys[key] == on {
		return f.loadErr
	}
	rows := make([]Favorite, 0, len(f.rows)+1)
	if on {
		rows = append(rows, Favorite{Item: it, SavedAt: time.Now().UTC()})
	}
	for _, row := range f.rows {
		if row.Key() != key {
			rows = append(rows, row)
		}
	}
	if f.path != "" {
		data, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		if err := writeAtomic(f.path, data); err != nil {
			return err
		}
	}
	f.rows = rows
	if on {
		if f.keys == nil {
			f.keys = make(map[string]bool)
		}
		f.keys[key] = true
	} else {
		delete(f.keys, key)
	}
	return nil
}
