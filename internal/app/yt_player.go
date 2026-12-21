package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/aisub"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/media"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

const (
	ytDrawerTabComments  = 0
	ytDrawerTabChapters  = 1
	ytDrawerTabRelated   = 2
	ytHoverPrefetchDelay = 180 * time.Millisecond
	ytPrefetchTTL        = 60 * time.Second
	ytPrefetchMaxEntries = 4
	ytCheckpointInterval = 15 * time.Second
)

type ytPrefetchEntry struct {
	done    chan struct{}
	ws      *yt.WatchSession
	err     error
	readyAt time.Time
}

type ytWatchPrefetch struct {
	// UI-thread only.
	hoverID    string
	hoverSince time.Time
	lastSeenAt time.Time
	activeID   string
	activeStop context.CancelFunc

	mu      sync.Mutex
	entries map[string]*ytPrefetchEntry
	order   []string
}

func (p *ytWatchPrefetch) removeOrderLocked(videoID string) {
	for i, id := range p.order {
		if id == videoID {
			p.order = append(p.order[:i], p.order[i+1:]...)
			return
		}
	}
}

func (p *ytWatchPrefetch) close() {
	if p.activeStop != nil {
		p.activeStop()
		p.activeStop = nil
	}
	p.hoverID = ""
	p.activeID = ""
	p.mu.Lock()
	clear(p.entries)
	p.order = nil
	p.mu.Unlock()
}

func (p *ytWatchPrefetch) hasFresh(videoID string, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.entries[videoID]
	if !ok {
		return false
	}
	select {
	case <-e.done:
		return e.err == nil && e.ws != nil && now.Sub(e.readyAt) < ytPrefetchTTL
	default:
		return true
	}
}

func (p *ytWatchPrefetch) putInFlight(videoID string) *ytPrefetchEntry {
	e := &ytPrefetchEntry{done: make(chan struct{})}
	p.mu.Lock()
	if p.entries == nil {
		p.entries = make(map[string]*ytPrefetchEntry, ytPrefetchMaxEntries)
	}
	if _, exists := p.entries[videoID]; !exists {
		if len(p.order) >= ytPrefetchMaxEntries {
			evict := p.order[0]
			p.order = p.order[1:]
			delete(p.entries, evict)
		}
		p.order = append(p.order, videoID)
	}
	p.entries[videoID] = e
	p.mu.Unlock()
	return e
}

func (p *ytWatchPrefetch) deleteIf(videoID string, target *ytPrefetchEntry) {
	p.mu.Lock()
	if p.entries[videoID] == target {
		delete(p.entries, videoID)
		p.removeOrderLocked(videoID)
	}
	p.mu.Unlock()
}

// Consumes the entry so retries always fetch fresh state.
func (p *ytWatchPrefetch) take(ctx context.Context, videoID string) (*yt.WatchSession, bool) {
	p.mu.Lock()
	e, ok := p.entries[videoID]
	if ok {
		delete(p.entries, videoID)
		p.removeOrderLocked(videoID)
	}
	p.mu.Unlock()
	if !ok || e == nil {
		return nil, false
	}
	select {
	case <-e.done:
	case <-ctx.Done():
		return nil, false
	}
	if e.err != nil || e.ws == nil || time.Since(e.readyAt) >= ytPrefetchTTL {
		return nil, false
	}
	return e.ws, true
}

func ytPreconnectMedia(ctx context.Context, svc yt.Service, rawURL string) {
	if svc == nil || rawURL == "" {
		return
	}
	client := svc.MediaClient()
	if client == nil {
		return
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return
	}
	pctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, u.Scheme+"://"+u.Host+"/generate_204", nil)
	if err != nil {
		return
	}
	for k, v := range svc.MediaHeaders() {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
}

func (a *app) ytNoteCardHover(c *ui.Context, v yt.Video) {
	y := a.yt
	if y == nil || y.svc == nil || v.ID == "" || v.IsLive || !y.svc.FastWatchReady() {
		return
	}
	if y.player != nil && y.player.video.ID == v.ID {
		return
	}
	now := c.Now()
	p := &y.prefetch
	if p.hoverID != v.ID || now.Sub(p.lastSeenAt) > ytHoverPrefetchDelay+120*time.Millisecond {
		p.hoverID = v.ID
		p.hoverSince = now
	}
	p.lastSeenAt = now
	elapsed := now.Sub(p.hoverSince)
	if elapsed < ytHoverPrefetchDelay {
		c.After(ytHoverPrefetchDelay - elapsed)
		return
	}
	if p.hasFresh(v.ID, now) {
		return
	}
	if p.activeStop != nil && p.activeID != v.ID {
		p.activeStop()
		p.activeStop = nil
	}
	pctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	p.activeID = v.ID
	p.activeStop = cancel
	entry := p.putInFlight(v.ID)
	svc := y.svc
	vid := v.ID
	go func() {
		ws, err := svc.Watch(pctx, vid)
		if err != nil || ws == nil || ws.PlayabilityErr != "" {
			entry.err = err
			if err == nil {
				entry.err = errors.New("unplayable")
			}
			close(entry.done)
			p.deleteIf(vid, entry)
			cancel()
			return
		}
		entry.ws = ws
		entry.readyAt = time.Now()
		close(entry.done)
		if ws.ServerABRURL != "" {
			ytPreconnectMedia(pctx, svc, ws.ServerABRURL)
		}
		cancel()
	}()
}

type ytReplyThread struct {
	open    bool
	items   []yt.Comment
	seen    map[string]bool
	cont    string
	hasMore bool
	loaded  bool
	loading bool
	err     string
	gen     int
}

type ytCommentFeed struct {
	token   string
	items   []yt.Comment
	seen    map[string]bool
	total   string
	cont    string
	hasMore bool
	loaded  bool
	loading bool
	err     string
	gen     int
	threads map[string]*ytReplyThread
	list    ui.ListState
}

func newYTCommentFeed() *ytCommentFeed {
	return &ytCommentFeed{
		seen:    map[string]bool{},
		threads: map[string]*ytReplyThread{},
	}
}

func (f *ytCommentFeed) appendUnique(items []yt.Comment) {
	if f.seen == nil {
		f.seen = map[string]bool{}
	}
	for _, it := range items {
		if it.ID != "" {
			if f.seen[it.ID] {
				continue
			}
			f.seen[it.ID] = true
		}
		f.items = append(f.items, it)
	}
}

type ytPlayer struct {
	video   yt.Video
	session *yt.WatchSession
	detail  yt.VideoDetail

	wantHeight int // 0 = auto
	streamItag int // eligible for an SDR retry if nonzero
	curHeight  int
	curFPS     int
	heights    []int

	// audioTracks are a dubbed video's sound tracks, none for one sound;
	// audioTrack the ID of the one playing, or the one picked to play next.
	audioTracks []yt.AudioTrack
	audioTrack  string

	pl       players
	stream   extStream // what pl plays, as 外部播放 hands it over
	extShown bool      // 外部播放 fit in the controls row as last laid out
	loading  bool
	status   string
	cancel   context.CancelFunc
	loadGen  int
	errMsg   string
	signIn   bool // the error is YouTube wanting a sign-in
	paused   bool
	resume   time.Duration
	lastAt   time.Duration
	seekTo   time.Duration
	seeking  bool
	seekWait seekWait
	finished bool
	dragging bool
	dragAt   float32

	// SABR tells us when to retry, without necessarily identifying why.
	// Count down from the first frame showing the wait (#129).
	startWait     time.Duration
	startWaitFrom time.Time

	hud          stageHUD
	qualityOpen  bool
	speedOpen    bool
	volumeOpen   bool
	subtitleOpen bool

	drawerOpen  bool
	drawerInit  bool
	drawerFull  theaterDrawer
	drawerTab   int
	descOpen    bool
	belowScroll ui.ScrollState

	// Subtitles (original + Chinese translation)
	subtitles    []yt.SubtitleTrack
	activeSubIdx int
	subHidden    bool // C hides the selected track without discarding its cues
	subCues      []yt.SubtitleCue
	subBilingual bool
	subLoading   bool
	subGen       int

	// Interactions
	likeBusy  bool
	subBusy   bool
	laterBusy bool

	// Comments & related
	commentComposer[string]
	comments    *ytCommentFeed
	relatedList ui.ListState
	chapList    ui.ListState

	// Local hub timeline reporting (throttled on per-frame ticks)
	lastHubWall time.Time
}

func (yp *ytPlayer) isLive() bool {
	if yp == nil {
		return false
	}
	return yp.video.IsLive || yp.detail.IsLive || (yp.session != nil && yp.session.IsLive)
}

func (yp *ytPlayer) stageKey() string {
	if yp == nil {
		return ""
	}
	return yp.video.ID
}

func (yp *ytPlayer) aiSubKey() string {
	if yp == nil || yp.video.ID == "" {
		return ""
	}
	return "yt:" + yp.video.ID
}

func (yp *ytPlayer) aiSubSource() aisub.StreamSource {
	if yp == nil || yp.video.ID == "" {
		return aisub.StreamSource{}
	}
	rawURL := ""
	if yp.session != nil {
		rawURL = yp.session.HLSManifestURL
	}
	return aisub.StreamSource{
		Key:      yp.aiSubKey(),
		URL:      rawURL,
		Live:     yp.isLive(),
		Duration: yp.duration(),
		Media:    yp.pl.live,
	}
}

func (yp *ytPlayer) duration() time.Duration {
	if yp == nil {
		return 0
	}
	if yp.pl.vp != nil {
		if sp, ok := yp.pl.vp.(*streamPlayer); ok && sp.engine != nil && sp.engine.Duration() > 0 {
			return sp.engine.Duration()
		}
		if cp, ok := yp.pl.vp.(playbackClock); ok && cp.Duration() > 0 {
			return cp.Duration()
		}
	}
	if yp.detail.DurationSec > 0 {
		return time.Duration(yp.detail.DurationSec) * time.Second
	}
	if yp.video.DurationSec > 0 {
		return time.Duration(yp.video.DurationSec) * time.Second
	}
	return 0
}

func (yp *ytPlayer) resolveLivePos(pos time.Duration, liveSeeking bool) time.Duration {
	if yp.seeking {
		if !liveSeeking {
			yp.seeking = false
		} else {
			return yp.seekTo
		}
	}
	if pos > 0 {
		return pos
	}
	return yp.resume
}

func (yp *ytPlayer) at() time.Duration {
	if yp == nil {
		return 0
	}
	if yp.pl.vp != nil {
		if yp.pl.live != nil {
			if sp, ok := yp.pl.vp.(*streamPlayer); ok {
				sp.update()
			}
			return yp.resolveLivePos(yp.pl.live.Position(), yp.pl.live.Seeking())
		} else if cp, ok := yp.pl.vp.(playbackClock); ok {
			if pos := cp.Position(); pos > 0 {
				return pos
			}
		}
	}
	return yp.resume
}

func (yp *ytPlayer) releasePlayer() {
	if yp == nil {
		return
	}
	if yp.cancel != nil {
		yp.cancel()
		yp.cancel = nil
	}
	yp.pl.close()
	yp.pl = players{}
	yp.streamItag = 0
	yp.loading = false
	yp.seeking = false
}

func (yp *ytPlayer) applyVolume(gain float64, muted bool) {
	if yp == nil {
		return
	}
	if yp.pl.live != nil {
		yp.pl.live.SetLoudnessNorm(loudnessNormNow.Load())
		yp.pl.live.SetMuted(muted)
		yp.pl.live.SetVolume(gain)
	}
	if cp, ok := yp.pl.vp.(playbackClock); ok {
		cp.SetMuted(muted)
		cp.SetVolume(gain)
	}
}

func (yp *ytPlayer) applySpeed(speed float64) {
	if yp == nil || speed <= 0 {
		return
	}
	if yp.pl.live != nil {
		yp.pl.live.SetSpeed(speed)
	}
	if cp, ok := yp.pl.vp.(playbackClock); ok {
		cp.SetSpeed(speed)
	}
}

func (yp *ytPlayer) playMedia(gain float64, muted bool) {
	if yp == nil || yp.pl.vp == nil {
		return
	}
	yp.pl.vp.Play()
	yp.applyVolume(gain, muted)
	if yp.isLive() && yp.pl.live != nil {
		yp.pl.live.Play()
	} else {
		yp.pl.playWhenReady()
	}
}

func (yp *ytPlayer) pauseMedia() {
	if yp == nil || yp.pl.vp == nil {
		return
	}
	yp.pl.vp.Pause()
	if yp.pl.live != nil {
		yp.pl.live.Pause()
	}
}

// jump is a seek the user asked for: the stage shows when it waits for data.
func (yp *ytPlayer) jump(t time.Duration) {
	yp.seekMedia(t)
	yp.seekWait.start()
}

func (yp *ytPlayer) seekMedia(t time.Duration) {
	if yp == nil {
		return
	}
	yp.pl.seek(t)
	yp.seekTo = t
	yp.seeking = true
	yp.lastAt = t
	yp.resume = t
	yp.finished = false
}

func (a *app) ytPlaying() bool {
	if a.mode != modeYouTube || a.yt == nil {
		return false
	}
	top := a.yt.top()
	return top != nil && top.kind == ytPagePlayer
}

func (a *app) ytApplyVolume(gain float64, muted bool) {
	if a.yt != nil && a.yt.player != nil {
		a.yt.player.applyVolume(gain, muted)
	}
}

func (a *app) ytApplySpeed(speed float64) {
	if a.yt != nil && a.yt.player != nil {
		a.yt.player.applySpeed(speed)
	}
}

func (a *app) ytStopPlayer() {
	a.ytReleasePlayer()
	if a.mode == modeYouTube && a.theater {
		a.setFullScreen(false)
	}
}

// Replacing the current video keeps the player's presentation mode.
func (a *app) ytReleasePlayer() {
	a.ytCheckpoint()
	if a.yt != nil && a.yt.player != nil {
		if p := a.yt.top(); p != nil && p.kind == ytPagePlayer {
			p.resume = a.yt.player.at()
		}
		a.yt.player.releasePlayer()
		a.yt.player = nil
	}
	a.dropPicture(modeYouTube)
}

// ytCheckpoint puts the video playing, at where it is, on the cross-mode
// timeline. The stop paths, pause, seek, and completion call it.
func (a *app) ytCheckpoint() {
	y := a.yt
	if y == nil || y.player == nil {
		return
	}
	yp := y.player
	pos := yp.at()
	if yp.finished {
		if dur := yp.duration(); dur > 0 {
			pos = dur
		}
	}
	a.ytCheckpointAt(pos, true)
}

func (a *app) ytCheckpointAt(pos time.Duration, force bool) {
	y := a.yt
	if y == nil || y.player == nil {
		return
	}
	yp := y.player
	if yp.video.ID == "" || yp.pl.vp == nil {
		return
	}
	now := time.Now()
	if !force && !yp.lastHubWall.IsZero() && now.Sub(yp.lastHubWall) < ytCheckpointInterval {
		return
	}
	if yp.isLive() {
		yp.lastHubWall = now
		a.recordItem(hub.Item{
			Source: hub.YouTube, ID: yp.video.ID, Title: yp.video.Title,
			Author: yp.video.Author, Cover: yp.video.Cover,
			Live: true,
		})
		return
	}
	if pos <= 0 {
		return
	}
	yp.lastHubWall = now
	a.recordItem(hub.Item{
		Source: hub.YouTube, ID: yp.video.ID, Title: yp.video.Title,
		Author: yp.video.Author, Cover: yp.video.Cover,
		Duration: yp.duration(), Progress: pos,
	})
}

func (a *app) ytUpdatePlayback(yp *ytPlayer, at, dur time.Duration) {
	if yp == nil || yp.pl.vp == nil || yp.paused {
		return
	}
	yp.lastAt = at
	yp.resume = at
	if !yp.isLive() && dur > 0 && !yp.seeking && (at >= dur-500*time.Millisecond || errors.Is(yp.pl.vp.Err(), io.EOF)) {
		yp.finished = true
		yp.paused = true
		yp.lastAt = dur
		yp.resume = dur
		yp.pauseMedia()
		a.ytCheckpointAt(dur, true)
		return
	}
	a.ytCheckpointAt(at, false)
}

func (a *app) ytTogglePlay() {
	if a.yt == nil || a.yt.player == nil || a.yt.player.pl.vp == nil {
		return
	}
	yp := a.yt.player
	if yp.paused {
		if yp.finished {
			yp.jump(0)
		}
		yp.paused = false
		yp.playMedia(a.sound(modeYouTube))
	} else {
		yp.paused = true
		yp.pauseMedia()
		a.ytCheckpoint()
	}
}

func (a *app) ytSeekRelative(delta time.Duration) {
	if a.yt != nil && a.yt.player != nil {
		yp := a.yt.player
		a.ytSeekTo(yp, yp.at()+delta)
	}
}

func (a *app) ytSeekTo(yp *ytPlayer, target time.Duration) {
	if yp.pl.vp == nil || yp.isLive() {
		return
	}
	if dur := yp.duration(); dur > 0 {
		target = min(target, dur)
	}
	yp.jump(max(0, target))
	a.ytCheckpoint()
}

func (a *app) ytStepChapter(yp *ytPlayer, delta int) {
	chapters := yp.detail.Chapters
	sec := int(yp.at().Seconds())
	current := 0
	for current+1 < len(chapters) && chapters[current+1].StartSec <= sec {
		current++
	}
	if next := current + delta; next >= 0 && next < len(chapters) {
		a.ytSeekTo(yp, time.Duration(chapters[next].StartSec)*time.Second)
	}
}

func (a *app) ytOpenVideo(v yt.Video) {
	a.ytOpenVideoAt(v, 0)
}

// ytOpenVideoAt opens v at resume, as the hub's history does.
func (a *app) ytOpenVideoAt(v yt.Video, resume time.Duration) {
	if strings.TrimSpace(v.ID) == "" {
		return
	}
	y := a.ensureYT()
	if y == nil {
		return
	}
	a.ytReleasePlayer()

	if a.ytTheater && a.mode == modeYouTube && !a.theater && !a.fullScreen() { // 网页全屏 is the main pane's, not 分屏's side
		a.theater = true
	}
	yp := &ytPlayer{
		video:        v,
		detail:       yt.VideoDetail{Video: v},
		wantHeight:   a.ytQuality,
		drawerTab:    ytDrawerTabComments,
		activeSubIdx: -1,
		subBilingual: true,
		comments:     newYTCommentFeed(),
	}
	p := &ytPage{
		kind:  ytPagePlayer,
		title: ytFirstNonEmpty(v.Title, v.ID),
		video: v,
	}
	p.from = a.videos.opening
	if top := y.top(); top != nil && top.kind == ytPagePlayer && p.from == nil {
		p.from = top.from
		y.stack[len(y.stack)-1] = p
	} else {
		y.stack = append(y.stack, p)
	}
	y.player = yp
	a.ytLoadWatchAndPlay(yp, resume)
}

func (a *app) ytLoadWatchAndPlay(yp *ytPlayer, resume time.Duration) {
	a.ytLoadPlayback(yp, resume, 0)
}

func (a *app) ytRetrySDR(yp *ytPlayer, rejectedItag int, resume time.Duration, err error) bool {
	if rejectedItag == 0 || yp.session == nil || !errors.Is(err, media.ErrNoCompatibleDisplayVideo) {
		return false
	}
	a.ytLoadPlayback(yp, resume, rejectedItag)
	return true
}

func (a *app) ytLoadPlayback(yp *ytPlayer, resume time.Duration, rejectedItag int) {
	y := a.yt
	if y == nil || y.svc == nil || yp == nil || yp.video.ID == "" {
		return
	}
	keepPaused := rejectedItag != 0 && yp.pl.vp != nil && yp.paused
	pauseOnOpen := a.pauseOnOpen()
	yp.releasePlayer()
	ctx, cancel := context.WithCancel(context.Background())
	yp.cancel = cancel
	yp.loading = true
	yp.startWait, yp.startWaitFrom = 0, time.Time{}
	yp.status = "正在获取视频信息…"
	var retrySession *yt.WatchSession
	if rejectedItag != 0 {
		retrySession = yp.session
		yp.status = "当前显示输出不支持此视频轨，正在切换到 SDR…"
	}
	yp.loadGen++
	yp.errMsg = ""
	yp.signIn = false
	yp.resume = max(0, resume)

	gen := yp.loadGen
	videoID := yp.video.ID
	wantH := yp.wantHeight
	wantTrack, trackLang := yp.audioTrack, a.ytAudioLang
	svc := y.svc
	allowAV1 := y.cfg.AllowAV1
	preferH264 := y.cfg.PreferH264 || !allowAV1
	native := a.win != nil && media.NativeAvailable
	openFn := a.openYTStream
	if openFn == nil {
		if native && resume == 0 {
			openFn = a.openYTStreamNativeImmediate
		} else {
			openFn = a.openVideoStream
		}
	}
	prepFn := a.prepareYTSABR
	if prepFn == nil {
		a.ytWeb.a = a
		a.ytWeb.open() // robots.txt loads while the watch page downloads
		prepFn = func(c context.Context, s yt.Service, ws *yt.WatchSession) (string, []byte, error) {
			return a.ytWeb.PrepareSABR(c, s, ws)
		}
	}

	go func() {
		start := time.Now()
		var watched, signed time.Duration
		ws := retrySession
		var err error
		if ws == nil {
			if cached, ok := y.prefetch.take(ctx, videoID); ok {
				ws = cached
			} else {
				wctx, wcancel := context.WithTimeout(ctx, ytRequestTimeout)
				ws, err = svc.Watch(wctx, videoID)
				wcancel()
			}
		}
		watched = time.Since(start)
		if err != nil {
			a.post(func() {
				if a.yt != y || y.player != yp || yp.loadGen != gen {
					return
				}
				yp.loading = false
				yp.errMsg = "载入失败：" + err.Error()
			})
			return
		}

		// Publish detail, chapters, related videos, and subtitle list immediately while stream prepares.
		a.post(func() {
			if retrySession != nil || a.yt != y || y.player != yp || yp.loadGen != gen {
				return
			}
			yp.session = ws
			yp.detail = ws.Detail
			if ws.Detail.Title != "" {
				yp.video.Title = ws.Detail.Title
				if top := y.top(); top != nil && top.kind == ytPagePlayer {
					top.title = ws.Detail.Title
				}
			}
			if ws.Detail.Author != "" {
				yp.video.Author = ws.Detail.Author
				yp.video.ChannelID = ws.Detail.ChannelID
				yp.video.AuthorAvatar = ws.Detail.AuthorAvatar
			}
			if ws.Detail.DurationSec > 0 {
				yp.video.DurationSec = ws.Detail.DurationSec
				yp.video.DurationText = ws.Detail.DurationText
			}
			yp.heights = yt.AvailableHeights(ws.Formats, allowAV1)
			yp.subtitles = ws.Subtitles
			yp.status = "正在准备原生播放流…"
			// Reloading the stream (e.g. a quality change) keeps the same
			// video's comments, including posts absent from the public feed.
			if ws.Detail.CommentsToken != "" && (yp.comments.token == "" || yp.comments.err != "") {
				yp.comments.token = ws.Detail.CommentsToken
				a.ytLoadComments(yp, true)
			}
			if !a.subtitlesOff && !a.aiSub.on && len(ws.Subtitles) > 0 && yp.activeSubIdx < 0 {
				idx := pickYTSubtitleTrack(ws.Subtitles, ytLang())
				if idx >= 0 {
					a.ytSelectSubtitle(yp, idx)
				}
			}
		})

		if retrySession == nil && (ws.DetailPending || ws.AccountPending) {
			needPage := ws.DetailPending
			needAccount := ws.AccountPending
			chID := ws.Detail.ChannelID
			go func() {
				dctx, dcancel := context.WithTimeout(ctx, ytRequestTimeout)
				det, derr := svc.WatchDetail(dctx, videoID, chID, needPage)
				dcancel()
				if derr != nil {
					return
				}
				a.post(func() {
					if a.yt != y || y.player != yp || yp.loadGen != gen {
						return
					}
					mergeYTWatchDetail(yp, det, needAccount)
					if yp.detail.CommentsToken != "" && yp.comments.token == "" {
						yp.comments.token = yp.detail.CommentsToken
						a.ytLoadComments(yp, true)
					}
				})
			}()
		}

		if ws.PlayabilityErr != "" {
			a.post(func() {
				if a.yt != y || y.player != yp || yp.loadGen != gen {
					return
				}
				yp.loading = false
				yp.errMsg = "YouTube 提示：" + ws.PlayabilityErr
				yp.signIn = ws.NeedSignIn
			})
			return
		}

		var (
			pl      players
			stream  extStream
			selH    int
			selFPS  int
			selItag int
		)
		if ws.IsLive && ws.HLSManifestURL != "" {
			opts := media.StreamOptions{
				Headers:  svc.MediaHeaders(),
				Client:   svc.MediaClient(),
				Loudness: ws.Loudness,
			}
			stream = extStream{url: ws.HLSManifestURL, opts: opts, live: true}
			pl, err = openFn(ctx, ws.HLSManifestURL, opts, native)
		} else {
			if ws.ServerABRURL == "" || len(ws.UstreamerConfig) == 0 {
				err = fmt.Errorf("未获取到 SABR 播放流（可能是受 DRM 保护或受限视频，可点击「浏览器打开」）")
			} else {
				formats := ws.Formats
				if rejectedItag != 0 {
					formats = slices.DeleteFunc(slices.Clone(formats), func(f yt.Format) bool {
						return f.IsVideo && (f.IsHDR || f.Itag == rejectedItag)
					})
				}
				tracks := yt.AudioTracks(formats)
				if !slices.ContainsFunc(tracks, func(t yt.AudioTrack) bool { return t.ID == wantTrack }) {
					wantTrack = yt.PickAudioTrack(tracks, trackLang, ytLang())
				}
				vFmt, aFmt := yt.PickFormats(formats, wantH, preferH264, ytPickAV1(allowAV1, wantH), wantTrack)
				if vFmt == nil {
					if rejectedItag != 0 {
						err = errors.New("当前显示输出没有兼容的 SDR 视频轨")
					} else {
						err = errors.New("未找到可硬件解码的视频轨")
					}
				} else {
					selH, selFPS = vFmt.Res(), vFmt.FPS
					if rejectedItag == 0 {
						selItag = vFmt.Itag
					}
					if a.prepareYTSABR == nil && !a.ytWeb.isWarm(ws.PlayerJSURL) {
						go ytPreconnectMedia(ctx, svc, ws.ServerABRURL)
					}
					var solvedURL string
					var poToken []byte
					solvedURL, poToken, err = prepFn(ctx, svc, ws)
					signed = time.Since(start) - watched
					if err == nil {
						sabrSrc := a.ytSABRSource(svc, ws, vFmt, aFmt, solvedURL, poToken, prepFn, func(wait time.Duration) {
							a.post(func() {
								if a.yt != y || y.player != yp || yp.loadGen != gen {
									return
								}
								yp.startWait, yp.startWaitFrom = wait, time.Time{}
							})
						})
						opts := media.StreamOptions{
							Headers:  svc.MediaHeaders(),
							Client:   svc.MediaClient(),
							SABR:     sabrSrc,
							Loudness: ws.Loudness,
						}
						stream = extStream{opts: opts, live: ws.IsLive}
						pl, err = openFn(ctx, "", opts, native)
						if errors.Is(err, media.ErrSABRLiveUnsupported) {
							err = errors.New("Windows 版暂不支持播放 YouTube 直播，可点击「浏览器打开」观看")
						}
					}
				}
			}
		}

		log.Printf("youtube: %s opened in %v: watch %v, sign %v, stream %v, err %v", videoID,
			time.Since(start).Round(time.Millisecond), watched.Round(time.Millisecond), signed.Round(time.Millisecond),
			(time.Since(start) - watched - signed).Round(time.Millisecond), err)
		a.post(func() {
			if a.yt != y || y.player != yp || yp.loadGen != gen || ctx.Err() != nil {
				pl.close()
				cancel()
				return
			}
			yp.loading = false
			yp.startWait, yp.startWaitFrom = 0, time.Time{}
			yp.cancel = nil
			cancel()
			if err != nil {
				pl.close()
				if !a.ytRetrySDR(yp, selItag, resume, err) {
					yp.errMsg = err.Error()
				}
				return
			}
			yp.pl, yp.stream = pl, stream
			yp.audioTracks, yp.audioTrack = yt.AudioTracks(ws.Formats), wantTrack
			yp.streamItag = selItag
			yp.curHeight = selH
			yp.curFPS = selFPS
			yp.errMsg = ""
			yp.finished = false
			speed := a.speedOf(modeYouTube)
			if speed <= 0 {
				speed = 1
			}
			yp.applySpeed(speed)
			if resume > 0 {
				yp.seekMedia(resume)
			}
			volumeNow.Store(a.loudness())
			yp.paused = keepPaused || pauseOnOpen()
			if yp.paused {
				yp.applyVolume(a.sound(modeYouTube))
				yp.pauseMedia()
			} else {
				yp.playMedia(a.sound(modeYouTube))
			}
		})
	}()
}

// ytSABRSource is the SABR stream of ws in the formats picked, solved and
// with its PO token as prep gives them: what plays it and what saves it
// (ytDownload) sign, mint and reload alike. onBackoff reports a server wait.
func (a *app) ytSABRSource(svc yt.Service, ws *yt.WatchSession, vFmt, aFmt *yt.Format, solvedURL string, poToken []byte,
	prep func(context.Context, yt.Service, *yt.WatchSession) (string, []byte, error), onBackoff func(time.Duration)) *media.SABRSource {
	var jsMu sync.Mutex
	curJSURL := ws.PlayerJSURL
	src := &media.SABRSource{
		VideoID:         ws.VideoID,
		StreamingURL:    solvedURL,
		UstreamerConfig: ws.UstreamerConfig,
		PoToken:         poToken,
		ClientNameID:    ws.ClientNameID,
		ClientVersion:   ws.ClientVersion,
		Video:           ytFormatToSABR(*vFmt),
		Duration:        time.Duration(ws.Detail.DurationSec) * time.Second,
		Live:            ws.IsLive,
		OnMintPo: func(mctx context.Context) ([]byte, error) {
			a.ytWeb.a = a
			return a.ytWeb.MintPoToken(mctx, svc, ws.VideoID)
		},
		OnBackoff: onBackoff,
		OnSolveN: func(sctx context.Context, origN string) (string, error) {
			jsMu.Lock()
			jsURL := curJSURL
			jsMu.Unlock()
			if jsURL == "" {
				return origN, nil
			}
			a.ytWeb.a = a
			return a.ytWeb.SolveN(sctx, svc, jsURL, origN)
		},
		OnReload: func(rctx context.Context, _ string) (media.SABRReloadResult, error) {
			nws, rerr := svc.Watch(rctx, ws.VideoID)
			if rerr != nil {
				return media.SABRReloadResult{}, rerr
			}
			nu, np, perr := prep(rctx, svc, nws)
			if perr != nil {
				return media.SABRReloadResult{}, perr
			}
			if nws.PlayerJSURL != "" {
				jsMu.Lock()
				curJSURL = nws.PlayerJSURL
				jsMu.Unlock()
			}
			return media.SABRReloadResult{
				StreamingURL:    nu,
				UstreamerConfig: nws.UstreamerConfig,
				PoToken:         np,
				ClientNameID:    nws.ClientNameID,
				ClientVersion:   nws.ClientVersion,
			}, nil
		},
	}
	if aFmt != nil {
		at := ytFormatToSABR(*aFmt)
		src.Audio = &at
	}
	return src
}

func (a *app) openYTStreamNativeImmediate(ctx context.Context, rawURL string, opts media.StreamOptions, _ bool) (players, error) {
	opts.LoudnessNorm = loudnessNormNow.Load()
	live, err := media.OpenNativeWithOptions(ctx, rawURL, opts, true)
	if err != nil {
		return players{}, err
	}
	if ctx.Err() != nil {
		live.Close()
		return players{}, ctx.Err()
	}
	return newYTNativePlayers(live, opts), nil
}

// The immediate path publishes the player before WaitReady. Stop its
// muted clock before applying the user's speed and volume for VOD.
func newYTNativePlayers(live *media.Live, opts media.StreamOptions) players {
	sp := &streamPlayer{live: live, native: true}
	if src := opts.SABR; src != nil {
		sp.width, sp.height = src.Video.Width, src.Video.Height
		if !src.Live {
			live.Pause()
			sp.Pause()
			sp.prepareBuffer(opts)
		}
	}
	return players{live: live, vp: sp}
}

func mergeYTWatchDetail(yp *ytPlayer, det yt.VideoDetail, applyAccount bool) {
	if det.Title != "" && yp.detail.Title == "" {
		yp.detail.Title = det.Title
		yp.video.Title = det.Title
	}
	if det.Author != "" {
		yp.detail.Author = det.Author
		yp.video.Author = det.Author
	}
	if det.ChannelID != "" {
		yp.detail.ChannelID = det.ChannelID
		yp.video.ChannelID = det.ChannelID
	}
	if det.AuthorAvatar != "" {
		yp.detail.AuthorAvatar = det.AuthorAvatar
		yp.video.AuthorAvatar = det.AuthorAvatar
	}
	if det.SubCountText != "" {
		yp.detail.SubCountText = det.SubCountText
	}
	if det.ViewText != "" {
		yp.detail.ViewText = det.ViewText
		yp.video.ViewText = det.ViewText
	}
	if det.PublishText != "" {
		yp.detail.PublishText = det.PublishText
		yp.video.PublishText = det.PublishText
	}
	if det.LikesText != "" {
		yp.detail.LikesText = det.LikesText
	}
	if det.FullDescription != "" {
		yp.detail.FullDescription = det.FullDescription
	}
	if len(det.Chapters) > 0 {
		yp.detail.Chapters = det.Chapters
	}
	if len(det.Related) > 0 {
		yp.detail.Related = det.Related
	}
	if det.CommentsToken != "" {
		yp.detail.CommentsToken = det.CommentsToken
	}
	if applyAccount {
		yp.detail.Liked = det.Liked
		yp.detail.Subscribed = det.Subscribed
	}
}

func ytFormatToSABR(f yt.Format) media.SABRTrack {
	return media.SABRTrack{
		Itag:          f.Itag,
		LastModified:  f.LastModified,
		Xtags:         f.Xtags,
		MimeType:      f.MimeType,
		Codecs:        f.Codecs,
		Width:         f.Width,
		Height:        f.Height,
		FPS:           f.FPS,
		Bitrate:       f.Bitrate,
		AudioChannels: f.AudioChannels,
		AudioTrackID:  f.AudioTrackID,
		IsHDR:         f.IsHDR,
		IsDRC:         f.IsDRC,
	}
}

// ytLang is the language the viewer reads, as the app shows it: "en" or
// "zh". YouTube names tracks in it, and captions and sound prefer it.
func ytLang() string { return onOff(uiEnglish.Load(), "en", "zh") }

// ytHL is the language YouTube answers the app in, its hl.
func ytHL() string { return onOff(uiEnglish.Load(), "en", "zh-CN") }

// pickYTSubtitleTrack is the caption track a video starts with for a viewer
// reading lang, "en" or "zh": written captions in lang, then English captions
// (written before auto-generated), then any written captions, then auto-
// generated captions in lang, then the first. -1 is none.
func pickYTSubtitleTrack(tracks []yt.SubtitleTrack, lang string) int {
	if len(tracks) == 0 {
		return -1
	}
	in := func(tr yt.SubtitleTrack, l string) bool {
		code, _, _ := strings.Cut(strings.ToLower(tr.Lang), "-")
		return code == l
	}
	for _, want := range []func(yt.SubtitleTrack) bool{
		func(tr yt.SubtitleTrack) bool { return !tr.Auto && in(tr, lang) },
		func(tr yt.SubtitleTrack) bool { return !tr.Auto && in(tr, "en") },
		func(tr yt.SubtitleTrack) bool { return tr.Auto && in(tr, "en") },
		func(tr yt.SubtitleTrack) bool { return !tr.Auto },
		func(tr yt.SubtitleTrack) bool { return tr.Auto && in(tr, lang) },
	} {
		if i := slices.IndexFunc(tracks, want); i >= 0 {
			return i
		}
	}
	return 0
}

// ytSubtitleOrder is the order the caption menu lists tracks in: written
// ones first, then ones generated from speech, each as YouTube gives them.
func ytSubtitleOrder(tracks []yt.SubtitleTrack) []int {
	order := make([]int, 0, len(tracks))
	for _, auto := range []bool{false, true} {
		for i, tr := range tracks {
			if tr.Auto == auto {
				order = append(order, i)
			}
		}
	}
	return order
}

// ytTranslates is whether captions in lang are shown translated to Chinese:
// only when the viewer explicitly enabled subtitle translation in the player
// or global settings, and the track is not Chinese already (#16).
func (a *app) ytTranslates(lang string) bool {
	return a.subTranslate && !isChineseSubtitleLang(lang)
}

// ytRefreshSubtitleTranslation ensures the active subtitle track has
// translated cues after the viewer enables subtitle translation.
func (a *app) ytRefreshSubtitleTranslation(yp *ytPlayer) {
	if yp == nil || yp.subHidden || yp.activeSubIdx < 0 || yp.activeSubIdx >= len(yp.subtitles) {
		return
	}
	if !a.ytTranslates(yp.subtitles[yp.activeSubIdx].Lang) {
		return
	}
	if !yp.subLoading && slices.ContainsFunc(yp.subCues, func(c yt.SubtitleCue) bool { return c.Translated != "" }) {
		return
	}
	a.ytSelectSubtitle(yp, yp.activeSubIdx)
}

func (a *app) ytToggleCaptions(yp *ytPlayer) {
	on := a.aiSub.on || yp.activeSubIdx >= 0 && !yp.subHidden
	if !on && len(yp.subtitles) == 0 {
		a.indicate("暂无字幕", "")
		return
	}
	a.setAISubEnabled(false, yp.aiSubKey())
	yp.subHidden = on
	a.subtitlesOff = on // the next video starts as this one is left
	if !on && yp.activeSubIdx < 0 {
		a.ytSelectSubtitle(yp, pickYTSubtitleTrack(yp.subtitles, ytLang()))
	}
	a.indicate(onOff(on, "字幕已关闭", "字幕已开启"), "")
}

func (a *app) ytSelectSubtitle(yp *ytPlayer, idx int) {
	y := a.yt
	if y == nil || y.svc == nil || yp == nil {
		return
	}
	yp.subtitleOpen = false
	if idx < 0 || idx >= len(yp.subtitles) {
		yp.activeSubIdx = -1
		yp.subCues = nil
		yp.subLoading = false
		yp.subGen++
		return
	}
	yp.subHidden = false
	yp.activeSubIdx = idx
	yp.subCues = nil
	yp.subLoading = true
	yp.subGen++
	gen := yp.subGen
	tr := yp.subtitles[idx]
	svc := y.svc
	wantTrans := a.ytTranslates(tr.Lang)
	targetLang := a.subtitleTranslateTarget()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		cues, err := svc.FetchSubtitles(ctx, tr)
		cancel()
		a.post(func() {
			if a.yt != y || y.player != yp || yp.subGen != gen {
				return
			}
			yp.subLoading = false
			if err != nil {
				return
			}
			yp.subCues = cues
		})
		if err != nil || !wantTrans || len(cues) == 0 {
			return
		}
		tctx, tcancel := context.WithTimeout(context.Background(), 45*time.Second)
		translated, terr := svc.TranslateSubtitles(tctx, cues, targetLang)
		tcancel()
		if terr != nil {
			return
		}
		a.post(func() {
			if a.yt != y || y.player != yp || yp.subGen != gen {
				return
			}
			yp.subCues = translated
		})
	}()
}

func (a *app) ytLoadComments(yp *ytPlayer, reset bool) {
	y := a.yt
	if y == nil || y.svc == nil || yp == nil || yp.comments == nil {
		return
	}
	cf := yp.comments
	tok := cf.cont
	if reset {
		tok = cf.token
		cf.gen++
		cf.items = nil
		cf.seen = map[string]bool{}
		cf.cont = ""
		cf.hasMore = true
		cf.err = ""
	}
	if tok == "" || cf.loading {
		return
	}
	cf.loading = true
	gen := cf.gen
	svc := y.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), ytRequestTimeout)
		page, err := svc.Comments(ctx, tok)
		cancel()
		a.post(func() {
			if a.yt != y || y.player != yp || cf.gen != gen {
				return
			}
			cf.loading = false
			cf.loaded = true
			if err != nil {
				cf.err = err.Error()
				return
			}
			if page.TotalText != "" {
				cf.total = page.TotalText
			}
			cf.appendUnique(page.Items)
			cf.cont = page.Continuation
			// A page can consist entirely of a comment we just inserted.
			cf.hasMore = page.HasMore && cf.cont != "" && cf.cont != tok && len(page.Items) > 0
		})
	}()
}

func (f *ytCommentFeed) thread(cm yt.Comment) *ytReplyThread {
	th := f.threads[cm.ID]
	if th == nil {
		th = &ytReplyThread{seen: map[string]bool{}, cont: cm.ReplyToken, hasMore: cm.ReplyToken != ""}
		f.threads[cm.ID] = th
	}
	return th
}

func (a *app) ytToggleReplies(yp *ytPlayer, cm yt.Comment) {
	th := yp.comments.thread(cm)
	th.open = !th.open
	if th.open && !th.loaded {
		a.ytLoadReplies(yp, th)
	}
}

func (a *app) ytPostComment(yp *ytPlayer) {
	y := a.yt
	if y == nil || y.svc == nil || yp == nil || y.player != yp || yp.comments == nil || yp.cmSending {
		return
	}
	f := yp.comments
	msg := strings.TrimSpace(yp.cmDraft)
	if msg == "" || f.token == "" || yp.video.ID == "" {
		return
	}
	if !y.signedIn {
		a.ytOpenLogin()
		return
	}
	// YouTube has a single level of replies. Address another reply's
	// author in the same thread by their handle.
	root := yp.cmReplyRoot
	if root != "" && yp.cmReplyParent != root && yp.cmReplyToName != "" {
		handle := "@" + strings.TrimPrefix(yp.cmReplyToName, "@")
		if msg != handle && !strings.HasPrefix(msg, handle+" ") {
			msg = handle + " " + msg
		}
	}
	yp.cmSending = true
	svc, vid := y.svc, yp.video.ID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), ytRequestTimeout)
		cm, err := svc.PostComment(ctx, vid, root, msg)
		cancel()
		a.post(func() {
			if a.yt != y || y.player != yp || yp.comments != f {
				return
			}
			yp.cmSending = false
			if err != nil {
				a.toast = err.Error()
				if errors.Is(err, yt.ErrNeedLogin) && a.mode == modeYouTube && y.signedIn && !a.hasPage(pageYTLogin) {
					a.ytOpenLogin()
				}
				return
			}
			yp.cmDraft = ""
			yp.cancelReply()
			a.toast = "评论已发布"
			a.ytShowPostedComment(yp, root, cm)
		})
	}()
}

func (a *app) ytShowPostedComment(yp *ytPlayer, root string, cm yt.Comment) {
	f := yp.comments
	if cm.ID == "" {
		return
	}
	if root == "" {
		if !f.seen[cm.ID] {
			f.seen[cm.ID] = true
			f.items = slices.Insert(f.items, 0, cm)
			if total, err := strconv.Atoi(f.total); err == nil {
				f.total = strconv.Itoa(total + 1)
			}
		}
		f.list.ScrollTo(0, ui.Start)
		return
	}
	for i := range f.items {
		parent := &f.items[i]
		if parent.ID != root {
			continue
		}
		th := f.thread(*parent)
		if !th.seen[cm.ID] {
			th.seen[cm.ID] = true
			th.items = slices.Insert(th.items, 0, cm)
			parent.ReplyCount++
		}
		th.open = true
		if !th.loaded {
			a.ytLoadReplies(yp, th)
		}
		break
	}
}

// ytLoadReplies loads th's next page of replies.
func (a *app) ytLoadReplies(yp *ytPlayer, th *ytReplyThread) {
	y := a.yt
	if y == nil || y.svc == nil || th.loading || th.cont == "" {
		return
	}
	th.loading = true
	th.err = ""
	th.gen++
	gen := th.gen
	tok := th.cont
	svc := y.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), ytRequestTimeout)
		page, err := svc.Comments(ctx, tok)
		cancel()
		a.post(func() {
			if a.yt != y || y.player != yp || th.gen != gen {
				return
			}
			th.loading = false
			th.loaded = true
			if err != nil {
				th.err = err.Error()
				return
			}
			for _, it := range page.Items {
				if !th.seen[it.ID] {
					th.seen[it.ID] = true
					th.items = append(th.items, it)
				}
			}
			th.cont = page.Continuation
			th.hasMore = page.HasMore && page.Continuation != ""
		})
	}()
}

func (a *app) ytToggleLike(yp *ytPlayer) {
	y := a.yt
	if y == nil || y.svc == nil || yp == nil || yp.likeBusy {
		return
	}
	if !y.signedIn {
		a.ytOpenLogin()
		return
	}
	want := !yp.detail.Liked
	yp.likeBusy = true
	vid := yp.video.ID
	svc := y.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		err := svc.SetLiked(ctx, vid, want)
		cancel()
		a.post(func() {
			yp.likeBusy = false
			if err != nil {
				a.toast = "操作失败：" + err.Error()
				return
			}
			yp.detail.Liked = want
			a.toast = onOff(want, "已点赞", "已取消点赞")
		})
	}()
}

func (a *app) ytToggleSubscribe(yp *ytPlayer) {
	y := a.yt
	if y == nil || y.svc == nil || yp == nil || yp.subBusy || yp.detail.ChannelID == "" {
		return
	}
	if !y.signedIn {
		a.ytOpenLogin()
		return
	}
	want := !yp.detail.Subscribed
	yp.subBusy = true
	cid := yp.detail.ChannelID
	svc := y.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		err := svc.SetSubscribed(ctx, cid, want)
		cancel()
		a.post(func() {
			yp.subBusy = false
			if err != nil {
				a.toast = "订阅操作失败：" + err.Error()
				return
			}
			yp.detail.Subscribed = want
			a.toast = onOff(want, "已订阅频道", "已取消订阅")
		})
	}()
}

func (a *app) ytAddToWatchLater(yp *ytPlayer) {
	y := a.yt
	if y == nil || y.svc == nil || yp == nil || yp.laterBusy {
		return
	}
	if !y.signedIn {
		a.ytOpenLogin()
		return
	}
	yp.laterBusy = true
	vid := yp.video.ID
	svc := y.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		err := svc.AddToWatchLater(ctx, vid)
		cancel()
		a.post(func() {
			yp.laterBusy = false
			if err != nil {
				a.toast = "加入稍后观看失败：" + err.Error()
				return
			}
			a.toast = "已加入稍后观看"
		})
	}()
}

func ytActiveCue(cues []yt.SubtitleCue, at time.Duration) (yt.SubtitleCue, bool) {
	if len(cues) == 0 {
		return yt.SubtitleCue{}, false
	}
	lo, hi := 0, len(cues)-1
	for lo <= hi {
		mid := (lo + hi) / 2
		c := cues[mid]
		if at < c.Start {
			hi = mid - 1
		} else if at > c.End {
			lo = mid + 1
		} else {
			return c, true
		}
	}
	return yt.SubtitleCue{}, false
}

// --- 16:9 YouTube Watch Page UI ---

func (a *app) ytPlayerView(c *ui.Context, y *ytApp) {
	yp := y.player
	if yp == nil {
		return
	}
	name := ytFirstNonEmpty(yp.detail.Author, yp.video.Author)
	avatar := ytFirstNonEmpty(yp.detail.AuthorAvatar, yp.video.AuthorAvatar)
	v := watchPage{
		key: yp.video.ID, title: ytFirstNonEmpty(yp.detail.Title, yp.video.Title, yp.video.ID),
		description: ytFirstNonEmpty(yp.detail.FullDescription, yp.video.Description),
		meta:        joinMeta(ytFirstNonEmpty(yp.detail.ViewText, yp.video.ViewText), ytFirstNonEmpty(yp.detail.PublishText, yp.video.PublishText)),
		creator:     name, byline: yp.detail.SubCountText, creatorLabel: "频道主页",
		avatar: func() { a.ytAvatar(c, y, avatar, name, 38) },
		open:   &yp.drawerOpen, initialized: &yp.drawerInit, full: &yp.drawerFull, expanded: &yp.descOpen, scroll: &yp.belowScroll,
		stage: func() { a.ytStage(c, y, yp) },
		panel: func(width float32) { a.ytDrawer(c, y, yp, width) },
		actions: func() {
			if watchAction(c, "watch-like", onOff(yp.detail.Liked, iconThumbFill, iconThumb), "点赞", ytFirstNonEmpty(yp.detail.LikesText, "点赞"), yp.detail.Liked, yp.likeBusy).Clicked() {
				a.ytToggleLike(yp)
			}
			if watchAction(c, "watch-save", iconBookmark, "稍后观看", "稍后观看", false, false).Clicked() {
				a.ytAddToWatchLater(yp)
			}
			if yp.video.ID != "" {
				a.watchShare(c, "https://www.youtube.com/watch?v="+yp.video.ID)
			}
		},
	}
	if yp.detail.ChannelID != "" {
		v.openCreator = func() { a.ytOpenChannel(yp.detail.ChannelID, name, avatar) }
		v.follow = func() {
			if followPill(c, "yt-sub-action", onOff(yp.detail.Subscribed, "已订阅", "+ 订阅"), yp.detail.Subscribed, yp.subBusy) {
				a.ytToggleSubscribe(yp)
			}
		}
	}
	a.watchView(c, v)
}

func (a *app) ytStage(c *ui.Context, y *ytApp, yp *ytPlayer) {
	box, radius := a.watchStage(c, "yt-stage", yp.pl.vp, yp.drawerOpen)
	box.Children(func() {
		picture := ui.Box(c.Key("yt-picture")).Absolute().Top(0).Left(0).Right(0).Bottom(0).HandleInput(a.videoInput(a.ytTogglePlay))

		bounds := box.Bounds()
		now := c.Now()
		px, py, over := box.PointerPosition()
		overBar := over && bounds.H > 0 && py >= bounds.H-watchBarInset
		overOverlay := over && !a.clear && yp.hud.overlayHovered
		pinned := yp.paused || yp.dragging || yp.loading || yp.errMsg != "" ||
			yp.qualityOpen || yp.speedOpen || yp.volumeOpen || yp.subtitleOpen || overBar || overOverlay
		wantControls, hideIn := yp.hud.want(yp.stageKey(), now, px, py, over, pinned)
		if hideIn > 0 {
			c.After(hideIn)
		}
		alpha := box.AnimateTo("yt-controls-alpha", onOff(wantControls, float32(1), float32(0)), ui.Animation{Duration: 200 * time.Millisecond})
		if !wantControls {
			box.Cursor(ui.CursorNone)
			picture.Cursor(ui.CursorNone)
		}

		picture.Children(func() {
			if yp.pl.vp != nil {
				a.mainVideo.video(c, yp.pl.vp, false, ui.Element{}, radius).Fill().Fit(ui.Contain)
			}
			if !videoPictureReady(yp.pl.vp) && y != nil && y.img != nil && yp.video.Cover != "" {
				ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGB(0, 0, 0)).PassThrough().Children(func() {
					if bmp := y.img.get(yp.video.Cover); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Contain).PassThrough()
					}
				})
			}
		})

		at := yp.at()
		dur := yp.duration()
		if yp.pl.vp != nil && yp.errMsg == "" {
			if err := yp.pl.vp.Err(); err != nil && !errors.Is(err, io.EOF) {
				if !a.ytRetrySDR(yp, yp.streamItag, at, err) {
					yp.errMsg = err.Error()
					yp.releasePlayer()
				}
			}
		}
		a.ytUpdatePlayback(yp, at, dur)

		// Native bilingual / Chinese subtitle overlay or AI real-time subtitle above HUD.
		bottomOffset := float32(20)
		if alpha > 0.05 {
			bottomOffset = watchBarInset
		}
		hasNative := !yp.subHidden && yp.activeSubIdx >= 0 && len(yp.subCues) > 0
		if !a.syncAndDrawAISubtitle(c, "yt", yp.aiSubSource(), at, yp.paused, hasNative, bottomOffset, bounds.H) {
			if !a.clear && hasNative {
				if cue, ok := ytActiveCue(yp.subCues, at); ok {
					ui.Column(c.Key("yt-sub-overlay")).Absolute().Left(32).Right(32).Bottom(bottomOffset).
						AlignItems(ui.Center).PassThrough().ZIndex(12).Children(func() {
						size := a.subtitleFont(bounds.H)
						ui.Column(c).Padding(size*0.38, size*0.85).Gap(3).Radius(8).AlignItems(ui.Center).
							Background(ui.RGBA(0, 0, 0, 0.72)).PassThrough().Children(func() {
							showTrans := yp.activeSubIdx >= 0 && yp.activeSubIdx < len(yp.subtitles) && a.ytTranslates(yp.subtitles[yp.activeSubIdx].Lang)
							if showTrans && cue.Translated != "" && cue.Translated != cue.Text {
								ui.Text(c, tl(cue.Translated)).FontSize(size).FontWeight(600).TextColor(white)
								if yp.subBilingual { // the original, smaller under it
									ui.Text(c, tl(cue.Text)).FontSize(size * 0.78).TextColor(ui.RGBA(255, 255, 255, 0.78))
								}
							} else {
								ui.Text(c, tl(cue.Text)).FontSize(size).FontWeight(500).TextColor(white)
							}
						})
					})
				}
			}
		}

		// Loading / Error overlay.
		sp, _ := yp.pl.vp.(*streamPlayer)
		if yp.seekWait.spinning(c, yp.pl.vp != nil && !yp.paused && !yp.finished, at) || sp != nil && sp.playOnPicture {
			seekSpinner(c, "yt-seek-wait")
		}
		yp.pl.logShown("youtube", yp.video.ID, yp.errMsg)
		if yp.loading {
			ui.Column(c.Key("yt-loading")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(8).
				Background(ui.RGBA(0, 0, 0, 0.45)).ZIndex(14).Children(func() {
				if yp.startWait > 0 && yp.startWaitFrom.IsZero() {
					yp.startWaitFrom = now
				}
				left := yp.startWait - now.Sub(yp.startWaitFrom)
				if yp.startWait <= 0 || left <= 0 {
					ui.Text(c, tl(ytFirstNonEmpty(yp.status, "正在载入…"))).FontSize(13.5).FontWeight(500).TextColor(white)
					return
				}
				secs := int(math.Ceil(left.Seconds()))
				c.After(left - time.Duration(secs-1)*time.Second) // the next whole second
				ui.Text(c, tl(fmt.Sprintf("YouTube 暂未返回视频，%d 秒后重试", secs))).FontSize(13.5).FontWeight(500).TextColor(white)
				const trackW = float32(220)
				done := float32(yp.startWait-left) / float32(yp.startWait)
				ui.Box(c.Key("yt-start-wait")).Width(trackW).Height(4).Radius(2).Clip().Background(ui.RGBA(255, 255, 255, 0.22)).Children(func() {
					ui.Box(c).Width(trackW * min(1, max(0, done))).Height(4).Radius(2).Background(pal.accent)
				})
			})
		} else if yp.errMsg != "" {
			ui.Column(c.Key("yt-err")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(12).PaddingX(24).
				Background(ui.RGBA(0, 0, 0, 0.72)).ZIndex(14).Children(func() {
				ui.Text(c, tl(yp.errMsg)).FontSize(13.5).TextColor(white).MaxLines(4)
				ui.Row(c).Gap(10).Children(func() {
					if yp.signIn && ui.Button(c.Key("yt-verify"), tl("登录验证")).Clicked() {
						a.ytOpenVerify(yp)
					}
					if ui.Button(c.Key("yt-retry"), tl("重试")).Clicked() {
						a.ytLoadWatchAndPlay(yp, yp.resume)
					}
					if ui.Button(c.Key("yt-open-ext"), tl("在浏览器打开")).Clicked() {
						u := "https://www.youtube.com/watch?v=" + yp.video.ID
						go func() { _ = openExternalBrowser(u) }()
					}
				})
			})
		}

		yp.hud.overlayHovered = a.watchTheaterTop(c, ytFirstNonEmpty(yp.detail.Title, yp.video.Title), alpha, wantControls)
		if overOverlay && !yp.hud.overlayHovered {
			c.After(controlsHideAfter)
		}
		a.ytControlsBar(c, yp, dur, bounds.W, alpha, wantControls)
		a.watchMiniProgress(c, yp.pl.vp, yp.at, dur, yp.paused, alpha)
		a.stageIndicator(c)
	})
}

func (a *app) ytControlsBar(c *ui.Context, yp *ytPlayer, dur time.Duration, w, alpha float32, active bool) {
	if alpha <= 0.01 && !active {
		return
	}
	h := watchHUD{
		source: modeYouTube, width: w, alpha: alpha, active: active, paused: yp.paused,
		panel: &yp.drawerOpen, volume: &yp.volumeOpen, speed: &yp.speedOpen,
		toggle:     a.ytTogglePlay,
		closeMenus: func() { yp.speedOpen, yp.qualityOpen, yp.subtitleOpen, yp.volumeOpen = false, false, false, false },
	}
	h.vp, h.handoff = yp.pl.vp, a.ytHandoff
	h.timeline = watchTimeline{
		duration: dur, at: yp.at, buffer: playbackBuffer(yp.pl.vp), ready: yp.pl.vp != nil, playing: !yp.paused,
		dragging: &yp.dragging, dragAt: &yp.dragAt,
		seek: func(target time.Duration) { a.ytSeekTo(yp, target) },
	}
	for _, ch := range yp.detail.Chapters {
		h.timeline.chapters = append(h.timeline.chapters, time.Duration(ch.StartSec)*time.Second)
	}
	h.timeline.chapter = func(at time.Duration) string { return ytCurrentChapter(yp.detail.Chapters, int(at.Seconds())) }
	h.subtitle = func() { a.ytSubtitleMenu(c, yp) }
	h.settings = func() { a.ytQualityMenu(c, yp) }
	a.watchControls(c, h)
}

func ytCurrentChapter(chaps []yt.Chapter, sec int) string {
	cur := ""
	for _, ch := range chaps {
		if ch.StartSec <= sec {
			cur = ch.Title
		} else {
			break
		}
	}
	return cur
}

func (a *app) ytQualityMenu(c *ui.Context, yp *ytPlayer) {
	btn := watchIcon(c.Key("yt-quality"), iconSettings, "清晰度", yp.qualityOpen)
	btn.Label(tl("清晰度：" + yt.QualityLabel(yp.curHeight, yp.curFPS)))
	if btn.Clicked() {
		yp.qualityOpen = !yp.qualityOpen
		yp.speedOpen, yp.volumeOpen, yp.subtitleOpen = false, false, false
	}
	barMenu(c, "yt-quality-menu", btn, &yp.qualityOpen, onOff[float32](len(yp.audioTracks) > 1, 220, 148), func() {
		opt := func(key, lbl string, on bool) bool {
			btn := ui.ButtonBase(c.Key(key)).Height(28).PaddingX(10).Radius(6).
				Justify(ui.Start).AlignItems(ui.Center).FocusRing(false).Label(tl(lbl))
			if on {
				btn.Background(pal.accent.Alpha(0.25))
			} else if btn.Hovered() {
				btn.Background(ui.RGBA(255, 255, 255, 0.10))
			}
			btn.Children(func() {
				ui.Text(c, tl(lbl)).FontSize(12.5).FontWeight(onOff(on, 600, 400)).TextColor(onOff(on, pal.accent, white)).SingleLine()
			})
			return btn.Clicked()
		}
		addOpt := func(h int, lbl string) {
			on := (h == 0 && yp.wantHeight == 0) || (h > 0 && yp.wantHeight == h)
			if opt(fmt.Sprintf("ytq:%d", h), lbl, on) {
				yp.qualityOpen = false
				a.ytSetQuality(h)
			}
		}
		if yp.wantHeight > 0 && yp.curHeight > 0 && !slices.Contains(yp.heights, yp.wantHeight) {
			ui.Text(c, tl("本片没有 "+yt.QualityLabel(yp.wantHeight, 0)+"，已回退到 "+yt.QualityLabel(yp.curHeight, 0))).
				FontSize(11).TextColor(ui.RGBA(255, 255, 255, 0.6)).Padding(4, 10, 4, 10)
		}
		addOpt(0, "自动")
		for _, h := range yp.heights {
			addOpt(h, yt.QualityLabel(h, 0))
		}
		if len(yp.audioTracks) > 1 {
			ui.Box(c).FillWidth().Height(1).Margin(3, 0, 3, 0).Background(ui.RGBA(255, 255, 255, 0.12))
			ui.Text(c, tl("音轨")).FontSize(11).TextColor(ui.RGBA(255, 255, 255, 0.6)).Padding(2, 10, 2, 10)
			for _, t := range yp.audioTracks {
				if opt("yta:"+t.ID, t.Name, t.ID == yp.audioTrack) {
					yp.qualityOpen = false
					a.ytSetAudioTrack(t)
				}
			}
		}
	})
}

// ytSetAudioTrack plays the video on in t, and the next dubbed videos in
// t's language, or in their original when t is this one's (#16).
func (a *app) ytSetAudioTrack(t yt.AudioTrack) {
	yp := a.yt.player
	if yp == nil || yp.audioTrack == t.ID {
		return
	}
	a.ytAudioLang = onOff(t.ID == yt.PickAudioTrack(yp.audioTracks, "", ""), "", t.Lang())
	yp.audioTrack = t.ID
	a.ytLoadWatchAndPlay(yp, yp.at())
}

func (a *app) ytSubtitleMenu(c *ui.Context, yp *ytPlayer) {
	enabled := a.aiSub.on || yp.activeSubIdx >= 0 && !yp.subHidden
	btn := watchIcon(c.Key("yt-subtitle"), iconWatchCaptions, "字幕", enabled)
	if btn.Clicked() {
		yp.subtitleOpen = !yp.subtitleOpen
		yp.speedOpen, yp.volumeOpen, yp.qualityOpen = false, false, false
	}
	key := yp.aiSubKey()
	barMenu(c, "yt-subtitle-menu", btn, &yp.subtitleOpen, 230, func() {
		// Off option + bilingual toggle
		offBtn := ui.ButtonBase(c.Key("ytsub:off")).Height(28).PaddingX(10).Radius(6).Justify(ui.Start).AlignItems(ui.Center).FocusRing(false).Label(tl("关闭字幕"))
		if !enabled {
			offBtn.Background(pal.accent.Alpha(0.25))
		} else if offBtn.Hovered() {
			offBtn.Background(ui.RGBA(255, 255, 255, 0.10))
		}
		offBtn.Children(func() {
			ui.Text(c, tl("关闭字幕")).FontSize(12.5).TextColor(onOff(!enabled, pal.accent, white))
		})
		if offBtn.Clicked() {
			a.setAISubEnabled(false, key)
			a.subtitlesOff = true
			a.ytSelectSubtitle(yp, -1)
		}

		if len(yp.subtitles) > 0 {
			trOn := !a.aiSub.on && a.subTranslate
			trBtn := ui.ButtonBase(c.Key("ytsub:trans")).Height(28).PaddingX(10).Radius(6).Justify(ui.Start).AlignItems(ui.Center).FocusRing(false).Label(tl("自动译为中文"))
			if trOn {
				trBtn.Background(pal.accent.Alpha(0.25))
			} else if trBtn.Hovered() {
				trBtn.Background(ui.RGBA(255, 255, 255, 0.10))
			}
			trBtn.Children(func() {
				ui.Text(c, tl("自动译为中文")).FontSize(12).TextColor(onOff(trOn, pal.accent, ui.RGBA(255, 255, 255, 0.85)))
			})
			if trBtn.Clicked() {
				yp.subtitleOpen = false
				a.setAISubEnabled(false, key)
				a.subTranslate = !a.subTranslate
				if a.subTranslate {
					if yp.activeSubIdx < 0 || yp.subHidden {
						a.subtitlesOff, yp.subHidden = false, false
						if yp.activeSubIdx < 0 {
							a.ytSelectSubtitle(yp, pickYTSubtitleTrack(yp.subtitles, ytLang()))
						} else {
							a.ytRefreshSubtitleTranslation(yp)
						}
					} else {
						a.ytRefreshSubtitleTranslation(yp)
					}
				}
			}

			// Two lines only when the track shows translated.
			if i := yp.activeSubIdx; i >= 0 && i < len(yp.subtitles) && a.ytTranslates(yp.subtitles[i].Lang) {
				biBtn := ui.ButtonBase(c.Key("ytsub:bi")).Height(28).PaddingX(10).Radius(6).Justify(ui.Start).AlignItems(ui.Center).FocusRing(false).Label(tl("双语显示"))
				if biBtn.Hovered() {
					biBtn.Background(ui.RGBA(255, 255, 255, 0.10))
				}
				biBtn.Children(func() {
					ui.Text(c, tl(onOff(yp.subBilingual, "✓ 双语字幕", "  仅显示译文"))).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.85))
				})
				if biBtn.Clicked() {
					yp.subBilingual = !yp.subBilingual
				}
			}

			ui.Box(c).FillWidth().Height(1).Background(ui.RGBA(255, 255, 255, 0.12))
			// Every track, however many: scrolled past a dozen.
			ui.Scroll(c.Key("ytsub:list")).MaxHeight(28*12 + 2*11).Gap(2).Children(func() {
				for _, i := range ytSubtitleOrder(yp.subtitles) {
					tr := yp.subtitles[i]
					on := !a.aiSub.on && !yp.subHidden && yp.activeSubIdx == i
					lbl := ytSubtitleLabel(tr)
					btn := ui.ButtonBase(c.Key(fmt.Sprintf("ytsub:%d", i))).Height(28).PaddingX(10).Radius(6).Justify(ui.Start).AlignItems(ui.Center).FocusRing(false).Label(tl(lbl))
					if on {
						btn.Background(pal.accent.Alpha(0.25))
					} else if btn.Hovered() {
						btn.Background(ui.RGBA(255, 255, 255, 0.10))
					}
					btn.Children(func() {
						ui.Text(c, tl(lbl)).FontSize(12).TextColor(onOff(on, pal.accent, white)).SingleLine()
					})
					if btn.Clicked() {
						a.setAISubEnabled(false, key)
						a.subtitlesOff = false
						a.ytSelectSubtitle(yp, i)
					}
				}
			})
		}
		a.aiSubMenuItems(c, "yt-sub", key, func() { yp.subtitleOpen = false }, func() { a.ytSelectSubtitle(yp, -1) })
		a.subtitleSizeRow(c, "ytsub-size")
	})
}

// ytSubtitleLabel is how the caption menu names tr: as YouTube does, in the
// app's language, marked when generated from speech unless YouTube's name
// says so already.
func ytSubtitleLabel(tr yt.SubtitleTrack) string {
	if !tr.Auto || strings.Contains(tr.Name, "自动") || strings.Contains(strings.ToLower(tr.Name), "auto") {
		return tr.Name
	}
	return tr.Name + " (自动)"
}

// descRuns is a B 站 or YouTube description at lines: its links open where
// they point, as a comment's.
func (a *app) descRuns(c *ui.Context, desc string, lines int) ui.Element {
	if biliLinkPattern.MatchString(desc) {
		return a.biliCommentRuns(c, nil, bili.Comment{Content: desc}, 13, lines)
	}
	return ui.Text(c, tl(desc)).FontSize(13).TextColor(pal.muted).MaxLines(lines).Selectable()
}

func (a *app) ytActionPill(c *ui.Context, key, label string, active bool) bool {
	btn := ui.ButtonBase(c.Key(key)).Height(32).PaddingX(12).Radius(16).Center().FocusRing(false).Label(tl(label))
	if active {
		btn.Background(pal.accent.Alpha(0.16)).Border(1, pal.accent.Alpha(0.45))
	} else {
		btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
	}
	btn.Children(func() {
		ui.Text(c, tl(label)).FontSize(12.5).FontWeight(500).TextColor(onOff(active, pal.accent, pal.text)).SingleLine()
	})
	return btn.Clicked()
}

func (a *app) ytDrawer(c *ui.Context, y *ytApp, yp *ytPlayer, width float32) {
	count := ""
	if yp.comments != nil {
		count = yp.comments.total
	}
	tabs := []watchTab{watchCommentsTab(ytDrawerTabComments, count)}
	if len(yp.detail.Chapters) > 0 {
		tabs = append(tabs, watchTab{ytDrawerTabChapters, "章节"})
	}
	tabs = append(tabs, watchTab{ytDrawerTabRelated, "相关推荐"})
	a.watchPanel(c, width, &yp.drawerOpen, &yp.drawerTab, tabs, func() {
		switch yp.drawerTab {
		case ytDrawerTabChapters:
			a.ytDrawerChapters(c, yp, width)
		case ytDrawerTabRelated:
			a.ytDrawerRelated(c, y, yp, width)
		default:
			a.ytDrawerComments(c, y, yp)
		}
	})
}

// ytDrawerRelated is 相关推荐 in rows as B 站's (sideRow).
func (a *app) ytDrawerRelated(c *ui.Context, y *ytApp, yp *ytPlayer, width float32) {
	items := yp.detail.Related
	if len(items) == 0 {
		ui.Column(c.Key("yt-rel-empty")).Grow(1).Center().Padding(20).Children(func() {
			ui.Text(c, tl("暂无相关推荐")).FontSize(12.5).TextColor(pal.faint)
		})
		return
	}
	yp.relatedList.KeepOffset = true
	ui.List(c.Key("yt-rel-list"), &yp.relatedList, len(items), func(i int) {
		v := items[i]
		var cover *ui.Bitmap
		if y.img != nil && v.Cover != "" {
			cover = y.img.getSized(v.Cover, thumbEdge)
		}
		row := sideRow(c, "ytrel:"+v.ID, v.Title, true, cover, v.DurationText, width, false, func() {
			ui.Text(c, tl(v.Author)).FontSize(12).TextColor(pal.faint).SingleLine()
			if v.ViewText != "" {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, iconPlay).Size(iconXS, iconXS).TextColor(pal.faint)
					ui.Text(c, tl(v.ViewText)).FontSize(12).TextColor(pal.faint).SingleLine()
				})
			}
		})
		if row.Hovered() {
			a.ytNoteCardHover(c, v)
		}
		if row.Clicked() {
			a.ytOpenVideo(v)
		}
	}).Grow(1).Padding(4, 8, 12, 8)
}

// ytDrawerChapters are the chapters as B 站's 选集 without covers: the title,
// and where it starts under it; the one playing tinted.
func (a *app) ytDrawerChapters(c *ui.Context, yp *ytPlayer, width float32) {
	chaps := yp.detail.Chapters
	curSec := int(yp.at().Seconds())
	yp.chapList.KeepOffset = true
	ui.List(c.Key("yt-chap-list"), &yp.chapList, len(chaps), func(i int) {
		ch := chaps[i]
		nextStart := math.MaxInt
		if i+1 < len(chaps) {
			nextStart = chaps[i+1].StartSec
		}
		active := curSec >= ch.StartSec && curSec < nextStart
		if sideRow(c, fmt.Sprintf("ytch:%d", i), ch.Title, false, nil, "", width, active, func() {
			ui.Text(c, tl(formatClock(time.Duration(ch.StartSec)*time.Second))).FontSize(12).
				TextColor(onOff(active, pal.accent, pal.faint)).SingleLine()
		}).Clicked() {
			a.ytSeekTo(yp, time.Duration(ch.StartSec)*time.Second)
		}
	}).Grow(1).Padding(4, 8, 12, 8)
}

func (a *app) ytDrawerComments(c *ui.Context, y *ytApp, yp *ytPlayer) {
	cf := yp.comments
	if cf == nil {
		return
	}
	n := len(cf.items)
	cf.list.KeepOffset = true
	ui.List(c.Key("yt-cm-list"), &cf.list, n+1, func(i int) {
		if i >= n-2 && cf.hasMore && !cf.loading && cf.err == "" && cf.cont != "" {
			a.ytLoadComments(yp, false)
		}
		if i == n {
			ui.Column(c.Key("yt-cm-foot")).Padding(12, 14, 20, 14).AlignItems(ui.Center).Gap(6).Children(func() {
				switch {
				case cf.err != "":
					ui.Text(c, tl(cf.err)).FontSize(12).TextColor(pal.faint).TextAlign(ui.Center)
				case cf.loading:
					ui.Text(c, tl("正在加载评论…")).FontSize(12).TextColor(pal.faint)
				case n == 0:
					ui.Text(c, tl("暂无评论")).FontSize(12).TextColor(pal.faint)
				case !cf.hasMore:
					ui.Text(c, tl("没有更多评论了")).FontSize(11.5).TextColor(pal.faint)
				}
			})
			return
		}
		a.ytCommentItem(c, y, yp, cf.items[i])
	}).Grow(1)
	if cf.token != "" {
		yp.drawComposer(c, "yt-cm", func() { a.ytPostComment(yp) })
	}
}

// ytCommentItem is a comment as B 站's (biliCommentItem), in the scale every
// comment list draws in: who wrote it, what, when and its likes, then its
// replies.
func (a *app) ytCommentItem(c *ui.Context, y *ytApp, yp *ytPlayer, cm yt.Comment) {
	watchComment(c, "ytcm:"+cm.ID, func() {
		a.ytAvatar(c, y, cm.Avatar, cm.Author, cmAvatar)
	}, func() {
		ytCommenterLine(c, yp, cm, cmText-2)
		a.ytCommentText(c, cm.Text, cmText)
		ytCommentMeta(c, yp, cm, cm.ID)
		a.ytCommentReplies(c, y, yp, cm)
	})
}

// ytCommenterLine is who wrote cm, marked when it is the channel's own or
// pinned.
func ytCommenterLine(c *ui.Context, yp *ytPlayer, cm yt.Comment, size float32) {
	ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(ytFirstNonEmpty(cm.Author, "YouTube 用户"))).FontSize(size).FontWeight(600).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0)
		if cm.ChannelID != "" && cm.ChannelID == yp.detail.ChannelID {
			biliTag(c, "作者", white, pal.accent)
		}
		if cm.Pinned {
			biliTag(c, "置顶", pal.accent, pal.accent.Alpha(0.14))
		}
	})
}

func (a *app) ytCommentText(c *ui.Context, text string, size float32) {
	if biliLinkPattern.MatchString(text) {
		a.biliCommentRuns(c, nil, bili.Comment{Content: text}, size, 0)
		return
	}
	ui.Text(c, tl(text)).FontSize(size).LineHeight(cmLineHeight).TextColor(pal.text).Selectable()
}

// ytCommentMeta is when cm was written and its likes, as B 站's meta line.
func ytCommentMeta(c *ui.Context, yp *ytPlayer, cm yt.Comment, root string) {
	ui.Row(c).Height(26).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(cm.TimeText)).FontSize(cmSmall).TextColor(pal.faint).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		if root != "" && yp.comments.token != "" {
			yp.replyButton(c, "ytcm-reply:"+cm.ID, root, cm.ID, cm.Author)
		}
		if cm.Likes != "" && cm.Likes != "0" {
			ui.Row(c).Gap(4).PaddingX(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconThumb).Size(iconSM, iconSM).TextColor(pal.faint)
				ui.Text(c, tl(cm.Likes)).FontSize(cmSmall).TextColor(pal.faint)
			})
		}
	})
}

// ytCommentReplies are the replies to cm once opened, in a tinted box as
// B 站's thread, a page at a time.
func (a *app) ytCommentReplies(c *ui.Context, y *ytApp, yp *ytPlayer, cm yt.Comment) {
	th := yp.comments.threads[cm.ID]
	if cm.ReplyToken == "" && th == nil {
		return
	}
	if th == nil || !th.open {
		if biliTextButton(c, "ytrep:"+cm.ID, fmt.Sprintf("共 %d 条回复 ›", max(1, cm.ReplyCount))) {
			a.ytToggleReplies(yp, cm)
		}
		return
	}
	ui.Column(c.Key("ytth:"+cm.ID)).Margin(4, 0, 0, 0).Padding(12, 12, 8, 12).Gap(14).Radius(8).
		Background(pal.hover).Children(func() {
		for _, rep := range th.items {
			ui.Row(c.Key("ytri:" + rep.ID)).Gap(10).AlignItems(ui.Start).Children(func() {
				a.ytAvatar(c, y, rep.Avatar, rep.Author, cmReplyAvatar)
				ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					ytCommenterLine(c, yp, rep, cmReplyText-2)
					a.ytCommentText(c, rep.Text, cmReplyText)
					ytCommentMeta(c, yp, rep, cm.ID)
				})
			})
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			switch {
			case th.loading:
				ui.Text(c, tl("正在加载回复…")).FontSize(cmLink).TextColor(pal.faint)
			case th.err != "":
				ui.Text(c, tl(th.err)).FontSize(cmLink).TextColor(pal.accent).Shrink(1)
			case th.hasMore && th.cont != "":
				if biliTextButton(c, "ytmore:"+cm.ID, "加载更多回复") {
					a.ytLoadReplies(yp, th)
				}
			}
			if biliTextButton(c, "ytrep:"+cm.ID, "收起回复") {
				a.ytToggleReplies(yp, cm)
			}
		})
	})
}

func formatClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int(d.Seconds())
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

// ytSupportsAV1Hardware lets SABR pick AV1, and above 1080p, where the system
// decodes AV1 in hardware: M3 and later Macs, and Windows with the AV1 Video
// Extension and a GPU that decodes it, through the muxed fMP4 bridge.
func ytSupportsAV1Hardware() bool { return media.SABRSupportsAV1() }

// ytQualities are the heights 固定画质 offers, 自动 first, as the quality
// menu names them.
var ytQualities = []int{0, 2160, 1440, 1080, 720, 480, 360, 240, 144}

// ytSetQuality makes h the height every video starts at, the one playing
// switching to it now (#128).
func (a *app) ytSetQuality(h int) {
	a.ytQuality = h
	if a.yt == nil || a.yt.player == nil || a.yt.player.wantHeight == h {
		return
	}
	yp := a.yt.player
	yp.wantHeight = h
	a.ytLoadWatchAndPlay(yp, yp.at())
}

// ytPickAV1 is whether a video picks among AV1 formats too: on Windows only
// for 2K and 4K, which need it, so that 自动 and 1080p and below stay on the
// H.264 path Windows has played YouTube on all along.
func ytPickAV1(allowAV1 bool, wantH int) bool {
	return allowAV1 && (runtime.GOOS != "windows" || wantH > 1080)
}
