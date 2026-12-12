package clusters

import (
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// refusedAs wants the preview of an action refused as 409 with the code, and its execution too.
func (r *rig) refusedAs(code, name string, body actionBody) {
	r.t.Helper()
	status, out := r.post("/api/v1/clusters/demo/actions/plan", body)
	var e struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(out, &e)
	if status != 409 || e.Code != code {
		r.t.Errorf("%s, plan: %d %s", name, status, out)
	}
	if status, out := r.execute(body, "whatever", body.Group); status != 409 || !strings.Contains(string(out), code) {
		r.t.Errorf("%s, execute: %d %s", name, status, out)
	}
}

// The gestures of the group page are refused for a group of the streams type, with a clear code, and
// for a share group as every action on offsets is; a classic group is not refused by the type.
func TestGroupGesturesAreRefusedForStreamsAndShareGroups(t *testing.T) {
	r := rigWith(t, openCluster)
	r.withShare(source.Group{Name: "kstreams", State: "Empty", Type: "streams", ProtocolType: "streams"})
	shift := actionBody{Kind: actOffsetsReset, To: "shift:-1", Topics: []string{"orders"}}
	shift.Group = "kstreams"
	r.refusedAs("streams_group", "relative reset of a streams group", shift)
	shift.Group = "share-g"
	r.refusedAs("share_group", "relative reset of a share group", shift)
	shift.Group = "analytics"
	if status, out := r.post("/api/v1/clusters/demo/actions/plan", shift); status == 409 && strings.Contains(string(out), "_group") {
		t.Errorf("a classic group is not refused by its type: %d %s", status, out)
	}
}
