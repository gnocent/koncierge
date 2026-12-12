package clusters

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// positionsOf gives the positions of a group on a topic, as the web freezes them into the request.
func (r *rig) positionsOf(group, topic string) []positionIn {
	r.t.Helper()
	var out []positionIn
	for id, at := range r.commitsOf(group)[topic] {
		out = append(out, positionIn{Topic: topic, Partition: id, Offset: at})
	}
	slices.SortFunc(out, func(a, b positionIn) int { return int(a.Partition - b.Partition) })
	return out
}

func (p planIn) blocked(code string) bool {
	for _, n := range p.Blockers {
		if n.Code == code {
			return true
		}
	}
	return false
}

// A purge up to the positions of the group that is the furthest behind: each partition goes to its position, the other groups
// that are behind it are named with what they lose, and the group itself is not caught.
func TestPurgeUpToTheSlowestGroup(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(6)
	pos := r.positionsOf("analytics", "orders")
	if len(pos) == 0 {
		t.Skip("analytics has no position on orders")
	}
	body := actionBody{Kind: actTopicPurge, Topic: "orders", To: purgeToPositions, Group: "analytics", Positions: pos}
	p := r.plan(body)
	v := purgeOf(t, p)
	if len(p.Blockers) != 0 || v.Group != "analytics" || len(v.Partitions) != len(r.topology().Topic("orders").Partitions) {
		t.Fatalf("plan: %+v %+v", p.Blockers, v)
	}
	for _, row := range v.Partitions {
		if row.Position == nil || row.To != min(max(*row.Position, row.Start), row.End) || row.Removed != row.To-row.Start {
			t.Errorf("row: %+v", row)
		}
	}
	for _, c := range v.Caught {
		if c.Group == "analytics" || c.Lost <= 0 {
			t.Errorf("caught: %+v", c)
		}
	}
	r.apply(body)
	r.wantStarts("orders", v)
}

// A position under the start of the log is already deleted by the retention: 0 removed, nothing blocks. A partition without a
// position is not purged, and said; with none at all, the purge is blocked. Past the end, it is blocked.
func TestPurgeUpToPositionsOutsideTheLogOrMissing(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(6)
	tp := r.topology().Topic("orders")
	sample, _ := r.c.src.Offsets(r.ctx, []string{"orders"}, []string{})
	id := tp.Partitions[0].ID
	start, end := sample.Start["orders"][id], sample.End["orders"][id]
	body := func(positions ...positionIn) actionBody {
		return actionBody{Kind: actTopicPurge, Topic: "orders", To: purgeToPositions, Group: "analytics", Positions: positions}
	}

	below := r.plan(body(positionIn{Topic: "orders", Partition: id, Offset: max(start-1, 0)}))
	if start > 0 {
		if v := purgeOf(t, below); v.Removed != 0 || !below.blocked("no_change") {
			t.Errorf("under the start: removed %d, blockers %+v", v.Removed, below.Blockers)
		}
	}
	over := r.plan(body(positionIn{Topic: "orders", Partition: id, Offset: end + 50}))
	if !over.blocked("purge_outside_log") {
		t.Errorf("past the end: %+v", over.Blockers)
	}
	one := r.plan(body(positionIn{Topic: "orders", Partition: id, Offset: end}))
	v := purgeOf(t, one)
	if len(tp.Partitions) > 1 && one.warning("purge_partitions_without_position") == "" {
		t.Errorf("no warning for the partitions without a position: %+v", one.Warnings)
	}
	for _, row := range v.Partitions {
		if row.Partition != id && (row.Position == nil || *row.Position != -1 || row.Removed != 0) {
			t.Errorf("partition %d without a position is purged: %+v", row.Partition, row)
		}
	}
	// Positions of another topic, a group that does not exist, no group: refused.
	for name, b := range map[string]actionBody{
		"no group":             {Kind: actTopicPurge, Topic: "orders", To: purgeToPositions, Positions: []positionIn{{Topic: "orders", Partition: id, Offset: end}}},
		"other topic":          {Kind: actTopicPurge, Topic: "orders", To: purgeToPositions, Group: "analytics", Positions: []positionIn{{Topic: "payments", Partition: 0, Offset: 1}}},
		"positions without to": {Kind: actTopicPurge, Topic: "orders", To: "keep:3", Positions: []positionIn{{Topic: "orders", Partition: id, Offset: 1}}},
	} {
		status, out := r.post("/api/v1/clusters/demo/actions/plan", b)
		if status != 400 || (!strings.Contains(string(out), "position") && !strings.Contains(string(out), "group")) {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	// A group with no position on the topic: a plan blocked with its reason, not a refusal.
	if none := r.plan(actionBody{Kind: actTopicPurge, Topic: "orders", To: purgeToPositions, Group: "analytics"}); !none.blocked("purge_group_without_position") {
		t.Errorf("no positions: %+v", none.Blockers)
	}
	if status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actTopicPurge, Topic: "orders", To: purgeToPositions, Group: "nobody", Positions: []positionIn{{Topic: "orders", Partition: id, Offset: end}}}); status != 404 || !strings.Contains(string(out), "unknown group") {
		t.Errorf("unknown group: %d %s", status, out)
	}
}

// The plan holds for the topic and the positions asked, not for where the log ends: the topic goes on writing between the
// preview and the execution (the group with it), and the purge goes, with no plan_stale.
func TestPurgeUpToPositionsOfAGroupAtTheEndOfAWritingTopic(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(6)
	pos := r.positionsOf("analytics", "orders")
	body := actionBody{Kind: actTopicPurge, Topic: "orders", To: purgeToPositions, Group: "analytics", Positions: pos}
	p := r.plan(body)
	r.run(4)
	if status, out := r.execute(body, p.Fingerprint, p.Confirm); status != 200 {
		t.Fatalf("execute after the topic wrote: %d %s", status, out)
	}
}

// groupReread changes what the cluster says of the group when Koncierge reads it again at the start of the purge.
type groupReread struct {
	source.Source
	group string
	alter func(s *source.OffsetsSample) error
}

func (g groupReread) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	s, err := g.Source.Offsets(ctx, topics, groups)
	if err != nil || len(groups) != 1 || groups[0] != g.group {
		return s, err
	}
	if err := g.alter(s); err != nil {
		return nil, err
	}
	return s, nil
}

// The group is read again when the purge starts, after the approval: moved back, gone, its positions expired or one partition
// missing, refused, unreachable: nothing is deleted and the reason is said; moved on, the purge goes to the positions frozen.
func TestPurgeUpToPositionsReadsTheGroupAgainAtTheStart(t *testing.T) {
	cases := map[string]struct {
		alter func(s *source.OffsetsSample) error
		code  string
	}{
		"moved back":       {func(s *source.OffsetsSample) error { s.Commits["analytics"]["orders"][0]--; return nil }, "purge_past_group"},
		"group gone":       {func(s *source.OffsetsSample) error { delete(s.Commits, "analytics"); return nil }, "purge_group_unread"},
		"expired":          {func(s *source.OffsetsSample) error { s.Commits["analytics"] = map[string]map[int32]int64{}; return nil }, "purge_group_unread"},
		"partition absent": {func(s *source.OffsetsSample) error { delete(s.Commits["analytics"]["orders"], 0); return nil }, "purge_group_unread"},
		"refused": {func(s *source.OffsetsSample) error {
			s.GroupErrors = map[string]string{"analytics": "GROUP_AUTHORIZATION_FAILED"}
			return nil
		}, "purge_group_unread"},
		"unreachable": {func(s *source.OffsetsSample) error { return errors.New("connection refused") }, "purge_group_unread"},
		"moved on":    {func(s *source.OffsetsSample) error { s.Commits["analytics"]["orders"][0] += 5; return nil }, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := rigWith(t, openCluster)
			r.run(6)
			pos := r.positionsOf("analytics", "orders")
			if len(pos) == 0 {
				t.Skip("analytics has no position on orders")
			}
			body := actionBody{Kind: actTopicPurge, Topic: "orders", To: purgeToPositions, Group: "analytics", Positions: pos}
			p := r.plan(body)
			v := purgeOf(t, p)
			if len(p.Blockers) != 0 || v.Removed == 0 {
				t.Skipf("nothing to purge: %+v %+v", p.Blockers, v)
			}
			starts := r.startsOf("orders")
			r.c.src = groupReread{Source: r.c.src, group: "analytics", alter: c.alter}
			status, out := r.execute(body, p.Fingerprint, p.Confirm)
			if c.code == "" {
				if status != 200 {
					t.Fatalf("moved on: %d %s", status, out)
				}
				r.wantStarts("orders", v)
				return
			}
			if status < 400 || !strings.Contains(string(out), c.code) {
				t.Errorf("%s: %d %s", name, status, out)
			}
			if got := r.startsOf("orders"); !maps.Equal(got, starts) {
				t.Errorf("something was deleted: %v then %v", starts, got)
			}
		})
	}
}
