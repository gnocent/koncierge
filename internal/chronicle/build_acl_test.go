package chronicle

import "testing"

// A campaign of ACL that cover the object (2000 are read) must not push the older changes of the object out of the cut.
func TestBuildCutKeepsTheChangesOfTheObjectBeforeItsACL(t *testing.T) {
	obj := Object{Kind: KindTopic, Name: "orders"}
	var items []Item
	for i := 1; i <= 150; i++ {
		items = append(items, Item{Source: "event", Type: "topic_config_changed", Ts: int64(i), Ref: int64(i), Object: obj, Relation: RelSelf})
	}
	for i := 1; i <= 300; i++ { // newer than every change
		items = append(items, Item{Source: "event", Type: "acl_added", Ts: int64(1000 + i), Ref: int64(1000 + i), Object: obj, Relation: RelSelf, Covers: "topic orders"})
	}
	out, partial := Build(items, 0, func(c, g Item) bool { return false })
	own, acl := 0, 0
	for _, it := range out {
		if it.Covers != "" {
			acl++
		} else {
			own++
		}
	}
	if !partial || len(out) != MaxItems || own != 150 || acl != 50 {
		t.Fatalf("partial=%v len=%d own=%d acl=%d, want true, %d, 150, 50", partial, len(out), own, acl, MaxItems)
	}
}
