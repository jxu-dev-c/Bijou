// Package transcript gives what a video says, whichever way its site or the
// app has it, as one bijou.transcript/v1 (#24), and keeps it on disk. It
// talks to the sites through the app's clients, so only the app uses it:
// what it answers with is internal/agentapi's.
package transcript

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// keepFor is how long a site's subtitles are kept; what the user paid an ASR
// service for is for good.
const keepFor = 7 * 24 * time.Hour

// Video is the one asked about, its target concrete: for Bilibili also the
// BV and cid its player is asked with.
type Video struct {
	Target     agentapi.Target
	Title      string
	BVID       string
	CID        int64
	Duration   time.Duration
	Restricted string // why this account may not play all of it, "" where it may
}

// Options choose the track: Lang and Kind where given, else the surest in
// the video's own language.
type Options struct {
	Lang, Kind string
	Refresh    bool // past what is kept on disk
}

// Source has the transcripts. Bili and YT are the sites' clients; Ask waits
// for a turn to ask the site and then runs fn; Live is what the app's AI
// subtitles have of v, if they run on it. Dir is where they are kept, "" not
// to.
type Source struct {
	Dir  string
	Bili func(ctx context.Context) (bili.Service, error)
	YT   func(ctx context.Context) (yt.Service, error)
	Ask  func(ctx context.Context, src hub.Source, fn func(ctx context.Context) error) error
	Live func(ctx context.Context, v Video) (agentapi.Transcript, bool)
}

// track is one a site has, and how to get it.
type track struct {
	agentapi.SubtitleTrack
	machineTranslated bool // by its site, as Bilibili's ai-en of a Chinese video
	fetch             func(ctx context.Context) ([]agentapi.Segment, error)
	translate         func(ctx context.Context, lang string) ([]agentapi.Segment, error)
}

// Get is v's transcript. It never comes empty: without one the error tells
// why.
func (s Source) Get(ctx context.Context, v Video, o Options) (agentapi.Transcript, error) {
	switch o.Kind {
	case agentapi.KindASR:
		if t, ok := s.ASR(v, o.Lang); ok {
			return t, nil
		}
		return agentapi.Transcript{}, NoTranscript("这个视频还没有整片转写过")
	case agentapi.KindAISub:
		if t, ok := s.live(ctx, v, o.Lang); ok {
			return t, nil
		}
		return agentapi.Transcript{}, NoTranscript("AI 字幕没有在这个视频上运行，或还没有转写出内容")
	}
	t, err := s.site(ctx, v, o)
	if err == nil || o.Kind != "" {
		return t, err
	}
	// The app's own, where the site has none for this account.
	if t, ok := s.ASR(v, o.Lang); ok {
		return t, nil
	}
	if agentapi.Code(err) != agentapi.CodeInternal {
		if t, ok := s.live(ctx, v, o.Lang); ok {
			return t, nil
		}
	}
	return t, err
}

// NoTranscript is the error of a video with none.
func NoTranscript(why string) error {
	return agentapi.NewError(agentapi.CodeNoTranscript, why)
}

func (s Source) live(ctx context.Context, v Video, lang string) (agentapi.Transcript, bool) {
	if s.Live == nil {
		return agentapi.Transcript{}, false
	}
	t, ok := s.Live(ctx, v)
	if !ok || len(t.Segments) == 0 || lang != "" && t.Lang != "" && !SameLang(t.Lang, lang) {
		return agentapi.Transcript{}, false
	}
	s.fill(&t, v)
	t.Kind, t.Complete = agentapi.KindAISub, false
	return t, true
}

func (s Source) fill(t *agentapi.Transcript, v Video) {
	t.Schema, t.Title = agentapi.TranscriptSchema, v.Title
	t.Target = agentapi.VideoTarget{Target: v.Target, CID: v.CID}
}

// Tracks are the transcripts v has.
func (s Source) Tracks(ctx context.Context, v Video) ([]agentapi.SubtitleTrack, error) {
	list, err := s.list(ctx, &v)
	var out []agentapi.SubtitleTrack
	for _, t := range list {
		out = append(out, t.SubtitleTrack)
	}
	if t, ok := s.live(ctx, v, ""); ok {
		out = append(out, agentapi.SubtitleTrack{Lang: t.Lang, Label: t.Label, Kind: t.Kind})
	}
	if t, ok := s.ASR(v, ""); ok {
		out = append(out, agentapi.SubtitleTrack{Lang: t.Lang, Label: t.Label, Kind: t.Kind})
	}
	if len(out) > 0 {
		return out, nil
	}
	return nil, err
}

// site is one of the site's own tracks, from disk where it is kept.
func (s Source) site(ctx context.Context, v Video, o Options) (agentapi.Transcript, error) {
	if v.Restricted != "" {
		return agentapi.Transcript{}, agentapi.NewError(agentapi.CodeRestricted, v.Restricted)
	}
	translated := o.Kind == agentapi.KindTranslated
	if !o.Refresh {
		var kept []track
		for _, t := range s.keptTracks(v) {
			kept = append(kept, track{SubtitleTrack: t.SubtitleTrack, machineTranslated: t.MachineTranslated})
		}
		name := agentapi.SubtitleTrack{Lang: o.Lang, Kind: o.Kind}
		if t, ok := choose(kept, o.Lang, o.Kind); ok && !translated {
			name = t.SubtitleTrack
		}
		if t, ok := s.read(v, name.Lang, name.Kind, keepFor); ok {
			return t, nil
		}
	}
	list, err := s.list(ctx, &v)
	if err != nil {
		return agentapi.Transcript{}, err
	}
	kind, lang := o.Kind, o.Lang
	if translated {
		kind, lang = "", ""
	}
	pick, ok := choose(list, lang, kind)
	if !ok {
		var have []string
		for _, t := range list {
			have = append(have, t.Lang+"（"+t.Kind+"）")
		}
		return agentapi.Transcript{}, NoTranscript(fmt.Sprintf("没有要的那种字幕，这个视频有：%s", strings.Join(have, "、")))
	}
	fetch, name := pick.fetch, pick.SubtitleTrack
	if translated {
		if SameLang(pick.Lang, o.Lang) {
			return agentapi.Transcript{}, agentapi.NewError(agentapi.CodeBadRequest, "原来的字幕就是 "+pick.Lang+"，不用翻译")
		}
		if pick.translate == nil {
			return agentapi.Transcript{}, agentapi.NewError(agentapi.CodeUnsupported, "B站字幕不支持翻译")
		}
		name = agentapi.SubtitleTrack{Lang: o.Lang, Label: "译自 " + pick.Lang, Kind: agentapi.KindTranslated}
		fetch = func(ctx context.Context) ([]agentapi.Segment, error) { return pick.translate(ctx, o.Lang) }
	}
	var segs []agentapi.Segment
	err = s.Ask(ctx, v.Target.Source, func(ctx context.Context) (err error) {
		segs, err = fetch(ctx)
		return err
	})
	if err != nil {
		return agentapi.Transcript{}, err
	}
	if len(segs) == 0 {
		return agentapi.Transcript{}, NoTranscript("字幕 " + name.Lang + " 是空的")
	}
	t := agentapi.Transcript{Lang: name.Lang, Label: name.Label, Kind: name.Kind, Complete: true, Segments: segs}
	s.fill(&t, v)
	end := max(v.Duration.Seconds(), segs[len(segs)-1].End)
	t.Coverage = [][2]float64{{0, end}}
	now := time.Now().UTC().Truncate(time.Millisecond)
	t.CachedAt = &now
	s.write(v, t)
	s.keepTracks(v, list)
	return t, nil
}

// list are the site's tracks; what it tells of v beside them goes into v.
func (s Source) list(ctx context.Context, v *Video) (list []track, err error) {
	switch v.Target.Source {
	case hub.Bili:
		err = s.Ask(ctx, hub.Bili, func(ctx context.Context) (err error) {
			list, err = s.biliTracks(ctx, v)
			return err
		})
	case hub.YouTube:
		err = s.Ask(ctx, hub.YouTube, func(ctx context.Context) (err error) {
			list, err = s.ytTracks(ctx, v)
			return err
		})
	default:
		err = agentapi.NewError(agentapi.CodeUnsupported, "不支持的视频来源")
	}
	if err == nil && len(list) == 0 {
		err = NoTranscript("这个视频没有字幕。可以在 Bijou 的设置里配置 AI 字幕，再用 --kind asr --allow-asr 转写整片")
	}
	return list, err
}

func (s Source) biliTracks(ctx context.Context, v *Video) ([]track, error) {
	svc, err := s.Bili(ctx)
	if err != nil {
		return nil, err
	}
	// PlayerInfo answers nothing, and no error, without both.
	if v.BVID == "" || v.CID <= 0 {
		return nil, agentapi.NewError(agentapi.CodeInternal, "没有取得这个视频的 cid")
	}
	info, err := svc.PlayerInfo(ctx, v.BVID, v.CID)
	if err != nil {
		return nil, err
	}
	if len(info.Subtitles) == 0 && info.NeedLoginSubtitle {
		return nil, agentapi.NewError(agentapi.CodeNeedsLogin, "这个视频的字幕要在 Bijou 里登录 B站 后才能看")
	}
	var out []track
	for _, t := range info.Subtitles {
		kind := agentapi.KindManual
		if strings.HasPrefix(t.Lang, "ai-") {
			kind = agentapi.KindAuto
		}
		out = append(out, track{
			SubtitleTrack:     agentapi.SubtitleTrack{Lang: t.Lang, Label: t.Label, Kind: kind},
			machineTranslated: kind == agentapi.KindAuto && strings.Contains(t.Label, "翻译"),
			fetch: func(ctx context.Context) ([]agentapi.Segment, error) {
				cues, err := svc.FetchSubtitle(ctx, t.URL)
				var segs []agentapi.Segment
				for _, c := range cues {
					segs = append(segs, agentapi.Segment{Start: sec(c.From), End: sec(c.To), Text: c.Text})
				}
				return segs, err
			},
		})
	}
	return out, nil
}

func (s Source) ytTracks(ctx context.Context, v *Video) ([]track, error) {
	svc, err := s.YT(ctx)
	if err != nil {
		return nil, err
	}
	sess, err := svc.Watch(ctx, v.Target.ID)
	if err != nil {
		return nil, err
	}
	if v.Title == "" {
		v.Title = sess.Detail.Title
	}
	if v.Duration == 0 {
		v.Duration = time.Duration(sess.Detail.DurationSec) * time.Second
	}
	switch {
	case sess.IsLive:
		return nil, agentapi.NewError(agentapi.CodeUnsupported, "直播没有完整的字幕")
	case len(sess.Subtitles) > 0:
	case sess.NeedSignIn:
		return nil, agentapi.NewError(agentapi.CodeNeedsLogin, "YouTube 要求登录后才能看这个视频")
	case sess.PlayabilityErr != "":
		return nil, agentapi.NewError(agentapi.CodeRestricted, sess.PlayabilityErr)
	}
	// FetchTrack does not stand another language in for one it cannot get.
	fetch := svc.FetchSubtitles
	if exact, ok := svc.(interface {
		FetchTrack(ctx context.Context, t yt.SubtitleTrack) ([]yt.SubtitleCue, error)
	}); ok {
		fetch = exact.FetchTrack
	}
	var out []track
	for _, t := range sess.Subtitles {
		kind := agentapi.KindManual
		if t.Auto {
			kind = agentapi.KindAuto
		}
		out = append(out, track{
			SubtitleTrack: agentapi.SubtitleTrack{Lang: t.Lang, Label: t.Name, Kind: kind},
			fetch: func(ctx context.Context) ([]agentapi.Segment, error) {
				cues, err := fetch(ctx, t)
				return ytSegments(cues, false), err
			},
			translate: func(ctx context.Context, lang string) ([]agentapi.Segment, error) {
				cues, err := fetch(ctx, t)
				if err != nil {
					return nil, err
				}
				if from, ok := svc.(interface {
					TranslateSubtitlesFrom(ctx context.Context, cues []yt.SubtitleCue, from, to string) ([]yt.SubtitleCue, error)
				}); ok {
					cues, err = from.TranslateSubtitlesFrom(ctx, cues, t.Lang, lang)
				} else {
					cues, err = svc.TranslateSubtitles(ctx, cues, lang)
				}
				if err != nil {
					return nil, err
				}
				if slices.ContainsFunc(cues, func(c yt.SubtitleCue) bool {
					return strings.TrimSpace(c.Text) != "" && strings.TrimSpace(c.Translated) == ""
				}) {
					return nil, errors.New("字幕没有全部翻译成功，请稍后再试")
				}
				return ytSegments(cues, true), nil
			},
		})
	}
	return out, nil
}

func ytSegments(cues []yt.SubtitleCue, translated bool) []agentapi.Segment {
	var out []agentapi.Segment
	for _, c := range cues {
		text := c.Text
		if translated {
			text = c.Translated
		}
		if text = strings.TrimSpace(text); text != "" {
			out = append(out, agentapi.Segment{Start: sec(c.Start), End: sec(c.End), Text: text})
		}
	}
	return out
}

// choose is the track for lang and kind, "" being any: of lang, a person's
// before a machine's; without lang, a person's in the language the video is
// spoken in, which the machine's track tells, then a person's in any, then
// the machine's of what is spoken before its translations.
func choose(list []track, lang, kind string) (track, bool) {
	spoken := ""
	for _, t := range list {
		if t.Kind == agentapi.KindAuto && !t.machineTranslated {
			spoken = t.Lang
			break
		}
	}
	best, score := track{}, 0
	for _, t := range list {
		if kind != "" && t.Kind != kind {
			continue
		}
		n := 1
		if t.Kind == agentapi.KindManual {
			n += 4
		}
		if lang != "" {
			switch {
			case strings.EqualFold(plain(t.Lang), plain(lang)):
				n += 16
			case SameLang(t.Lang, lang):
				n += 8
			default:
				continue
			}
		} else if spoken != "" && SameLang(t.Lang, spoken) {
			n += 2
		}
		if t.machineTranslated {
			n--
		}
		if n > score {
			best, score = t, n
		}
	}
	return best, score > 0
}

// Pick is the one of tracks to show for lang.
func Pick(tracks []agentapi.SubtitleTrack, lang string) (int, bool) {
	list := make([]track, len(tracks))
	for i, t := range tracks {
		list[i] = track{SubtitleTrack: t}
	}
	best, ok := choose(list, lang, "")
	return slices.Index(tracks, best.SubtitleTrack), ok
}

// plain is lang without what Bilibili puts before a machine's.
func plain(lang string) string {
	return strings.TrimPrefix(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(lang)), "_", "-"), "ai-")
}

// SameLang reports whether a and b are one language, whatever region or
// script: zh-Hans is zh, but not zh-Hant where both say.
func SameLang(a, b string) bool {
	a, b = plain(a), plain(b)
	la, ra, _ := strings.Cut(a, "-")
	lb, rb, _ := strings.Cut(b, "-")
	if la != lb {
		return false
	}
	return la != "zh" || ra == "" || rb == "" || traditional(ra) == traditional(rb)
}

func traditional(region string) bool {
	return strings.HasPrefix(region, "hant") || region == "tw" || region == "hk" || region == "mo"
}

func sec(d time.Duration) float64 { return float64(d.Milliseconds()) / 1000 }

// Files: transcripts/{source}/{id}/{part}/{lang}.{kind}.json.

type keptTrack struct {
	agentapi.SubtitleTrack
	MachineTranslated bool `json:"machineTranslated,omitempty"`
}

type keptTracks struct {
	At     time.Time   `json:"at"`
	ID     string      `json:"id"`
	CID    int64       `json:"cid,omitempty"`
	Tracks []keptTrack `json:"tracks"`
}

var reName = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z_-]*$`)

// Folder is where v's are kept, "" for nowhere.
func (s Source) Folder(v Video) string {
	if s.Dir == "" || !v.Target.Source.Supported() || !reID.MatchString(v.Target.ID) {
		return ""
	}
	return filepath.Join(s.Dir, string(v.Target.Source), v.Target.ID, strconv.Itoa(max(1, v.Target.Part)))
}

var reID = regexp.MustCompile(`^[0-9A-Za-z_-]+$`)

func (s Source) file(v Video, lang, kind string) string {
	dir := s.Folder(v)
	if dir == "" || !reName.MatchString(lang) || !reName.MatchString(kind) {
		return ""
	}
	return filepath.Join(dir, lang+"."+kind+".json")
}

func (s Source) read(v Video, lang, kind string, keep time.Duration) (agentapi.Transcript, bool) {
	var t agentapi.Transcript
	path := s.file(v, lang, kind)
	if path == "" {
		return t, false
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &t) != nil || t.Schema != agentapi.TranscriptSchema || len(t.Segments) == 0 || t.CachedAt == nil ||
		keep > 0 && time.Since(*t.CachedAt) > keep || v.CID > 0 && t.Target.CID != v.CID ||
		t.Target.ID != v.Target.ID { // as a disk that takes A for a has it
		return agentapi.Transcript{}, false
	}
	if v.Title != "" {
		t.Title = v.Title
	}
	return t, true
}

func (s Source) write(v Video, t agentapi.Transcript) {
	path := s.file(v, t.Lang, t.Kind)
	if path == "" {
		return
	}
	if b, err := json.Marshal(t); err == nil {
		_ = hub.WriteAtomic(path, b) // a cache: without it the site is asked again
	}
}

func (s Source) keptTracks(v Video) []keptTrack {
	dir := s.Folder(v)
	if dir == "" {
		return nil
	}
	var k keptTracks
	b, err := os.ReadFile(filepath.Join(dir, "tracks.json"))
	if err != nil || json.Unmarshal(b, &k) != nil || time.Since(k.At) > keepFor || v.CID > 0 && k.CID != v.CID || k.ID != v.Target.ID {
		return nil
	}
	return k.Tracks
}

func (s Source) keepTracks(v Video, list []track) {
	dir := s.Folder(v)
	if dir == "" {
		return
	}
	k := keptTracks{At: time.Now().UTC(), ID: v.Target.ID, CID: v.CID}
	for _, t := range list {
		k.Tracks = append(k.Tracks, keptTrack{SubtitleTrack: t.SubtitleTrack, MachineTranslated: t.machineTranslated})
	}
	if b, err := json.Marshal(k); err == nil {
		_ = hub.WriteAtomic(filepath.Join(dir, "tracks.json"), b)
	}
}

// ASR is the whole-video transcript made of v before (#29), of lang where
// given.
func (s Source) ASR(v Video, lang string) (agentapi.Transcript, bool) {
	dir := s.Folder(v)
	if dir == "" {
		return agentapi.Transcript{}, false
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*."+agentapi.KindASR+".json"))
	for _, f := range files {
		have := strings.TrimSuffix(filepath.Base(f), "."+agentapi.KindASR+".json")
		if lang != "" && !SameLang(have, lang) {
			continue
		}
		if t, ok := s.read(v, have, agentapi.KindASR, 0); ok && t.Complete {
			return t, true
		}
	}
	return agentapi.Transcript{}, false
}

// SaveASR keeps a whole-video transcript for good.
func (s Source) SaveASR(v Video, t agentapi.Transcript) error {
	s.fill(&t, v)
	now := time.Now().UTC().Truncate(time.Millisecond)
	t.Kind, t.CachedAt = agentapi.KindASR, &now
	path := s.file(v, t.Lang, t.Kind)
	if path == "" {
		return errors.New("没有放转写结果的地方")
	}
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return hub.WriteAtomic(path, b)
}
