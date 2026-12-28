package diag

import (
	"fmt"

	"koncierge/internal/source"
)

// shareVerdict is the verdict of a share group. It has no position per member and no commit: what
// is known of it is the lag the broker counts (messages not acknowledged), the age of the oldest
// of those messages, and whether members are connected. So it is caught by the retention (members
// or none), healthy (members, and nothing that waits for long or grows), slow (members, and a lag
// that grows, as together they acknowledge less than what is produced, or a message that has waited
// a minute), stopped (no member, and messages wait), idle (no member, nothing waits) or unknown
// (the lag was not read, with the cause, or the members cannot tell). It is never stuck or on a hot
// partition: nothing says which member holds which message, nor where a member stands.
func (in Input) shareVerdict(g *source.Group, rows []GroupLag) Verdict {
	if in.Lags == nil {
		return Verdict{Name: VerdictUnknown, Proofs: []Proof{proof("positions_unknown", "The positions of the groups are not read yet (or not known at this date): nothing can be said of the lag.")}}
	}
	if cause := in.shareCause(g.Name, rows); cause != "" {
		return Verdict{Name: VerdictUnknown, Proofs: []Proof{proof("lag_unreadable", fmt.Sprintf("The broker did not give the lag of the group (%s): whether anything waits cannot be told.", cause), "cause", cause)}}
	}
	var lag int64
	growing := false
	for _, r := range rows {
		lag += r.Lag
		growing = growing || r.Growing
	}
	members := len(g.Members)
	atRisk := retentionProofs(rows, lag)
	switch {
	case g.Undescribed && lag > 0:
		// Its members are not known, which is not none.
		return Verdict{Name: VerdictUnknown, Proofs: []Proof{proof("not_described", fmt.Sprintf("%d messages wait and the group could not be described: whether anyone reads cannot be told.", lag), "lag", lag)}}
	case len(rows) == 0 && in.ShareNotRead[g.Name]:
		// Nothing is known of its lag (not sampled yet, or no series at this date): not idle, which says
		// that nothing waits.
		return Verdict{Name: VerdictUnknown, Proofs: []Proof{proof("positions_unknown", "The lag of the group is not read yet (or not known at this date): nothing can be said of it.")}}
	case len(atRisk) > 0:
		return Verdict{Name: VerdictRetention, Proofs: atRisk}
	case members == 0 && lag > 0:
		return Verdict{Name: VerdictStopped, Proofs: []Proof{proof("no_member", fmt.Sprintf("No member is connected and %d messages wait: nothing reads, the lag can only grow.", lag), "lag", lag)}}
	case members == 0:
		return Verdict{Name: VerdictIdle, Proofs: []Proof{proof("no_member_no_lag", "No member and nothing to read: the group does not consume, and nothing waits for it.")}}
	case len(rows) == 0:
		// Members, and no reading of the lag yet.
		return Verdict{Name: VerdictUnknown, Proofs: []Proof{proof("positions_unknown", "The lag of the group is not read yet: nothing can be said of it.")}}
	case lag == 0:
		return Verdict{Name: VerdictHealthy, Proofs: []Proof{proof("up_to_date", "Up to date: nothing waits.")}}
	case growing:
		// Members are connected and the lag grows: the group as a whole acknowledges less than what is
		// produced, which is slow. Which member is slow, or whether one is stuck, a share group does
		// not say (there is no position of a member to look at), and the proof says so.
		return Verdict{Name: VerdictSlow, Proofs: []Proof{proof("lag_not_falling", fmt.Sprintf("%d messages wait and the lag grows with %d members connected: together they acknowledge less than what is produced. A share group has no position per member, so which one is slow, or whether one is stuck, cannot be told.", lag, members), "lag", lag, "members", members)}}
	}
	if p, ok := in.oldestProof(g, rows, lag); ok {
		return Verdict{Name: VerdictSlow, Proofs: []Proof{p}}
	}
	return Verdict{Name: VerdictHealthy, Proofs: []Proof{proof("catching_up", fmt.Sprintf("%d messages wait, and the lag has not risen steadily over the last readings.", lag), "lag", lag)}}
}

// shareCause is why the lag of a share group was not read, "" when it was: a topic of its rows that
// was not, or the whole group (which has no row when it was never read).
func (in Input) shareCause(group string, rows []GroupLag) string {
	cause := in.ShareUnreadable[group]
	for _, r := range rows {
		if r.Unreadable != "" && (cause == "" || r.Unreadable < cause) {
			cause = r.Unreadable
		}
	}
	return cause
}
