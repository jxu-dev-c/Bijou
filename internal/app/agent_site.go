package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// What the agent asks of a site (#23): through the app's own client, few
// requests at a time and each a while after the last, and what one answered
// kept a minute.

const (
	agentCacheFor   = time.Minute
	agentSiteEvery  = 300 * time.Millisecond // between the starts of two requests
	agentSiteAtOnce = 2
)

// agentSite is a site as the agent's requests share it.
type agentSite struct {
	mu    sync.Mutex
	owner string // the account whose answers these are
	gen   int
	kept  map[string]agentKept
	next  time.Time     // no request starts before
	every time.Duration // agentSiteEvery where 0
	slots chan struct{}
}

type agentKept struct {
	at time.Time
	v  any
}

// own drops what the site answered another account.
func (s *agentSite) own(owner string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owner != owner || s.kept == nil {
		s.owner, s.kept = owner, map[string]agentKept{}
		s.gen++
	}
}

func (s *agentSite) turns() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.slots == nil {
		s.slots = make(chan struct{}, agentSiteAtOnce)
	}
	return s.slots
}

// wait is a turn to ask the site, given back by the function it returns.
func (s *agentSite) wait(ctx context.Context) (func(), error) {
	slots := s.turns()
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	s.mu.Lock()
	now := time.Now()
	start := now
	if s.next.After(now) {
		start = s.next
	}
	every := s.every
	if every == 0 {
		every = agentSiteEvery
	}
	s.next = start.Add(every)
	s.mu.Unlock()
	if d := start.Sub(now); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
			<-slots
			return nil, ctx.Err()
		}
	}
	return func() { <-slots }, nil
}

// agentFetch is what key's last fetch answered less than agentCacheFor ago,
// and when, or what fetch answers now. refresh asks again; it waits its turn
// as any other.
func agentFetch[T any](ctx context.Context, s *agentSite, key string, refresh bool, fetch func(ctx context.Context) (T, error)) (T, time.Time, error) {
	s.mu.Lock()
	gen := s.gen
	if k, ok := s.kept[key]; ok && !refresh && time.Since(k.at) < agentCacheFor {
		if v, ok := k.v.(T); ok {
			s.mu.Unlock()
			return v, k.at, nil
		}
	}
	s.mu.Unlock()
	var none T
	done, err := s.wait(ctx)
	if err != nil {
		return none, time.Time{}, err
	}
	defer done()
	v, err := fetch(ctx)
	if err != nil {
		return none, time.Time{}, agentSiteError(err)
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gen == gen {
		for k, old := range s.kept {
			if now.Sub(old.at) >= agentCacheFor {
				delete(s.kept, k)
			}
		}
		s.kept[key] = agentKept{at: now, v: v}
	}
	return v, now, nil
}

// agentSiteError is a site's failure as bijou tells it.
func agentSiteError(err error) error {
	switch {
	case bili.NeedsLogin(err):
		return needsLogin(hub.Bili)
	case errors.Is(err, yt.ErrNeedLogin):
		return needsLogin(hub.YouTube)
	}
	switch bili.ErrorCode(err) {
	case -404, 62002, 62004, 62012: // deleted, hidden, under review, the uploader's only
		return agentapi.NewError(agentapi.CodeNotFound, agentapi.PublicText(err.Error()))
	case -403, -10403:
		return agentapi.NewError(agentapi.CodeRestricted, agentapi.PublicText(err.Error()))
	}
	return agentapi.AsError(err)
}

func needsLogin(src hub.Source) error {
	return agentapi.NewError(agentapi.CodeNeedsLogin, fmt.Sprintf("需要先在 Bijou 里登录 %s", src.Label()))
}

// biliSvc and ytSvc are a site's client, set up on the UI thread where the
// user has not opened its mode, which it does not open.
func (b *agentBridge) biliSvc(ctx context.Context) (bili.Service, error) {
	svc, err := onUI(ctx, b.app, func() (bili.Service, error) { return b.app.ensureBili().svc, nil })
	if err != nil {
		return nil, err
	}
	b.biliSite.own(fmt.Sprint(svc.LoggedIn(), svc.CurrentAccount().MID))
	return svc, nil
}

func (b *agentBridge) ytSvc(ctx context.Context) (yt.Service, error) {
	svc, err := onUI(ctx, b.app, func() (yt.Service, error) { return b.app.ensureYT().svc, nil })
	if err != nil {
		return nil, err
	}
	acc := svc.CurrentAccount()
	b.ytSite.own(fmt.Sprint(svc.HasSession(), acc.ChannelID, acc.Handle, acc.Name))
	return svc, nil
}
