package app

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
)

const biliHoverDelay = 200 * time.Millisecond

// A sustained hover prepares just the next API call. A card with no CID
// needs detail first. No video bytes are requested until the user clicks.
type biliPrefetch struct {
	hover       string
	since, seen time.Time
	pending     *biliPreparation
}

type biliPreparation struct {
	id     string
	cid    int64
	start  time.Time
	cancel context.CancelFunc
	done   chan struct{}
	// The worker publishes one result by closing done.
	detail bili.VideoDetail
	play   bili.Playback
	err    error
}

func (p *biliPrefetch) clear() {
	if p.pending != nil {
		p.pending.cancel()
	}
	*p = biliPrefetch{}
}

func (b *biliApp) hoverVideo(c *ui.Context, id string, cid int64) {
	if b == nil || b.svc == nil || b.logoutBusy || id == "" || biliSeasonOf(id) > 0 {
		return
	}
	p, now := &b.prefetch, c.Now()
	if p.hover != id || now.Sub(p.seen) > 2*biliHoverDelay {
		p.hover, p.since = id, now
	}
	p.seen = now
	if wait := biliHoverDelay - now.Sub(p.since); wait > 0 {
		c.After(wait)
		return
	}
	if old := p.pending; old != nil {
		if old.id == id && old.cid == cid {
			return
		}
		old.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	e := &biliPreparation{id: id, cid: cid, start: time.Now(), cancel: cancel, done: make(chan struct{})}
	p.pending = e
	svc := b.svc
	go func() {
		defer cancel()
		defer close(e.done)
		if cid > 0 {
			e.play, e.err = svc.PlayURL(ctx, id, cid, 0)
		} else {
			e.detail, e.err = svc.VideoDetail(ctx, id)
		}
	}()
}

// Consume once on the UI thread. Retries and quality changes get fresh URLs.
func (p *biliPrefetch) take(id string, cid int64) *biliPreparation {
	e := p.pending
	if e == nil || e.id != id || e.cid != cid {
		return nil
	}
	*p = biliPrefetch{}
	if time.Since(e.start) > 30*time.Second {
		e.cancel()
		return nil
	}
	return e
}

func (e *biliPreparation) ready(ctx context.Context) bool {
	if e == nil {
		return false
	}
	defer e.cancel()
	select {
	case <-ctx.Done():
		return false
	case <-e.done:
		return e.err == nil
	}
}
