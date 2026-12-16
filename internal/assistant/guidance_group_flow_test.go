package assistant

import "testing"

// The flow of a consumer group is on its Description (the sankey), not on its
// Activity: view=flow alone opens the Activity, and only the highlight of the
// flow zooms on the reading of a group that reads one topic.
func TestOpenScreenGroupFlowAnchor(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: gestes\n")
	b.collect(4)
	for args, want := range map[string]string{
		// Several topics read: the flow of the group, on its Description.
		`{"screen":"group","group":"billing-sink","highlight":"flow"}`: "/c/demo/g/billing-sink?hl=flow&view=description",
		// view=flow alone is the Activity of the group, with no highlight.
		`{"screen":"group","group":"billing-sink","view":"flow"}`: "/c/demo/g/billing-sink?view=flow",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: %v, want %s", args, out["link"], want)
		}
	}
	// The diagnosis that opens the flow of such a group lights it on the Description too; its plain flow link stays the Activity.
	if d := b.run("diagnose_group", `{"group":"billing-sink","open":true}`); d["opened_link"] != "/c/demo/g/billing-sink?hl=flow&view=description" || d["flow_link"] != "/c/demo/g/billing-sink?view=flow" {
		t.Errorf("diagnosis of a group of several topics: opened %v, flow %v", d["opened_link"], d["flow_link"])
	}
	// One topic read: view=flow stays on the Activity, it does not open the crossing.
	one := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	one.collect(4)
	if out := one.run("open_screen", `{"screen":"group","group":"billing","view":"flow"}`); out["link"] != "/c/demo/g/billing?view=flow" || out["zoomed"] != nil {
		t.Errorf("view=flow on a group of one topic: %v", out)
	}
	// A share group has no Description, so no flow anchor: its first view, the Lag.
	share := newBench(t, topologieYAML)
	share.collect(4)
	if out := share.run("open_screen", `{"screen":"group","group":"mail-queue","highlight":"flow"}`); out["link"] != "/c/demo/g/mail-queue?hl=flow&view=topics" {
		t.Errorf("share group: %v", out["link"])
	}
}
