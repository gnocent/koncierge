package sim

import (
	"context"
	"slices"
	"testing"
	"time"
)

// The ACLs of the preset kafka4 change at the dates the demo counts on, none before the third day, and
// the changes leave the reading as a tool of the brokers would: added, then one removed.
func TestKafka4ACLsChangeOutsideKoncierge(t *testing.T) {
	c, clk := preset(t, "kafka4")
	ctx := context.Background()
	has := func() (contractor, migration bool) {
		acls, err := c.ACLs(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return slices.Contains(acls, aclContractor), slices.Contains(acls, aclMigration)
	}
	for i, ch := range Kafka4OutsideChanges {
		if ch.At < 72*time.Hour || (i > 0 && ch.At < Kafka4OutsideChanges[i-1].At+10*time.Hour) {
			t.Errorf("change %d at %v: before the third day or too close to the one before", i, ch.At)
		}
	}
	clk.Advance(299 * time.Hour)
	if a, b := has(); a || b {
		t.Fatalf("before the first change: %v %v", a, b)
	}
	clk.Advance(2 * time.Hour) // 301 h
	if a, b := has(); !a || b {
		t.Fatalf("after 300 h: %v %v", a, b)
	}
	clk.Advance(10 * time.Hour) // 311 h
	if a, b := has(); !a || !b {
		t.Fatalf("after 310 h: %v %v", a, b)
	}
	clk.Advance(20 * time.Hour) // 331 h
	if a, b := has(); a || !b {
		t.Fatalf("after 330 h: %v %v", a, b)
	}
}
