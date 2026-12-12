package diag

import (
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
)

// A group node says the state its group has in Kafka, as it was read, and the node of a family of groups none.
func TestTheStateOfAGroupNode(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	in := flowInput()
	// A name that Koncierge does not list is given as Kafka rendered it (the screen says it unknown and keeps the raw name in its bubble).
	in.Topology.Groups[0].State = "Sleepy"
	in.Topology.Groups[2].State = "Reconciling"
	for group, want := range map[string]string{"agg-clicks": "Sleepy", "analytics": "Empty", "billing": "Reconciling"} {
		fl := BuildFlow(in, f, FlowQuery{Group: group})
		n := node(fl.Groups, "g:"+group)
		if n == nil || n.GroupState != want {
			t.Errorf("%s: state %+v, want %s", group, n, want)
		}
	}
	if fl := BuildFlow(in, f, FlowQuery{}); node(fl.Groups, "gf:billing").GroupState != "" {
		t.Error("a family of groups has no state of its own")
	}
	// The slope is in the catch-up of the node, read in the same formula as everywhere: agg-clicks lags and reads under what is produced.
	fl := BuildFlow(in, f, FlowQuery{Group: "agg-clicks"})
	if n := node(fl.Groups, "g:agg-clicks"); n.CatchUp == nil || n.CatchUp.Trend != TrendRising {
		t.Errorf("agg-clicks rises: %+v", n.CatchUp)
	}
}
