package clusters

import (
	"slices"
	"strconv"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/operations"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

const climbMin = int64(60_000)

// climbBroker is a broker that ran the versions given, the k-th change (from 1) after a stop of a minute at k*20 minutes + id.
func climbBroker(id int32, versions ...string) BrokerVersions {
	b := BrokerVersions{Broker: id}
	for i, v := range versions {
		at := int64(1)
		if i > 0 {
			back := (int64(i)*20*int64(id) + 1) * climbMin
			b.Stops = append(b.Stops, VersionStop{From: back - climbMin, To: back})
			at = back
		}
		if v != "" {
			s := VersionSpan{From: at, Line: diag.LineOfVersion(v)}
			if v != s.Line {
				s.Patch = v
			}
			b.Spans = append(b.Spans, s)
		}
	}
	return b
}

func climbOver(brokers []BrokerVersions) climbInput {
	t := &source.Topology{Quorum: &source.Quorum{LeaderID: 1, Voters: []int32{1, 2, 3}}}
	for _, b := range brokers {
		t.Brokers = append(t.Brokers, source.Broker{ID: b.Broker, Host: "h" + strconv.Itoa(int(b.Broker)), Rack: "r" + strconv.Itoa(int(b.Broker)%3)})
	}
	return climbInput{Brokers: brokers, In: diag.Input{Topology: t}, Live: true, Now: 10_000 * climbMin}
}

func climbIDs(l []ClimbBroker) []int32 {
	var out []int32
	for _, b := range l {
		out = append(out, b.Broker)
	}
	return out
}

// many gives n brokers from id first that ran the versions.
func many(first, n int, versions ...string) []BrokerVersions {
	var out []BrokerVersions
	for i := range n {
		out = append(out, climbBroker(int32(first+i), versions...))
	}
	return out
}

func TestClimb(t *testing.T) {
	check := func(name string, c *Climb, from, to, state string, done, left, off int) {
		t.Helper()
		if c == nil || c.From != from || c.To != to || c.State != state || len(c.Done) != done || len(c.Left) != left || len(c.Off) != off {
			t.Fatalf("%s: %+v", name, c)
		}
	}

	simple := climbOf(climbOver(slices.Concat(many(1, 3, "3.9.1", "4.0.1"), many(4, 3, "3.9.1"))))
	check("simple", simple, "3.9.1", "4.0.1", "going", 3, 3, 0)
	// The leader of the quorum has climbed; returns at 21, 41 and 61 minutes.
	if len(simple.Order) != 3 || simple.EveryMs != 20*climbMin || simple.End != 0 || simple.Next == nil || simple.Next.Unit != simple.Order[0] || simple.Since != 0 {
		t.Errorf("simple: %+v", simple)
	}

	first := climbOf(climbOver(slices.Concat(many(1, 1, "3.9.1", "4.0.1"), many(2, 11, "3.9.1"))))
	check("first broker alone", first, "3.9.1", "4.0.1", "going", 1, 11, 0)

	forgotten := climbOf(climbOver(slices.Concat(many(1, 11, "3.9", "4.0"), many(12, 1, "3.9"))))
	check("forgotten", forgotten, "3.9", "4.0", "going", 11, 1, 0)

	declared := climbOver(slices.Concat(many(1, 2, "3.9.1", "4.0.1"), many(3, 3, "3.9.1")))
	declared.Declared = &ClimbDeclared{ID: 7, At: 5 * climbMin, Unit: "rack", Version: "4.1.0"}
	declared.MixedSince = 3 * climbMin
	c := climbOf(declared)
	check("declared version", c, "3.9.1", "4.1.0", "going", 0, 5, 0)
	if c.Since != 5*climbMin || c.Unit != "rack" || len(c.Order) != 3 || c.Declared.ID != 7 {
		t.Errorf("declared: %+v", c)
	}

	big := climbOf(climbOver(slices.Concat(many(1, 31, "3.9.1", "4.0.1"), many(32, 60, "3.9.1"), many(92, 4, "3.8.1"), many(96, 1, "4.1.0"))))
	check("96 brokers", big, "3.9.1", "4.0.1", "going", 31, 64, 5)

	all := climbOver(many(1, 6, "3.9.1", "4.0.1"))
	all.Finalized = "3.9"
	c = climbOf(all)
	check("all arrived", c, "3.9.1", "4.0.1", "to_finalize", 6, 0, 0)
	if c.Since != 20*climbMin || c.Next != nil {
		t.Errorf("all arrived, since the first stop: %+v", c)
	}
	for i := range all.Brokers {
		all.Brokers[i].Stops = nil
	}
	if c = climbOf(all); c.Since != 0 {
		t.Errorf("no stop known: %+v", c)
	}
	all.Finalized = "4.0"
	if c = climbOf(all); c != nil {
		t.Errorf("one version, finalised: no climb: %+v", c)
	}
	never := climbOver(many(1, 6, "4.0"))
	never.Finalized = "3.9"
	check("finalised below, never seen climbing", climbOf(never), "3.9", "4.0", "to_finalize", 6, 0, 0)

	half := climbOf(climbOver(slices.Concat(many(1, 2, "3.9.1", "4.0.1"), many(3, 1, "3.9.1", "4.0"), many(4, 1, "3.9.1"))))
	check("fix half read", half, "3.9.1", "4.0.1", "going", 3, 1, 0)
	if half.PatchUnread != 1 {
		t.Errorf("fix half read: %+v", half)
	}

	unread := climbOf(climbOver(slices.Concat(many(1, 2, "3.9.1", "4.0.1"), many(3, 1, "3.9.1"), many(4, 1, ""))))
	check("one unread", unread, "3.9.1", "4.0.1", "going", 2, 1, 0)
	if !slices.Equal(unread.Unread, []int32{4}) || !slices.Equal(climbIDs(unread.Left), []int32{3}) {
		t.Errorf("unread: %+v", unread)
	}

	// Two facts: the units of an operation, each with its stop, date the end.
	two := climbOver(slices.Concat(many(1, 2, "3.9.1", "4.0.1"), many(3, 2, "3.9.1")))
	two.Declared = &ClimbDeclared{ID: 1, At: climbMin, Unit: "broker", Version: "4.0.1"}
	two.Units = []store.OperationUnit{
		{Unit: "1", State: store.UnitChecked, Down: 10 * climbMin, Back: 12 * climbMin, Synced: 15 * climbMin},
		{Unit: "2", State: store.UnitChecked, Down: 20 * climbMin, Back: 22 * climbMin, Synced: 25 * climbMin},
		{Unit: "3", State: store.UnitDown, Down: two.Now - climbMin},
		{Unit: "4", State: store.UnitPending},
	}
	two.Parallel = 1
	c = climbOf(two)
	want := operations.Forecast(operations.ForecastInput{Now: two.Now, Parallel: 1,
		Done:    []operations.Stop{{Unit: "1", Down: 10 * climbMin, Back: 12 * climbMin, Synced: 15 * climbMin}, {Unit: "2", Down: 20 * climbMin, Back: 22 * climbMin, Synced: 25 * climbMin}},
		Running: []operations.Stop{{Unit: "3", Down: two.Now - climbMin}}, Left: []string{"4"}}).EndMs
	if want == 0 || c.End != want || c.Next == nil || c.Next.Unit != "4" {
		t.Errorf("two facts: end %d want %d, %+v", c.End, want, c)
	}
	two.Live = false
	if c = climbOf(two); c.Order != nil || c.End != 0 || c.EveryMs != 0 || c.Next != nil {
		t.Errorf("a past date: %+v", c)
	}
}

// A broker that climbed and then stopped, or whose version is not read, keeps the finalisation closed.
func TestClimbStoppedBrokerWaits(t *testing.T) {
	in := climbOver(many(1, 12, "3.9.2", "4.0.0"))
	in.Finalized = "3.9"
	in.Brokers[11].Stops = append(in.Brokers[11].Stops, VersionStop{From: in.Now - climbMin})
	c := climbOf(in)
	if c.State != ClimbGoing || len(c.Done) != 11 || !slices.Equal(c.Down, []int32{12}) {
		t.Fatalf("stopped after climbing: %+v", c)
	}
	features := &source.Topology{Features: &kafkaclient.Features{MetadataVersion: "3.9-IV0"}}
	if got := kafkaLinesOf(features, in.Brokers, false); got.Finalized == nil || got.Finalized.Can != "" {
		t.Errorf("a stopped broker: nothing can be finalised: %+v", got.Finalized)
	}
	in.Brokers[11].Stops[len(in.Brokers[11].Stops)-1].To = in.Now
	if c = climbOf(in); c.State != ClimbToFinalize || len(c.Down) != 0 {
		t.Errorf("back: %+v", c)
	}
	if got := kafkaLinesOf(features, in.Brokers, false); got.Finalized.Can != "4.0" {
		t.Errorf("back: %+v", got.Finalized)
	}
}
