package clusters

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/diag"
)

// The history keeps the brokers that the collection had set aside: a view of a date during the
// silence tells the broker stale, with the dates the live view told then, on the layout, the map,
// the page of the broker and the problem broker_mute; a view of a date after the broker answered
// again tells nothing.
func TestAMuteBrokerIsStaleInTheViewsOfTheDatesOfItsSilence(t *testing.T) {
	r := newMuteRig(t)
	heard := r.topology()
	r.offsets()

	since := r.topology([]int32{5})
	r.offsets()
	live := map[int32][2]int64{5: {since, heard}}
	for range 4 { // a minute of silence
		r.topology([]int32{5})
		r.offsets()
	}
	back := r.topology()
	r.offsets()
	r.topology()
	r.offsets()

	check := func(step string, at int64, want map[int32][2]int64) {
		t.Helper()
		query := fmt.Sprintf("?at=%d", at)
		layout, mapped, page, _ := r.marksAt(query)
		for name, got := range map[string]map[int32][2]int64{"brokers": layout, "map": mapped, "broker page": page} {
			if len(got) != len(want) || got[5] != want[5] {
				t.Errorf("%s, %s: %v, want %v", step, name, got, want)
			}
		}
		var issues issuesOut
		if status := r.get("/api/v1/clusters/demo/issues"+query, &issues); status != 200 {
			t.Fatalf("%s: issues %d", step, status)
		}
		iss := issue(issues, diag.KindBrokerMute)
		switch w, ok := want[5]; {
		case ok && (iss == nil || iss.ID != "broker_mute:5" || iss.Since != w[0] || iss.ValuesAt != w[1]):
			t.Errorf("%s: the problem %+v, want since %d values at %d", step, iss, w[0], w[1])
		case !ok && iss != nil:
			t.Errorf("%s: a problem on a broker that answers: %+v", step, iss)
		}
	}
	check("before", heard, nil)
	check("the first silent capture", since, live)
	check("a minute into the silence", since+time.Minute.Milliseconds(), live)
	check("the capture that hears it again", back, nil)
	check("a later date", r.c.coll.Latest().Topology.At, nil)
}
