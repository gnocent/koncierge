package streams

import (
	"slices"
	"testing"
)

func grp(names ...string) []Group {
	out := make([]Group, len(names))
	for i, n := range names {
		out[i] = Group{Name: n, State: "Stable"}
	}
	return out
}

// The leftovers of orders-enricher do not count in the live group orders.
func TestAttachGeneratedNameBelongsToTheApplicationNamedBefore(t *testing.T) {
	in := Input{
		Groups: grp("orders"),
		Topics: topics(3, "orders-agg-changelog", "orders-enricher-KSTREAM-AGGREGATE-STATE-STORE-0000000003-changelog",
			"orders-enricher-KSTREAM-KEY-SELECT-0000000002-repartition"),
	}
	a := find(t, Deduce(in), "orders")
	if len(a.Stores) != 1 || a.Stores[0].Changelog != "orders-agg-changelog" || len(a.Repartitions) != 0 {
		t.Fatalf("orders took what is not its own: %+v", a)
	}
	loose := Unattached(in)
	if len(loose) != 2 || loose[0].App != "orders-enricher" || !loose[0].Generated || !loose[1].Repartition {
		t.Fatalf("loose %+v", loose)
	}
}

// A group that is gone does not give its topics to a shorter group that is there.
func TestAttachGoneGroupKeepsItsTopics(t *testing.T) {
	in := Input{
		Groups:     grp("orders"),
		SeenGroups: []string{"orders", "orders-enricher"},
		Topics:     topics(3, "orders-enricher-totals-changelog", "orders-sum-changelog"),
	}
	a := find(t, Deduce(in), "orders")
	if len(a.Stores) != 1 || a.Stores[0].Name != "sum" {
		t.Fatalf("%+v", a.Stores)
	}
	loose := Unattached(in)
	if len(loose) != 1 || loose[0].App != "orders-enricher" || loose[0].Generated {
		t.Fatalf("%+v", loose)
	}
}

// A name that tells nothing, without a generated part or a group seen, is never listed.
func TestAttachNothingKnownIsNeverListed(t *testing.T) {
	in := Input{Groups: grp("orders"), Topics: topics(3, "audit-changelog", "audit-log-changelog")}
	if l := Unattached(in); len(l) != 0 {
		t.Fatalf("%+v", l)
	}
	if apps := Deduce(in); len(apps) != 0 {
		t.Fatalf("%+v", apps)
	}
}

func TestAttachSupposedWhenAnotherGroupSeenCouldOwn(t *testing.T) {
	in := Input{
		Groups:     grp("orders"),
		SeenGroups: []string{"orders-enricher-v2"},
		Topics:     topics(3, "orders-enricher-totals-changelog", "orders-sum-changelog"),
	}
	a := find(t, Deduce(in), "orders")
	if !slices.Equal(a.Supposed, []string{"orders-enricher-totals-changelog"}) {
		t.Fatalf("supposed %v", a.Supposed)
	}
}

func TestAttachAbandonedTopicsAreOutOfTheApplication(t *testing.T) {
	in := Input{
		Groups:    grp("orders"),
		Topics:    topics(3, "orders-old-changelog", "orders-new-changelog"),
		Abandoned: map[string]bool{"orders-old-changelog": true},
	}
	a := find(t, Deduce(in), "orders")
	if len(a.Stores) != 1 || a.Stores[0].Name != "new" {
		t.Fatalf("%+v", a.Stores)
	}
}

// A repartition judged abandoned that the group still lists in its subscription is not a source of the application.
func TestAttachAbandonedTopicStillReadIsNoSource(t *testing.T) {
	old := "orders-KSTREAM-AGGREGATE-0000000004-repartition"
	g := Group{Name: "orders", State: "Stable", Reads: []string{"orders.events", old}}
	in := Input{Groups: []Group{g}, Topics: topics(3, "orders.events", old, "orders-KSTREAM-AGGREGATE-0000000009-repartition"),
		Abandoned: map[string]bool{old: true}}
	a := find(t, Deduce(in), "orders")
	if len(a.Sources) != 1 || a.Sources[0].Topic != "orders.events" || len(a.Repartitions) != 1 {
		t.Fatalf("sources %+v repartitions %+v", a.Sources, a.Repartitions)
	}
}

// The attacher gives what AppOfTopic gives, for any topic, with the index built once.
func TestTopicAttacherSaysWhatAppOfTopicSays(t *testing.T) {
	attach := TopicAttacher([]string{"orders"}, []string{"orders-enricher"})
	for _, topic := range []string{"orders-KSTREAM-x-changelog", "orders-enricher-agg-repartition", "plain"} {
		if got, want := attach(topic), AppOfTopic(topic, []string{"orders"}, []string{"orders-enricher"}); got != want {
			t.Fatalf("%s: %q %q", topic, got, want)
		}
	}
	if attach("orders-enricher-agg-repartition") != "orders-enricher" {
		t.Fatal("the group seen is searched like the present ones")
	}
}

// The lag of an abandoned repartition is not the application's, and is said apart: Lag + LagLeftOut is the lag of the
// consumer group.
func TestLagLeftOutIsTheLagOfTheAbandonedTopics(t *testing.T) {
	old := "orders-KSTREAM-AGGREGATE-0000000004-repartition"
	g := Group{Name: "orders", State: "Stable", ProtocolType: "consumer", Protocol: "stream", Members: 2, Reads: []string{"orders.events", old}}
	in := Input{Groups: []Group{g}, LagsKnown: true,
		Topics:    topics(3, "orders.events", old),
		Lags:      []Lag{{Group: "orders", Topic: "orders.events", Lag: 1440}, {Group: "orders", Topic: old, Lag: 480}},
		Abandoned: map[string]bool{old: true}}
	a := find(t, Deduce(in), "orders")
	if a.Lag != 1440 || a.LagLeftOut != 480 || a.LagLeftOutTopics != 1 || a.Lag+a.LagLeftOut != 1920 {
		t.Fatalf("lag %d left out %d on %d topics", a.Lag, a.LagLeftOut, a.LagLeftOutTopics)
	}
}
