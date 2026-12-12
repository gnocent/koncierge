package export

import (
	"context"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// shareFixture is the fixture with three share groups: share-ok (1 410 messages not acknowledged on
// the topic orders), share-idle (nothing waits), and share-denied, whose lag the broker did not give.
// A share group has no commit, and no speed or delay in seconds.
func shareFixture() Input {
	in := fixture()
	topo := in.Snapshot.Topology
	topo.Groups = append(topo.Groups,
		source.Group{Name: "share-ok", State: "Stable", Type: "share", Members: []source.Member{{ID: "m1"}}},
		source.Group{Name: "share-idle", State: "Stable", Type: "share", Members: []source.Member{{ID: "m1"}}},
		source.Group{Name: "share-denied", State: "Empty", Type: "share"})
	in.Snapshot.Offsets.Share = map[string]source.ShareLag{
		"share-ok": {Topics: map[string]map[int32]source.SharePartition{"orders": {
			0: {Start: 0, Lag: 1000}, 1: {Start: 0, Lag: 410}, 2: {Start: 0, Lag: 0}}}},
		"share-idle":   {Topics: map[string]map[int32]source.SharePartition{"orders": {0: {Start: 0, Lag: 0}}}},
		"share-denied": {Unreadable: "GROUP_AUTHORIZATION_FAILED: Group authorization failed."},
	}
	in.Lags = append(in.Lags,
		diag.GroupLag{Group: "share-ok", Topic: "orders", Lag: 1410, RateUnknown: true},
		diag.GroupLag{Group: "share-idle", Topic: "orders", Lag: 0, RateUnknown: true},
		diag.GroupLag{Group: "share-denied", Topic: "orders", RateUnknown: true, Unreadable: "GROUP_AUTHORIZATION_FAILED: Group authorization failed."})
	return in
}

func shareGroup(t *testing.T, f Frame, id string) Group {
	t.Helper()
	for _, g := range f.Groups {
		if g.ID == id {
			return g
		}
	}
	t.Fatalf("no group %s in the frame", id)
	return Group{}
}

func sharePair(t *testing.T, f Frame, id string) Pair {
	t.Helper()
	for _, p := range f.Pairs {
		if p.Group == id {
			return p
		}
	}
	t.Fatalf("no pair of %s in the frame", id)
	return Pair{}
}

// A share group exports the lag the broker counts: its total and its lag on the topic; one it could not
// read has none (unknown, never 0), and none has a delay in seconds.
func TestTheFrameCarriesTheLagOfAShareGroup(t *testing.T) {
	f := Build(shareFixture(), 1_000_000)
	if g := shareGroup(t, f, "share-ok"); g.Lag != 1410 || g.Behind != nil || g.Read != Unknown {
		t.Errorf("share-ok: %+v, the lag of the broker is 1410", g)
	}
	if p := sharePair(t, f, "share-ok"); p.Lag != 1410 || p.Behind != nil || p.Read != Unknown {
		t.Errorf("share-ok on orders: %+v", p)
	}
	if g := shareGroup(t, f, "share-idle"); g.Lag != 0 {
		t.Errorf("share-idle: %+v", g)
	}
	if g := shareGroup(t, f, "share-denied"); g.Lag != Unknown || g.Behind != nil {
		t.Errorf("share-denied: %+v, its lag was not read", g)
	}
	if p := sharePair(t, f, "share-denied"); p.Lag != Unknown {
		t.Errorf("share-denied on orders: %+v, its lag was not read", p)
	}
	// The groups of the other types are as they were.
	if g := shareGroup(t, f, "g1"); g.Lag != 300+0 {
		t.Errorf("g1: %+v", g)
	}
}

// What the sinks send: OTLP and Elastic give the lag of the share group, none for the one not read, and
// no delay in seconds for any.
func TestTheSinksSendTheLagOfAShareGroup(t *testing.T) {
	f := Build(shareFixture(), 1_000_000)

	rc := newOTLPFake(t)
	s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	if err := s.SendMetrics(context.Background(), []Frame{f}); err != nil {
		t.Fatal(err)
	}
	v := rc.metricsOf("Production")
	if got, ok := v.value("kafka.consumer_group.lag_total", pk("group", "share-ok")); !ok || got != 1410 {
		t.Errorf("OTLP lag_total of share-ok: %v, %v", got, ok)
	}
	if got, ok := v.value("kafka.consumer_group.lag_sum", pk("group", "share-ok", "topic", "orders")); !ok || got != 1410 {
		t.Errorf("OTLP lag_sum of share-ok on orders: %v, %v", got, ok)
	}
	if got, ok := v.value("kafka.consumer_group.lag_total", pk("group", "share-denied")); ok {
		t.Errorf("OTLP lag_total of share-denied sent: %v", got)
	}
	if got, ok := v.value("kafka.consumer_group.lag_sum", pk("group", "share-denied", "topic", "orders")); ok {
		t.Errorf("OTLP lag_sum of share-denied sent: %v", got)
	}
	for _, name := range []string{"kafka.consumer_group.lag_seconds.lower", "kafka.consumer_group.lag_seconds.upper"} {
		for _, id := range []string{"share-ok", "share-idle", "share-denied"} {
			if got, ok := v.value(name, pk("group", id)); ok {
				t.Errorf("OTLP %s of %s sent: %v", name, id, got)
			}
		}
	}

	lines := collectDocs(t, f)
	group := func(id string) map[string]any {
		t.Helper()
		return only(t, id, pick(byDataset(lines, "koncierge.group"), "koncierge.group", "kafka.consumergroup.id", id))
	}
	expect(t, "Elastic share-ok", group("share-ok"), map[string]any{"kafka.consumergroup.lag_sum": 1410, "kafka.lag.seconds_lower": nil})
	expect(t, "Elastic share-idle", group("share-idle"), map[string]any{"kafka.consumergroup.lag_sum": 0, "kafka.lag.seconds_lower": nil})
	expect(t, "Elastic share-denied", group("share-denied"), map[string]any{"kafka.consumergroup.lag_sum": nil, "kafka.lag.seconds_lower": nil})
	for _, l := range byDataset(lines, "koncierge.lag") {
		g, _ := at(l.Doc, "kafka.consumergroup.id")
		switch g {
		case "share-ok":
			expect(t, "Elastic lag of share-ok", l.Doc, map[string]any{"kafka.lag.offsets_sum": 1410, "kafka.lag.seconds_lower": nil, "kafka.lag.method": nil})
		case "share-idle":
			expect(t, "Elastic lag of share-idle", l.Doc, map[string]any{"kafka.lag.offsets_sum": 0, "kafka.lag.seconds_lower": nil, "kafka.lag.method": nil})
		case "share-denied":
			expect(t, "Elastic lag of share-denied", l.Doc, map[string]any{"kafka.lag.offsets_sum": nil, "kafka.lag.seconds_lower": nil, "kafka.lag.method": nil})
		}
	}
}
