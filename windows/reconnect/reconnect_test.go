package reconnect

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestExhaustsRetriesWithExponentialBackoff(t *testing.T) {
	var delays []time.Duration
	var progress []Progress
	unreachable := errors.New("receiver unavailable")
	lastFailure := errors.New("last attempt failed")
	err := run(context.Background(), func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		return nil
	}, func(p Progress) {
		progress = append(progress, p)
	}, func(_ context.Context, attempt int) error {
		if attempt == MaxAttempts {
			return lastFailure
		}
		return unreachable
	})
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}
	if !errors.Is(err, lastFailure) || !reflect.DeepEqual(delays, want) {
		t.Fatalf("retry delays = %v, error = %v", delays, err)
	}
	if len(progress) != 2*len(want) {
		t.Fatalf("retry progress = %+v", progress)
	}
	for i, delay := range want {
		if progress[2*i] != (Progress{Attempt: i + 1, Delay: delay}) ||
			progress[2*i+1] != (Progress{Attempt: i + 1}) {
			t.Fatalf("attempt %d progress = %+v", i+1, progress[2*i:2*i+2])
		}
	}
}

func TestStopsAtFirstSuccessAndNewSessionResetsBackoff(t *testing.T) {
	for range 2 {
		var attempts []int
		var delays []time.Duration
		err := run(context.Background(), func(_ context.Context, delay time.Duration) error {
			delays = append(delays, delay)
			return nil
		}, func(Progress) {}, func(_ context.Context, attempt int) error {
			attempts = append(attempts, attempt)
			if attempt == 1 {
				return errors.New("receiver unavailable")
			}
			return nil
		})
		if err != nil || !reflect.DeepEqual(attempts, []int{1, 2}) ||
			!reflect.DeepEqual(delays, []time.Duration{time.Second, 2 * time.Second}) {
			t.Fatalf("attempts = %v, delays = %v, error = %v", attempts, delays, err)
		}
	}
}

func TestAlreadyCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := run(ctx, wait, func(Progress) { t.Fatal("reported progress after cancel") },
		func(context.Context, int) error {
			t.Fatal("attempted reconnect after cancel")
			return nil
		}); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestOneOwnerAndLateCompletion(t *testing.T) {
	var state State
	first := state.Start()
	if first == nil || state.Start() != nil || state.Active() != first {
		t.Fatal("a duplicate start changed the active session")
	}
	if !state.Cancel() || state.Cancel() {
		t.Fatal("cancel did not release the active slot exactly once")
	}
	select {
	case <-first.Done():
	default:
		t.Fatal("cancel did not interrupt the first session")
	}
	second := state.Start()
	t.Cleanup(func() { state.Cancel() })
	if second == nil || second == first || state.Complete(first) || state.Active() != second {
		t.Fatal("a stale result changed the active session")
	}
	if !state.Complete(second) || state.Active() != nil || state.Complete(second) {
		t.Fatal("completion did not release the active slot exactly once")
	}
}

func TestCancellationInProgressCallbackPreventsAttempt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := run(ctx, func(context.Context, time.Duration) error { return nil }, func(progress Progress) {
		if progress.Delay == 0 {
			cancel()
		}
	}, func(context.Context, int) error {
		t.Fatal("attempt started after cancel")
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestCancellationInterruptsBackoff(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		finished <- run(ctx, func(ctx context.Context, _ time.Duration) error {
			close(started)
			return wait(ctx, time.Hour)
		}, func(Progress) {}, func(context.Context, int) error {
			return errors.New("attempt started during cancellation")
		})
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("recovery did not enter backoff")
	}
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("backoff did not stop when canceled")
	}
}

func TestCancellationWinsOverAttemptResult(t *testing.T) {
	for _, result := range []error{nil, errors.New("receiver unavailable")} {
		ctx, cancel := context.WithCancel(context.Background())
		attempts := 0
		err := run(ctx, func(context.Context, time.Duration) error { return nil },
			func(Progress) {}, func(ctx context.Context, _ int) error {
				attempts++
				cancel()
				<-ctx.Done()
				return result
			})
		cancel()
		if attempts != 1 || !errors.Is(err, context.Canceled) {
			t.Fatalf("attempts = %d, error = %v, want one canceled attempt", attempts, err)
		}
	}
}
