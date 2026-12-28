package assistant

import (
	"strings"
	"testing"
)

// A screen narrowed to one thing by its address (web/src/lib/zoomOn.ts): the assistant opens the same one.
func TestOpenScreenNarrowed(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	for args, want := range map[string]string{
		// The Partitions and Consumers tabs of a topic.
		`{"screen":"topic","topic":"orders","tab":"partitions","broker":2}`:               "/c/demo/t/orders?broker=2&lu=broker%3A2&tab=partitions",
		`{"screen":"topic","topic":"orders","tab":"placement","broker":"2"}`:              "/c/demo/t/orders?broker=2&lu=broker%3A2&tab=partitions",
		`{"screen":"topic","topic":"orders","tab":"partitions","broker":2,"partition":0}`: "/c/demo/t/orders?broker=2&lu=partition%3A0&tab=partitions",
		`{"screen":"topic","topic":"orders","tab":"consumers","group":"billing"}`:         "/c/demo/t/orders?group=billing&lu=group%3Abilling&tab=consumers",
		// A consumer group, on the tabs that read q.
		`{"screen":"group","group":"billing","q":"orders"}`:                   "/c/demo/g/billing?q=orders",
		`{"screen":"group","group":"billing","view":"members","q":"kafka-a"}`: "/c/demo/g/billing?q=kafka-a&view=members",
		// The replicas of a broker.
		`{"screen":"broker","broker":2,"tab":"replicas","family":"orders"}`: "/c/demo/b/2?family=orders&lu=family%3Aorders&tab=replicas",
		`{"screen":"broker","broker":2,"tab":"replicas","topic":"orders"}`:  "/c/demo/b/2?lu=topic%3Aorders&tab=replicas&topic=orders",
		// A receiving broker of Reassignments.
		`{"screen":"moves","broker":2}`: "/c/demo/moves?broker=2&lu=broker%3A2",
		// The flow by broker.
		`{"screen":"flow","broker":2}`:                        "/c/demo/flow?broker=2&lu=broker%3A2&view=physical",
		`{"screen":"flow","broker":"2, 1,2","physical":true}`: "/c/demo/flow?broker=1%2C2&view=physical",
		// The events of one object.
		`{"screen":"events","subject":"orders","of":"topic"}`:        "/c/demo/events?of=topic&subject=orders",
		`{"screen":"events","subject":"billing","of":"group"}`:       "/c/demo/events?of=group&subject=billing",
		`{"screen":"events","subject":"2","of":"broker"}`:            "/c/demo/events?of=broker&subject=2",
		`{"screen":"events","subject":"main/sink","of":"connector"}`: "/c/demo/events?of=connector&subject=main%2Fsink",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: %v, want %s", args, out["link"], want)
		}
	}
	// The tab Consumers keeps the screen of the topic.
	if out := b.run("open_screen", `{"screen":"topic","topic":"orders","tab":"consumers","group":"billing"}`); out["screen"] != "topic" {
		t.Errorf("screen %v, want topic", out["screen"])
	}
	for args, msg := range map[string]string{
		`{"screen":"topic","topic":"orders","broker":2}`:                        "goes with the tab partitions",
		`{"screen":"topic","topic":"orders","tab":"partitions","broker":"1,2"}`: "one broker alone",
		`{"screen":"group","group":"billing","view":"activity","q":"orders"}`:   "does not go with the view activity",
		`{"screen":"broker","broker":2,"family":"orders"}`:                      "goes with the tab replicas",
		`{"screen":"broker","broker":2,"tab":"replicas","topic":"nope"}`:        "not_found",
		`{"screen":"moves","broker":"x"}`:                                       "broker must be",
		`{"screen":"flow","broker":"a"}`:                                        "broker must be",
		`{"screen":"events","of":"topic"}`:                                      "needs a subject",
		`{"screen":"events","subject":"orders","of":"rack"}`:                    "of of the screen events",
		`{"screen":"events","subject":"orders","of":"broker"}`:                  "broker number",
		`{"screen":"events","subject":"sink","of":"connector"}`:                 "connect/name",
	} {
		if _, err := b.try("open_screen", args); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want %q", args, err, msg)
		}
	}
}
