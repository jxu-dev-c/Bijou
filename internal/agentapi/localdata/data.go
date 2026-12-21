package localdata

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/notes"
)

// The app's files, in agentapi.Paths.Data.
const (
	hubFile       = "hub.json"
	favoritesFile = "favorites.json"
	downloadsFile = "youtube-downloads.json"
	notesFile     = notes.File
)

// Dir reads the files of an app that does not run.
type Dir struct{ Paths agentapi.Paths }

// Allowed is agent_disabled where the user has not let the agent read: the
// switch holds for the files as it does for the running app.
func (d Dir) Allowed() error {
	if !agentapi.OfflineStatus(d.Paths).AgentRead {
		return agentapi.ReadDisabled()
	}
	return nil
}

// unreadable says a file could not be read, not what it holds.
func unreadable(file string) error {
	return agentapi.NewError(agentapi.CodeInternal, "无法读取 "+file)
}

func (d Dir) Config(key string) (agentapi.Config, error) {
	raw, err := os.ReadFile(d.Paths.Settings)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return agentapi.Config{}, unreadable("settings.json")
	}
	return Config(raw, key, false)
}

func (d Dir) log() (*hub.Log, error) {
	l, err := hub.OpenLog(filepath.Join(d.Paths.Data, hubFile))
	if err != nil {
		return nil, unreadable(hubFile)
	}
	return l, nil
}

func (d Dir) History(q agentapi.ListQuery) (agentapi.History, error) {
	l, err := d.log()
	if err != nil {
		return agentapi.History{}, err
	}
	return History(l, q, false), nil
}

func (d Dir) Searches(q agentapi.ListQuery) (agentapi.Searches, error) {
	l, err := d.log()
	if err != nil {
		return agentapi.Searches{}, err
	}
	return Searches(l, q, false), nil
}

func (d Dir) Favorites() (agentapi.Favorites, error) {
	var f hub.Favorites
	if err := f.Open(filepath.Join(d.Paths.Data, favoritesFile)); err != nil {
		return agentapi.Favorites{}, unreadable(favoritesFile)
	}
	rows, _ := f.List()
	return agentapi.FavoritesOf(rows, false), nil
}

func (d Dir) notes() ([]notes.Note, error) {
	var s notes.Store
	if err := s.Open(filepath.Join(d.Paths.Data, notesFile)); err != nil {
		return nil, unreadable(notesFile)
	}
	return s.List()
}

// Notes are those q asks for. Only the app knows what a slot plays, a short
// link opens or an av number's BV is.
func (d Dir) Notes(q agentapi.NotesQuery) (agentapi.Notes, error) {
	var v notes.Video
	if q.Target != "" {
		t, err := agentapi.ParseTarget(q.Target)
		if err != nil {
			return agentapi.Notes{}, err
		}
		if !t.Concrete() {
			return agentapi.Notes{}, agentapi.NewError(agentapi.CodeAppNotRunning, "Bijou 没有运行，认不出这个目标；可以用 bili:BV… 或 youtube:<视频 ID>")
		}
		v = agentapi.NoteVideo(t)
	}
	rows, err := d.notes()
	if err != nil {
		return agentapi.Notes{}, err
	}
	return q.Pick(rows, v, false), nil
}

func (d Dir) Note(id string) (agentapi.OneNote, error) {
	rows, err := d.notes()
	if err != nil {
		return agentapi.OneNote{}, err
	}
	for _, n := range rows {
		if n.ID == id {
			return agentapi.OneNote{Schema: agentapi.NoteSchema, Note: n}, nil
		}
	}
	return agentapi.OneNote{}, agentapi.NewError(agentapi.CodeNotFound, notes.ErrNotFound.Error())
}

func (d Dir) Downloads() (agentapi.Downloads, error) {
	items, err := ReadDownloads(filepath.Join(d.Paths.Data, downloadsFile))
	return agentapi.Downloads{Schema: agentapi.DownloadsSchema, Items: items}, err
}

// History is the watch log's, without what the user cleared or deleted.
func History(l *hub.Log, q agentapi.ListQuery, live bool) agentapi.History {
	return agentapi.History{Schema: agentapi.HistorySchema, Live: live, Scope: agentapi.HistoryLocal, Items: q.Pick(l.Visible(l.Recent(0)))}
}

// Searches are the watch log's; one typed for every source answers any
// --source.
func Searches(l *hub.Log, q agentapi.ListQuery, live bool) agentapi.Searches {
	out := agentapi.Searches{Schema: agentapi.SearchesSchema, Live: live, Items: []agentapi.Search{}}
	for _, s := range l.Searches(0) {
		if q.Limit > 0 && len(out.Items) == q.Limit {
			break
		}
		if s.Source == "" || q.Has(s.Source) {
			out.Items = append(out.Items, agentapi.Search{Query: s.Text, Source: s.Source, At: s.At})
		}
	}
	return out
}

// ReadDownloads reads youtube-downloads.json, whose records hold the
// streams' parameters too, which are not given out.
func ReadDownloads(path string) ([]agentapi.Download, error) {
	out := []agentapi.Download{}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	var jobs []struct {
		VideoID, Title, Dst, Error string
		Completed                  bool
	}
	if err == nil {
		err = json.Unmarshal(raw, &jobs)
	}
	if err != nil {
		return nil, unreadable(downloadsFile)
	}
	for _, j := range jobs {
		if j.VideoID != "" {
			out = append(out, agentapi.Download{Source: hub.YouTube, ID: j.VideoID, Title: j.Title, Path: j.Dst, Completed: j.Completed, Error: agentapi.PublicText(j.Error)})
		}
	}
	return out, nil
}
