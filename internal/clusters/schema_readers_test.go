package clusters

import (
	"testing"
	"time"

	"koncierge/internal/source"
)

func TestTheOrderOfAnUpdateFollowsTheLevel(t *testing.T) {
	for level, want := range map[string]string{
		"BACKWARD": orderConsumersFirst, "BACKWARD_TRANSITIVE": orderConsumersFirst,
		"FORWARD": orderProducersFirst, "FORWARD_TRANSITIVE": orderProducersFirst,
		"FULL": orderAny, "FULL_TRANSITIVE": orderAny, "NONE": orderNone,
	} {
		if got := orderOfLevel(level); got != want {
			t.Errorf("%s: %s, want %s", level, got, want)
		}
	}
}

func TestThePreviewOfALevelTellsWhoReadsAndKeepsTheFingerprint(t *testing.T) {
	r := compatRig(t)
	p := r.plan(actionBody{Kind: actSchemaCompat, Subject: "orders-value", Level: "FORWARD"})
	sr := p.SchemaReaders
	if sr == nil || sr.Order != orderProducersFirst || sr.Level != "FORWARD" || sr.ReadAt == 0 || len(sr.Topics) != 1 || sr.Topics[0].Name != "orders" || len(sr.Topics[0].Readers) == 0 {
		t.Fatalf("readers: %+v", sr)
	}
	// Following the global level (BACKWARD) again: consumers first.
	if p := r.plan(actionBody{Kind: actSchemaCompat, Subject: "orders-value", Reset: true}); p.SchemaReaders == nil || p.SchemaReaders.Order != orderConsumersFirst {
		t.Errorf("reset: %+v", p.SchemaReaders)
	}
	// A subject with no topic: no topic, no failure.
	if p := r.plan(actionBody{Kind: actSchemaCompat, Subject: "no-topic-at-all-value", Level: "FULL"}); p.SchemaReaders == nil || p.SchemaReaders.Order != orderAny || len(p.SchemaReaders.Topics) != 0 {
		t.Errorf("no topic: %+v", p.SchemaReaders)
	}
	// The global level counts the subjects that follow it, and names no group.
	g := r.plan(actionBody{Kind: actSchemaCompat, Level: "NONE"})
	if g.SchemaReaders == nil || g.SchemaReaders.Order != orderNone || g.SchemaReaders.Followers == nil || *g.SchemaReaders.Followers == 0 || len(g.SchemaReaders.Topics) != 0 {
		t.Errorf("global: %+v", g.SchemaReaders)
	}
	// A group that changes state does not make the preview stale: the readers lie outside the fingerprint.
	r.clk.Advance(time.Minute)
	r.run(2)
	again := r.plan(actionBody{Kind: actSchemaCompat, Subject: "orders-value", Level: "FORWARD"})
	if again.Fingerprint != p.Fingerprint {
		t.Errorf("fingerprint moved")
	}
	if again.SchemaReaders == nil || len(again.SchemaReaders.Topics) != 1 || again.SchemaReaders.ReadAt <= sr.ReadAt {
		t.Errorf("the readers were not read again: %+v", again.SchemaReaders)
	}
}

// One reading measures no speed: the preview then gives none, and says it of each reader.
func TestThePreviewOfALevelSaysNoRateThatIsNotMeasured(t *testing.T) {
	r := rigWith(t, schemasSim)
	topic := func() readersTopic {
		t.Helper()
		sr := r.c.schemaReadersOf(r.ctx, "clickstream-value", "BACKWARD")
		if len(sr.Topics) != 1 || len(sr.Topics[0].Readers) == 0 {
			t.Fatalf("readers: %+v", sr)
		}
		return sr.Topics[0]
	}
	r.run(1)
	if v := topic(); v.Rate != nil || !v.Readers[0].RateUnknown {
		t.Errorf("after one reading: %+v", v)
	}
	r.run(4)
	if v := topic(); v.Rate == nil || *v.Rate == 0 || v.Readers[0].RateUnknown {
		t.Errorf("after five readings: %+v", v)
	}
}

// The preview reads the collection only: not one call to the cluster, whatever the subject or the level.
func TestThePreviewOfReadersAsksNothingOfTheCluster(t *testing.T) {
	r := compatRig(t)
	real := r.c.src
	r.c.src = struct{ source.Source }{} // a call to any method panics: the request fails
	defer func() { r.c.src = real }()
	for _, b := range []actionBody{
		{Kind: actSchemaCompat, Subject: "orders-value", Level: "FORWARD"},
		{Kind: actSchemaCompat, Level: "NONE"},
		{Kind: actSchemaRegister, Subject: "orders-value", Schema: orderCompatible},
	} {
		if p := r.plan(b); p.SchemaReaders == nil {
			t.Errorf("%+v: no readers", b)
		}
	}
}

// A subject that was never detailed is not known to follow the global level: it is said unknown, not counted as a follower.
func TestASubjectNeverDetailedIsUnknownNotAFollower(t *testing.T) {
	r := compatRig(t)
	g := r.plan(actionBody{Kind: actSchemaCompat, Level: "NONE"}).SchemaReaders
	if g.Followers == nil || g.Unknown != 0 || *g.Followers < 2 {
		t.Fatalf("before: %+v", g)
	}
	before := *g.Followers
	r.c.schemaSt.mu.Lock()
	var one string
	for name, st := range r.c.schemaSt.subject {
		if st.Detail.OwnLevel == "" {
			one, st.ReadMs = name, 0
			break
		}
	}
	r.c.schemaSt.mu.Unlock()
	if one == "" {
		t.Fatal("no subject that follows the global level")
	}
	g = r.plan(actionBody{Kind: actSchemaCompat, Level: "NONE"}).SchemaReaders
	if g.Unknown != 1 || g.Followers == nil || *g.Followers != before-1 {
		t.Errorf("after: unknown %d, followers %v (before %d)", g.Unknown, g.Followers, before)
	}
}

func TestThePreviewOfARegistrationTellsWhoReads(t *testing.T) {
	r := compatRig(t)
	p := r.plan(actionBody{Kind: actSchemaRegister, Subject: "orders-value", Schema: orderCompatible})
	if p.SchemaReaders == nil || p.SchemaReaders.Order != orderConsumersFirst || len(p.SchemaReaders.Topics) != 1 {
		t.Errorf("register: %+v", p.SchemaReaders)
	}
}
