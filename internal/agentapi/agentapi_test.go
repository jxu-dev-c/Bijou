package agentapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/notes"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite testdata/agent_v1.json from the Go wire types")

// sockDir is short: a socket's path may not pass 104 bytes on macOS, which
// t.TempDir's often does.
var sockDir string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "bj")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	sockDir = dir
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

var sockN atomic.Int64

func sockPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(sockDir, fmt.Sprintf("%d.sock", sockN.Add(1)))
}

func TestParseTarget(t *testing.T) {
	for in, want := range map[string]Target{
		"":                      {Slot: SlotFocus},
		"focus":                 {Slot: SlotFocus},
		"main":                  {Slot: SlotMain},
		"SIDE":                  {Slot: SlotSide},
		"pip":                   {Slot: SlotPIP},
		"bili:BV1xx411c7mD":     {Source: hub.Bili, ID: "BV1xx411c7mD"},
		"bili:BV1xx411c7mD?p=2": {Source: hub.Bili, ID: "BV1xx411c7mD", Part: 2},
		"bili:av170001":         {Source: hub.Bili, ID: "av170001"},
		"youtube:dQw4w9WgXcQ":   {Source: hub.YouTube, ID: "dQw4w9WgXcQ"},
		"https://www.bilibili.com/video/BV1xx411c7mD?p=3&t=12": {Source: hub.Bili, ID: "BV1xx411c7mD", Part: 3},
		"bili:ss33":          {Source: hub.Bili, ID: "ss33"},
		"bili:ep777":         {Source: hub.Bili, ID: "ep777"},
		"bili:live:21452505": {Source: hub.Bili, ID: "live:21452505"},
		"https://www.bilibili.com/bangumi/play/ep777?t=3":        {Source: hub.Bili, ID: "ep777"},
		"https://www.bilibili.com/bangumi/play/ss33/":            {Source: hub.Bili, ID: "ss33"},
		"https://live.bilibili.com/21452505?x=1":                 {Source: hub.Bili, ID: "live:21452505"},
		"https://www.bilibili.com/video/av170001?p=2":            {Source: hub.Bili, ID: "av170001", Part: 2},
		"看这个 https://www.bilibili.com/video/BV1xx411c7mD?p=3 真好": {Source: hub.Bili, ID: "BV1xx411c7mD", Part: 3},
		"https://youtu.be/dQw4w9WgXcQ?t=754":                     {Source: hub.YouTube, ID: "dQw4w9WgXcQ"},
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ":            {Source: hub.YouTube, ID: "dQw4w9WgXcQ"},
		"【干货】 https://b23.tv/abc123 快来看":                         {Source: hub.Bili, URL: "https://b23.tv/abc123"},
		"BV1xx411c7mD": {Source: hub.Bili, ID: "BV1xx411c7mD"},
	} {
		got, err := ParseTarget(in)
		if err != nil || got != want {
			t.Errorf("ParseTarget(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"流浪地球", "other:BV1xx411c7mD", "https://example.org/video/BV1xx411c7mD", "https://example.org/movie.m3u8", "bili:BV1", "bili:BV1xx411c7mD?p=0", "bili:BV1xx411c7mD?p=x", "youtube:short", "youtube:dQw4w9WgXcQ?t=1",
		"https://www.bilibili.com/video/BV1xx411c7mD?p=-1", "bili:ss0", "bili:ep", "bili:live:x", "bili:ep7?p=2", "https://www.bilibili.com/", "https://space.bilibili.com/9"} {
		if got, err := ParseTarget(in); Code(err) != CodeBadRequest {
			t.Errorf("ParseTarget(%q) = %+v, %v; want bad_request", in, got, err)
		}
	}
}

func TestParseTime(t *testing.T) {
	for in, want := range map[string]Time{
		"754":        {Sec: 754},
		"754.5":      {Sec: 754.5},
		"0":          {Sec: 0},
		"12:34":      {Sec: 754},
		"75:00":      {Sec: 4500},
		"1:02:03":    {Sec: 3723},
		"1:02:03.25": {Sec: 3723.25},
		"now":        {Now: true},
		"NOW":        {Now: true},
		"+30s":       {Now: true, Sec: 30},
		"-10s":       {Now: true, Sec: -10},
		"+1m30s":     {Now: true, Sec: 90},
		"+90":        {Now: true, Sec: 90},
		"-1:30":      {Now: true, Sec: -90},
		" 12:34 ":    {Sec: 754},
	} {
		got, err := ParseTime(in)
		if err != nil || got != want {
			t.Errorf("ParseTime(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "abc", "12:60", "1:60:00", "1:2:3:4", "1.5:00", "12:", ":12", "+", "+-5s", "1e3", "0x1p3", "Inf", "NaN", "-", "+abc"} {
		if got, err := ParseTime(in); Code(err) != CodeBadRequest {
			t.Errorf("ParseTime(%q) = %+v, %v; want bad_request", in, got, err)
		}
	}
	if got := (Time{Now: true, Sec: -10}).Resolve(754); got != 744 {
		t.Errorf("-10s at 754 = %v", got)
	}
	if got := (Time{Sec: 30}).Resolve(754); got != 30 {
		t.Errorf("30 at 754 = %v", got)
	}
}

func TestParseListQuery(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	for in, want := range map[string]time.Time{
		"":                     {},
		"7d":                   now.AddDate(0, 0, -7),
		"2w":                   now.AddDate(0, 0, -14),
		"90m":                  now.Add(-90 * time.Minute),
		"2026-12-01":           time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		"2026-12-01T08:00:00Z": time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC),
	} {
		if got, err := ParseSince(in, now); err != nil || !got.Equal(want) {
			t.Errorf("ParseSince(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"d", "-7d", "0d", "yesterday", "-1h"} {
		if got, err := ParseSince(in, now); Code(err) != CodeBadRequest {
			t.Errorf("ParseSince(%q) = %v, %v", in, got, err)
		}
	}
	q := ListQuery{Sources: []hub.Source{hub.YouTube, hub.Bili}, Since: now, Limit: 3, Unfinished: true, Cloud: true, Cursor: "c"}
	if got, err := ParseListQuery(q.Values()); err != nil || !reflect.DeepEqual(got, q) {
		t.Errorf("%+v came back as %+v, %v", q, got, err)
	}
	for _, bad := range []string{"source=douyin", "source=bili,", "limit=0", "limit=x", "since=x"} {
		v, _ := url.ParseQuery(bad)
		if got, err := ParseListQuery(v); Code(err) != CodeBadRequest {
			t.Errorf("%s = %+v, %v", bad, got, err)
		}
	}
}

func TestPublicText(t *testing.T) {
	for in, want := range map[string]string{
		"http://u:p@127.0.0.1:7890":          "http://127.0.0.1:7890",
		"u:p@host:1":                         "host:1",
		"http://u:p/q@x@host/a?key=1#t":      "http://host/a",
		"socks5://127.0.0.1:1080":            "socks5://127.0.0.1:1080",
		"":                                   "",
		"https://api.example.com/v1?token=1": "https://api.example.com/v1",
	} {
		if got := PublicURL(in); got != want {
			t.Errorf("PublicURL(%q) = %q, want %q", in, got, want)
		}
	}
	if got := AsError(errors.New(`Get "https://u:p@h/x?sig=1": EOF`)); got.Code != CodeInternal || got.Message != `Get "https://h/x": EOF` {
		t.Errorf("AsError = %+v", got)
	}
}

func TestItemOf(t *testing.T) {
	at := time.Date(2026, 12, 13, 20, 15, 0, 0, time.UTC)
	got := ItemOf(hub.Item{Source: hub.Bili, ID: "ss1", Episode: 3, Ref: 99, Title: "t", Author: "a",
		Duration: 90 * time.Second, Progress: 1500 * time.Millisecond, WatchedAt: at, Cover: "c", UID: "u"})
	want := Item{Source: hub.Bili, ID: "ss1", Episode: 3, Ref: 99, Title: "t", Author: "a", Dur: 90, Pos: 1.5, At: &at}
	if got.At == nil || !got.At.Equal(at) {
		t.Fatalf("at = %v", got.At)
	}
	got.At = want.At
	if got != want {
		t.Fatalf("ItemOf = %+v, want %+v", got, want)
	}
	if ItemOf(hub.Item{Source: hub.YouTube, ID: "x"}).At != nil {
		t.Fatal("an item never watched has a time")
	}
}

// fakeProvider panics on what a test does not have it answer.
type fakeProvider struct {
	Provider
	mu sync.Mutex
	st Status
}

func (p *fakeProvider) Favorites(context.Context) (Favorites, error) {
	return FavoritesOf(nil, true), nil
}

func (p *fakeProvider) Status() Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.st
}

func (p *fakeProvider) setRead(on bool) {
	p.mu.Lock()
	p.st.AgentRead = on
	p.mu.Unlock()
}

func TestServer(t *testing.T) {
	t.Parallel()
	path := sockPath(t)
	p := &fakeProvider{st: Status{Version: "0.3.0", DataDir: "/d", Modes: ModeStates(nil, nil)}}
	srv, err := Listen(path, p)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("socket mode: %v, %v", fi, err)
		}
	}
	cl, err := Dial(path, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// status answers with reading off: it is how the user sees it is off.
	var st Status
	if err := cl.Get(ctx, RouteStatus, nil, &st); err != nil {
		t.Fatal(err)
	}
	if st.Schema != StatusSchema || !st.Running || st.Socket != path || st.Version != "0.3.0" || st.AgentRead {
		t.Fatalf("status = %+v", st)
	}
	err = cl.Get(ctx, "/agent/v1/nope", nil, &struct{}{})
	if e, ok := err.(*Error); !ok || e.Code != CodeAgentDisabled || e.Action != ActionSettings || e.Status != 403 {
		t.Fatalf("with reading off: %#v", err)
	}
	var favorites Favorites
	if err := cl.Get(ctx, RouteFavorites, nil, &favorites); Code(err) != CodeAgentDisabled {
		t.Fatalf("favorites without permission: %v", err)
	}
	p.setRead(true)
	if err := cl.Get(ctx, RouteFavorites, nil, &favorites); err != nil || favorites.Schema != FavoritesSchema || favorites.Items == nil {
		t.Fatalf("empty favorites: %+v %v", favorites, err)
	}
	if err := cl.Get(ctx, "/agent/v1/nope", nil, &struct{}{}); Code(err) != CodeNotFound {
		t.Fatalf("an unknown route with reading on: %v", err)
	}
}

// A socket file an app that crashed left is removed; one another app still
// answers on is not; Close removes it.
func TestListenStaleSocket(t *testing.T) {
	t.Parallel()
	path := sockPath(t)
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	if l, ok := ln.(*net.UnixListener); ok {
		l.SetUnlinkOnClose(false) // as a crash leaves it
	}
	if _, err := Listen(path, &fakeProvider{}); err == nil {
		t.Fatal("served over an app that still answers")
	}
	ln.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("no stale socket to test with: %v", err)
	}
	if _, err := Dial(path, time.Second); Code(err) != CodeAppNotRunning {
		t.Fatalf("a stale socket dials as %v", err)
	}
	srv, err := Listen(path, &fakeProvider{})
	if err != nil {
		t.Fatalf("over a stale socket: %v", err)
	}
	if _, err := Dial(path, time.Second); err != nil {
		t.Fatal(err)
	}
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("socket left after Close: %v", err)
	}
	if _, err := Dial(path, time.Second); Code(err) != CodeAppNotRunning {
		t.Fatalf("after Close: %v", err)
	}
}

func TestOfflineStatus(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := Paths{Data: dir, Settings: filepath.Join(dir, "settings.json"), Socket: filepath.Join(dir, "agent.sock")}
	enabled := func(st Status) (out []hub.Source) {
		for _, m := range st.Modes {
			if m.Enabled {
				out = append(out, m.Source)
			}
		}
		return out
	}

	st := OfflineStatus(p) // a first launch's
	if st.Running || st.AgentRead || st.AgentControl || st.Schema != StatusSchema || len(enabled(st)) != 2 {
		t.Fatalf("no settings.json: %+v", st)
	}
	os.WriteFile(p.Settings, []byte(`{"agentRead":true,"hiddenModes":["bilibili","youtube"],"aiSub":{"apiKey":"sk-x"}}`), 0o644)
	st = OfflineStatus(p)
	if !st.AgentRead || st.AgentControl || len(enabled(st)) != 1 || !st.Modes[0].Enabled || st.Modes[1].Enabled {
		t.Fatalf("settings.json with reading on: %+v", st)
	}
	os.WriteFile(p.Settings, []byte(`{"agentRead":tr`), 0o644)
	if st = OfflineStatus(p); st.AgentRead || len(enabled(st)) != len(Modes) {
		t.Fatalf("a damaged settings.json: %+v", st)
	}
}

func goldenFixtures() map[string]any {
	at := time.Date(2026, 12, 13, 20, 15, 3, 120e6, time.UTC)
	input, pos, main := at.Add(-5*time.Second), 754.2, SlotMain
	noteAt, noteEnd := 754.2, 790.0
	note := notes.Note{ID: "n_06fxg2k9v4", CreatedAt: at, Author: notes.Agent, Target: notes.Video{Source: hub.Bili, ID: "ep777", SeasonID: 33},
		At: &noteAt, AtEnd: &noteEnd, Text: "这里讲的是……", Quote: "原话", Tags: []string{"概念"}, VideoTitle: "番剧 · 第三话"}
	spoken := VideoTarget{Target: Target{Source: hub.Bili, ID: "BV1xx411c7mD", Part: 2}, CID: 123456}
	event := func(typ, slot string, payload any) Event {
		return Event{Schema: EventSchema, Type: typ, At: at, Slot: slot, Payload: payload}
	}
	return map[string]any{
		"events": []Event{
			event(EventFocus, SlotMain, FocusChanged{Focused: &main, Reason: FocusOnlyPlayer, Target: &Target{Source: hub.YouTube, ID: "dQw4w9WgXcQ"}, Title: "标题"}),
			event(EventClosed, SlotSide, VideoClosed{Target: spoken.Target, Title: "标题", PositionSec: &pos}),
			event(EventState, SlotMain, PlaybackState{State: StatePaused, PositionSec: &pos, Rate: 1.5}),
			event(EventSeeked, SlotMain, PlaybackSeeked{FromSec: 10, ToSec: 100.5}),
			event(EventChapter, SlotMain, NowChapter{Index: 2, Title: "第二章", Start: 60, End: 300}),
			event(EventNote, "", note),
			event(EventDropped, "", EventsDropped{Count: 3}),
			event(EventPing, "", nil),
			event(EventEnd, "", map[string]*Error{"error": ReadDisabled()}),
		},
		"control": Control{Action: ControlSeek, Target: "main", At: "chapter:3"},
		"controlled": Controlled{Schema: ControlSchema, Action: ControlPause, Player: PlayerSnapshot{Slot: SlotMain, Source: hub.YouTube, Target: Target{Source: hub.YouTube, ID: "dQw4w9WgXcQ"},
			PositionSec: &pos, DurationSec: 1832, Paused: true, Rate: 1, WindowMode: WindowNormal, ObservedAt: at}},
		"errorControlDisabled": map[string]*Error{"error": ControlDisabled(Status{AgentRead: true})},
		"transcript": Transcript{Schema: TranscriptSchema, Target: spoken, Title: "标题 · 第二集", Lang: "zh-CN", Kind: KindManual, Complete: true,
			Coverage: [][2]float64{{0, 1832.4}}, Window: &[2]float64{10, 100}, Segments: []Segment{{Start: 12.3, End: 15.8, Text: "……"}}, Truncated: true, CachedAt: &at},
		"transcriptAISub": Transcript{Schema: TranscriptSchema, Target: VideoTarget{Target: Target{Source: hub.YouTube, ID: "dQw4w9WgXcQ"}}, Lang: "en", Label: "AI 字幕", Kind: KindAISub,
			Coverage: [][2]float64{{0, 30}, {60, 90.5}}, Segments: []Segment{{Start: 1, End: 2, Text: "hello", Translated: "你好"}}},
		"tracks": Tracks{Schema: TracksSchema, Target: spoken, Tracks: []SubtitleTrack{{Lang: "ai-zh", Label: "中文", Kind: KindAuto}}},
		"video": VideoInfo{Schema: VideoSchema, Target: spoken, URL: spoken.Link(0), Title: "标题", Author: "UP", AuthorID: "5", Page: 2, PartTitle: "第二集", DurationSec: 1832,
			PublishedAt: &at, Description: "简介", Tags: []string{"音乐"}, Stats: &Stats{Views: 100, Likes: 9},
			Chapters: []NowChapter{{Index: 1, Title: "开头", End: 60}}, Parts: []VideoPart{{Index: 1, Target: "bili:BV1xx411c7mD", Title: "第一集", DurationSec: 60}},
			Season: &Season{ID: 7, Title: "合集", Episodes: []VideoPart{{Index: 1, Target: "bili:BV1xx411c7mD", Title: "标题"}}}},
		"accounts": Accounts{Schema: AccountsSchema, Accounts: []Account{
			{Source: hub.Bili, SignedIn: true, Name: "阿三", UID: "42", Avatar: "https://i0.hdslb.com/a.jpg", VIP: true, VIPLabel: "年度大会员", CachedAt: &at},
			{Source: hub.YouTube},
		}},
		"library": Library{Schema: LibrarySchema, Kind: LibraryHistory, Groups: []LibraryGroup{
			{Source: hub.Bili, CachedAt: &at, Items: []LibraryItem{{Item: Item{Source: hub.Bili, ID: "ss33", Ref: 777, Title: "番剧", At: &at}}}, NextCursor: Cursor{Source: hub.Bili, Kind: LibraryHistory, At: `{"Max":1}`, Skip: 1}.String()},
			{Source: hub.YouTube, Error: NewError(CodeNeedsLogin, "需要先在 Bijou 里登录 YouTube")},
		}},
		"libraryFolders":   Library{Schema: LibrarySchema, Kind: LibraryFolders, Groups: []LibraryGroup{{Source: hub.Bili, CachedAt: &at, Folders: []Folder{{ID: 7, Title: "默认收藏夹", Count: 3}}}}},
		"libraryFolder":    Library{Schema: LibrarySchema, Kind: LibraryFolder, Groups: []LibraryGroup{{Source: hub.Bili, CachedAt: &at, Items: []LibraryItem{{Item: Item{Source: hub.Bili, ID: "BV1xx411c7mD"}, AddedAt: &at}}}}},
		"libraryFollowing": Library{Schema: LibrarySchema, Kind: LibraryFollowing, Groups: []LibraryGroup{{Source: hub.Bili, CachedAt: &at, Note: "这是动态栏里的 UP 主，不是完整的关注列表", People: []Person{{ID: "5", Name: "UP", New: true}}}}},
		"notes":            Notes{Schema: NotesSchema, Live: true, Items: []notes.Note{note}},
		"note":             OneNote{Schema: NoteSchema, Note: note},
		"noteAdd":          NoteAdd{Text: "这里讲的是……", Target: "focus", At: "now", To: "+30s", Quote: "30s", Tags: []string{"概念"}, By: notes.Agent},
		"now": NowPlaying{
			Schema: NowSchema, Running: true, AppForeground: true, ObservedAt: at, Focused: &main, FocusReason: FocusLastInput,
			Players: []PlayerSnapshot{{
				Slot: SlotMain, Source: hub.YouTube, Target: Target{Source: hub.YouTube, ID: "dQw4w9WgXcQ"}, Title: "标题", Author: "频道",
				URL: "https://youtu.be/dQw4w9WgXcQ?t=754", PositionSec: &pos, DurationSec: 1832, Rate: 1.25,
				Chapter:       &NowChapter{Index: 3, Title: "第三章", Start: 700, End: 910},
				Cue:           &NowCue{Start: 753.1, End: 756, Text: "字幕", Track: "en (auto)"},
				SubtitleTrack: &SubtitleTrack{Lang: "en", Label: "English", Kind: KindAuto},
				Quality:       "1080p", WindowMode: WindowTheater, ObservedAt: at, LastInputAt: &input, LastPlayingAt: &at,
			}, {
				Slot: SlotSide, Source: hub.Bili, Target: Target{Source: hub.Bili, ID: "ep777"}, Title: "番剧", CID: 3001, Page: 3,
				PartTitle: "第三话", SeasonID: 33, EpID: 777, URL: "https://www.bilibili.com/bangumi/play/ep777", PositionSec: new(float64),
				DurationSec: 1400, Paused: true, Rate: 1, WindowMode: WindowNormal, ObservedAt: at,
			}},
		},
		"nowNothing": NowPlaying{Schema: NowSchema, Running: true, ObservedAt: at, Players: []PlayerSnapshot{}, LastFocused: &LastFocused{
			Source: hub.Bili, Target: Target{Source: hub.Bili, ID: "BV1xx411c7mD", Part: 2}, Title: "标题", PositionSec: &pos, LeftAt: at,
		}},
		"context": Context{Schema: ContextSchema, Player: &PlayerSnapshot{Slot: SlotMain, Source: hub.YouTube, Target: Target{Source: hub.YouTube, ID: "dQw4w9WgXcQ"}, PositionSec: &pos, Rate: 1, ObservedAt: at},
			Video:      VideoInfo{Schema: VideoSchema, Target: VideoTarget{Target: Target{Source: hub.YouTube, ID: "dQw4w9WgXcQ"}}, Title: "标题", Description: "简…"},
			Transcript: &ContextTranscript{Lang: "en", Kind: KindAuto, Complete: true, Window: [2]float64{694, 814}, Text: "[12:34] a line\n", Truncated: true},
			Comments:   &Comments{Schema: CommentsSchema, Target: VideoTarget{Target: Target{Source: hub.YouTube, ID: "dQw4w9WgXcQ"}}, Sort: SortHot, TotalText: "1.2万", Items: []Comment{{ID: "Ug", Author: "@jo", Text: "3:21", LikesText: "12", Published: "1 天前", Timestamps: []float64{201}}}},
			Trimmed:    []string{"description", "transcript"}},
		"contextWithout": Context{Schema: ContextSchema, Video: VideoInfo{Schema: VideoSchema, Target: VideoTarget{Target: Target{Source: hub.Bili, ID: "BV1xx411c7mD"}, CID: 1}, Title: "标题"},
			TranscriptError: NewError(CodeNoTranscript, "这个视频没有字幕"), DanmakuError: NewError(CodeInternal, "请求超时"), Note: "说明"},
		"resolve": Resolved{Schema: ResolveSchema, Live: true, Target: VideoTarget{Target: Target{Source: hub.Bili, ID: "BV1xx411c7mD", Part: 2}, CID: 2}, Name: "bili:BV1xx411c7mD?p=2",
			URL: "https://www.bilibili.com/video/BV1xx411c7mD?p=2&t=754", Title: "标题", PartTitle: "二", Author: "UP 主", At: 754},
		"search": SearchResults{Schema: SearchSchema, Query: "流浪地球", Groups: []SearchGroup{
			{Source: hub.Bili, Items: []Item{ItemOf(hub.Item{Source: hub.Bili, ID: "BV1xx411c7mD", Title: "标题", Author: "UP 主", Duration: time.Minute})}},
			{Source: hub.YouTube, Items: []Item{}, Error: NewError(CodeInternal, "请求超时")}}},
		"frame": Frame{Schema: FrameSchema, Slot: SlotMain, Target: VideoTarget{Target: Target{Source: hub.YouTube, ID: "dQw4w9WgXcQ"}}, Title: "标题", URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=754",
			PositionSec: &pos, Width: 1280, Height: 720, PNG: []byte("PNG")},
		"comments": Comments{Schema: CommentsSchema, Target: VideoTarget{Target: Target{Source: hub.Bili, ID: "BV1xx411c7mD"}, CID: 1}, Sort: SortHot, Total: 100, Items: []Comment{
			{ID: "1", Author: "阿三", Text: "3:21 这里笑死", Likes: 9, At: &at, Pinned: true, ReplyCount: 1, Timestamps: []float64{201}, Replies: []Comment{{ID: "2", Author: "李四", Text: "同意", At: &at, ReplyTo: "阿三"}}}}},
		"danmaku": Danmaku{Schema: DanmakuSchema, Target: VideoTarget{Target: Target{Source: hub.Bili, ID: "BV1xx411c7mD"}, CID: 1}, From: 60, To: 120, Count: 2, Items: []DanmakuItem{{At: 61.5, Text: "前方高能"}}, Note: "说明"},
		"danmakuPeaks": Danmaku{Schema: DanmakuSchema, Target: VideoTarget{Target: Target{Source: hub.Bili, ID: "BV1xx411c7mD"}, CID: 1}, To: 600, Count: 900,
			Peaks: []DanmakuPeak{{Start: 120, End: 130, Count: 60, Samples: []string{"哈哈哈"}}}},
		"job": TranscriptJob{Schema: JobSchema, ID: "j_1a2b3c4d", State: JobRunning, Target: VideoTarget{Target: Target{Source: hub.Bili, ID: "BV1xx411c7mD"}, CID: 1}, Title: "标题", Model: "whisper-1",
			DurationSec: 600, Requests: 20, DoneSec: 180.5, ResumedSec: 60, StartedAt: at},
		"jobFailed": TranscriptJob{Schema: JobSchema, ID: "j_1a2b3c4d", State: JobFailed, Target: VideoTarget{Target: Target{Source: hub.YouTube, ID: "dQw4w9WgXcQ"}}, StartedAt: at, EndedAt: &at,
			Error: NewError(CodeInternal, "语音识别接口返回 HTTP 401，请检查 API Key 和访问权限")},
		"errorBusy": map[string]*Error{"error": NewError(CodeBusy, "正在转写另一个视频")},
		"segments":  Segments{Schema: SegmentsSchema, Target: VideoTarget{Target: Target{Source: hub.Bili, ID: "BV1xx411c7mD"}, CID: 1}, Segments: []SkipSegment{{Category: "sponsor", Name: "广告", Action: "skip", Start: 60, End: 90}}},
		"favorites": FavoritesOf([]hub.Favorite{{
			Item:    hub.Item{Source: hub.YouTube, ID: "dQw4w9WgXcQ", Title: "标题", Author: "频道", Duration: 1832 * time.Second},
			SavedAt: time.Date(2026, 12, 13, 20, 15, 0, 0, time.UTC),
		}}, true),
		"config": Config{Schema: ConfigSchema, Live: true, Key: "aiSub.apiKey", Value: "<redacted:set>"},
		"history": History{Schema: HistorySchema, Live: true, Scope: HistoryMerged, Errors: map[hub.Source]*Error{hub.YouTube: NewError(CodeInternal, "请求超时")}, Items: []Item{ItemOf(hub.Item{
			Source: hub.Bili, ID: "ss1", Episode: 3, Ref: 99, Title: "番剧", Duration: 1400 * time.Second, Progress: 30 * time.Second,
			WatchedAt: time.Date(2026, 12, 13, 20, 15, 0, 0, time.UTC)})}},
		"searches":  Searches{Schema: SearchesSchema, Items: []Search{{Query: "流浪地球", At: time.Date(2026, 12, 13, 20, 15, 0, 0, time.UTC)}}},
		"downloads": Downloads{Schema: DownloadsSchema, Items: []Download{{Source: hub.YouTube, ID: "dQw4w9WgXcQ", Title: "标题", Path: "/home/me/Downloads/a.mp4", Completed: true}}},
		"status": Status{
			Schema: StatusSchema, Running: true, Version: "0.3.0", AgentRead: true,
			DataDir:  "/home/me/.config/Bijou",
			CacheDir: "/home/me/.cache/Bijou",
			LogFile:  "/home/me/.config/Bijou/logs/app.log",
			Socket:   "/home/me/.config/Bijou/agent.sock",
			Modes:    ModeStates(nil, nil),
		},
		"statusNotRunning": OfflineStatus(Paths{
			Data: "/home/me/.config/Bijou", Cache: "/home/me/.cache/Bijou",
			Settings: "/nonexistent/settings.json", Log: "/home/me/.config/Bijou/logs/app.log",
			Socket: "/home/me/.config/Bijou/agent.sock",
		}),
		"errorAgentDisabled": map[string]*Error{"error": NewError(CodeAgentDisabled, "Bijou 没有允许本机 Agent 读取：在设置 → 通用 → 本机 Agent 里打开")},
		"errorAppNotRunning": map[string]*Error{"error": notRunning()},
		"target":             Target{Source: hub.Bili, ID: "BV1xx411c7mD", Part: 2},
		"targetSlot":         Target{Slot: SlotFocus},
		"time":               Time{Now: true, Sec: -10},
		"item": ItemOf(hub.Item{Source: hub.YouTube, ID: "dQw4w9WgXcQ", Title: "标题", Author: "频道",
			Duration: 1832 * time.Second, Progress: 754200 * time.Millisecond, WatchedAt: time.Date(2026, 12, 13, 20, 15, 0, 0, time.UTC)}),
	}
}

// The wire shapes bijou and agents read are pinned in testdata, as
// internal/core's contract is: a change to one shows in review.
func TestWireGolden(t *testing.T) {
	got, err := json.MarshalIndent(goldenFixtures(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", "agent_v1.json")
	if *updateGolden {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s (run `go test ./internal/agentapi -run TestWireGolden -update-golden`): %v", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is out of sync with the wire types; if the change is meant, bump the schema's version where it breaks agents, update docs/agent-cli.md and run `go test ./internal/agentapi -run TestWireGolden -update-golden`\n%s", path, got)
	}
}
