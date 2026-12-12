package clusters

import "testing"

// The window of reprocessing comes from the stream: a list without it says why, a list with it gives every group that
// commits a window and a cadence, and sorts on it, those with none last.
func TestGroupsReprocessIsTheStreamsAndSaysWhyWhenItIsNot(t *testing.T) {
	r := newRig(t)
	r.run(4)
	var none offsetsStateList
	r.get("/api/v1/clusters/demo/groups?limit=200", &none)
	for _, g := range none.Items {
		if g.Reprocess != nil || g.ReprocessReason != "" {
			t.Fatalf("%s without a stream: %+v %q", g.Name, g.Reprocess, g.ReprocessReason)
		}
	}

	r = rigWith(t, streamYAML)
	r.run(6)
	var l offsetsStateList
	if s := r.get("/api/v1/clusters/demo/groups?limit=200&sort=reprocess&desc=true", &l); s != 200 {
		t.Fatal(s)
	}
	known, last := 0, int64(-1)
	for i, g := range l.Items {
		if g.Reprocess == nil {
			if g.ReprocessReason == "" {
				t.Errorf("%s: neither a window nor a reason", g.Name)
			}
			continue
		}
		if known != i {
			t.Errorf("%s: a group with none comes before one with a window", g.Name)
		}
		known++
		if g.Reprocess.EveryMs <= 0 || g.Reprocess.At == 0 || (last >= 0 && g.Reprocess.Messages > last) {
			t.Errorf("%s: %+v after %d", g.Name, g.Reprocess, last)
		}
		last = g.Reprocess.Messages
	}
	if known == 0 {
		t.Fatal("no group has a window with the stream")
	}
	var one struct {
		Summary groupOut `json:"summary"`
	}
	r.get("/api/v1/clusters/demo/groups/billing", &one)
	if one.Summary.Reprocess == nil || one.Summary.Reprocess.EveryMs <= 0 {
		t.Errorf("the page of a group: %+v %q", one.Summary.Reprocess, one.Summary.ReprocessReason)
	}
}
