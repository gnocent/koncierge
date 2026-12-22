package clusters

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

func TestFlowGroupNatures(t *testing.T) {
	groups := map[string]*source.Group{
		"connect-sink": {Name: "connect-sink"},
		"app-streams":  {Name: "app-streams", Protocol: "stream"},
		"billing":      {Name: "billing"},
	}
	f := diag.Flow{Groups: []diag.FlowNode{
		{Kind: diag.NodeGroup, Name: "connect-sink"}, {Kind: diag.NodeGroup, Name: "app-streams"},
		{Kind: diag.NodeGroup, Name: "billing"}, {Kind: diag.NodeGroupFamily, Name: "connect-sink"}, {Kind: diag.NodeGroup, Name: "gone"},
	}}
	flowGroupNatures(&f, func(n string) *source.Group { return groups[n] }, map[string]bool{"connect-sink": true})
	want := []string{"connect", "streams", "", "", ""}
	for i, w := range want {
		if f.Groups[i].Nature != w {
			t.Errorf("node %d: nature %q, want %q", i, f.Groups[i].Nature, w)
		}
	}
}
