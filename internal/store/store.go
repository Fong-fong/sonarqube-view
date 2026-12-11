// Package store holds the one shared Snapshot the TUI and web read. Only the
// in-flight fetch goroutine writes it, and concurrent refreshes share that fetch.
package store

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Fong-fong/sonarqube-view/internal/core"
)

type Store struct {
	fetch   func(context.Context) (core.Result, error)
	timeout time.Duration

	cur      atomic.Pointer[core.Snapshot]
	mu       sync.Mutex
	inflight chan struct{} // closed when the running fetch has stored its result
}

// New wraps fetch (usually sonar.Client.Load). timeout bounds one fetch,
// since it no longer follows any single caller's context.
func New(fetch func(context.Context) (core.Result, error), timeout time.Duration) *Store {
	return &Store{fetch: fetch, timeout: timeout}
}

// Get returns the current snapshot without touching SonarQube. Its Issues
// slice is shared with every other reader: treat it as read-only.
func (s *Store) Get() core.Snapshot {
	if p := s.cur.Load(); p != nil {
		return *p
	}
	return core.Snapshot{}
}

// Refresh fetches again, or joins a fetch already running, and returns the
// resulting snapshot. If ctx ends first it returns the current snapshot with
// Err set to ctx.Err(); the shared fetch keeps going for the other callers.
func (s *Store) Refresh(ctx context.Context) core.Snapshot {
	s.mu.Lock()
	done := s.inflight
	if done == nil {
		done = make(chan struct{})
		s.inflight = done
		go s.run(context.WithoutCancel(ctx), done)
	}
	s.mu.Unlock()

	select {
	case <-done:
		return s.Get()
	case <-ctx.Done():
		snap := s.Get()
		snap.Err = ctx.Err() // only this caller's copy; the stored snapshot is untouched
		return snap
	}
}

func (s *Store) run(ctx context.Context, done chan struct{}) {
	r, err := s.safeFetch(ctx)
	next := core.NextSnapshot(s.Get(), r, err, time.Now())
	s.cur.Store(&next)

	s.mu.Lock()
	s.inflight = nil
	s.mu.Unlock()
	close(done)
}

// safeFetch turns a panic into an error so run always clears inflight and
// closes done; otherwise every later Refresh would wait forever.
func (s *Store) safeFetch(ctx context.Context) (r core.Result, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("fetch panicked: %v", p)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	return s.fetch(ctx)
}

// RefreshEvery refreshes on a timer until ctx ends, so pages that only poll
// the store still see new analyses. d <= 0 turns it off.
func (s *Store) RefreshEvery(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Refresh(ctx)
		}
	}
}
