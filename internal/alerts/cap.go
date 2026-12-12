package alerts

import (
	"context"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// capped says whether a message waits for the end of the hour because its channel reached its cap, and keeps
// its line in the queue when it does (held = 1, due at the end of the hour). In doubt, the message goes: an
// unreadable count or a line that cannot be kept lets it through.
func (e *Engine) capped(ctx context.Context, o store.Outgoing, n Notification, now time.Time) bool {
	_, _, max := e.ChannelKind(o.Channel)
	if max <= 0 || exemptFromCap(n) {
		return false
	}
	hour := store.HourStart(now.UnixMilli())
	sent, err := e.st.SentInHour(ctx, o.Channel, hour)
	if err != nil {
		e.log.Error("alerts: cap", "channel", o.Channel, "err", err)
		return false
	}
	if sent < max {
		return false
	}
	if behind, err := e.st.SevereBehind(ctx, o.ID); err != nil || behind {
		return false // it leaves before a severe start of its alert, which the cap never keeps
	}
	if err := e.st.Cap(ctx, o.ID, hour+time.Hour.Milliseconds()); err != nil {
		e.log.Error("alerts: cap", "channel", o.Channel, "err", err)
		return false
	}
	return true
}

// exemptFromCap says that a message does not wait for the cap of its channel: a severe one (it counts, but is
// never kept), a request of approval and the trial.
func exemptFromCap(n Notification) bool {
	return n.Severity == diag.Severe || n.Phase == PhaseApproval || n.Phase == PhaseTrial || n.Phase == PhaseDigest
}

// countSent counts a message that left on a channel in the hour of its cap. It never fails the send.
func (e *Engine) countSent(ctx context.Context, channel string, now time.Time, n Notification) {
	if _, _, max := e.ChannelKind(channel); max <= 0 || n.Phase == PhaseDigest { // a digest does not count
		return
	}
	if err := e.st.CountSent(ctx, channel, store.HourStart(now.UnixMilli())); err != nil {
		e.log.Error("alerts: cap", "channel", channel, "err", err)
	}
}
