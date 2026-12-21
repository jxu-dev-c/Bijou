package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/notes"
)

// Notes (#26): the app alone writes them, whose store then holds each
// change of several bijous at once.

func noteError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, notes.ErrNotFound):
		return agentapi.NewError(agentapi.CodeNotFound, notes.ErrNotFound.Error())
	}
	return agentapi.NewError(agentapi.CodeInternal, "笔记没能保存或读取，原来的文件没有改动")
}

func oneNote(n notes.Note, err error) (agentapi.OneNote, error) {
	return agentapi.OneNote{Schema: agentapi.NoteSchema, Note: n}, noteError(err)
}

func (b *agentBridge) Notes(ctx context.Context, q agentapi.NotesQuery) (agentapi.Notes, error) {
	var v notes.Video
	if q.Target != "" {
		t, err := agentapi.ParseTarget(q.Target)
		if err != nil {
			return agentapi.Notes{}, err
		}
		switch {
		case t.Slot != "":
			found, err := b.find(ctx, t)
			if err != nil {
				return agentapi.Notes{}, err
			}
			t = found.Target
		case !t.Concrete():
			found, err := b.recorded(ctx, t)
			if err != nil {
				return agentapi.Notes{}, err
			}
			t = found.Target
		}
		v = agentapi.NoteVideo(t)
	}
	rows, err := b.app.notes.List()
	if err != nil {
		return agentapi.Notes{}, noteError(err)
	}
	return q.Pick(rows, v, true), nil
}

func (b *agentBridge) Note(_ context.Context, id string) (agentapi.OneNote, error) {
	return oneNote(b.app.notes.Get(id))
}

func (b *agentBridge) NoteRemove(_ context.Context, id string) (agentapi.OneNote, error) {
	return oneNote(b.app.notes.Remove(id))
}

func (b *agentBridge) NoteAdd(ctx context.Context, q agentapi.NoteAdd) (agentapi.OneNote, error) {
	none := agentapi.OneNote{}
	bad := func(message string) (agentapi.OneNote, error) {
		return none, agentapi.NewError(agentapi.CodeBadRequest, message)
	}
	n := notes.Note{Text: q.Text, Author: notes.User, Tags: noteTags(q.Tags)}
	if strings.TrimSpace(q.Text) == "" {
		return bad("笔记没有内容")
	}
	switch q.By {
	case "", notes.User:
	case notes.Agent:
		n.Author = notes.Agent
	default:
		return bad("--by 只能是 user 或 agent")
	}
	t, err := agentapi.ParseTarget(q.Target)
	if err != nil {
		return none, err
	}
	var around time.Duration
	if q.Quote != "" {
		if around, err = time.ParseDuration(q.Quote); err != nil || around <= 0 || around > 30*time.Minute {
			return bad("--quote 是引用多长的字幕，如 30s")
		}
	}
	asked := time.Now() // before what the site takes to answer
	v, err := b.recorded(ctx, t)
	if err != nil {
		return none, err
	}
	n.Target = agentapi.NoteVideo(v.Target)
	n.Target.SeasonID = v.SeasonID
	n.VideoTitle, n.VideoAuthor = v.Title, v.Author
	if v.PartTitle != "" && v.PartTitle != v.Title {
		n.VideoTitle += " · " + v.PartTitle
	}
	if q.At == "" && (q.To != "" || q.Quote != "") {
		q.At = "now"
	}
	if q.At != "" {
		if v.Live {
			return bad("直播没有可以记下的时间点")
		}
		at, err := v.seconds(q.At, asked)
		if err != nil {
			return none, err
		}
		n.At = &at
	}
	if q.To != "" {
		to, err := v.seconds(q.To, asked)
		if err != nil {
			return none, err
		}
		if to < *n.At {
			return bad("--to 在 --at 之前")
		}
		n.AtEnd = &to
	}
	if around > 0 {
		if n.Quote, err = b.quote(ctx, v, *n.At, n.AtEnd, around); err != nil {
			return none, err
		}
	}
	return oneNote(b.app.notes.Add(n))
}

// seconds is where in v the time argument s is, now being where v played at
// asked.
func (v agentVideo) seconds(s string, asked time.Time) (float64, error) {
	t, err := agentapi.ParseTime(s)
	if err != nil {
		return 0, err
	}
	pos := 0.0
	if t.Now {
		if v.Player == nil || v.Player.IsLive {
			return 0, agentapi.NewError(agentapi.CodeBadRequest, "这个视频没有在播放，时间要写成 12:34 这样")
		}
		pos = v.Player.At(asked)
	}
	sec := max(0, t.Resolve(pos))
	if d := v.Duration.Seconds(); d > 0 && sec > d+1 {
		if !t.Now {
			return 0, agentapi.NewError(agentapi.CodeBadRequest, "时间 "+s+" 超出了视频长度 "+agentapi.Clock(d))
		}
		sec = d
	}
	return agentSec(time.Duration(sec * float64(time.Second))), nil
}

func (b *agentBridge) NoteEdit(_ context.Context, q agentapi.NoteEdit) (agentapi.OneNote, error) {
	old, err := b.app.notes.Get(q.ID)
	if err != nil {
		return oneNote(old, err)
	}
	if q.Text != nil && strings.TrimSpace(*q.Text) == "" {
		return agentapi.OneNote{}, agentapi.NewError(agentapi.CodeBadRequest, "笔记没有内容")
	}
	at, to := old.At, old.AtEnd
	for _, x := range []struct {
		given *string
		into  **float64
	}{{q.At, &at}, {q.To, &to}} {
		if x.given == nil {
			continue
		}
		if *x.given == "none" {
			*x.into = nil
			continue
		}
		sec, err := agentVideo{}.seconds(*x.given, time.Time{})
		if err != nil {
			return agentapi.OneNote{}, err
		}
		*x.into = &sec
	}
	if at == nil && q.To == nil {
		to = nil
	}
	if to != nil && (at == nil || *to < *at) {
		return agentapi.OneNote{}, agentapi.NewError(agentapi.CodeBadRequest, "--to 要在 --at 之后")
	}
	return oneNote(b.app.notes.Edit(q.ID, func(n *notes.Note) {
		n.At, n.AtEnd = at, to
		if q.Text != nil {
			n.Text = *q.Text
		}
		if q.Quote != nil {
			n.Quote = strings.TrimSpace(*q.Quote)
		}
		if q.Tags != nil {
			n.Tags = noteTags(*q.Tags)
		}
	}))
}

// noteTags are tags without a leading #, blanks and repeats.
func noteTags(tags []string) []string {
	var out []string
	for _, t := range tags {
		if t = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(t), "#")); t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func (b *agentBridge) quote(ctx context.Context, v agentVideo, at float64, end *float64, around time.Duration) (string, error) {
	return "", agentapi.NewError(agentapi.CodeUnsupported, "还不能引用字幕")
}
