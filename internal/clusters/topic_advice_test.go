package clusters

import (
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
)

// The page of a topic serves its pill and what to do about it; a past date or an old reading is not advised on.
func TestTopicDetailAdvises(t *testing.T) {
	r := newRig(t)
	r.run(40)
	type answer struct {
		State  diag.ObjectState `json:"state"`
		Advice *[]diag.Advice   `json:"advice"`
	}
	get := func(topic, query string) (out answer) {
		t.Helper()
		if st := r.get("/api/v1/clusters/demo/topics/"+topic+"?"+query, &out); st != 200 {
			t.Fatalf("%s?%s: %d", topic, query, st)
		}
		return out
	}
	d := get("clickstream", "")
	if d.State.Level != diag.StateBad || d.State.Code != diag.TopicLate || d.Advice == nil || len(*d.Advice) == 0 || (*d.Advice)[0].Group != "clickstream-agg" {
		t.Errorf("clickstream: %+v %+v", d.State, d.Advice)
	}
	quiet := ""
	for _, row := range statesOf(r, "state=ok") {
		if a := get(row.Name, ""); a.State.Calm != "" && a.Advice != nil && len(*a.Advice) == 0 {
			quiet = row.Name
		}
	}
	if quiet == "" {
		t.Error("no topic with an empty advice and its calm")
	}
	past := "at=" + itoa(r.c.coll.Latest().Topology.At)
	r.run(2)
	unjudged := func(name, code string, a answer) {
		t.Helper()
		if a.Advice != nil || a.State.Calm != "" || a.State.Code != code {
			t.Errorf("%s: %+v %+v", name, a.State, a.Advice)
		}
	}
	// At a past date the state is the one of the list at that date.
	for _, row := range statesOf(r, past) {
		if row.Name == "clickstream" {
			unjudged("past date", row.State, get("clickstream", past))
		}
	}
	r.clk.Advance(6 * time.Minute)
	unjudged("reading six minutes old", diag.TopicLate, get("clickstream", ""))
	r.c.coll.CollectTopology(r.ctx)
	unjudged("positions not read since", diag.TopicLate, get("clickstream", ""))
}

// « As usual » is said of the two figures the screens compare (web/src/lib/usual.ts), the last hour and the usual of that hour: never
// of the reading of the moment beside the last hour, which are close whatever the habit.
func TestTopicFarFromItsUsualIsNotAsUsual(t *testing.T) {
	calmOf := func(today float64) string {
		t.Helper()
		r := newRig(t)
		r.c.usualZone = usualTestZone
		r.seedRate(collector.KindTopicEnd, "payments", t0.AddDate(0, 0, -12), t0, func(at time.Time) float64 {
			if !at.Before(t0.Add(-24 * time.Hour)) {
				return today
			}
			return 20
		})
		r.run(9)
		r.rawGet("/api/v1/clusters/demo/topics")
		r.c.bgWG.Wait()
		var out struct {
			Summary topicOut         `json:"summary"`
			State   diag.ObjectState `json:"state"`
			Advice  []diag.Advice    `json:"advice"`
		}
		r.get("/api/v1/clusters/demo/topics/payments", &out)
		if u := out.Summary.Usual; u == nil || u.Rate == nil || u.Rate.Value == nil || !usualNear(*u.Rate.Value, 20) || !usualNear(*u.Rate.Now, today) {
			t.Fatalf("payments = %+v %+v, want 20 usually and %v now", out.Summary.Usual, out.Advice, today)
		}
		return out.State.Calm
	}
	for today, want := range map[float64]string{20: diag.CalmUsual, 24: diag.CalmUsual, 33: diag.CalmNow, 12: diag.CalmNow} {
		if got := calmOf(today); got != want {
			t.Errorf("%v msg/s for 20 usually: calm %q, want %q", today, got, want)
		}
	}
}
