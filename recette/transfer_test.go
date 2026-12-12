//go:build bench

package recette

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// TestRealTransfer is the transfer of reading of criterion 3 of the v4 on the
// bench, against kafka-consumer-groups.sh: the reading of orders passes from
// analytics, stopped, to a new group, whose positions are then those of
// analytics, which keeps its own; an active target is refused; with the erase,
// the old group has no position left on the topic.
func TestRealTransfer(t *testing.T) {
	s := start(t, "auth:\n  mode: none\n", fastCluster("banc")+"    actions: {enabled: true}\n")
	c := s.client()
	waitFor(t, "the first reading", 30*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/groups/analytics", nil) == 200
	})
	stamp := time.Now().UnixMilli()
	first, second := fmt.Sprintf("recette-transfer-%d-a", stamp), fmt.Sprintf("recette-transfer-%d-b", stamp)
	t.Cleanup(func() {
		tool(t, "kafka-consumer-groups.sh", "--delete", "--group", first)
		tool(t, "kafka-consumer-groups.sh", "--delete", "--group", second)
	})
	from := oracleOffsets(t, "analytics", "orders")
	if len(from) == 0 {
		t.Fatal("no offsets of analytics in the oracle")
	}

	// An active target: refused by the plan, and by the execution behind it.
	active := action{"kind": "offsets.transfer", "group": "billing", "source": "analytics", "topic": "orders", "force": true}
	p := c.plan(active)
	if !p.blockedBy("group_active") {
		t.Fatalf("active target: %+v", p)
	}
	if status, b := c.execute(active, p, ""); status != 409 {
		t.Errorf("active target: %d %s", status, b)
	}

	// A new group: the preview by partition, nothing written before the confirmation.
	copyTo := action{"kind": "offsets.transfer", "group": first, "source": "analytics", "topic": "orders"}
	p = c.plan(copyTo)
	if len(p.Blockers) != 0 || p.Destructive {
		t.Fatalf("copy: %+v", p)
	}
	var view struct {
		Partitions []struct {
			Partition int32  `json:"partition"`
			Source    *int64 `json:"source"`
			After     *int64 `json:"after"`
		} `json:"partitions"`
	}
	if err := json.Unmarshal(p.After, &view); err != nil || len(view.Partitions) == 0 {
		t.Fatalf("preview: %v %s", err, p.After)
	}
	for _, r := range view.Partitions {
		if want, ok := from[r.Partition]; ok && (r.Source == nil || *r.Source != want || r.After == nil || *r.After != want) {
			t.Errorf("preview of partition %d: %+v, oracle %d", r.Partition, r, want)
		}
	}
	if got := oracleOffsets(t, first, "orders"); len(got) != 0 {
		t.Fatalf("written by the preview: %v", got)
	}
	if status, b := c.execute(copyTo, p, ""); status != 200 {
		t.Fatalf("copy: %d %s", status, b)
	}
	if got := oracleOffsets(t, first, "orders"); fmt.Sprint(got) != fmt.Sprint(from) {
		t.Errorf("copied %v, analytics %v", got, from)
	}
	if got := oracleOffsets(t, "analytics", "orders"); fmt.Sprint(got) != fmt.Sprint(from) {
		t.Errorf("analytics moved: %v, was %v", got, from)
	}

	// Copy and erase: the name of the old group typed again, its positions gone.
	erase := action{"kind": "offsets.transfer", "group": second, "source": first, "topic": "orders", "erase": true}
	p = c.plan(erase)
	if len(p.Blockers) != 0 || !p.Destructive || p.Confirm != first {
		t.Fatalf("copy and erase: %+v", p)
	}
	if status, b := c.execute(erase, p, first); status != 200 {
		t.Fatalf("copy and erase: %d %s", status, b)
	}
	if got := oracleOffsets(t, second, "orders"); fmt.Sprint(got) != fmt.Sprint(from) {
		t.Errorf("copied %v, analytics %v", got, from)
	}
	if got := oracleOffsets(t, first, "orders"); len(got) != 0 {
		t.Errorf("not erased: %v", got)
	}
}
