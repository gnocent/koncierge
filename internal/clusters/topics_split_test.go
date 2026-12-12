package clusters

import (
	"net/url"
	"testing"
)

type splitRow struct {
	Name         string   `json:"name"`
	Skew         *float64 `json:"skew"`
	SkewOn       string   `json:"skew_on"`
	Split        string   `json:"split"`
	Concentrated bool     `json:"concentrated"`
	RuleBroken   int      `json:"rule_broken"`
}

func listWith(r *rig, query string) (rows []splitRow, status int) {
	var out struct {
		Items []splitRow `json:"items"`
	}
	status = r.get("/api/v1/clusters/demo/topics?"+query, &out)
	return out.Items, status
}

// TopicList: the list carries the verdict and the skew of each topic from the collection, filters by the verdict, sorts by the skew, and a
// date in the past carries none of them.
func TestTopicListCarriesTheSplitAndFiltersAndSortsOnIt(t *testing.T) {
	r := newRig(t)
	r.run(6)
	rows, status := listWith(r, "limit=500")
	if status != 200 || len(rows) == 0 {
		t.Fatalf("status %d, %d rows", status, len(rows))
	}
	for _, o := range rows {
		if o.Split == "" {
			t.Errorf("%s has no verdict", o.Name)
		}
	}
	want := map[string]int{}
	for _, o := range rows {
		want[o.Split]++
	}
	for _, f := range []string{"under", "over"} {
		got, st := listWith(r, "limit=500&split="+f)
		if st != 200 || len(got) != want[f] {
			t.Errorf("split=%s: %d rows (status %d), want %d", f, len(got), st, want[f])
		}
	}
	if _, st := listWith(r, "split=nope"); st != 400 {
		t.Errorf("split=nope: %d", st)
	}
	sorted, st := listWith(r, url.Values{"limit": {"500"}, "sort": {"skew"}, "desc": {"true"}}.Encode())
	if st != 200 {
		t.Fatalf("sort=skew: %d", st)
	}
	prev := -1.0
	seenNone := false
	for i, o := range sorted {
		switch {
		case o.Skew == nil:
			seenNone = true
		case seenNone:
			t.Errorf("row %d has a skew after one without", i)
		case prev >= 0 && *o.Skew > prev:
			t.Errorf("row %d: %v after %v", i, *o.Skew, prev)
		default:
			prev = *o.Skew
		}
	}
	// In the past: no verdict, and the filter keeps nothing.
	at := r.c.coll.Latest().Topology.At
	past, st := listWith(r, "limit=500&at="+url.QueryEscape(itoa(at)))
	if st != 200 {
		t.Fatalf("past: %d", st)
	}
	for _, o := range past {
		if o.Split != "" || o.Skew != nil {
			t.Errorf("%s: verdict in the past: %+v", o.Name, o)
		}
	}
	if got, _ := listWith(r, "limit=500&split=under&at="+itoa(at)); len(got) != 0 {
		t.Errorf("the filter keeps %d rows in the past", len(got))
	}
}
