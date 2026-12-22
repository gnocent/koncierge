package main

import (
	"context"
	"sync/atomic"
)

// restartState lets the server ask for its own restart: it marks the request and cancels the
// context of the process, so the stop is the one a signal causes (the long flows end, the
// stores close). main then tells a restart from a signal and executes the binary again.
type restartState struct {
	asked  atomic.Bool
	cancel context.CancelFunc
}

type restartKey struct{}

// withRestart returns ctx, cancelled by the request of a restart, and the state that says so.
func withRestart(ctx context.Context) (context.Context, *restartState) {
	ctx, cancel := context.WithCancel(ctx)
	st := &restartState{cancel: cancel}
	return context.WithValue(ctx, restartKey{}, st), st
}

// request marks the restart as asked, then stops the process.
func (r *restartState) request() {
	r.asked.Store(true)
	r.cancel()
}

// restartOf is the state carried by ctx (nil: a restart cannot be asked, as in most tests).
func restartOf(ctx context.Context) *restartState {
	r, _ := ctx.Value(restartKey{}).(*restartState)
	return r
}
