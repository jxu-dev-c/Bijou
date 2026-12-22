package app

import (
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/media"
)

type videoPlayer interface {
	Play()
	Pause()
	Playing() bool
	Close()
	Err() error
	Size() (int, int)
}

// AVPlayer already schedules frames. Drawing its current one on the UI thread
// needs one RGBA buffer, without VideoPlayer's copied first/ahead/free frames.
// On Windows, engine holds a mygo/ui/video player backed by Media Foundation
// and D3D11 shared GPU textures (zero CPU pixel copies).
type streamPlayer struct {
	live                 *media.Live
	engine               *ui.VideoPlayer
	bitmap               *ui.Bitmap
	small                *image.RGBA // a shrunk picture of bitmap's, taken once wantSmall
	wantSmall            bool
	layer                *media.Layer
	native               bool
	playOnPicture        bool // start the paused Live once both picture and buffer are ready
	prebuffer            bufferedPlayback
	startBuffer          time.Duration
	bufferSince          time.Time
	bufferEnd            time.Duration
	width, height        int
	loop, paused, closed bool
	err                  error
	// lastUpdate is when the player last moved on, waitFrom since when it
	// has played with no new picture.
	lastUpdate, waitFrom time.Time
	lastPos              time.Duration
	hasPos               bool
	lastPictures         uint64
	// BIJOU_VIDEO_DIAG: whether the picture was ready, and when the
	// position last moved on.
	diagReady bool
	diagMoved time.Time
}

// diagStall is the shortest stall BIJOU_VIDEO_DIAG logs: a few frames.
const diagStall = 80 * time.Millisecond

// noPictureFor is how long a playing stream may show no new picture.
const noPictureFor = 20 * time.Second

var errNoPicture = errors.New("media: the stream sent no picture for 20 s")

func newStreamPlayer(live *media.Live, loop bool) (*streamPlayer, error) {
	if vp := live.Player(); vp != nil {
		live.SetLoop(loop) // through live, which a cancel may be closing
		return &streamPlayer{live: live, engine: vp, loop: loop}, nil
	}
	f, err := live.Next()
	if err != nil {
		return nil, err
	}
	return &streamPlayer{live: live, bitmap: ui.NewBitmap(f.Image), loop: loop, width: f.Image.Bounds().Dx(), height: f.Image.Bounds().Dy()}, nil
}

// newNativePlayer is for media.OpenNative: AVPlayerLayer draws the first
// picture itself, so only wait until the item can play.
func newNativePlayer(live *media.Live, loop bool) (*streamPlayer, error) {
	w, h, err := live.WaitReady()
	if err != nil {
		return nil, err
	}
	return &streamPlayer{live: live, native: true, loop: loop, width: w, height: h}, nil
}

// Play and Pause leave live to the caller, which sets its sound first.
func (p *streamPlayer) Play() {
	if p.paused {
		p.lastUpdate = time.Time{}
	}
	p.paused = false
}
func (p *streamPlayer) Pause() {
	p.paused = true
	p.playOnPicture = false
	p.bufferSince = time.Time{}
}
func (p *streamPlayer) Playing() bool { return !p.paused && !p.closed && p.Err() == nil }
func (p *streamPlayer) Err() error {
	if p.err != nil {
		return p.err
	}
	if p.engine != nil {
		return p.engine.Err()
	}
	return nil
}
func (p *streamPlayer) Size() (int, int) {
	if p.engine != nil {
		return p.engine.Size()
	}
	return p.width, p.height
}
func (p *streamPlayer) Close() {
	p.closed = true
	if p.layer != nil {
		p.layer.Close()
		p.layer = nil
	}
	p.bitmap = nil
	p.live.Close()
}

func (p *streamPlayer) enableNative() {
	if !p.native || p.layer != nil || p.closed {
		return
	}
	var err error
	p.layer, err = p.live.NewLayer()
	if err != nil {
		p.fallback(err)
	}
}

func (p *streamPlayer) fallback(reason error) {
	log.Printf("native video unavailable, using pixels: %v", reason)
	if p.layer != nil {
		p.layer.Close()
		p.layer = nil
	}
	p.native = false
	if err := p.live.UsePixels(); err != nil {
		p.err = err
		return
	}
	if p.loop {
		p.live.Seek(p.live.Position())
	}
	p.waitFrom = time.Now()
}

// Some playback engines only report whether they're waiting, not how
// much media is loaded. Leave their timeline unshaded.
type bufferedPlayback interface {
	BufferedUntil(at time.Duration) time.Duration
}

func playbackBuffer(vp videoPlayer) bufferedPlayback {
	var source any = vp
	if sp, ok := vp.(*streamPlayer); ok && sp.live != nil {
		source = sp.live
	}
	buffer, _ := source.(bufferedPlayback)
	return buffer
}

// Start is the amount of contiguous media required at startup and after
// seeks. Forward is AVPlayer's preferred read-ahead throughout playback.
type bufferProfile struct {
	start, forward time.Duration
}

// Use the selected track, including quality fallback and rotated video.
// SABR often delivers several segments together. Bilibili's individual
// DASH reads need more headroom, especially on the enhanced 1080p tiers.
func vodBufferProfile(opts media.StreamOptions, width, height int) bufferProfile {
	short, long := min(width, height), max(width, height)
	if opts.FastRates || long <= 0 {
		return bufferProfile{}
	}
	if src := opts.SABR; src != nil {
		switch {
		case src.Live:
			return bufferProfile{}
		case short >= 2160 || long >= 3840:
			return bufferProfile{6 * time.Second, 24 * time.Second}
		case short >= 1440 || long >= 2560:
			return bufferProfile{4 * time.Second, 18 * time.Second}
		case short >= 1080 || long >= 1920:
			return bufferProfile{3 * time.Second, 15 * time.Second}
		case short >= 720 || long >= 1280:
			return bufferProfile{2 * time.Second, 12 * time.Second}
		default:
			return bufferProfile{time.Second, 10 * time.Second}
		}
	}
	if src := opts.DASH; src != nil {
		qn := src.Video.QualityID
		switch {
		case qn == 120 || qn == 127 || short >= 2160 || long >= 3840:
			return bufferProfile{10 * time.Second, 30 * time.Second}
		case qn == 112 || qn == 116 || qn == 125 || qn == 126 || short >= 1440 || long >= 2560:
			return bufferProfile{8 * time.Second, 30 * time.Second}
		case qn == 80 || short >= 1080 || long >= 1920:
			return bufferProfile{6 * time.Second, 25 * time.Second}
		case qn == 64 || short >= 720 || long >= 1280:
			return bufferProfile{5 * time.Second, 20 * time.Second}
		default:
			return bufferProfile{3 * time.Second, 15 * time.Second}
		}
	}
	return bufferProfile{}
}

func (p *streamPlayer) prepareBuffer(opts media.StreamOptions) {
	controller, ok := any(p.live).(interface {
		bufferedPlayback
		SetForwardBuffer(time.Duration)
	})
	if !ok || p.live == nil {
		return
	}
	profile := vodBufferProfile(opts, p.width, p.height)
	if profile.start > 0 {
		p.prebuffer, p.startBuffer = controller, profile.start
		controller.SetForwardBuffer(profile.forward)
	}
}

// WaitReady can return before the UI has attached a layer (#50).
func (pl players) playWhenReady() {
	if pl.live == nil {
		return
	}
	if sp, ok := pl.vp.(*streamPlayer); ok && sp.engine == nil && !sp.startReady(time.Now()) {
		sp.playOnPicture = true
		return
	}
	pl.live.Play()
}

func (pl players) seek(t time.Duration) {
	if pl.live != nil {
		if sp, ok := pl.vp.(*streamPlayer); ok && sp.prebuffer != nil {
			sp.bufferSince = time.Time{}
			if !sp.paused {
				pl.live.Pause()
				sp.playOnPicture = true
			}
		}
		pl.live.Seek(t)
	}
	if cp, ok := pl.vp.(playbackClock); ok {
		cp.Seek(t)
	}
}

// Let video build a reserve across segment boundaries. A short tail
// needs only what's left. If AVPlayer stops loading while paused, hand
// control back to its automatic buffering rather than waiting forever.
func (p *streamPlayer) startReady(now time.Time) bool {
	if !videoPictureReady(p) {
		return false
	}
	if p.prebuffer == nil {
		return true
	}
	if p.live.Seeking() {
		return false
	}
	at := p.live.Position()
	end := p.prebuffer.BufferedUntil(at)
	if p.bufferSince.IsZero() || end > p.bufferEnd {
		p.bufferSince, p.bufferEnd = now, end
	}
	target := at + p.startBuffer
	if dur := p.live.Duration(); dur > 0 {
		target = min(target, dur-100*time.Millisecond)
	}
	if end < target && now.Sub(p.bufferSince) < stallKickAfter {
		return false
	}
	p.bufferSince = time.Time{}
	return true
}

// update also runs while listening with the picture hidden, so loops still happen.
func (p *streamPlayer) update() {
	if p.closed || (p.err != nil && !errors.Is(p.err, errNoPicture)) {
		return
	}
	if p.engine != nil {
		p.syncEngine()
		return
	}
	now := time.Now()
	if p.paused || now.Sub(p.lastUpdate) > time.Second {
		p.waitFrom = now
	}
	p.lastUpdate = now
	f, err := p.live.Frame()
	if err == io.EOF && p.loop {
		err = p.live.Rewind()
		p.waitFrom = now
	}
	if err != nil {
		p.err = err
		return
	}
	if f.Image != nil {
		if p.bitmap == nil {
			p.bitmap = ui.NewBitmap(f.Image)
		} else {
			p.bitmap.Update(f.Image)
		}
		if p.wantSmall {
			p.small, p.wantSmall = shrunk(f.Image, 320), false
		}
		p.waitFrom = now
		if errors.Is(p.err, errNoPicture) {
			p.err = nil
		}
	} else if p.native && (p.layer == nil || p.layer.Ready() || p.layer.Hidden()) { // no pixels to wait for before mounting or while hidden
		p.waitFrom = now
		if errors.Is(p.err, errNoPicture) {
			p.err = nil
		}
	} else if now.Sub(p.waitFrom) > noPictureFor {
		p.err = errNoPicture
	}
	if p.playOnPicture && p.startReady(now) {
		p.playOnPicture = false
		p.live.Play()
	}
}

// watch fails an engine's player that has played where it shows with no
// picture for noPictureFor: none yet, a stream stuck buffering, or a video
// with sound that stands still. MyGo
// learns both only as it draws the player, so watch runs as video does.
func (p *streamPlayer) watch(now time.Time) {
	e := p.engine
	// MyGo holds a muted video still while it is out of sight or the
	// desktop asks for less motion, so only one with sound must move on.
	ready, buffering, mustAdvance, pos := e.Ready(), e.Buffering(), e.Playing() && !e.Muted(), e.Position()
	if media.VideoDiag() {
		p.diag(now, ready, buffering, mustAdvance, pos)
	}
	p.watchState(now, ready, buffering, mustAdvance, pos, e.PictureCount())
}

// diag logs, for BIJOU_VIDEO_DIAG, the picture becoming ready and each
// stall of a video that must move on: no frame built for dt, which Media
// Foundation asks for at each new picture, or the position standing still.
// It runs before watchState, so lastUpdate and lastPos are the last frame's.
func (p *streamPlayer) diag(now time.Time, ready, buffering, mustAdvance bool, pos time.Duration) {
	if ready != p.diagReady {
		p.diagReady = ready
		media.VideoDiagf("player ready=%v pos=%v", ready, pos)
	}
	if !mustAdvance || p.lastUpdate.IsZero() {
		p.diagMoved = now
		return
	}
	if dt := now.Sub(p.lastUpdate); dt > diagStall {
		media.VideoDiagf("player no frame for %v: pos=%v ready=%v buffering=%v", dt, pos, ready, buffering)
	}
	if pos != p.lastPos {
		if dt := now.Sub(p.diagMoved); dt > diagStall {
			media.VideoDiagf("player position stood %v at %v: ready=%v buffering=%v", dt, p.lastPos, ready, buffering)
		}
		p.diagMoved = now
	}
}

// watchState takes whether the video must be moving on: Media Foundation
// reports no buffering while it waits on a stream that stopped sending,
// so a video that must move on and does not is not playing, whatever the
// engine reports. pictures is how many pictures the engine has shown: a
// new one is playing, though the position stands where a seek Media
// Foundation never confirmed holds it (#310).
func (p *streamPlayer) watchState(now time.Time, ready, buffering, mustAdvance bool, pos time.Duration, pictures uint64) {
	advancing := p.hasPos && pos != p.lastPos
	p.lastPos, p.hasPos = pos, true
	newPicture := pictures != p.lastPictures
	p.lastPictures = pictures
	playing := ready && (advancing || newPicture || !buffering && !mustAdvance)
	if p.paused || now.Sub(p.lastUpdate) > time.Second || playing {
		p.waitFrom = now
		if p.err == errNoPicture && playing {
			p.err = nil
		}
	}
	p.lastUpdate = now
	if p.err == nil && now.Sub(p.waitFrom) >= noPictureFor {
		p.err = errNoPicture
	}
}

func (p *streamPlayer) syncEngine() {
	p.live.Sync()
	if vp := p.live.Player(); vp != nil && vp != p.engine {
		p.engine = vp
		p.lastUpdate, p.waitFrom = time.Time{}, time.Now()
		p.hasPos = false
	}
}

func video(c *ui.Context, p videoPlayer) ui.Element {
	if s, ok := p.(*streamPlayer); ok {
		if s.engine != nil {
			s.syncEngine()
			element := ui.Video(c, s.engine)
			s.watch(c.Now())
			if !s.paused {
				c.After(500 * time.Millisecond) // MF can stop waking the window on a stall.
			}
			return element
		}
		s.update()
		if s.Playing() || s.live.Seeking() {
			c.AnimationFrame()
		}
		if s.bitmap == nil {
			return ui.Box(c)
		}
		return ui.Image(c, s.bitmap)
	}
	if vp, ok := p.(*ui.VideoPlayer); ok {
		return ui.Video(c, vp)
	}
	return ui.Box(c)
}

const (
	// seekSpinnerAfter is how long a seek may wait for its data before the
	// stage shows a spinner: a seek into what is buffered ends within it.
	seekSpinnerAfter = 250 * time.Millisecond
	seekPollEvery    = 100 * time.Millisecond
)

// seekWait is a seek waiting for its data, from the seek (seekMedia) until
// the video plays on from it.
type seekWait struct {
	waits bool
	since time.Time     // the frame that first saw the seek, or the play after it
	pos   time.Duration // the position last seen, -1 before one
}

func (s *seekWait) start() { *s = seekWait{waits: true, pos: -1} }

// spinning tells whether the stage shows the spinner, given whether the video
// plays and its position, and ends the wait once the position moves on as
// playback does. A paused video waits for nothing yet: the wait starts over
// on play. It asks c to look again while the wait lasts.
func (s *seekWait) spinning(c *ui.Context, playing bool, pos time.Duration) bool {
	if !s.waits {
		return false
	}
	now := c.Now()
	movedOn := s.pos >= 0 && pos > s.pos && pos-s.pos < time.Second
	s.pos = pos
	if !playing || s.since.IsZero() {
		s.since = now
	}
	if !playing {
		return false
	}
	if movedOn {
		*s = seekWait{}
		return false
	}
	if wait := seekSpinnerAfter - now.Sub(s.since); wait > 0 {
		c.After(wait)
		return false
	}
	c.After(seekPollEvery)
	return true
}

const (
	// stallSpinnerAfter is how long a playing video may stand still before
	// the stage says it is buffering: well past a frame at any speed, so a
	// start or a seek within the buffer never shows it.
	stallSpinnerAfter = time.Second
	// stallKickAfter is how long it may stand before it is sought where it
	// stands, as a drag of the progress bar got it going (#14), and then how
	// long more before the stage asks the viewer what to do.
	stallKickAfter = 8 * time.Second
)

// stallWatch follows a video that plays and does not move on: waiting for
// its data at the start or partway, or stuck until a seek gets it going
// again (#14). seekWait covers the wait a seek asks for; this, the rest.
type stallWatch struct {
	pos    time.Duration // the position last seen
	since  time.Time     // when it last moved on, began to play or was kicked
	kicked bool          // sought where it stood for this stall
	told   bool          // the stall that outlived the kick was logged
}

// stood tells how long the video has played without moving on, given
// whether it plays and its position, and asks c to look again when that
// reaches stallSpinnerAfter or stallKickAfter. A position that moves on
// while it plays ends the stall; one a seek moves does not.
func (w *stallWatch) stood(c *ui.Context, playing bool, pos time.Duration) time.Duration {
	now := c.Now()
	movedOn := playing && !w.since.IsZero() && pos > w.pos
	w.pos = pos
	if movedOn {
		*w = stallWatch{pos: pos, since: now}
		return 0
	}
	if !playing || w.since.IsZero() {
		w.since = now
		return 0
	}
	d := now.Sub(w.since)
	for _, at := range []time.Duration{stallSpinnerAfter, stallKickAfter} {
		if d < at {
			c.After(at - d)
			break
		}
	}
	return d
}

// kick marks the seek in place made for this stall, which then has
// stallKickAfter to get the video going.
func (w *stallWatch) kick(now time.Time) { w.kicked, w.since = true, now }

// stallState is, for a log line, what the player does while the app has it
// play: AVPlayer's own state on macOS, the engine's elsewhere.
func stallState(pl players) string {
	if s, ok := any(pl.live).(interface{ StallState() string }); ok && pl.live != nil {
		return s.StallState()
	}
	if sp, ok := pl.vp.(*streamPlayer); ok && sp.engine != nil {
		return fmt.Sprintf("ready=%v buffering=%v", sp.engine.Ready(), sp.engine.Buffering())
	}
	return "unknown"
}

// seekSpinner shows, over a stage, that a seek waits for its data.
func seekSpinner(c *ui.Context, key string) {
	ui.Column(c.Key(key)).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().ZIndex(13).Children(func() {
		ui.Box(c).Size(56, 56).Radius(28).Background(ui.RGBA(0, 0, 0, 0.55)).Center().PassThrough().Children(func() {
			ui.Spinner(c).Size(26, 26).TextColor(white).Label(tl("正在缓冲")).PassThrough() // a click on it pauses, as on the picture
		})
	})
}
