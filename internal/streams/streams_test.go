package streams

import (
	"fmt"
	"slices"
	"testing"
)

func topics(parts int, names ...string) []Topic {
	out := make([]Topic, len(names))
	for i, n := range names {
		out[i] = Topic{Name: n, Partitions: parts}
	}
	return out
}

func find(t *testing.T, apps []Application, name string) Application {
	t.Helper()
	for _, a := range apps {
		if a.Name == name {
			return a
		}
	}
	t.Fatalf("no application %q among %d", name, len(apps))
	return Application{}
}

func names(apps []Application) []string {
	var out []string
	for _, a := range apps {
		out = append(out, a.Name)
	}
	return out
}

// The cases of the mock-up: a certain application of two sub-topologies, a probable one on an
// empty group, one without repartition, and a repartition read by a second group.
func TestMockupCases(t *testing.T) {
	const rep = "orders-enricher-KSTREAM-AGGREGATE-0000000004-repartition"
	in := Input{
		Topics: slices.Concat(
			topics(12, "orders.v2.events", "payments.card-auth", rep, "orders-enricher-orders-store-changelog", "orders-enricher-orders-dedup-store-changelog"),
			topics(6, "customers.v1.profiles", "orders-enricher-orders-by-customer-store-changelog", "fraud-scoring-stream-scores-store-changelog", "payments.card-auth.dlq"),
			topics(24, "billing.invoices.v1", "legacy-billing-sync-invoice-state-store-changelog"),
			[]Topic{{Name: "__consumer_offsets", Partitions: 50, Internal: true}},
		),
		Groups: []Group{
			{Name: "orders-enricher", State: "Stable", ProtocolType: "consumer", Protocol: "stream", Members: 3,
				Reads: []string{"orders.v2.events", "payments.card-auth", "customers.v1.profiles", rep, "__consumer_offsets"}},
			{Name: "fraud-scoring-stream", State: "Rebalancing", ProtocolType: "consumer", Protocol: "stream", Members: 2,
				Reads: []string{"payments.card-auth", "customers.v1.profiles"}},
			{Name: "legacy-billing-sync", State: "Empty", ProtocolType: "consumer", Reads: []string{"billing.invoices.v1"}},
			{Name: "orders-enricher-canary", State: "Stable", ProtocolType: "consumer", Protocol: "roundrobin", Members: 1, Reads: []string{rep}},
			{Name: "billing", State: "Stable", ProtocolType: "consumer", Protocol: "roundrobin", Reads: []string{"billing.invoices.v1"}},
		},
		LagsKnown: true,
		Lags: []Lag{
			{"orders-enricher", "orders.v2.events", 1204}, {"orders-enricher", "payments.card-auth", 0},
			{"orders-enricher", "customers.v1.profiles", 212}, {"orders-enricher", rep, 3870},
			{"orders-enricher-canary", rep, 61},
			{"fraud-scoring-stream", "payments.card-auth", 18204},
			{"legacy-billing-sync", "billing.invoices.v1", 412903},
			{"billing", "billing.invoices.v1", 7},
		},
		Written: map[string][]string{"orders-enricher": {"orders.v2.enriched", "orders-enricher-orders-store-changelog"}},
	}
	apps := Deduce(in)
	if got := names(apps); !slices.Equal(got, []string{"fraud-scoring-stream", "legacy-billing-sync", "orders-enricher"}) {
		t.Fatalf("applications = %v", got)
	}

	o := find(t, apps, "orders-enricher")
	if o.Confidence != Certain || o.Basis != BasisAssignor {
		t.Errorf("orders-enricher: %s by %s", o.Confidence, o.Basis)
	}
	if len(o.Subtopologies) != 2 || len(o.Repartitions) != 1 {
		t.Fatalf("subtopologies %d, repartitions %d", len(o.Subtopologies), len(o.Repartitions))
	}
	r := o.Repartitions[0]
	if r.Topic != rep || r.Name != "KSTREAM-AGGREGATE-0000000004" || r.From != 0 || r.To != 1 || !r.Certain || r.Lag != 3870 || r.Partitions != 12 {
		t.Errorf("repartition = %+v", r)
	}
	if o.Subtopologies[1].Reads != rep || o.Subtopologies[1].Partitions != 12 || o.Subtopologies[0].Partitions != 12 {
		t.Errorf("subtopologies = %+v", o.Subtopologies)
	}
	if len(o.Stores) != 3 {
		t.Fatalf("stores = %+v", o.Stores)
	}
	for _, s := range o.Stores {
		if !s.Approx {
			t.Errorf("store %s should be approximate: no repartition of its name", s.Name)
		}
	}
	// The sources: what the group reads outside its own and outside Kafka's internal topics.
	var src []string
	for _, s := range o.Sources {
		src = append(src, s.Topic)
	}
	if !slices.Equal(src, []string{"customers.v1.profiles", "orders.v2.events", "payments.card-auth"}) {
		t.Errorf("sources = %v", src)
	}
	if o.Sources[0].Lag != 212 || o.Sources[0].Partitions != 6 {
		t.Errorf("source = %+v", o.Sources[0])
	}
	if o.Lag != 1204+212+3870 || !o.LagKnown {
		t.Errorf("lag = %d (known %v)", o.Lag, o.LagKnown)
	}
	// The outputs: the topic the application writes, not its own changelog.
	if !o.WrittenSeen || !slices.Equal(o.Written, []string{"orders.v2.enriched"}) {
		t.Errorf("written = %v seen %v", o.Written, o.WrittenSeen)
	}
	if slices.Contains(o.Blind, BlindWritesUnseen) {
		t.Errorf("blind = %v", o.Blind)
	}
	// The second reader of the repartition.
	if len(o.Anomalies) != 1 || o.Anomalies[0] != (Anomaly{Topic: rep, Group: "orders-enricher-canary", Lag: 61}) {
		t.Errorf("anomalies = %+v", o.Anomalies)
	}
	for _, code := range []string{BlindStatelessNodes, BlindSubtopologiesMin, BlindStoresWithoutLog} {
		if !slices.Contains(o.Blind, code) {
			t.Errorf("blind lacks %s: %v", code, o.Blind)
		}
	}

	// A group emptied with its changelog: only its name says it.
	l := find(t, apps, "legacy-billing-sync")
	if l.Confidence != Probable || l.Basis != BasisNames || l.State != "Empty" || l.Members != 0 {
		t.Errorf("legacy: %+v", l)
	}
	if len(l.Subtopologies) != 1 || len(l.Stores) != 1 || l.Stores[0].Approx || l.Stores[0].Subtopology != 0 || l.Stores[0].Name != "invoice-state-store" {
		t.Errorf("legacy structure: %+v", l)
	}
	if l.Lag != 412903 || l.WrittenSeen || !slices.Contains(l.Blind, BlindWritesUnseen) || len(l.Anomalies) != 0 {
		t.Errorf("legacy: lag %d seen %v blind %v", l.Lag, l.WrittenSeen, l.Blind)
	}

	// Without repartition: one sub-topology, a store, and the lag of the group.
	f := find(t, apps, "fraud-scoring-stream")
	if f.Confidence != Certain || len(f.Subtopologies) != 1 || len(f.Repartitions) != 0 || f.Lag != 18204 || len(f.Stores) != 1 {
		t.Errorf("fraud: %+v", f)
	}
	if f.Subtopologies[0].Stores[0] != "scores-store" {
		t.Errorf("fraud stores = %v", f.Subtopologies[0].Stores)
	}
}

// WordCountDemo: streams-wordcount reads streams-plaintext-input, its internal topics are the
// repartition and the changelog of counts-store.
func TestWordCountDemo(t *testing.T) {
	const rep = "streams-wordcount-counts-store-repartition"
	const clog = "streams-wordcount-counts-store-changelog"
	in := Input{
		Topics: topics(1, "streams-plaintext-input", "streams-wordcount-output", rep, clog),
		Groups: []Group{{Name: "streams-wordcount", State: "Stable", ProtocolType: "consumer", Protocol: "stream", Members: 1,
			Reads: []string{"streams-plaintext-input", rep}}},
	}
	apps := Deduce(in)
	if len(apps) != 1 {
		t.Fatalf("applications = %v", names(apps))
	}
	a := apps[0]
	if a.Confidence != Certain || len(a.Subtopologies) < 2 {
		t.Errorf("confidence %s, %d sub-topologies", a.Confidence, len(a.Subtopologies))
	}
	if len(a.Stores) != 1 || a.Stores[0].Name != "counts-store" || a.Stores[0].Subtopology != 1 || a.Stores[0].Approx {
		t.Errorf("stores = %+v", a.Stores)
	}
	if !slices.Equal(a.Subtopologies[1].Stores, []string{"counts-store"}) || a.Subtopologies[1].Reads != rep {
		t.Errorf("subtopology 1 = %+v", a.Subtopologies[1])
	}
	if len(a.Sources) != 1 || a.Sources[0].Topic != "streams-plaintext-input" {
		t.Errorf("sources = %+v", a.Sources)
	}
	if a.LagKnown || a.WrittenSeen || len(a.Anomalies) != 0 {
		t.Errorf("lag known %v, written seen %v, anomalies %v", a.LagKnown, a.WrittenSeen, a.Anomalies)
	}
	// With no assignor, the commits on its repartition still make it certain.
	in.Groups[0].Protocol, in.Groups[0].ProtocolType = "", ""
	if a := Deduce(in)[0]; a.Confidence != Certain || a.Basis != BasisCommits {
		t.Errorf("by commits: %s by %s", a.Confidence, a.Basis)
	}
	// Without both, a name only.
	in.Groups[0].Reads = []string{"streams-plaintext-input"}
	if a := Deduce(in)[0]; a.Confidence != Probable || a.Repartitions[0].Certain || !slices.Contains(a.Blind, BlindNoPositionsOnLinks) {
		t.Errorf("by names: %+v", a)
	}
}

// The longest prefix that names a group is the application, whatever the groups that share
// the start of its name.
func TestTrickyNames(t *testing.T) {
	in := Input{
		Topics: topics(3,
			"a-b-orders-changelog", // a-b, store orders (and not a, store b-orders)
			"a-b-orders-repartition",
			"a-c-changelog", // a, store c: a-c is no group
			"a-b-changelog", // a, store b: a-b is a group but its store would have no name
			"x-changelog",   // no store name: no application
			"y-z-changelog", // no group y
		),
		Groups: []Group{
			{Name: "a", ProtocolType: "consumer"}, {Name: "a-b", ProtocolType: "consumer"},
			{Name: "x", ProtocolType: "consumer"},
		},
	}
	apps := Deduce(in)
	if got := names(apps); !slices.Equal(got, []string{"a", "a-b"}) {
		t.Fatalf("applications = %v", got)
	}
	ab := find(t, apps, "a-b")
	if len(ab.Stores) != 1 || ab.Stores[0].Name != "orders" || len(ab.Repartitions) != 1 || ab.Stores[0].Subtopology != 1 {
		t.Errorf("a-b = %+v", ab)
	}
	var stores []string
	for _, s := range find(t, apps, "a").Stores {
		stores = append(stores, s.Name)
	}
	slices.Sort(stores)
	if !slices.Equal(stores, []string{"b", "c"}) {
		t.Errorf("a stores = %v", stores)
	}
}

// A group that declares the assignor but owns no internal topic is an application whose
// structure is not known; a plain group is none.
func TestStatelessAndPlain(t *testing.T) {
	in := Input{
		Topics: topics(4, "in", "out"),
		Groups: []Group{
			{Name: "tiny", State: "Stable", ProtocolType: "consumer", Protocol: "stream", Members: 1, Reads: []string{"in"}},
			{Name: "plain", State: "Stable", ProtocolType: "consumer", Protocol: "range", Reads: []string{"in"}},
			{Name: "other", State: "Stable", ProtocolType: "connect", Protocol: "stream"},
		},
	}
	apps := Deduce(in)
	if len(apps) != 1 || apps[0].Name != "tiny" {
		t.Fatalf("applications = %v", names(apps))
	}
	a := apps[0]
	if len(a.Subtopologies) != 1 || len(a.Stores) != 0 || !slices.Contains(a.Blind, BlindStructureUnknown) {
		t.Errorf("tiny = %+v", a)
	}
	if Deduce(Input{Topics: topics(1, "in"), Groups: []Group{{Name: "g"}}}) != nil {
		t.Error("no application expected")
	}
}

// Many repartitions form a chain in the order of their names; a store goes to the
// sub-topology that reads its repartition.
func TestChain(t *testing.T) {
	var tp []Topic
	var reads []string
	for i := 0; i < 11; i++ {
		r := fmt.Sprintf("wide-s%02d-repartition", i)
		tp = append(tp, Topic{Name: r, Partitions: 4}, Topic{Name: fmt.Sprintf("wide-s%02d-changelog", i), Partitions: 4})
		reads = append(reads, r)
	}
	slices.Reverse(tp)
	a := Deduce(Input{Topics: tp, Groups: []Group{{Name: "wide", ProtocolType: "consumer", Protocol: "stream", Reads: reads}}})[0]
	if len(a.Subtopologies) != 12 || len(a.Repartitions) != 11 {
		t.Fatalf("%d subtopologies, %d repartitions", len(a.Subtopologies), len(a.Repartitions))
	}
	for i, s := range a.Stores {
		if s.Subtopology != i+1 || s.Approx {
			t.Errorf("store %d = %+v", i, s)
		}
	}
	if a.Repartitions[3].Name != "s03" || a.Repartitions[3].From != 3 || a.Repartitions[3].To != 4 {
		t.Errorf("repartition 3 = %+v", a.Repartitions[3])
	}
	if slices.Contains(a.Blind, BlindNoPositionsOnLinks) {
		t.Errorf("every link is proven: %v", a.Blind)
	}
}

// A store without the repartition of its name goes to the first sub-topology that reads as
// many partitions, approximately, else to the first.
func TestStoreByPartitions(t *testing.T) {
	in := Input{
		Topics: []Topic{{Name: "in", Partitions: 6}, {Name: "app-k-repartition", Partitions: 12},
			{Name: "app-s1-changelog", Partitions: 12}, {Name: "app-s2-changelog", Partitions: 6}, {Name: "app-s3-changelog", Partitions: 9}},
		Groups: []Group{{Name: "app", ProtocolType: "consumer", Protocol: "stream", Reads: []string{"in", "app-k-repartition"}}},
	}
	a := Deduce(in)[0]
	got := map[string]Store{}
	for _, s := range a.Stores {
		got[s.Name] = s
	}
	if s := got["s1"]; s.Subtopology != 1 || !s.Approx {
		t.Errorf("s1 = %+v", s)
	}
	if s := got["s2"]; s.Subtopology != 0 || !s.Approx {
		t.Errorf("s2 = %+v", s)
	}
	if s := got["s3"]; s.Subtopology != 0 || !s.Approx {
		t.Errorf("s3 (no match) = %+v", s)
	}
}

// The lag of an abandoned topic (a repartition left by an old topology) is no lag of the application.
func TestAbandonedTopicsDoNotAddToTheLag(t *testing.T) {
	const old, cur = "app-KSTREAM-AGGREGATE-0000000004-repartition", "app-KSTREAM-AGGREGATE-0000000009-repartition"
	in := Input{
		Topics:    topics(4, "in", old, cur),
		Groups:    []Group{{Name: "app", State: "Stable", ProtocolType: "consumer", Protocol: "stream", Members: 1, Reads: []string{"in", cur}}},
		LagsKnown: true,
		Lags:      []Lag{{"app", "in", 10}, {"app", cur, 5}, {"app", old, 9000}},
	}
	in.Abandoned = map[string]bool{old: true}
	if a := find(t, Deduce(in), "app"); a.Lag != 15 {
		t.Fatalf("lag %d", a.Lag)
	}
}

// A topic without a position of the group has no lag: it is said unknown, not told as 0.
func TestALagWithoutPositionIsNotZero(t *testing.T) {
	const repart = "app-KSTREAM-AGGREGATE-0000000004-repartition"
	in := Input{
		Topics:    topics(4, "in", "other", repart),
		Groups:    []Group{{Name: "app", State: "Stable", ProtocolType: "consumer", Protocol: "stream", Members: 1, Reads: []string{"in", "other"}}},
		LagsKnown: true,
		Lags:      []Lag{{"app", "in", 0}},
	}
	a := find(t, Deduce(in), "app")
	if len(a.Sources) != 2 || !a.Sources[0].LagKnown || a.Sources[1].LagKnown || len(a.Repartitions) != 1 || a.Repartitions[0].LagKnown {
		t.Fatalf("sources %+v, repartitions %+v", a.Sources, a.Repartitions)
	}
}
