package store

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Fong-fong/sonarqube-view/internal/core"
)

func TestGetBeforeFirstRefresh(t *testing.T) {
	s := New(func(context.Context) (core.Result, error) { return core.Result{}, nil }, time.Second)
	if got := s.Get(); got.Result.Project != "" || !got.At.IsZero() {
		t.Fatalf("want empty snapshot, got %+v", got)
	}
}

// A TUI "r" and a browser reload at the same moment must hit SonarQube once.
func TestConcurrentRefreshesShareOneFetch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		release := make(chan struct{})
		s := New(func(context.Context) (core.Result, error) {
			calls.Add(1)
			<-release
			return core.Result{Project: "proj"}, nil
		}, time.Second)

		var wg sync.WaitGroup
		got := make([]core.Snapshot, 5)
		for i := range got {
			wg.Go(func() { got[i] = s.Refresh(context.Background()) })
		}
		synctest.Wait() // every caller is now blocked on the one in-flight fetch
		close(release)
		wg.Wait()

		if n := calls.Load(); n != 1 {
			t.Fatalf("fetch called %d times, want 1", n)
		}
		for i, snap := range got {
			if snap.Result.Project != "proj" {
				t.Errorf("caller %d got %+v", i, snap)
			}
		}
	})
}

func TestFailedRefreshKeepsLastGood(t *testing.T) {
	fail := false
	s := New(func(context.Context) (core.Result, error) {
		if fail {
			return core.Result{}, errors.New("sonarqube down")
		}
		return core.Result{Project: "proj"}, nil
	}, time.Second)

	s.Refresh(context.Background())
	fail = true
	snap := s.Refresh(context.Background())
	if snap.Result.Project != "proj" || snap.Err == nil {
		t.Fatalf("want old data plus error, got %+v", snap)
	}
	if s.Get().Err == nil {
		t.Fatal("Get should report the failed refresh too")
	}
}

// Closing a browser tab cancels its request; that must not cancel the fetch
// another caller (the TUI) is waiting on.
func TestCallerCancelDoesNotCancelSharedFetch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		var fetchErr error
		s := New(func(ctx context.Context) (core.Result, error) {
			<-release
			fetchErr = ctx.Err()
			return core.Result{Project: "proj"}, nil
		}, time.Second)

		ctx, cancel := context.WithCancel(context.Background())
		first := make(chan core.Snapshot)
		go func() { first <- s.Refresh(ctx) }()
		synctest.Wait() // the fetch is running
		cancel()
		// the cancelled caller returns early and is told why, not handed old data as if fresh
		if snap := <-first; !errors.Is(snap.Err, context.Canceled) {
			t.Fatalf("cancelled caller should get context.Canceled, got %+v", snap)
		}

		second := make(chan core.Snapshot)
		go func() { second <- s.Refresh(context.Background()) }()
		synctest.Wait() // the second caller joined the same fetch
		close(release)
		if snap := <-second; snap.Result.Project != "proj" {
			t.Fatalf("second caller got %+v", snap)
		}
		if fetchErr != nil {
			t.Fatalf("shared fetch saw its context cancelled: %v", fetchErr)
		}
	})
}

// A panicking fetch must not leave the store stuck on a fetch that never ends.
func TestPanickingFetchDoesNotWedgeTheStore(t *testing.T) {
	panicky := true
	s := New(func(context.Context) (core.Result, error) {
		if panicky {
			panic("boom")
		}
		return core.Result{Project: "proj"}, nil
	}, time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if snap := s.Refresh(ctx); snap.Err == nil {
		t.Fatalf("want the panic reported as an error, got %+v", snap)
	}
	panicky = false
	if snap := s.Refresh(ctx); snap.Result.Project != "proj" || snap.Err != nil {
		t.Fatalf("store did not recover after a panic: %+v", snap)
	}
}

// sona web re-reads SonarQube on its own so polling pages see new analyses.
func TestRefreshEvery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		s := New(func(context.Context) (core.Result, error) {
			calls.Add(1)
			return core.Result{Project: "proj"}, nil
		}, time.Second)

		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { s.RefreshEvery(ctx, 5*time.Minute); close(done) }()

		time.Sleep(15*time.Minute + time.Second) // fake clock inside the bubble
		synctest.Wait()
		if n := calls.Load(); n != 3 {
			t.Fatalf("after 15 minutes at 5m: %d fetches, want 3", n)
		}
		cancel()
		<-done // stops when ctx ends
	})
}

func TestRefreshEveryZeroIsOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		s := New(func(context.Context) (core.Result, error) { calls.Add(1); return core.Result{}, nil }, time.Second)
		s.RefreshEvery(context.Background(), 0) // must return at once
		if calls.Load() != 0 {
			t.Fatal("0 must disable periodic refresh")
		}
	})
}
