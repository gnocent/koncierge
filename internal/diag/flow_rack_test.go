package diag

import (
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
)

// A reader without a rack is not read from another rack, nor from its own: the flow says it is not known.
func TestFlowUnknownRack(t *testing.T) {
	in, _ := simInput(t, "small")
	for i := range in.Topology.Groups {
		for j := range in.Topology.Groups[i].Members {
			in.Topology.Groups[i].Members[j].Rack = ""
		}
	}
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{})
	if g := node(fl.Groups, "gf:billing"); g == nil || g.Copies == nil || g.Copies.UnknownRack != 6 || g.Copies.CrossRack != 0 {
		t.Errorf("billing: %+v", g.Copies)
	}
}
