package app

import (
	"context"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/aisub"
	"douyin/internal/yt"
)

// ytTrackHarness is ytPlayerHarness whose videos come with captions, as
// subs gives them by video ID, and with formats, as fmts does (the
// harness's own without). Fetched captions read "Hello <lang>"; translated
// ones "你好"; translations counts how many were asked for.
func ytTrackHarness(t *testing.T, subs map[string][]yt.SubtitleTrack, fmts map[string][]yt.Format) (*app, *ui.Tester, *biliOpenedPlayers, *atomic.Int32) {
	t.Helper()
	a, tt, opened := ytPlayerHarness(t, filepath.Join(t.TempDir(), "settings.json"), nil, nil)
	svc := a.yt.svc.(*stubYTService)
	var translations atomic.Int32
	svc.mu.Lock()
	inner := svc.watchFn
	svc.watchFn = func(ctx context.Context, id string) (*yt.WatchSession, error) {
		ws, err := inner(ctx, id)
		if err != nil {
			return ws, err
		}
		ws.Subtitles = subs[id]
		if f, ok := fmts[id]; ok {
			ws.Formats = f
		}
		return ws, nil
	}
	svc.fetchSubFn = func(_ context.Context, tr yt.SubtitleTrack) ([]yt.SubtitleCue, error) {
		return []yt.SubtitleCue{{Start: 0, End: time.Hour, Text: "Hello " + tr.Lang}}, nil
	}
	svc.transSubFn = func(_ context.Context, cues []yt.SubtitleCue, _ string) ([]yt.SubtitleCue, error) {
		translations.Add(1)
		out := slices.Clone(cues)
		for i := range out {
			out[i].Translated = "你好"
		}
		return out, nil
	}
	svc.mu.Unlock()
	return a, tt, opened, &translations
}

// Turning captions off holds: through a quality switch, which loads the
// video again, and on into the next video, as TikTok's 关闭字幕 does (#16).
func TestYTCaptionsStayOffOnceTurnedOff(t *testing.T) {
	t.Parallel()
	en := []yt.SubtitleTrack{{Lang: "en", Name: "英语", BaseURL: "https://example.test/en"}}
	a, tt, _, _ := ytTrackHarness(t, map[string][]yt.SubtitleTrack{"first": en, "second": en}, nil)

	yp := ytOpenAndWait(t, a, tt, "first")
	waitYTPost(t, a, tt, func() bool { return len(yp.subCues) == 1 })
	if yp.activeSubIdx != 0 || !tt.HasText("Hello en") {
		t.Fatalf("captions should start on, track %d, texts %q", yp.activeSubIdx, tt.Texts())
	}

	yp.subtitleOpen = true
	tt.Frame()
	if err := tt.Click("关闭字幕"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if yp.activeSubIdx >= 0 || tt.HasText("Hello en") {
		t.Fatalf("关闭字幕 left track %d on", yp.activeSubIdx)
	}

	a.ytSetQuality(720)
	waitYTPost(t, a, tt, func() bool { return yp.curHeight == 720 && !yp.loading && len(yp.subtitles) == 1 })
	if yp.activeSubIdx >= 0 || tt.HasText("Hello en") {
		t.Fatalf("a quality switch turned captions back on: track %d", yp.activeSubIdx)
	}

	next := ytOpenAndWait(t, a, tt, "second")
	waitYTPost(t, a, tt, func() bool { return len(next.subtitles) == 1 })
	if next.activeSubIdx >= 0 {
		t.Fatalf("the next video turned captions back on: track %d", next.activeSubIdx)
	}

	// C brings them back, for this video and the ones after.
	tt.Key(0, ui.KeyC)
	waitYTPost(t, a, tt, func() bool { return len(next.subCues) == 1 })
	if next.activeSubIdx != 0 || a.subtitlesOff {
		t.Fatalf("C should turn captions on: track %d, off by default %v", next.activeSubIdx, a.subtitlesOff)
	}
}

// Switching quality while AI subtitles are active leaves native captions off.
func TestYTQualityReloadKeepsNativeCaptionsOffUnderAISub(t *testing.T) {
	t.Parallel()
	en := []yt.SubtitleTrack{{Lang: "en", Name: "英语", BaseURL: "https://example.test/en"}}
	a, tt, _, _ := ytTrackHarness(t, map[string][]yt.SubtitleTrack{"v": en}, nil)
	yp := ytOpenAndWait(t, a, tt, "v")
	waitYTPost(t, a, tt, func() bool { return len(yp.subCues) == 1 })

	a.aiSub.engine = &fakeAISubEngine{}
	a.aiSub.cfg = aisub.Config{BaseURL: "https://asr.example/v1", APIKey: "sk-test", Model: "whisper"}
	a.setAISubEnabled(true, yp.aiSubKey())
	a.ytSelectSubtitle(yp, -1)
	a.ytSetQuality(480)
	waitYTPost(t, a, tt, func() bool { return yp.curHeight == 480 && !yp.loading })
	if yp.activeSubIdx >= 0 {
		t.Fatalf("the reload turned native captions back on while AI subtitles were active: track %d", yp.activeSubIdx)
	}
}

func TestPickYTSubtitleTrack(t *testing.T) {
	t.Parallel()
	tr := func(lang string, auto bool) yt.SubtitleTrack {
		return yt.SubtitleTrack{Lang: lang, Name: lang, Auto: auto}
	}
	for _, tc := range []struct {
		name   string
		tracks []yt.SubtitleTrack
		lang   string
		want   int
	}{
		{"Chinese written", []yt.SubtitleTrack{tr("en", false), tr("zh-Hans", false)}, "zh", 1},
		{"English written over Chinese speech", []yt.SubtitleTrack{tr("zh", true), tr("en", false)}, "zh", 1},
		{"English speech over Chinese speech", []yt.SubtitleTrack{tr("zh", true), tr("en", true)}, "zh", 1},
		{"English speech over other writing", []yt.SubtitleTrack{tr("ja", false), tr("en", true)}, "zh", 1},
		{"English written over other writing", []yt.SubtitleTrack{tr("ja", false), tr("en-GB", false)}, "zh", 1},
		{"Chinese speech when only non-English auto tracks", []yt.SubtitleTrack{tr("ar", true), tr("zh", true)}, "zh", 1},
		{"English written", []yt.SubtitleTrack{tr("zh-Hans", false), tr("ar", false), tr("en", false)}, "en", 2},
		{"English speech over other writing", []yt.SubtitleTrack{tr("zh-Hans", false), tr("ar", true), tr("en", true)}, "en", 2},
		{"any writing over other speech", []yt.SubtitleTrack{tr("ar", true), tr("ja", false)}, "en", 1},
		{"the first otherwise", []yt.SubtitleTrack{tr("ar", true), tr("ja", true)}, "en", 0},
		{"none", nil, "en", -1},
	} {
		if got := pickYTSubtitleTrack(tc.tracks, tc.lang); got != tc.want {
			t.Errorf("%s (%s): got %d, want %d", tc.name, tc.lang, got, tc.want)
		}
	}
}

// The caption menu lists every track, written ones first: English is there
// though YouTube gives it 14th (#16).
func TestYTCaptionMenuListsEveryTrack(t *testing.T) {
	t.Parallel()
	langs := []string{"ar", "bg", "cs", "da", "de", "el", "es", "fi", "fr", "he", "hi", "hu", "id", "en"}
	var tracks []yt.SubtitleTrack
	for i, l := range langs {
		tracks = append(tracks, yt.SubtitleTrack{Lang: l, Name: "lang-" + l, BaseURL: "https://example.test/" + l, Auto: i == 0})
	}
	a, tt, _, _ := ytTrackHarness(t, map[string][]yt.SubtitleTrack{"many": tracks}, nil)
	yp := ytOpenAndWait(t, a, tt, "many")
	waitYTPost(t, a, tt, func() bool { return len(yp.subtitles) == len(langs) })

	if order := ytSubtitleOrder(yp.subtitles); order[len(order)-1] != 0 {
		t.Fatalf("the generated track should come last, order %v", order)
	}
	yp.subtitleOpen = true
	tt.Frame()
	for _, l := range langs {
		if !tt.HasText("lang-" + l) {
			t.Errorf("the menu lacks lang-%s", l)
		}
	}
	r, _ := tt.Find("lang-bg")
	tt.Scroll(r.X+r.W/2, r.Y+r.H/2, 0, 400)
	tt.Frame()
	if err := tt.Click("lang-en"); err != nil {
		t.Fatal(err)
	}
	if yp.subtitles[yp.activeSubIdx].Lang != "en" {
		t.Fatalf("picked %q", yp.subtitles[yp.activeSubIdx].Lang)
	}
}

// A viewer reading English gets English captions as they are, with YouTube
// asked in English, so it names the tracks in English (#16). Not parallel:
// the window's language is the whole process's.
func TestYTEnglishViewerCaptions(t *testing.T) {
	tracks := []yt.SubtitleTrack{
		{Lang: "zh-Hans", Name: "Chinese (Simplified)", BaseURL: "https://example.test/zh"},
		{Lang: "ja", Name: "Japanese", BaseURL: "https://example.test/ja"},
		{Lang: "en", Name: "English (auto-generated)", BaseURL: "https://example.test/en", Auto: true},
	}
	a, tt, _, translations := ytTrackHarness(t, map[string][]yt.SubtitleTrack{"v": tracks}, nil)
	setUILang(langEnglish)
	t.Cleanup(func() { setUILang("") })
	if hl := a.yt.cfg.Lang(); hl != "en" {
		t.Fatalf("YouTube asked in %q", hl)
	}
	yp := ytOpenAndWait(t, a, tt, "v")
	waitYTPost(t, a, tt, func() bool { return len(yp.subCues) == 1 })
	if yp.subtitles[yp.activeSubIdx].Lang != "en" || !tt.HasText("Hello en") {
		t.Fatalf("picked %q, texts %q", yp.subtitles[yp.activeSubIdx].Lang, tt.Texts())
	}
	yp.subtitleOpen = true
	tt.Frame()
	if tt.HasText("✓ Bilingual subtitles") {
		t.Fatal("English captions shown as they are offer no bilingual lines")
	}
	if err := tt.Click("Japanese"); err != nil {
		t.Fatal(err)
	}
	waitYTPost(t, a, tt, func() bool { return len(yp.subCues) == 1 && !yp.subLoading })
	tt.Frame()
	if n := translations.Load(); n != 0 || !tt.HasText("Hello ja") {
		t.Fatalf("translated %d times, texts %q", n, tt.Texts())
	}
}

// A dubbed video plays its original sound, not the dub with the highest
// bitrate; the 清晰度 menu switches the track, and the next dubbed video
// plays in the language picked until the original is picked again (#16).
func TestYTAudioTrack(t *testing.T) {
	t.Parallel()
	video := yt.Format{Itag: 137, IsVideo: true, MimeType: "video/mp4", Codecs: "avc1", Height: 1080, Width: 1920}
	dub := func(id, name string, def bool, kbps int) yt.Format {
		return yt.Format{Itag: 140, IsAudio: true, MimeType: "audio/mp4", Codecs: "mp4a.40.2", AudioChannels: 2, Bitrate: kbps * 1000,
			AudioTrackID: id, AudioTrackName: name, AudioDefault: def}
	}
	dubbed := []yt.Format{video,
		dub("ar.3", "Arabic", false, 131),
		dub("en-US.4", "English (United States) original", true, 129),
		dub("es-419.3", "Spanish (Latin America)", false, 130),
	}
	a, tt, opened, _ := ytTrackHarness(t, nil, map[string][]yt.Format{"dubbed": dubbed, "dubbed2": dubbed})
	playing := func() string { return opened.at(opened.len() - 1).opts.SABR.Audio.AudioTrackID }

	yp := ytOpenAndWait(t, a, tt, "dubbed")
	if got := playing(); got != "en-US.4" {
		t.Fatalf("a dubbed video should play its original, played %q", got)
	}
	yp.qualityOpen = true
	tt.Frame()
	if !tt.HasText("音轨") || !tt.HasText("Arabic") {
		t.Fatalf("the menu should offer the tracks, texts %q", tt.Texts())
	}
	yp.pl.vp.(*fakeHGVideoPlayer).Seek(42 * time.Second)
	if err := tt.Click("Spanish (Latin America)"); err != nil {
		t.Fatal(err)
	}
	waitYTPost(t, a, tt, func() bool { return opened.len() == 2 && !yp.loading })
	if got := playing(); got != "es-419.3" || yp.audioTrack != "es-419.3" || yp.resume != 42*time.Second {
		t.Fatalf("switched to %q (shown %q) at %v", got, yp.audioTrack, yp.resume)
	}

	ytOpenAndWait(t, a, tt, "dubbed2")
	if got := playing(); got != "es-419.3" {
		t.Fatalf("the next dubbed video should play in Spanish, played %q", got)
	}
	a.yt.player.qualityOpen = true
	tt.Frame()
	if err := tt.Click("English (United States) original"); err != nil {
		t.Fatal(err)
	}
	waitYTPost(t, a, tt, func() bool { return !a.yt.player.loading && playing() == "en-US.4" })
	if a.ytAudioLang != "" {
		t.Fatalf("picking the original should forget the language, kept %q", a.ytAudioLang)
	}

	single := ytOpenAndWait(t, a, tt, "plain")
	single.qualityOpen = true
	tt.Frame()
	if tt.HasText("音轨") {
		t.Fatal("a video with one sound offers no track")
	}
}

// Without manual Chinese captions, Chinese UI picks English captions and
// original audio without auto-translating; translation turns on only when the
// viewer enables it in the player menu or global settings (#16).
func TestYTSubtitleTranslationOptIn(t *testing.T) {
	t.Parallel()
	tracks := []yt.SubtitleTrack{
		{Lang: "zh-Hans", Name: "中文（自动生成）", BaseURL: "https://example.test/zh", Auto: true},
		{Lang: "en", Name: "英语", BaseURL: "https://example.test/en"},
	}
	video := yt.Format{Itag: 137, IsVideo: true, MimeType: "video/mp4", Codecs: "avc1", Height: 1080, Width: 1920}
	fmts := []yt.Format{
		video,
		{Itag: 140, IsAudio: true, MimeType: "audio/mp4", Codecs: "mp4a.40.2", AudioChannels: 2, Bitrate: 131000,
			AudioTrackID: "zh-CN.3", AudioTrackName: "中文（自动配音）", AudioDefault: true},
		{Itag: 140, IsAudio: true, MimeType: "audio/mp4", Codecs: "mp4a.40.2", AudioChannels: 2, Bitrate: 129000,
			AudioTrackID: "en-US.4", AudioTrackName: "英语（美国）原声", AudioDefault: false},
	}
	a, tt, opened, translations := ytTrackHarness(t, map[string][]yt.SubtitleTrack{"v": tracks}, map[string][]yt.Format{"v": fmts})

	yp := ytOpenAndWait(t, a, tt, "v")
	waitYTPost(t, a, tt, func() bool { return len(yp.subCues) == 1 && !yp.subLoading })
	tt.Frame()

	if got := opened.at(opened.len() - 1).opts.SABR.Audio.AudioTrackID; got != "en-US.4" {
		t.Fatalf("expected original audio en-US.4 over auto-dubbed default, played %q", got)
	}
	if yp.subtitles[yp.activeSubIdx].Lang != "en" {
		t.Fatalf("expected English subtitle over auto Chinese, picked %q", yp.subtitles[yp.activeSubIdx].Lang)
	}
	if n := translations.Load(); n != 0 || tt.HasText("你好") || !tt.HasText("Hello en") {
		t.Fatalf("should not auto-translate by default: translations=%d, texts=%q", n, tt.Texts())
	}
	if a.aiSub.on {
		t.Fatal("AI subtitles should stay off by default")
	}

	// Player subtitle menu toggles translation on and immediately translates.
	yp.subtitleOpen = true
	tt.Frame()
	if tt.HasText("✓ 双语字幕") {
		t.Fatal("bilingual toggle should stay hidden while translation is off")
	}
	if err := tt.Click("自动译为中文"); err != nil {
		t.Fatal(err)
	}
	waitYTPost(t, a, tt, func() bool { return len(yp.subCues) == 1 && yp.subCues[0].Translated == "你好" })
	tt.Frame()
	if !a.subTranslate || translations.Load() != 1 || !tt.HasText("你好") || !tt.HasText("Hello en") {
		t.Fatalf("expected bilingual translation after player toggle: on=%v n=%d texts=%q", a.subTranslate, translations.Load(), tt.Texts())
	}

	// Toggling off in player immediately restores raw English subtitles.
	yp.subtitleOpen = true
	tt.Frame()
	if !tt.HasText("✓ 双语字幕") {
		t.Fatalf("expected bilingual toggle while translation is on, texts=%q", tt.Texts())
	}
	if err := tt.Click("自动译为中文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.subTranslate || tt.HasText("你好") || !tt.HasText("Hello en") {
		t.Fatalf("expected raw English after turning translation off: on=%v texts=%q", a.subTranslate, tt.Texts())
	}

	// Global settings switch enables translation and persists across restarts.
	a.settingsOpen = true
	a.settingsPage = settingsWatch
	tt.Frame()
	tvClickScrolled(t, a, tt, "字幕自动译为中文开关")
	a.settingsOpen = false
	tt.Frame()
	if !a.subTranslate || !tt.HasText("你好") {
		t.Fatalf("expected global settings switch to enable translation: on=%v texts=%q", a.subTranslate, tt.Texts())
	}
	flushTestSettings(t, a)
	a2 := &app{}
	a2.loadSettings(a.settingsFile)
	if !a2.subTranslate {
		t.Fatal("expected subTranslate=true to persist in settings")
	}
}

// The language picked is kept for the next launch.
func TestYTAudioLangKept(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{settingsFile: file}
	a.ytAudioLang = "es-419"
	flushTestSettings(t, a)
	a2 := &app{}
	a2.loadSettings(file)
	if a2.ytAudioLang != "es-419" {
		t.Fatalf("kept %q", a2.ytAudioLang)
	}
}
