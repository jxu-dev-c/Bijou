package agentapi

import (
	"net/url"
	"strings"

	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/notes"
)

const (
	NotesSchema = "bijou.notes/v1"
	NoteSchema  = "bijou.note/v1"
)

// Notes are the notes a list asks for (#26), newest first.
type Notes struct {
	Schema string       `json:"schema"`
	Live   bool         `json:"live"`
	Items  []notes.Note `json:"items"`
}

// OneNote is one: as shown, added, edited or removed.
type OneNote struct {
	Schema string     `json:"schema"`
	Note   notes.Note `json:"note"`
}

// NotesQuery is a list's, narrowed to those of a video and those with every
// one of Tags.
type NotesQuery struct {
	ListQuery
	Target string // "" for every video's
	Tags   []string
}

func (q NotesQuery) Values() url.Values {
	v := q.ListQuery.Values()
	if q.Target != "" {
		v.Set("target", q.Target)
	}
	if len(q.Tags) > 0 {
		v["tag"] = q.Tags
	}
	return v
}

func ParseNotesQuery(v url.Values) (NotesQuery, error) {
	q, err := ParseListQuery(v)
	return NotesQuery{ListQuery: q, Target: v.Get("target"), Tags: v["tag"]}, err
}

// Pick is the rows q asks for, of the video v; the zero one is every one.
func (q NotesQuery) Pick(rows []notes.Note, v notes.Video, live bool) Notes {
	f := notes.Filter{Video: v, Sources: q.Sources, Tags: q.Tags, Since: q.Since, Limit: q.Limit}
	return Notes{Schema: NotesSchema, Live: live, Items: f.Pick(rows)}
}

// NoteAdd asks for a note. Its target, times and quote are as the command
// line has them; the app resolves them.
type NoteAdd struct {
	Text   string   `json:"text"`
	Target string   `json:"target,omitempty"`
	At     string   `json:"at,omitempty"`
	To     string   `json:"to,omitempty"`
	Quote  string   `json:"quote,omitempty"` // how much of the transcript about At to quote, as 30s
	Tags   []string `json:"tags,omitempty"`
	By     string   `json:"by,omitempty"` // notes.User, the default, or notes.Agent
}

// NoteEdit changes what it holds of the note ID, the rest kept. At and To
// are times into the video, "none" to have none.
type NoteEdit struct {
	ID    string    `json:"id"`
	Text  *string   `json:"text,omitempty"`
	At    *string   `json:"at,omitempty"`
	To    *string   `json:"to,omitempty"`
	Quote *string   `json:"quote,omitempty"` // the words themselves
	Tags  *[]string `json:"tags,omitempty"`
}

// NoteID names a note.
type NoteID struct {
	ID string `json:"id"`
}

func (n NoteAdd) audit() string  { return n.Target }
func (n NoteEdit) audit() string { return n.ID }
func (n NoteID) audit() string   { return n.ID }

// NoteTarget is v as --target takes it, and NoteVideo is the video t names;
// a slot or a short link names none.
func NoteTarget(v notes.Video) Target {
	return Target{Source: v.Source, ID: v.ID, Part: v.Part}
}

func NoteVideo(t Target) notes.Video {
	v := notes.Video{Source: t.Source, ID: t.ID, Part: t.Part}
	if t.Source == hub.Bili && strings.HasPrefix(t.ID, "ss") {
		v.SeasonID = t.Number()
	}
	return v
}

// NotesMarkdown is rows as a document, linked to the videos' own pages, or
// with inApp to where Bijou opens them.
func NotesMarkdown(rows []notes.Note, inApp bool) string {
	return notes.Markdown(rows, func(v notes.Video, sec float64) string {
		if link := NoteTarget(v).AppLink(sec); inApp && link != "" {
			return link
		}
		return NoteTarget(v).Link(sec)
	})
}
