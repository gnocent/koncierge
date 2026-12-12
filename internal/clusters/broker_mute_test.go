package clusters

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// quiet plays the brokers that a cycle of the simulator sets aside: each kind of cycle says,
// as the real source does, which brokers said nothing within a step of it.
type quiet struct {
	source.Source
	mu           sync.Mutex
	topo, offset []int32
}

func (q *quiet) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := q.Source.Topology(ctx)
	if err == nil {
		q.mu.Lock()
		t.Mute = q.topo
		q.mu.Unlock()
	}
	return t, err
}

func (q *quiet) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	s, err := q.Source.Offsets(ctx, topics, groups)
	if err == nil {
		q.mu.Lock()
		s.Mute = q.offset
		q.mu.Unlock()
	}
	return s, err
}

// muteRig is a rig whose collector reads the simulator through quiet.
type muteRig struct {
	*rig
	q *quiet
}

func newMuteRig(t *testing.T) *muteRig {
	t.Helper()
	r := newRig(t)
	q := &quiet{Source: r.c.src}
	r.c.coll.SetSource(q)
	return &muteRig{rig: r, q: q}
}

// topology and offsets are the two cycles of the collection, each at its own date.
func (r *muteRig) topology(mute ...[]int32) int64 {
	r.t.Helper()
	r.clk.Advance(15 * time.Second)
	r.q.mu.Lock()
	r.q.topo = nil
	if len(mute) > 0 {
		r.q.topo = mute[0]
	}
	r.q.mu.Unlock()
	r.c.coll.CollectTopology(r.ctx)
	return r.c.coll.Latest().Topology.At
}

func (r *muteRig) offsets(mute ...[]int32) int64 {
	r.t.Helper()
	r.q.mu.Lock()
	r.q.offset = nil
	if len(mute) > 0 {
		r.q.offset = mute[0]
	}
	r.q.mu.Unlock()
	r.c.coll.CollectOffsets(r.ctx)
	return r.c.coll.Latest().Offsets.At
}

// marks reads, in the three answers that carry a broker, the dates that tell it is stale, as
// the API says them: by broker, nothing for the others.
func (r *muteRig) marks() (layout, mapped, page map[int32][2]int64, raw string) {
	r.t.Helper()
	return r.marksAt("")
}

// marksAt is marks for the view of a date: query is "?at=<ms>", empty for the latest reading.
func (r *muteRig) marksAt(query string) (layout, mapped, page map[int32][2]int64, raw string) {
	r.t.Helper()
	read := func(path string) []byte {
		resp, err := http.Get(r.http.URL + path)
		if err != nil {
			r.t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			r.t.Fatalf("GET %s: %d %s", path, resp.StatusCode, b)
		}
		return b
	}
	type dates struct {
		ID         int32 `json:"id"`
		StaleSince int64 `json:"stale_since"`
		ValuesAt   int64 `json:"values_at"`
	}
	var l struct {
		Brokers []dates `json:"brokers"`
		Racks   []struct {
			Machines []struct {
				Brokers []dates `json:"brokers"`
			} `json:"machines"`
		} `json:"racks"`
	}
	body := read("/api/v1/clusters/demo/brokers" + query)
	if err := json.Unmarshal(body, &l); err != nil {
		r.t.Fatal(err)
	}
	layout = map[int32][2]int64{}
	for _, b := range l.Brokers {
		if b.StaleSince != 0 || b.ValuesAt != 0 {
			layout[b.ID] = [2]int64{b.StaleSince, b.ValuesAt}
		}
	}
	// The racks hold the same brokers: what the layout says of one it says everywhere.
	nested := map[int32][2]int64{}
	for _, rack := range l.Racks {
		for _, m := range rack.Machines {
			for _, b := range m.Brokers {
				if b.StaleSince != 0 || b.ValuesAt != 0 {
					nested[b.ID] = [2]int64{b.StaleSince, b.ValuesAt}
				}
			}
		}
	}
	if len(nested) != len(layout) {
		r.t.Errorf("the racks say %v, the list of brokers %v", nested, layout)
	}
	raw = string(body)
	var m struct {
		Racks []struct {
			Machines []struct {
				Brokers []dates `json:"brokers"`
			} `json:"machines"`
		} `json:"racks"`
	}
	body = read("/api/v1/clusters/demo/map" + query)
	if err := json.Unmarshal(body, &m); err != nil {
		r.t.Fatal(err)
	}
	raw += string(body)
	mapped = map[int32][2]int64{}
	for _, rack := range m.Racks {
		for _, mach := range rack.Machines {
			for _, b := range mach.Brokers {
				if b.StaleSince != 0 || b.ValuesAt != 0 {
					mapped[b.ID] = [2]int64{b.StaleSince, b.ValuesAt}
				}
			}
		}
	}
	page = map[int32][2]int64{}
	for _, id := range []int32{1, 5} {
		var p dates
		body = read("/api/v1/clusters/demo/brokers/" + string(rune('0'+id)) + query)
		if err := json.Unmarshal(body, &p); err != nil {
			r.t.Fatal(err)
		}
		raw += string(body)
		if p.StaleSince != 0 || p.ValuesAt != 0 {
			page[id] = [2]int64{p.StaleSince, p.ValuesAt}
		}
	}
	return layout, mapped, page, raw
}

// A broker that a cycle set aside is told stale by the API, since the cycle that began its
// silence and with the date of the last cycle that heard it; the others say nothing. It stays
// so while either kind of cycle counts it, keeps its date from one cycle to the next, and
// is fresh again at the first cycle after which neither does.
func TestAMuteBrokerIsStaleInTheAPIUntilNoCycleCountsIt(t *testing.T) {
	r := newMuteRig(t)
	r.topology()
	r.offsets()
	heard := r.topology()
	r.offsets()

	expect := func(step string, want map[int32][2]int64) {
		t.Helper()
		layout, mapped, page, raw := r.marks()
		for name, got := range map[string]map[int32][2]int64{"brokers": layout, "map": mapped, "broker page": page} {
			if len(got) != len(want) {
				t.Errorf("%s, %s: %v, want %v", step, name, got, want)
				continue
			}
			for id, w := range want {
				if got[id] != w {
					t.Errorf("%s, %s: broker %d has %v, want %v", step, name, id, got[id], w)
				}
			}
		}
		if len(want) == 0 {
			for _, key := range []string{"stale_since", "values_at"} {
				if strings.Contains(raw, key) {
					t.Errorf("%s: %q in the answers of a healthy cluster", step, key)
				}
			}
		}
	}
	expect("healthy", nil)

	// Broker 5 says nothing to the topology cycle.
	since := r.topology([]int32{5})
	r.offsets()
	expect("first silent cycle", map[int32][2]int64{5: {since, heard}})

	// It is still silent a cycle later: the series began where it began.
	r.topology([]int32{5})
	r.offsets()
	expect("second silent cycle", map[int32][2]int64{5: {since, heard}})

	// Only the offsets cycle counts it now, and the topology cycle, which still says it
	// the last time, is the one that holds it: it is stale until neither does.
	r.offsets([]int32{5})
	expect("offsets cycle alone", map[int32][2]int64{5: {since, heard}})
	r.topology()
	expect("topology cycle that hears it again", map[int32][2]int64{5: {since, heard}})
	back := r.offsets()
	expect("fresh again", nil)

	// Silent again, it is a new series.
	again := r.topology([]int32{5})
	expect("silent again", map[int32][2]int64{5: {again, back}})
	r.offsets()
	r.topology()
	r.offsets()
	expect("fresh again, second time", nil)
}

// A broker set aside is a problem, broker_mute (a warning, not broker_lost: it is still in the
// metadata), told by webhook once it lasts as long as the alerts want, and told over once it
// has answered again for as long.
func TestAMuteBrokerIsAProblemAndAnAlertThatEnds(t *testing.T) {
	r := newMuteRig(t)
	eng, hook := r.alerting()
	heard := r.topology()
	r.offsets()
	told := func() []alerts.Notification {
		hook.mu.Lock()
		defer hook.mu.Unlock()
		var out []alerts.Notification
		for _, n := range hook.got {
			if n.Kind == diag.KindBrokerMute {
				out = append(out, n)
			}
		}
		return out
	}
	problem := func() *diag.Issue {
		t.Helper()
		issues, _, err := r.c.liveIssues(r.ctx)
		if err != nil {
			t.Fatal(err)
		}
		return issue(issuesOut{Items: issues}, diag.KindBrokerMute)
	}
	r.observe(eng)
	if iss := problem(); iss != nil {
		t.Fatalf("a problem on a healthy cluster: %+v", iss)
	}

	since := r.topology([]int32{5})
	r.offsets()
	r.observe(eng)
	iss := problem()
	if iss == nil || iss.ID != "broker_mute:5" || iss.Severity != diag.Warn || iss.Subject != "5" || !slices.Equal(iss.Focus.Brokers, []int32{5}) || iss.Since != since || iss.ValuesAt != heard {
		t.Fatalf("the problem: %+v (since %d, values at %d)", iss, since, heard)
	}
	if lost := issue(issuesOut{Items: mustIssues(t, r)}, diag.KindBrokerLost); lost != nil {
		t.Errorf("a broker that is in the metadata is not lost: %+v", lost)
	}
	if got := told(); len(got) != 0 {
		t.Fatalf("told before the alerts want it: %+v", got)
	}

	// It lasts: the alert is told, once, with what the problem says.
	r.clk.Advance(11 * time.Minute)
	r.topology([]int32{5})
	r.offsets()
	r.observe(eng)
	got := told()
	if len(got) != 1 || got[0].ID != "broker_mute:5" || got[0].Phase != alerts.PhaseStart || got[0].Severity != diag.Warn || got[0].Subject != "5" || got[0].Cluster != "demo" {
		t.Fatalf("the webhook: %+v", got)
	}

	// It answers again at the first cycle after: the problem is gone at once, the end is told
	// once it has been gone as long as the alerts want.
	r.topology()
	r.offsets()
	if iss := problem(); iss != nil {
		t.Fatalf("a problem on a broker that answers: %+v", iss)
	}
	r.observe(eng)
	if got := told(); len(got) != 1 {
		t.Fatalf("over too soon: %+v", got)
	}
	r.clk.Advance(11 * time.Minute)
	r.topology()
	r.offsets()
	r.observe(eng)
	got = told()
	if len(got) != 2 || got[1].ID != "broker_mute:5" || got[1].Phase != alerts.PhaseEnd {
		t.Fatalf("the webhook: %+v", got)
	}
}

func mustIssues(t *testing.T, r *muteRig) []diag.Issue {
	t.Helper()
	issues, _, err := r.c.liveIssues(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return issues
}
