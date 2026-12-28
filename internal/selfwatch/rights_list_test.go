package selfwatch

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

// Each right once, what is lacking first, then what the most functions ask; a line to copy for what is missing only.
func TestRightsListEachRightOnce(t *testing.T) {
	out := ComputeRights(RightsInput{ID: "a", Started: true, Actions: true, Reading: &AuthorizedReading{ClusterKnown: true, Cluster: []string{"DescribeConfigs"}}})
	var seen []Need
	for i, r := range out.Rights {
		if slices.Contains(seen, r.Need) || len(r.Functions) == 0 {
			t.Errorf("%v %v", r.Need, r.Functions)
		}
		seen = append(seen, r.Need)
		if (len(r.Copy) > 0) != (r.State == NeedMissing || r.State == NeedPartial) {
			t.Errorf("%v %s: copy %v", r.Need, r.State, r.Copy)
		}
		if i == 0 {
			continue
		}
		p := out.Rights[i-1]
		if needOrder[p.State] > needOrder[r.State] || p.State == r.State && len(p.Functions) < len(r.Functions) {
			t.Errorf("%v (%s, %d) before %v (%s, %d)", p.Need, p.State, len(p.Functions), r.Need, r.State, len(r.Functions))
		}
	}
	if first := out.Rights[0]; first.String() != "Describe on Cluster" || first.State != NeedMissing || !slices.Contains(first.Functions, "log-dirs") {
		t.Errorf("%+v", first)
	}
	shut := ComputeRights(RightsInput{ID: "a", Started: true, GesturesShut: true, Reading: &AuthorizedReading{ClusterKnown: true}})
	writeOnly := 0
	for _, r := range shut.Rights {
		if slices.ContainsFunc(Functions, func(f Function) bool { return f.Group != "write" && slices.Contains(r.Functions, f.ID) }) {
			continue
		}
		writeOnly++
		if r.State == NeedMissing && r.Copy != nil {
			t.Errorf("a right of shut gestures only: %+v", r)
		}
	}
	if writeOnly == 0 {
		t.Error("no right of the gestures alone")
	}
}

// The answer for a fleet of 40 clusters, one in eight short of rights, stays under 400 KiB.
func TestRightsListWeight(t *testing.T) {
	ops := []string{"Describe", "DescribeConfigs", "Read", "Write", "Alter", "AlterConfigs", "ClusterAction", "Create", "Delete", "IdempotentWrite"}
	var rs Rights
	for i := range 40 {
		held := ops
		if i%8 == 0 {
			held = ops[:2]
		}
		rs.Clusters = append(rs.Clusters, ComputeRights(RightsInput{ID: fmt.Sprintf("kafka-prod-ams%d", i), Name: "Production Amsterdam", Started: true, Actions: true,
			Reading: &AuthorizedReading{At: 1, ClusterKnown: true, Cluster: held, TopicsKnown: true, Topics: map[string][]string{"a": held}, GroupsKnown: true, Groups: map[string][]string{"g": held}}}))
	}
	body, err := json.Marshal(rs)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("40 clusters: %d KiB", len(body)/1024)
	if len(body) > 400<<10 {
		t.Errorf("%d KiB", len(body)/1024)
	}
}
