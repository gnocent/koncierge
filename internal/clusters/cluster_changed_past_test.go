package clusters

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/source"
)

// lateReader is a source whose groups have no member (the topics a group read are told by its commits only), and
// whose next offsets reading, once armed, is the one a broker that has just started gives: it answers, with nothing
// of what it was asked and a group whose coordinator is not there.
type lateReader struct {
	source.Source
	empty atomic.Bool
	now   func() time.Time
}

func (s *lateReader) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := s.Source.Topology(ctx)
	if t != nil {
		for i := range t.Groups {
			t.Groups[i].Members = nil
		}
	}
	return t, err
}

func (s *lateReader) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	if !s.empty.CompareAndSwap(true, false) {
		return s.Source.Offsets(ctx, topics, groups)
	}
	errs := map[string]string{}
	for _, g := range groups {
		errs[g] = "NOT_COORDINATOR: This is not the correct coordinator."
	}
	return &source.OffsetsSample{At: s.now().UnixMilli(), End: map[string]map[int32]int64{}, Start: map[string]map[int32]int64{},
		Commits: map[string]map[string]map[int32]int64{}, GroupErrors: errs}, nil
}

// pastAnswers reads the routes that answer for a date, as the bodies they answer: those that take the date (at) and
// the curves and the lists of a window that ends at it.
func (r *rig) pastAnswers(at time.Time) map[string]string {
	r.t.Helper()
	ms := at.UnixMilli()
	window := fmt.Sprintf("from=%d&to=%d", ms-600_000, ms)
	out := map[string]string{}
	for _, path := range []string{
		fmt.Sprintf("groups/analytics?at=%d", ms), fmt.Sprintf("groups/analytics/topics/orders?at=%d", ms),
		fmt.Sprintf("groups/analytics/retention?at=%d", ms), fmt.Sprintf("topics/orders?at=%d", ms),
		fmt.Sprintf("groups?at=%d", ms), fmt.Sprintf("topics?at=%d", ms), fmt.Sprintf("brokers?at=%d", ms),
		"grid?kind=end&topic=orders&cols=10&" + window, "topics/orders/timeline?" + window,
		"activity?of=groups&" + window, "series?kind=commit&key=analytics|orders/0&step=60&" + window,
		"curve?kind=group_lag&key=analytics&" + window,
	} {
		resp, err := http.Get(r.http.URL + "/api/v1/clusters/demo/" + path)
		if err != nil {
			r.t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		out[path] = fmt.Sprintf("%d %s", resp.StatusCode, b)
	}
	return out
}

// A past date is read from the history alone. The last offsets reading, which the live pages stand on, is not the
// history: when it is empty (a cluster that just answered at the address, with nothing of the first one's groups, or
// a coordinator that moves), the answers at a date of the last minute and at an older one are what they were.
func TestPastAnswersDoNotLeanOnTheLastOffsetsReading(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change bool
	}{{"the cluster is changed", true}, {"a partial reading", false}} {
		t.Run(tc.name, func(t *testing.T) {
			r := rigWith(t, openCluster)
			ids := answeringFor(r.c, "first")
			late := &lateReader{Source: r.c.src, now: r.clk.Now}
			r.c.src = late
			r.c.coll.SetSource(late)
			for range 8 {
				r.run(1)
			}
			recent, older := r.clk.Now().Add(-20*time.Second), r.clk.Now().Add(-75*time.Second)
			before := map[string]map[string]string{"recent": r.pastAnswers(recent), "older": r.pastAnswers(older)}
			for name, answers := range before {
				for path, body := range answers {
					if !strings.HasPrefix(body, "200 ") {
						t.Fatalf("before, %s date, %s: %.200s", name, path, body)
					}
					if strings.HasPrefix(path, "groups/analytics?") && !strings.Contains(body, `"commit":`) {
						t.Fatalf("no position before, %s date: %.600s", name, body)
					}
				}
			}

			late.empty.Store(true)
			r.c.coll.CollectOffsets(r.ctx) // the reading that comes before the cycle that sees the other id
			if tc.change {
				ids.set("second")
				r.c.coll.CollectTopology(r.ctx)
				if r.c.coll.ClusterChange() == nil {
					t.Fatal("the state is not held")
				}
			}
			if got := r.c.coll.Latest().Offsets; got == nil || len(got.Commits) != 0 {
				t.Fatalf("the last reading is not the empty one: %+v", got)
			}
			for name, at := range map[string]time.Time{"recent": recent, "older": older} {
				now := r.pastAnswers(at)
				for path, want := range before[name] {
					if now[path] != want {
						t.Errorf("%s date, %s changed:\nbefore: %.500s\nafter:  %.500s", name, path, want, now[path])
					}
				}
			}
		})
	}
}
