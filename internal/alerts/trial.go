package alerts

import (
	"context"
	"errors"
	"fmt"
	"net/textproto"
	"time"
)

// PhaseTrial marks the message that a person sent to try a channel: it is about no alert.
const PhaseTrial = "trial"

// ErrUnknownChannel says that the channel asked for is not configured.
var ErrUnknownChannel = errors.New("unknown channel")

// TrialResult is what a try of a channel came to.
type TrialResult struct {
	OK         bool   `json:"ok"`
	DurationMs int64  `json:"duration_ms"`
	Reason     string `json:"reason,omitempty"` // the class of the failure (reason.go)
	// Detail is what the other side said, short: the status of the webhook, the answer of the relay. Never
	// an address, nor the text of an error of ours.
	Detail string `json:"detail,omitempty"`
}

// Try sends a message marked "trial" to a channel at once, outside the outbox: nothing is queued, kept or
// journaled by the engine, and it tells how long it took and why it failed, as a class. The caller keeps
// its own record. ErrUnknownChannel when the channel is not configured.
func (e *Engine) Try(ctx context.Context, channel string) (TrialResult, error) {
	send := e.sender(channel)
	if send == nil {
		return TrialResult{}, ErrUnknownChannel
	}
	start := e.clk.Now()
	n := Notification{ID: PhaseTrial, Kind: PhaseTrial, Severity: "info", Phase: PhaseTrial, Since: start.UnixMilli(), At: start.UnixMilli(), Lang: e.lang}
	err := send(ctx, n)
	res := TrialResult{OK: err == nil, DurationMs: e.clk.Now().Sub(start).Milliseconds(), Reason: classify(err)}
	var status *statusError
	var relay *textproto.Error
	switch {
	case errors.As(err, &status):
		res.Detail = fmt.Sprintf("HTTP %d", status.Code)
	case errors.As(err, &relay):
		res.Detail = fmt.Sprintf("%d %s", relay.Code, truncate(relay.Msg, 160))
	}
	return res, nil
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// trialHeadline is the line of a trial message.
func trialHeadline(at int64) string {
	return "Koncierge: test message sent on " + time.UnixMilli(at).UTC().Format(time.RFC3339) + ", not an alert"
}
