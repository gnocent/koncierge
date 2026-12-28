package clusters

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/source"
)

// shareFake adds one share group to the simulator, with the lag, the members and the cause the test
// chooses; its topic, audit-log unless the test names another, is one that nothing else reads.
type shareFake struct {
	source.Source
	state   string
	members int
	lags    map[int32]int64 // partition -> messages not acknowledged
	cause   string          // the whole group is unreadable
	partial string          // one partition (the last) is unreadable
	extra   []source.Group  // groups of the other types, with no position of their own
	topic   string          // audit-log, which is compacted, unless set
}

func (s *shareFake) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := s.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	g := source.Group{Name: "share-g", State: s.state, Type: "share", ProtocolType: "share"}
	for i := 0; i < s.members; i++ {
		g.Members = append(g.Members, source.Member{ID: "m", ClientID: "c", Assigned: map[string][]int32{s.name(): {0, 1, 2, 3}}})
	}
	topo.Groups = append(topo.Groups, g)
	topo.Groups = append(topo.Groups, s.extra...)
	slices.SortFunc(topo.Groups, func(a, b source.Group) int { return strings.Compare(a.Name, b.Name) })
	return topo, nil
}

func (s *shareFake) name() string { return cmp.Or(s.topic, "audit-log") }

func (s *shareFake) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	out, err := s.Source.Offsets(ctx, topics, groups)
	if err != nil {
		return nil, err
	}
	sl := source.ShareLag{Unreadable: s.cause}
	if s.cause == "" {
		sl.Topics = map[string]map[int32]source.SharePartition{s.name(): {}}
		for p, lag := range s.lags {
			sp := source.SharePartition{Start: 0, Lag: lag}
			if s.partial != "" && p == 3 {
				sp = source.SharePartition{Start: -1, Lag: -1, Unreadable: s.partial}
			}
			sl.Topics[s.name()][p] = sp
		}
	}
	out.Share = map[string]source.ShareLag{"share-g": sl}
	return out, nil
}

type shareRow struct {
	Name          string   `json:"name"`
	Lag           *int64   `json:"lag"`
	LagMax        *int64   `json:"lag_max"`
	LagUnreadable string   `json:"lag_unreadable"`
	Topics        []string `json:"topics"`
	Behind        *struct {
		Age int64 `json:"age"`
	} `json:"behind"`
	Verdict *struct {
		Name   string `json:"name"`
		Proofs []struct {
			Code   string         `json:"code"`
			Values map[string]any `json:"values"`
		} `json:"proofs"`
	} `json:"verdict"`
}

func (s shareRow) proof(code string) bool {
	if s.Verdict == nil {
		return false
	}
	for _, p := range s.Verdict.Proofs {
		if p.Code == code {
			return true
		}
	}
	return false
}

type sharePage struct {
	Summary   shareRow `json:"summary"`
	Positions []struct {
		Topic       string `json:"topic"`
		Partition   int32  `json:"partition"`
		Commit      *int64 `json:"commit"`
		StartOffset *int64 `json:"start_offset"`
		End         *int64 `json:"end"`
		Lag         *int64 `json:"lag"`
		Members     *int   `json:"members"`
		Behind      *int64 `json:"behind"`
		Left        *int64 `json:"retention_left_ms"`
	} `json:"positions"`
	Topics []struct {
		Topic         string `json:"topic"`
		Lag           int64  `json:"lag"`
		LagUnreadable bool   `json:"lag_unreadable"`
		Behind        *int64 `json:"behind"`
	} `json:"topics"`
	Readings []struct {
		Topic      string `json:"topic"`
		Health     string `json:"health"`
		Lag        int64  `json:"lag"`
		Unreadable string `json:"lag_unreadable"`
	} `json:"readings"`
}

func (r *rig) shareGroup(fake *shareFake) (row shareRow, page sharePage) {
	r.t.Helper()
	fake.Source = r.sim
	r.c.coll.SetSource(fake)
	r.run(6)
	var list struct {
		Items []shareRow `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/groups?type=share", &list); status != 200 || len(list.Items) != 1 {
		r.t.Fatalf("list: %d %+v", status, list)
	}
	if status := r.get("/api/v1/clusters/demo/groups/share-g", &page); status != 200 {
		r.t.Fatalf("page: %d", status)
	}
	return list.Items[0], page
}

func (r *rig) issueItems(kind string) []string {
	r.t.Helper()
	var out struct {
		Items []struct {
			Kind  string `json:"kind"`
			Items []struct {
				Name string `json:"name"`
			} `json:"items"`
		} `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/issues", &out); status != 200 {
		r.t.Fatalf("issues: %d", status)
	}
	var names []string
	for _, it := range out.Items {
		if it.Kind == kind {
			for _, i := range it.Items {
				names = append(names, i.Name)
			}
		}
	}
	return names
}

// Essay A1, first false display: a share group that is Stable with 1 410 messages not acknowledged
// was said to lag by 0 and to be healthy for "no position". Its lag is the one of the broker, on the
// list and on its page, and its verdict says what waits and for how long.
func TestAStableShareGroupShowsItsLag(t *testing.T) {
	r := newRig(t)
	row, page := r.shareGroup(&shareFake{state: "Stable", members: 1, lags: map[int32]int64{0: 1000, 1: 410, 2: 0, 3: 0}})
	if row.Lag == nil || *row.Lag != 1410 || row.LagMax == nil || *row.LagMax != 1000 {
		t.Errorf("the list says lag %v and max %v, want 1410 and 1000", row.Lag, row.LagMax)
	}
	if page.Summary.Lag == nil || *page.Summary.Lag != 1410 {
		t.Errorf("the page says lag %v", page.Summary.Lag)
	}
	if v := page.Summary.Verdict; v == nil || v.Name != "slow" || page.Summary.proof("no_position") || !page.Summary.proof("oldest_unread") {
		t.Errorf("verdict %+v: members read, a message has waited a minute", v)
	}
	if len(page.Positions) != 4 {
		t.Fatalf("positions: %+v", page.Positions)
	}
	p := page.Positions[0]
	if p.Partition != 0 || p.Lag == nil || *p.Lag != 1000 || p.StartOffset == nil || *p.StartOffset != 0 || p.End == nil || p.Members == nil || *p.Members != 1 || p.Commit != nil {
		t.Errorf("partition 0: %+v", p)
	}
	if len(page.Topics) != 1 || page.Topics[0].Lag != 1410 || page.Topics[0].LagUnreadable {
		t.Errorf("topics: %+v", page.Topics)
	}
}

// Essay A1, second false display: a share group that is Empty with 509 messages waiting was said to
// lag by 0, to read no topic, to be idle ("nothing waits for it"), and its topic to have no reader.
func TestAnEmptyShareGroupWithLagIsStopped(t *testing.T) {
	r := newRig(t)
	row, page := r.shareGroup(&shareFake{state: "Empty", lags: map[int32]int64{0: 300, 1: 209, 2: 0, 3: 0}})
	if row.Lag == nil || *row.Lag != 509 || !slices.Equal(row.Topics, []string{"audit-log"}) {
		t.Errorf("the list says lag %v and topics %v", row.Lag, row.Topics)
	}
	if row.Verdict == nil || row.Verdict.Name != "stopped" || !row.proof("no_member") {
		t.Errorf("verdict %+v", row.Verdict)
	}
	if page.Summary.Lag == nil || *page.Summary.Lag != 509 || !slices.Equal(page.Summary.Topics, []string{"audit-log"}) {
		t.Errorf("the page says lag %v and topics %v", page.Summary.Lag, page.Summary.Topics)
	}
	if len(page.Positions) != 4 || page.Positions[0].Members == nil || *page.Positions[0].Members != 0 {
		t.Errorf("positions: %+v", page.Positions)
	}
	if !slices.Contains(r.issueItems("stopped_with_lag"), "share-g") {
		t.Error("a share group nobody reads with is not stopped_with_lag")
	}
	if slices.Contains(r.issueItems("no_reader"), "audit-log") {
		t.Error("its topic has a reader: the share group, stopped")
	}
}

// A partition of a share group that waits says how old the oldest message not acknowledged is, and
// the time its retention leaves; one with nothing waiting is at 0.
func TestThePartitionsOfAShareGroupAreDated(t *testing.T) {
	r := newRig(t)
	_, page := r.shareGroup(&shareFake{state: "Stable", members: 1, lags: map[int32]int64{0: 1000, 1: 0, 2: 0, 3: 0}, topic: "orders"})
	if len(page.Positions) < 4 {
		t.Fatalf("positions: %+v", page.Positions)
	}
	if p := page.Positions[0]; p.Behind == nil || *p.Behind <= 0 || p.Left == nil {
		t.Errorf("a partition that waits: behind %v, left %v", p.Behind, p.Left)
	}
	if p := page.Positions[1]; p.Behind == nil || *p.Behind != 0 || p.Left != nil {
		t.Errorf("a partition up to date: behind %v, left %v", p.Behind, p.Left)
	}
}

// A share group with no member and no lag has nothing to read: idle, as before.
func TestAnEmptyShareGroupWithoutLagIsIdle(t *testing.T) {
	r := newRig(t)
	row, page := r.shareGroup(&shareFake{state: "Empty", lags: map[int32]int64{0: 0, 1: 0, 2: 0, 3: 0}})
	if row.Lag == nil || *row.Lag != 0 || row.Verdict == nil || row.Verdict.Name != "idle" || !row.proof("no_member_no_lag") {
		t.Errorf("%+v", row)
	}
	if page.Summary.Lag == nil || *page.Summary.Lag != 0 {
		t.Errorf("page lag %v", page.Summary.Lag)
	}
}

// A lag the broker did not give is unknown, not 0: no lag on the row, its cause in the place of it,
// an unknown verdict that says why, and no health on the topic. A share group that was never read
// has no topic to show and still says it cannot tell.
func TestAnUnreadableShareLagIsNotZero(t *testing.T) {
	for _, c := range []struct {
		name    string
		fake    shareFake
		partial bool
	}{
		{"a partition", shareFake{state: "Stable", members: 1, lags: map[int32]int64{0: 10, 1: 0, 2: 0, 3: 0}, partial: "UNKNOWN_SERVER_ERROR: unreadable"}, true},
		{"the whole group", shareFake{state: "Empty", lags: map[int32]int64{0: 10}, cause: "GROUP_AUTHORIZATION_FAILED: Group authorization failed."}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			fake := c.fake
			row, page := r.shareGroup(&fake)
			if row.Lag != nil || row.LagMax != nil || row.LagUnreadable == "" || page.Summary.Lag != nil || page.Summary.LagUnreadable == "" {
				t.Errorf("list %+v, page %+v: the lag is absent and its cause given", row, page.Summary)
			}
			if row.Verdict == nil || row.Verdict.Name != "unknown" || !row.proof("lag_unreadable") {
				t.Errorf("verdict %+v", row.Verdict)
			}
			for _, rd := range page.Readings {
				if rd.Health != "" || rd.Unreadable == "" {
					t.Errorf("the topic is judged on a lag that was not read: %+v", rd)
				}
			}
			if c.partial {
				if len(page.Topics) != 1 || !page.Topics[0].LagUnreadable {
					t.Errorf("topics: %+v", page.Topics)
				}
				if len(page.Positions) != 4 || page.Positions[3].Lag != nil {
					t.Errorf("the partition not read has a lag, or one is missing: %+v", page.Positions)
				}
			}
			if slices.Contains(r.issueItems("stopped_with_lag"), "share-g") {
				t.Error("a lag unknown is no lag that waits")
			}
		})
	}
}

// A view at a date keeps the lag of a share group by topic, and the age of the oldest message of
// each and of the group; a group up to date is at 0.
func TestAShareGroupAtADateSaysItsAge(t *testing.T) {
	for _, waiting := range []int64{1000, 0} {
		r := newRig(t)
		r.shareGroup(&shareFake{state: "Stable", members: 1, lags: map[int32]int64{0: waiting}, topic: "orders"})
		r.run(40)
		at := r.clk.Now().Add(-time.Minute).UnixMilli()
		var page sharePage
		if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/groups/share-g?at=%d", at), &page); status != 200 {
			t.Fatalf("status %d", status)
		}
		if len(page.Positions) != 0 || len(page.Topics) != 1 || page.Topics[0].Behind == nil || page.Summary.Behind == nil {
			t.Fatalf("lag %d: %+v", waiting, page)
		}
		if a := *page.Topics[0].Behind; (a > 0) != (waiting > 0) || page.Summary.Behind.Age != a {
			t.Errorf("lag %d: topic %d, summary %d", waiting, a, page.Summary.Behind.Age)
		}
	}
}
