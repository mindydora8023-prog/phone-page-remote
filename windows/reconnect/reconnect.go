// Package reconnect schedules a single recovery session independently of BLE.
package reconnect

import (
	"context"
	"time"
)

const MaxAttempts = 5

type Progress struct {
	Attempt int
	Delay   time.Duration // zero while the attempt is in progress
}

// State owns the active recovery session. The caller serializes its methods
// with the connection state so result publication and cancellation are atomic.
type State struct {
	active *Session
}

type Session struct {
	ctx    context.Context
	cancel context.CancelFunc
}

func (s *State) Active() *Session { return s.active }

// Start claims the retry slot. A duplicate request leaves its owner in place.
func (s *State) Start() *Session {
	if s.active != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.active = &Session{ctx: ctx, cancel: cancel}
	return s.active
}

// Complete releases the slot only if the result belongs to its current owner.
func (s *State) Complete(session *Session) bool {
	if session == nil || s.active != session {
		return false
	}
	s.active = nil
	return true
}

func (s *State) Cancel() bool {
	if s.active == nil {
		return false
	}
	s.active.cancel()
	s.active = nil
	return true
}

func (s *Session) Done() <-chan struct{} { return s.ctx.Done() }

// Run executes this session once. It waits 1, 2, 4, 8, and 16 seconds before
// successive attempts and returns the final error if all fail. It runs one
// attempt at a time. The attempt must honor ctx while accessing the transport.
func (s *Session) Run(update func(Progress), attempt func(context.Context, int) error) error {
	defer s.cancel()
	return run(s.ctx, wait, update, attempt)
}

func run(ctx context.Context, wait func(context.Context, time.Duration) error, update func(Progress), attempt func(context.Context, int) error) error {
	var err error
	for number, delay := 1, time.Second; number <= MaxAttempts; number, delay = number+1, delay*2 {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		update(Progress{Attempt: number, Delay: delay})
		if err := wait(ctx, delay); err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		update(Progress{Attempt: number})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err = attempt(ctx, number)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			return nil
		}
	}
	return err
}

func wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
