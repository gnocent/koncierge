package clusters

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
)

// Corrections after the independent review of the share groups (I3): the page and the verdict of a
// share group at a date, one the last sample does not know, the sum of a topic with a lag that was
// not read, the health of a share group whose lag grows, the preview on a topology read in part.

// shareLate is a share group that the topology knows and that the last sample of the offsets does
// not: it appeared in the topology after it.
type shareLate struct{ *shareFake }

func (s shareLate) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	out, err := s.shareFake.Offsets(ctx, topics, groups)
	if out != nil {
		out.Share = nil
	}
	return out, err
}

// atADate runs the rig long enough for the aggregates to hold the group, and says a date inside.
func (r *rig) atADate(fake source.Source) (at int64) {
	r.t.Helper()
	r.c.coll.SetSource(fake)
	r.run(49) // two aggregates at least
	at = r.clk.Now().Add(-time.Minute).UnixMilli()
	r.run(45)
	return at
}

// Review 1. A share group at a date has the lag of its series, as the list says it: the page said 0
// (no live reading, and the lag of a topic taken from positions that a date does not keep). What a date
// does not keep (the lag by partition, the start) is absent, not 0.
func TestTheShareGroupAtADateHasTheLagOfItsSeries(t *testing.T) {
	r := newRig(t)
	fake := &shareFake{Source: r.sim, state: "Stable", members: 1, lags: map[int32]int64{0: 1000, 1: 410, 2: 0, 3: 0}}
	at := r.atADate(fake)
	var list struct {
		Items []shareRow `json:"items"`
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/groups?type=share&at=%d", at), &list); status != 200 || len(list.Items) != 1 {
		t.Fatalf("list: %d %+v", status, list)
	}
	if l := list.Items[0].Lag; l == nil || *l != 1410 {
		t.Fatalf("the list says %v, want 1410 (what the page must say too)", l)
	}
	var page struct {
		Live bool `json:"live"`
		sharePage
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/groups/share-g?at=%d", at), &page); status != 200 || page.Live {
		t.Fatalf("page: %d live %v", status, page.Live)
	}
	if l := page.Summary.Lag; l == nil || *l != 1410 {
		t.Errorf("the page at a date says lag %v, the list 1410", l)
	}
	if !slices.Equal(page.Summary.Topics, []string{"audit-log"}) {
		t.Errorf("topics %v", page.Summary.Topics)
	}
	if len(page.Topics) != 1 || page.Topics[0].Topic != "audit-log" || page.Topics[0].Lag != 1410 {
		t.Errorf("the lag by topic: %+v", page.Topics)
	}
	for _, p := range page.Positions {
		if p.Lag != nil || p.StartOffset != nil {
			t.Errorf("a date keeps neither the lag by partition nor the start: %+v", p)
		}
	}
}

// The same page, live, for a share group that the topology knows and the last sample does not: it
// has no lag yet, which is not 0.
func TestAShareGroupNotYetSampledHasNoLagNotZero(t *testing.T) {
	r := newRig(t)
	fake := &shareFake{Source: r.sim, state: "Stable", members: 1, lags: map[int32]int64{0: 10}}
	r.c.coll.SetSource(shareLate{fake})
	r.run(6)
	var page sharePage
	if status := r.get("/api/v1/clusters/demo/groups/share-g", &page); status != 200 {
		t.Fatalf("page: %d", status)
	}
	if page.Summary.Lag != nil {
		t.Errorf("lag %d for a group that was not sampled", *page.Summary.Lag)
	}
}

// Review 2. A share group of which nothing is known of the lag (no row, no series at that date) is
// unknown, not idle, and does not make a topic nobody reads: a date, or a cycle in which it appeared.
func TestAShareGroupOfWhichNothingIsKnownIsNotIdle(t *testing.T) {
	cause := "GROUP_AUTHORIZATION_FAILED: Group authorization failed."
	check := func(t *testing.T, r *rig, query string) {
		t.Helper()
		var list struct {
			Items []shareRow `json:"items"`
		}
		if status := r.get("/api/v1/clusters/demo/groups?type=share"+query, &list); status != 200 || len(list.Items) != 1 {
			t.Fatalf("list: %d %+v", status, list)
		}
		if v := list.Items[0].Verdict; v == nil || v.Name != "unknown" {
			t.Errorf("verdict %+v: the lag of the group is not known", v)
		}
		var issues struct {
			Items []struct {
				Kind  string `json:"kind"`
				Items []struct {
					Name string `json:"name"`
				} `json:"items"`
			} `json:"items"`
		}
		if status := r.get("/api/v1/clusters/demo/issues?"+query, &issues); status != 200 {
			t.Fatalf("issues: %d", status)
		}
		for _, it := range issues.Items {
			if it.Kind == "no_reader" {
				t.Errorf("a topic is said to have no reader while a share group of unknown lag may read it: %+v", it)
			}
		}
	}
	t.Run("at a date", func(t *testing.T) {
		r := newRig(t)
		at := r.atADate(&shareFake{Source: r.sim, state: "Empty", cause: cause})
		check(t, r, fmt.Sprintf("&at=%d", at))
	})
	t.Run("not yet sampled", func(t *testing.T) {
		r := newRig(t)
		r.c.coll.SetSource(shareLate{&shareFake{Source: r.sim, state: "Empty", lags: map[int32]int64{0: 10}}})
		r.run(6)
		check(t, r, "")
	})
	// A series at that date serves: the group is stopped, as it is live.
	t.Run("a series at that date", func(t *testing.T) {
		r := newRig(t)
		at := r.atADate(&shareFake{Source: r.sim, state: "Empty", lags: map[int32]int64{0: 300, 1: 209}})
		var list struct {
			Items []shareRow `json:"items"`
		}
		if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/groups?type=share&at=%d", at), &list); status != 200 || len(list.Items) != 1 {
			t.Fatalf("list: %d %+v", status, list)
		}
		if v := list.Items[0].Verdict; v == nil || v.Name != "stopped" {
			t.Errorf("verdict %+v", v)
		}
	})
}

// Review 3. A topic read by a group whose lag was not read does not add it up as 0: the list says
// that its lag is partly unknown, and the others say nothing.
func TestTheLagOfATopicSaysWhenItIsPartlyUnknown(t *testing.T) {
	r := newRig(t)
	fake := &shareFake{Source: r.sim, state: "Stable", members: 1, lags: map[int32]int64{0: 10, 1: 0, 2: 0, 3: 0}, partial: "UNKNOWN_SERVER_ERROR: unreadable"}
	r.c.coll.SetSource(fake)
	r.run(6)
	var list struct {
		Items []struct {
			Name          string `json:"name"`
			Lag           int64  `json:"lag"`
			LagUnreadable bool   `json:"lag_unreadable"`
		} `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics?limit=1000", &list); status != 200 {
		t.Fatalf("list: %d", status)
	}
	seen := false
	for _, tp := range list.Items {
		if tp.LagUnreadable != (tp.Name == "audit-log") {
			t.Errorf("%s: lag_unreadable %v", tp.Name, tp.LagUnreadable)
		}
		seen = seen || tp.Name == "audit-log"
	}
	if !seen {
		t.Fatal("no audit-log in the list")
	}
}

// Review 4. A share group with members whose lag grows has the verdict unknown, and the problem
// growing_lag: its health is not "ok" then, on the list.
func TestAShareGroupWhoseLagGrowsIsNotHealthy(t *testing.T) {
	r := newRig(t)
	fake := &shareFake{Source: r.sim, state: "Stable", members: 2, lags: map[int32]int64{0: 100}}
	r.c.coll.SetSource(fake)
	for i := 0; i < 12; i++ {
		fake.lags[0] += 100
		r.run(1)
	}
	var list struct {
		Items []struct {
			Name    string `json:"name"`
			Health  string `json:"health"`
			Growing bool   `json:"growing"`
		} `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/groups?type=share", &list); status != 200 || len(list.Items) != 1 {
		t.Fatalf("list: %d %+v", status, list)
	}
	if !slices.Contains(r.issueItems("growing_lag"), "share-g") {
		t.Fatal("the lag grows with members: growing_lag is raised")
	}
	if h := list.Items[0].Health; h == "ok" || h == "" {
		t.Errorf("health %q while growing_lag is raised", h)
	}
}

// Review 6. The preview of an action on offsets for a group that the topology does not know, because
// the reading of the groups was partial (a coordinator did not answer), carries the blocker that says
// so (group_unread, which the unknown type of the group is part of), and its execution is refused: the
// guard of the share groups does not have to know the group for the preview to be blocked.
func TestThePreviewOnAnUnknownGroupOfAPartialTopologyIsBlocked(t *testing.T) {
	r := rigWith(t, openCluster)
	fake := partialGroups{r.sim}
	r.c.src = fake
	r.c.coll.SetSource(fake)
	r.run(2)
	body := actionBody{Kind: actOffsetsReset, Group: "share-g", To: "earliest", Topics: []string{"audit-log"}}
	p := r.plan(body)
	if !p.blockedBy("group_unread") {
		t.Errorf("blockers %+v, %d changes: a preview on a group whose type is not known is blocked", p.Blockers, len(p.Changes))
	}
	if status, out := r.execute(body, p.Fingerprint, p.Confirm); status == http.StatusOK {
		t.Errorf("executed: %s", out)
	}
}

// partialGroups reads the topology with a coordinator that did not answer: its groups are missing.
type partialGroups struct{ source.Source }

func (p partialGroups) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := p.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	topo.GroupsIncomplete = true
	return topo, nil
}
