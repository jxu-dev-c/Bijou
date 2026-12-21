// Package notes keeps what the user and their agent write down about videos
// (#26), each at its time into one, in notes.json beside the settings. It
// holds no UI, so the bijou CLI reads the file when the app does not run;
// only the app writes it.
package notes

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// File is the notes' file in the data directory.
const File = "notes.json"

// Who wrote a note.
const (
	User  = "user"
	Agent = "agent"
)

// Video is the one a note is about: never a slot or a short link, which
// come to name another. Part is a Bilibili video's of several; an episode
// of a season has the id ep and its number, and SeasonID the season's.
type Video struct {
	Source   hub.Source `json:"source"`
	ID       string     `json:"id"`
	Part     int        `json:"part,omitempty"`
	SeasonID int64      `json:"seasonId,omitempty"`
}

// Note is one, At seconds into its video, to AtEnd for a stretch of it;
// without At it is about the whole video. VideoTitle and VideoAuthor are as
// they were when it was written, for a video since taken down.
type Note struct {
	ID          string     `json:"id"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   *time.Time `json:"updatedAt,omitempty"`
	Author      string     `json:"author"` // User or Agent
	Target      Video      `json:"target"`
	At          *float64   `json:"at,omitempty"`
	AtEnd       *float64   `json:"atEnd,omitempty"`
	Text        string     `json:"text"`
	Quote       string     `json:"quote,omitempty"` // what was said there
	Tags        []string   `json:"tags,omitempty"`
	VideoTitle  string     `json:"videoTitle,omitempty"`
	VideoAuthor string     `json:"videoAuthor,omitempty"`
}

var (
	ErrNotFound = errors.New("没有这条笔记")
	errInvalid  = errors.New("invalid note")
)

func (n Note) valid() bool {
	return n.ID != "" && strings.TrimSpace(n.Text) != "" && n.Target.Source.Supported() && n.Target.ID != "" &&
		(n.At != nil || n.AtEnd == nil) && (n.AtEnd == nil || *n.AtEnd >= *n.At)
}

// Store is the notes, newest first. The zero value keeps them in memory
// only. What List gives is never changed after.
type Store struct {
	mu      sync.RWMutex
	path    string
	rows    []Note
	loadErr error
}

// Open reads path, once. A file it cannot read is never written over: the
// store then refuses every change.
func (s *Store) Open(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.path = path
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var rows []Note
	if err == nil {
		err = json.Unmarshal(data, &rows)
	}
	if err == nil && slices.ContainsFunc(rows, func(n Note) bool { return !n.valid() }) {
		err = errInvalid
	}
	if s.loadErr = err; err == nil {
		s.rows = rows
	}
	return err
}

// List is every note, newest first; not to be changed.
func (s *Store) List() ([]Note, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rows, s.loadErr
}

// Get is the note of id.
func (s *Store) Get(id string) (Note, error) {
	rows, err := s.List()
	if err != nil {
		return Note{}, err
	}
	i := slices.IndexFunc(rows, func(n Note) bool { return n.ID == id })
	if i < 0 {
		return Note{}, ErrNotFound
	}
	return rows[i], nil
}

// Add keeps n under an id of its own, created now.
func (s *Store) Add(n Note) (Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n.CreatedAt = time.Now().UTC()
	n.ID = newID(n.CreatedAt)
	n.Text = strings.TrimSpace(n.Text)
	if !n.valid() {
		return Note{}, errInvalid
	}
	return n, s.putLocked(append([]Note{n}, s.rows...))
}

// Edit changes the note of id by change, all but its id and when it was
// created.
func (s *Store) Edit(id string, change func(n *Note)) (Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.rows, func(n Note) bool { return n.ID == id })
	if i < 0 && s.loadErr == nil {
		return Note{}, ErrNotFound
	}
	rows := slices.Clone(s.rows)
	var n Note
	if i >= 0 {
		n = rows[i]
		n.Tags = slices.Clone(n.Tags)
		change(&n)
		now := time.Now().UTC()
		n.ID, n.CreatedAt, n.UpdatedAt = id, rows[i].CreatedAt, &now
		n.Text = strings.TrimSpace(n.Text)
		if !n.valid() {
			return Note{}, errInvalid
		}
		rows[i] = n
	}
	return n, s.putLocked(rows)
}

// Remove deletes the note of id.
func (s *Store) Remove(id string) (Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.rows, func(n Note) bool { return n.ID == id })
	if i < 0 {
		if s.loadErr != nil {
			return Note{}, s.loadErr
		}
		return Note{}, ErrNotFound
	}
	n := s.rows[i]
	return n, s.putLocked(slices.Delete(slices.Clone(s.rows), i, i+1))
}

// putLocked publishes rows once they are written.
func (s *Store) putLocked(rows []Note) error {
	if s.loadErr != nil {
		return s.loadErr
	}
	if s.path != "" {
		data, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		if err := hub.WriteAtomic(s.path, data); err != nil {
			return err
		}
	}
	s.rows = rows
	return nil
}

var idEncoding = base32.NewEncoding("0123456789abcdefghjkmnpqrstvwxyz").WithPadding(base32.NoPadding)

// newID sorts as when it was made does: n_, then the time and 80 random
// bits.
func newID(now time.Time) string {
	var b [16]byte
	binary.BigEndian.PutUint64(b[:8], uint64(now.UnixMilli())<<16)
	rand.Read(b[6:])
	return "n_" + idEncoding.EncodeToString(b[:])
}

// Filter narrows a list: to one video, all its parts where Part is 0, or a
// whole season's by the id ss and its number; to notes with every one of
// Tags, of Sources, and made since Since; to Limit of them, all when 0.
type Filter struct {
	Video   Video
	Sources []hub.Source
	Tags    []string
	Since   time.Time
	Limit   int
}

func (f Filter) match(n Note) bool {
	v, t := f.Video, n.Target
	switch {
	case len(f.Sources) > 0 && !slices.Contains(f.Sources, t.Source), n.CreatedAt.Before(f.Since):
		return false
	case v.ID != "" && v.Source != t.Source:
		return false
	case v.ID != "" && v.ID != t.ID && !(v.SeasonID > 0 && v.SeasonID == t.SeasonID && strings.HasPrefix(v.ID, "ss")):
		return false
	case v.ID != "" && v.Part > 0 && v.Part != max(1, t.Part):
		return false
	}
	for _, tag := range f.Tags {
		if !slices.ContainsFunc(n.Tags, func(have string) bool { return strings.EqualFold(have, tag) }) {
			return false
		}
	}
	return true
}

// Pick is the rows f asks for.
func (f Filter) Pick(rows []Note) []Note {
	out := []Note{}
	for _, n := range rows {
		if f.Limit > 0 && len(out) == f.Limit {
			break
		}
		if f.match(n) {
			out = append(out, n)
		}
	}
	return out
}
