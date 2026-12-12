package clusters

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

type activityPage struct {
	From, To int64
	Total    int
	Items    []activityOut
}

// seriesDelta adds up the increases of a stored total, as the oracle of an
// activity.
func (r *rig) seriesDelta(kind, key string, from, to int64) int64 {
	var s struct {
		Points []struct{ T, V int64 }
	}
	path := fmt.Sprintf("/api/v1/clusters/demo/series?kind=%s&key=%s&step=300&from=%d&to=%d", kind, url.QueryEscape(key), from, to)
	if code := r.get(path, &s); code != 200 {
		r.t.Fatalf("series %s %s: %d", kind, key, code)
	}
	var n int64
	for i := 1; i < len(s.Points); i++ {
		if d := s.Points[i].V - s.Points[i-1].V; d > 0 {
			n += d
		}
	}
	return n
}

func TestActivity(t *testing.T) {
	r := newRig(t)
	r.run(140) // 35 minutes: seven measures of the 5-minute totals
	from, to := t0.UnixMilli(), r.clk.Now().UnixMilli()
	window := fmt.Sprintf("&from=%d&to=%d", from, to)

	var topics activityPage
	if code := r.get("/api/v1/clusters/demo/activity?of=topics"+window, &topics); code != 200 || len(topics.Items) == 0 {
		t.Fatalf("topics: %d %+v", code, topics)
	}
	for i, it := range topics.Items {
		if i > 0 && it.Messages > topics.Items[i-1].Messages {
			t.Errorf("not most active first: %+v", topics.Items[:i+1])
		}
		if want := r.seriesDelta("topic_end", it.Name, from, to); it.Messages != want {
			t.Errorf("%s produced %d, series say %d", it.Name, it.Messages, want)
		}
		if it.From < from || it.To > to || it.From >= it.To {
			t.Errorf("%s measured from %d to %d, window %d to %d", it.Name, it.From, it.To, from, to)
		}
	}
	if topics.Items[0].Messages == 0 {
		t.Error("nothing produced in 35 minutes")
	}

	var groups activityPage
	if code := r.get("/api/v1/clusters/demo/activity?of=groups"+window, &groups); code != 200 || len(groups.Items) == 0 {
		t.Fatalf("groups: %d %+v", code, groups)
	}
	g := groups.Items[0]
	var detail struct {
		Summary struct{ Topics []string }
	}
	r.get("/api/v1/clusters/demo/groups/"+url.PathEscape(g.Name), &detail)
	var want int64
	for _, tp := range detail.Summary.Topics {
		want += r.seriesDelta("group_commit", g.Name+"|"+tp, from, to)
	}
	if g.Messages != want || g.Messages == 0 || g.Topics == 0 {
		t.Errorf("group %s read %d over %d topics, series say %d", g.Name, g.Messages, g.Topics, want)
	}

	// A window shorter than the step counts from the measure before it.
	var short activityPage
	five := fmt.Sprintf("&from=%d&to=%d", r.clk.Now().Add(-5*time.Minute).UnixMilli(), to)
	r.get("/api/v1/clusters/demo/activity?of=topics&q=clickstream"+five, &short)
	if len(short.Items) != 1 || short.Items[0].Messages == 0 || short.Items[0].From > r.clk.Now().Add(-5*time.Minute).UnixMilli() || short.Items[0].From >= short.Items[0].To {
		t.Errorf("five minutes: %+v", short.Items)
	}

	// Filters: a minimum, a part of the name, a window with nothing.
	var some activityPage
	r.get(fmt.Sprintf("/api/v1/clusters/demo/activity?of=topics&min=%d%s", topics.Items[0].Messages, window), &some)
	if some.Total == 0 || some.Total >= topics.Total || some.Items[0].Name != topics.Items[0].Name {
		t.Errorf("min: %d of %d", some.Total, topics.Total)
	}
	part := topics.Items[0].Name[:3]
	r.get("/api/v1/clusters/demo/activity?of=topics&q="+url.QueryEscape(strings.ToUpper(part))+window, &some)
	for _, it := range some.Items {
		if !strings.Contains(it.Name, part) {
			t.Errorf("q=%s kept %s", part, it.Name)
		}
	}
	// One topic: what it produced, and what each group read of it alone.
	var one activityPage
	tp := detail.Summary.Topics[0]
	r.get("/api/v1/clusters/demo/activity?of=groups&topic="+url.QueryEscape(tp)+window, &one)
	if len(one.Items) == 0 {
		t.Fatalf("groups of %s: none", tp)
	}
	for _, it := range one.Items {
		if want := r.seriesDelta("group_commit", it.Name+"|"+tp, from, to); it.Messages != want || it.Topics > 1 {
			t.Errorf("%s read %d of %s, series say %d", it.Name, it.Messages, tp, want)
		}
	}
	r.get("/api/v1/clusters/demo/activity?of=topics&topic="+url.QueryEscape(tp)+window, &one)
	if len(one.Items) != 1 || one.Items[0].Name != tp {
		t.Errorf("topic %s: %+v", tp, one.Items)
	}
	early := fmt.Sprintf("&from=%d&to=%d", t0.Add(-2*time.Hour).UnixMilli(), t0.Add(-time.Hour).UnixMilli())
	if r.get("/api/v1/clusters/demo/activity?of=groups"+early, &some); some.Total != 0 {
		t.Errorf("before the history: %+v", some)
	}
	for _, bad := range []string{"", "?of=brokers", "?of=topics&min=-1", "?of=topics&from=2&to=1"} {
		if code := r.get("/api/v1/clusters/demo/activity"+bad, nil); code != 400 {
			t.Errorf("%q: %d", bad, code)
		}
	}
}
