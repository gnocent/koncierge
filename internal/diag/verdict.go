package diag

import (
	"fmt"
	"math"
	"slices"

	"koncierge/internal/source"
)

// The verdicts of a group, from the worst to the best. A group has one: the worst that applies.
const (
	// VerdictRetention: the retention has caught the reading of the group, or is about to (retention_risk).
	VerdictRetention = "retention"
	// VerdictStuck: members present, and partitions they hold that lag and do not move (group_stuck).
	VerdictStuck = "stuck"
	// VerdictStopped: nobody reads and messages wait (stopped_with_lag, or a manual group judged inactive).
	VerdictStopped = "stopped"
	// VerdictHotPartition: one partition holds more than half of the lag of a group of three or more.
	VerdictHotPartition = "hot_partition"
	// VerdictSlow: the group reads and its lag grows (growing_lag), or the oldest message it has not read has waited
	// DelayWarn or more (oldest_unread).
	VerdictSlow = "slow"
	// VerdictUnsettled: it would be healthy, but it rebalances too often or too long, or a member does not converge.
	VerdictUnsettled = "unsettled"
	// VerdictHealthy: up to date, or nothing it has not read has waited DelayWarn.
	VerdictHealthy = "healthy"
	// VerdictIdle: no member, nothing to read.
	VerdictIdle = "idle"
	// VerdictUnknown: what the commits and the members say does not tell.
	VerdictUnknown = "unknown"
)

// VerdictNames lists the verdicts from the worst to the best, the order of the sort of the list.
var VerdictNames = []string{VerdictRetention, VerdictStuck, VerdictStopped, VerdictHotPartition, VerdictSlow, VerdictUnsettled, VerdictHealthy, VerdictIdle, VerdictUnknown}

// VerdictRank is the place of a verdict from the worst (0); a name that is not one ranks after them all.
func VerdictRank(name string) int {
	if i := slices.Index(VerdictNames, name); i >= 0 {
		return i
	}
	return len(VerdictNames)
}

// Verdict is the one word that says what is wrong, or not, with a group, with what decided it.
type Verdict struct {
	Name   string  `json:"name"`
	Proofs []Proof `json:"proofs"`
}

// Proof is one thing that decided a verdict (or that stays true under a worse one): a code and its
// values, from which the interface writes the sentence in the language of the reader, and an English
// text for whoever reads the API as text (the assistant). Dates are Unix ms, delays and durations ms,
// speeds msg/s, the others counts and names.
//
// The codes: retention_lost, retention_close, retention_deadline, retention_near, frozen_partitions, members_present, no_member,
// manual_inactive, hot_partition, lag_growing, oldest_unread, up_to_date, catching_up, keeping_pace, no_position, no_member_no_lag,
// not_judged, no_advance_seen, indiscernible, not_described, positions_unknown, beyond_end, rebalancing, rebalancing_often, member_lagging; and for a
// share group lag_unreadable (with its cause), and lag_not_falling with slow (verdict_share.go).
type Proof struct {
	Code   string         `json:"code"`
	Values map[string]any `json:"values,omitempty"`
	Text   string         `json:"text"`
}

// proof builds a proof from its values taken two by two, name then value; whole numbers are int64.
func proof(code, text string, kv ...any) Proof {
	p := Proof{Code: code, Text: text}
	if len(kv) > 0 {
		p.Values = make(map[string]any, len(kv)/2)
	}
	for i := 0; i+1 < len(kv); i += 2 {
		v := kv[i+1]
		if n, ok := v.(int); ok {
			v = int64(n)
		}
		p.Values[kv[i].(string)] = v
	}
	return p
}

// Verdicts gives the verdict of every group of the topology, at a date now (Unix ms), the one the
// delays of the texts are counted to. It reads what the problems of the home screen read, by the
// same rules, so that a group of a problem has the verdict of that problem or a worse one.
func Verdicts(in Input, now int64) map[string]Verdict {
	if in.Topology == nil {
		return nil
	}
	rows := map[string][]GroupLag{}
	for _, l := range in.Lags {
		rows[l.Group] = append(rows[l.Group], l)
	}
	stuck := stuckGroups(in)
	out := make(map[string]Verdict, len(in.Topology.Groups))
	for i := range in.Topology.Groups {
		g := &in.Topology.Groups[i]
		s, isStuck := stuck[g.Name]
		out[g.Name] = in.verdictOf(g, rows[g.Name], s, isStuck, now)
	}
	return out
}

// verdictNames gives the verdict of each of the named groups, as Verdicts does for all of them; only
// those are read. The date only dates the texts of the proofs, which are not kept here.
func (in Input) verdictNames(names map[string]int64, held map[string]stuck) map[string]string {
	rows := map[string][]GroupLag{}
	for _, l := range in.Lags {
		if _, ok := names[l.Group]; ok {
			rows[l.Group] = append(rows[l.Group], l)
		}
	}
	out := make(map[string]string, len(names))
	for name := range names {
		g := in.Topology.Group(name)
		if g == nil {
			out[name] = VerdictUnknown
			continue
		}
		s, isStuck := held[name]
		out[name] = in.verdictOf(g, rows[name], s, isStuck, 0).Name
	}
	return out
}

// judgement is what the commits say of a group, and whether it is judged at all.
func (in Input) judgement(name string) (Activity, bool) {
	if a, ok := in.Activity[name]; ok {
		return a, true
	}
	a, ok := in.Manual[name]
	return a, ok
}

// finding is a verdict that applies, with its proofs: the first of a group decides, the proofs of
// the others stay with it.
type finding struct {
	name   string
	proofs []Proof
}

func (in Input) verdictOf(g *source.Group, rows []GroupLag, st stuck, isStuck bool, now int64) Verdict {
	if g.Type == "share" {
		return in.shareVerdict(g, rows)
	}
	act, judged := in.judgement(g.Name)
	var lag int64
	for _, r := range rows {
		lag += r.Lag
	}
	manual := CoordinationOf(*g) == CoordManual
	reading := GroupReads(g, in.Manual)

	var fs []finding
	add := func(name string, ps ...Proof) { fs = append(fs, finding{name, ps}) }

	// The retention, whoever reads.
	if ps := retentionProofs(rows, lag); len(ps) > 0 {
		add(VerdictRetention, ps...)
	}
	if isStuck {
		add(VerdictStuck, stuckProofs(g, st, lag, now)...)
	}
	// Nobody reads, and messages wait.
	if lag > 0 && !reading {
		switch {
		case g.Undescribed:
			// Its members are not known, which is not none.
			add(VerdictUnknown, proof("not_described", fmt.Sprintf("%d messages wait and the group could not be described: whether anyone reads cannot be told.", lag), "lag", lag))
		case manual && !judged:
			add(VerdictUnknown, proof("not_judged", fmt.Sprintf("It assigns its partitions itself and %d messages wait, but its commits are not judged (not yet, or not at this date): whether it runs cannot be told.", lag), "lag", lag))
		case manual && act.State == ActivityUnknown:
			add(VerdictUnknown, proof("no_advance_seen", fmt.Sprintf("It assigns its partitions itself and %d messages wait, but fewer than two advances of its position were seen: whether it runs cannot be told yet.", lag), "lag", lag, "members", 0))
		case manual && act.State == ActivityInactive && act.Source == SourceCaptures:
			add(VerdictUnknown, proof("indiscernible", fmt.Sprintf("Its position does not move%s and %d messages wait, but Koncierge reads one position every 15 s here, not __consumer_offsets: stopped, stuck or committing rarely cannot be told apart.", sinceText(act.LastAdvance, now), lag),
				"lag", lag, "last_advance", act.LastAdvance, "source", act.Source))
		case manual:
			add(VerdictStopped, proof("manual_inactive", fmt.Sprintf("It assigns its partitions itself (no member in Kafka) and its commits do not move%s: %d messages wait.", sinceText(act.LastAdvance, now), lag),
				"lag", lag, "last_advance", act.LastAdvance, "source", act.Source))
		default:
			add(VerdictStopped, proof("no_member", fmt.Sprintf("No member is connected and %d messages wait%s: nothing reads, the lag can only grow.", lag, lastText(act.LastAdvance, now)),
				"lag", lag, "last_advance", act.LastAdvance))
		}
	}
	if judged && act.Hot.Applies() {
		h := act.Hot
		share := h.Lag * 100 / h.Total
		hp := proof("hot_partition", fmt.Sprintf("Partition %d of %s holds %d%% of the lag (%d of %d), over %d partitions.", h.Partition, h.Topic, share, h.Lag, h.Total, h.Counted),
			"topic", h.Topic, "partition", int64(h.Partition), "lag", h.Lag, "total", h.Total, "share", share, "partitions", h.Counted)
		// who holds the partition: its member, the client.id, the machine and the rack it declared (left out when none holds it)
		for _, m := range g.Members {
			if slices.Contains(m.Assigned[h.Topic], h.Partition) {
				hp.Values["member"], hp.Values["client_id"], hp.Values["host"] = m.ID, m.ClientID, CleanHost(m.ClientHost)
				if m.Rack != "" {
					hp.Values["rack"] = m.Rack
				}
				break
			}
		}
		add(VerdictHotPartition, hp)
	}
	if reading && !isStuck {
		p, ok := slowProof(in, rows, lag, now)
		// retention_close already says how old the oldest unread message is.
		if !ok && !slices.ContainsFunc(fs, func(f finding) bool {
			return slices.ContainsFunc(f.proofs, func(p Proof) bool { return p.Code == "retention_close" })
		}) {
			p, ok = in.oldestProof(g, rows, lag)
		}
		if ok {
			add(VerdictSlow, p)
		}
	}

	// The worst verdict decides, whatever the order the findings were met in (stable: the order of the proofs is kept).
	slices.SortStableFunc(fs, func(a, b finding) int { return VerdictRank(a.name) - VerdictRank(b.name) })

	var out Verdict
	switch {
	case in.Lags == nil:
		// The positions are not known: no lag to compare with anything.
		out = Verdict{Name: VerdictUnknown, Proofs: []Proof{proof("positions_unknown", "The positions of the groups are not read yet (or not known at this date): nothing can be said of the lag.")}}
	case len(fs) > 0:
		out.Name = fs[0].name
		for _, f := range fs {
			out.Proofs = append(out.Proofs, f.proofs...)
		}
		// A group that is late because it does not settle says so: the name of the verdict stays.
		if out.Name == VerdictSlow {
			if s, ok := in.RebalancesOf(g.Name); ok && s.Over {
				out.Proofs = append(out.Proofs, in.unsettledProofs(g, rows)[0])
			}
		}
	default:
		out = in.quiet(g, rows, lag, reading, judged, act)
	}
	if n := act.BeyondEnd; n > 0 && !slices.ContainsFunc(out.Proofs, func(p Proof) bool { return p.Code == "beyond_end" }) {
		out.Proofs = append(out.Proofs, beyondProof(n))
	}
	return out
}

// quiet is the verdict of a group that no problem of lag names: unsettled, up to date, catching up, idle, or
// what cannot be told. A group past the end of the log is none of the first two: its lag of zero says nothing.
func (in Input) quiet(g *source.Group, rows []GroupLag, lag int64, reading, judged bool, act Activity) Verdict {
	switch {
	case !reading:
		// Without lag (a lag is a finding): nobody there, nothing to read.
		return Verdict{Name: VerdictIdle, Proofs: []Proof{proof("no_member_no_lag", "No member and nothing to read: the group does not consume, and nothing waits for it.")}}
	case act.BeyondEnd > 0:
		return Verdict{Name: VerdictUnknown, Proofs: []Proof{beyondProof(act.BeyondEnd)}}
	case lag > 0 && judged && act.State == ActivityUnknown:
		// Members, and messages waiting, and not two advances seen: it may be stuck, it may run.
		return Verdict{Name: VerdictUnknown, Proofs: []Proof{proof("no_advance_seen", fmt.Sprintf("%d messages wait and fewer than two advances of its position were seen: whether it reads or is stuck cannot be told yet.", lag), "lag", lag, "members", len(g.Members))}}
	case lag > 0 && judged && act.State == ActivityInactive && rebalancing(g):
		// The members hold no assignment until it ends and commit nothing: the freeze that stuck would see is gone,
		// and the lag that does not grow reads as a group in good order.
		return Verdict{Name: VerdictUnknown, Proofs: []Proof{proof("rebalancing", fmt.Sprintf("The group is rebalancing (%s): its members hold no partition and no position moves while %d messages wait, so whether it reads cannot be told until the rebalance ends.", g.State, lag),
			"lag", lag, "state", g.State)}}
	case in.flaggedNoPosition(g, rows):
		// The problem group_no_position is raised for it (a topic that is written to, and no position on it for longer
		// than the grace): its lag cannot be counted there, so the group is not told healthy while its page lists the
		// problem, whether it has positions on other topics or none.
		return Verdict{Name: VerdictUnknown, Proofs: []Proof{proof("position_unread", "Members are connected and the group has committed no position on a topic that is written to, for longer than the grace: there is no lag to compare, and whether it reads cannot be told.")}}
	}
	if ps := in.unsettledProofs(g, rows); len(ps) > 0 {
		return Verdict{Name: VerdictUnsettled, Proofs: ps}
	}
	switch {
	case len(rows) == 0:
		return Verdict{Name: VerdictHealthy, Proofs: []Proof{proof("no_position", "Members are connected and the group has committed no position: there is no lag to compare.")}}
	case lag == 0:
		return Verdict{Name: VerdictHealthy, Proofs: []Proof{proof("up_to_date", "Up to date: nothing waits.")}}
	}
	if c := in.catchUpOf(g, rows); c != nil && c.State == CatchEta {
		rd, pr := c.OfTopic()
		return Verdict{Name: VerdictHealthy, Proofs: []Proof{proof("catching_up", fmt.Sprintf("Catching up: %d messages wait, about %s at the speed it reads against what is produced (it reads %s msg/s for %s produced).", lag, span(c.ETA), rate(*rd), rate(*pr)),
			"lag", lag, "eta_ms", c.ETA, "topic", c.Topic, "read", *rd, "produced", *pr)}}
	}
	if c := in.catchUpOf(g, rows); c != nil && c.State == CatchKeepingPace && c.Read != nil && c.Produced != nil {
		rd, pr := c.OfTopic()
		return Verdict{Name: VerdictHealthy, Proofs: []Proof{proof("keeping_pace", fmt.Sprintf("Keeping pace: %d messages wait and the lag is stable, it reads %s msg/s for %s produced (within 5 %%).", lag, rate(*rd), rate(*pr)),
			"lag", lag, "topic", c.Topic, "read", *rd, "produced", *pr)}}
	}
	return Verdict{Name: VerdictHealthy, Proofs: []Proof{proof("catching_up", fmt.Sprintf("%d messages wait, and the lag has not risen steadily over the last readings.", lag), "lag", lag)}}
}

// unsettledProofs says why a group that reads does not settle: it is in the problem group_rebalancing, or a
// member has been behind the epoch of its group for memberLaggingAfter or more, as of the date of the reading.
func (in Input) unsettledProofs(g *source.Group, rows []GroupLag) []Proof {
	var out []Proof
	if s, ok := in.RebalancesOf(g.Name); ok && s.Over {
		out = append(out, proof("rebalancing_often", fmt.Sprintf("The group does not settle: %d restarts in the last %s, the longest rebalance %s.", s.Restarts, span(RebalanceWindow.Milliseconds()), span(s.LongestMs)),
			"count", s.Restarts, "longest_ms", s.LongestMs))
	}
	r := in.Rebalancing[g.Name]
	if !r.Described || in.Topology.At <= 0 {
		return out
	}
	var members int
	var first int64
	for _, since := range r.Lagging {
		if in.Topology.At-since < memberLaggingAfter.Milliseconds() {
			continue
		}
		members++
		if first == 0 || since < first {
			first = since
		}
	}
	if members > 0 {
		unread := in.unheldPartitions(g, rows)
		out = append(out, proof("member_lagging", fmt.Sprintf("%d members have not converged for %s; %d partitions have no reader.", members, span(in.Topology.At-first), unread),
			"members", members, "since", first, "unread", unread))
	}
	return out
}

// unheldPartitions counts the partitions that no member holds, on the topics the group is assigned or has a position on.
func (in Input) unheldPartitions(g *source.Group, rows []GroupLag) int {
	held := map[string]map[int32]bool{}
	for _, r := range rows {
		held[r.Topic] = map[int32]bool{}
	}
	for _, m := range g.Members {
		for topic, parts := range m.Assigned {
			if held[topic] == nil {
				held[topic] = map[int32]bool{}
			}
			for _, p := range parts {
				held[topic][p] = true
			}
		}
	}
	n := 0
	for _, t := range in.Topology.Topics {
		if h, ok := held[t.Name]; ok {
			n += max(len(t.Partitions)-len(h), 0)
		}
	}
	return n
}

// rebalancing says that a group of the classic protocol is between two assignments.
func rebalancing(g *source.Group) bool {
	return g.State == statePreparing || g.State == "CompletingRebalance"
}

func beyondProof(n int) Proof {
	return proof("beyond_end", fmt.Sprintf("%d partitions are committed past the end of the log: the lag reads 0 and says nothing of whether the group reads; it reads nothing before the log reaches that point.", n), "partitions", n)
}

// sinceText says for how long, from a date (0: not known): " for 3 h".
func sinceText(at, now int64) string {
	if at <= 0 || now <= at {
		return ""
	}
	return " for " + span(now-at)
}

// lastText is the same for a sentence: "; its last advance was 3 h ago".
func lastText(at, now int64) string {
	if at <= 0 || now <= at {
		return ""
	}
	return "; its last advance was " + span(now-at) + " ago"
}

// retentionProofs says what the retention has done to the reading of a group, or will do: the topics
// where a commit stands before the start of the log, and the one with the least time left before the
// retention reaches its delay (the delay read is the upper bound, so a group is said too early rather
// than too late).
func retentionProofs(rows []GroupLag, lag int64) []Proof {
	var lost []string
	var risk []GroupLag
	var projected *GroupLag // the pair at risk by Projected alone that has the nearest deadline
	for i := range rows {
		r := &rows[i]
		if !AtRisk(*r) {
			continue
		}
		if r.Lost {
			lost = append(lost, r.Topic)
			continue
		}
		if !AtRiskByAge(*r) {
			// At risk by Projected alone: no age to count by, the deadline of the corridor dates the catch (none, no proof).
			if r.Next != nil && (projected == nil || r.Next.At-r.NextFrom < projected.Next.At-projected.NextFrom) {
				projected = r
			}
			continue
		}
		risk = append(risk, *r)
	}
	// The most urgent is the one with the least time left (retention minus age), not the oldest: RetentionLeft on the positions at risk.
	near := len(risk)
	nearest, nearestAge := nearestRetention(risk)
	var out []Proof
	if len(lost) > 0 {
		slices.Sort(lost)
		on := lost[0]
		if len(lost) > 1 {
			on = fmt.Sprintf("%s and %d more topics", lost[0], len(lost)-1)
		}
		out = append(out, proof("retention_lost", fmt.Sprintf("On %s, the position stands before the start of the log: the retention deleted messages the group had not read.", on),
			"topics", len(lost), "topic", lost[0], "lag", lag))
	}
	if nearest != nil {
		left := max(nearest.Retention-nearestAge, 0)
		out = append(out, proof("retention_close", fmt.Sprintf("The oldest message not read on %s (%s) will be purged in about %s (retention %s): messages will be lost before being read.", nearest.Topic, span(nearestAge), span(left), span(nearest.Retention)),
			"topics", near, "topic", nearest.Topic, "age_ms", nearestAge, "retention_ms", nearest.Retention, "remaining_ms", left, "lag", nearest.Lag))
	} else if projected != nil {
		out = append(out, deadlineProof(projected.Next, max(projected.Next.At-projected.NextFrom, 0)))
	}
	return out
}

// deadlineProof is the proof retention_deadline: the date at which the retention reaches the position of the group,
// left ms from the reading it comes from.
func deadlineProof(next *Deadline, left int64) Proof {
	return proof("retention_deadline", fmt.Sprintf("At the current pace, the retention reaches the position of the group on %s partition %d in about %s: messages will be lost before being read.", next.Topic, next.Partition, span(left)),
		"topic", next.Topic, "partition", int64(next.Partition), "at", next.At, "remaining_ms", left)
}

// AlignRetention puts the proof retention_close of a verdict in line with the corridor of retention of
// the group, which knows the pace of its reading (the count by age is exact for a group that does not
// read, not for one that does). next is the nearest deadline that the corridor projects (nil: none),
// reads says that the group reads, now is the date the delay is counted to (Unix ms). With a deadline
// the proof is retention_deadline; without one, for a group that reads, retention_near (the same figures
// without the countdown); otherwise the verdict is returned as it is. The other proofs are left intact,
// and v is not modified.
func AlignRetention(v Verdict, next *Deadline, reads bool, now int64) Verdict {
	i := slices.IndexFunc(v.Proofs, func(p Proof) bool { return p.Code == "retention_close" })
	if i < 0 || (next == nil && !reads) {
		return v
	}
	old := v.Proofs[i].Values
	var p Proof
	if next != nil {
		left := max(next.At-now, 0)
		p = deadlineProof(next, left)
	} else {
		topic, _ := old["topic"].(string)
		age, _ := old["age_ms"].(int64)
		ret, _ := old["retention_ms"].(int64)
		p = proof("retention_near", fmt.Sprintf("The oldest message not read on %s is %s old, for a retention of %s: little margin before messages are lost.", topic, span(age), span(ret)),
			"topics", old["topics"], "topic", topic, "age_ms", age, "retention_ms", ret, "lag", old["lag"])
	}
	proofs := slices.Clone(v.Proofs)
	proofs[i] = p
	v.Proofs = proofs
	return v
}

// stuckProofs: the partitions that do not move out of those the members hold, since when, and that
// the members are there.
func stuckProofs(g *source.Group, st stuck, lag, now int64) []Proof {
	unit := "partitions"
	if st.topics {
		unit = "topics"
	}
	return []Proof{
		proof("frozen_partitions", fmt.Sprintf("No position moves%s on %d of %d %s, with %d messages waiting.", sinceText(st.since, now), st.stalled, st.of, unit, lag),
			"stalled", st.stalled, "of", st.of, "unit", unit, "since", st.since, "lag", lag),
		proof("members_present", fmt.Sprintf("The %d members are present and the group is not stopped: a processing that is stuck, not a stop.", len(g.Members)), "members", len(g.Members)),
	}
}

// slowProof says that a group that reads has a lag that grows, on the topic where it is the largest,
// with what it reads against what is produced there when both are known.
func slowProof(in Input, rows []GroupLag, lag, now int64) (Proof, bool) {
	var worst *GroupLag
	n := 0
	var since int64
	for i := range rows {
		r := &rows[i]
		if !r.Growing {
			continue
		}
		n++
		if worst == nil || r.Lag > worst.Lag || (r.Lag == worst.Lag && r.Topic < worst.Topic) {
			worst = r
		}
		if r.Since > 0 && (since == 0 || r.Since < since) {
			since = r.Since
		}
	}
	if worst == nil {
		return Proof{}, false
	}
	kv := []any{"topic", worst.Topic, "topics", n, "lag", lag, "since", since}
	text := fmt.Sprintf("The lag of %s has been growing%s", worst.Topic, sinceText(since, now))
	produced, known := in.Rates[worst.Topic]
	known = known && !in.RateUnknown[worst.Topic]
	switch {
	case !worst.RateUnknown && known:
		text += fmt.Sprintf(": it reads %s msg/s for %s produced", rate(worst.Rate), rate(produced))
		kv = append(kv, "read", round1(worst.Rate), "produced", round1(produced))
	case !worst.RateUnknown:
		text += fmt.Sprintf(": it reads %s msg/s", rate(worst.Rate))
		kv = append(kv, "read", round1(worst.Rate))
	case known:
		kv = append(kv, "produced", round1(produced))
	}
	return proof("lag_growing", text+".", kv...), true
}

// oldestProof says that the oldest message a reading group has not read has waited DelayWarn or more, whether the lag
// holds or shrinks: the age that colours the group (see judge) makes it late too. The topic is that of the oldest one.
func (in Input) oldestProof(g *source.Group, rows []GroupLag, lag int64) (Proof, bool) {
	var worst *GroupLag
	n := 0
	for i := range rows {
		r := &rows[i]
		if r.Abandoned || r.Unreadable != "" || r.Lag <= 0 || r.Behind == nil || r.Behind.Age() < DelayWarn*1000 {
			continue
		}
		n++
		if worst == nil || r.Behind.Age() > worst.Behind.Age() || (r.Behind.Age() == worst.Behind.Age() && r.Topic < worst.Topic) {
			worst = r
		}
	}
	if worst == nil {
		return Proof{}, false
	}
	age := worst.Behind.Age()
	kv := []any{"topic", worst.Topic, "topics", n, "lag", lag, "age_ms", age}
	waited := span(age)
	if worst.Behind.Open {
		kv = append(kv, "open", true)
		waited = "more than " + waited
	}
	on := worst.Topic
	if n > 1 {
		on = fmt.Sprintf("%s and %d more topics", worst.Topic, n-1)
	}
	text := fmt.Sprintf("The oldest unread message of %s has waited for %s, with %d messages waiting", on, waited, lag)
	if c := in.catchUpOf(g, rows); c != nil {
		// The speeds are those of the topic the catch-up rests on: said of that topic only.
		rates := ""
		if c.Topic == worst.Topic {
			rd, pr := c.OfTopic()
			if rd != nil {
				kv = append(kv, "read", *rd)
			}
			if pr != nil {
				kv = append(kv, "produced", *pr)
			}
			if rd != nil && pr != nil {
				rates = fmt.Sprintf(" (it reads %s msg/s for %s produced)", rate(*rd), rate(*pr))
			}
		}
		switch c.State {
		case CatchEta:
			kv = append(kv, "eta_ms", c.ETA)
			text += fmt.Sprintf(": the lag is shrinking, about %s left%s", span(c.ETA), rates)
		case CatchKeepingPace:
			kv = append(kv, "steady", true)
			text += ": the lag is stable" + rates
		}
	}
	return proof("oldest_unread", text+".", kv...), true
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// rate writes a speed in msg/s: a decimal under 10.
func rate(v float64) string {
	if v >= 10 {
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.1f", v)
}

// span writes a duration for a reader: 40 s, 12 min, 3 h 20 min, 2 d 4 h.
func span(ms int64) string {
	switch d := (ms + 500) / 1000; {
	case d < 90:
		return fmt.Sprintf("%d s", d)
	case d < 5400:
		return fmt.Sprintf("%d min", (d+30)/60)
	case d < 2*86400:
		return fmt.Sprintf("%d h %d min", d/3600, d%3600/60)
	default:
		return fmt.Sprintf("%d d %d h", d/86400, d%86400/3600)
	}
}
