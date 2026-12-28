package moves

import (
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

func movingItem(topic string, part int32, before, after []int32, bytes int64) store.MoveItem {
	return store.MoveItem{Topic: topic, Partition: part, Before: before, After: after, Bytes: bytes, State: store.ItemMoving}
}

func size(topic string, part, broker int32, n int64) source.ReplicaSize {
	return source.ReplicaSize{Topic: topic, Partition: part, Broker: broker, Size: n}
}

func TestCopiedAtHalf(t *testing.T) {
	moving := []store.MoveItem{movingItem("a", 0, []int32{1}, []int32{2}, 100)}
	// The replica that leaves (broker 1) is not counted; the one that arrives is, at half.
	total, by, known := Copied(400, moving, []source.ReplicaSize{size("a", 0, 1, 100), size("a", 0, 2, 50)})
	if total != 450 || by[source.PartitionRef{Topic: "a", Partition: 0}] != 50 || !known {
		t.Errorf("total %d by %v known %v", total, by, known)
	}
}

func TestCopiedFromTwoToThree(t *testing.T) {
	// Factor 2 to 3: one replica arrives, on the broker 3; the two that stay are full.
	moving := []store.MoveItem{movingItem("a", 1, []int32{1, 2}, []int32{1, 2, 3}, 80)}
	total, by, _ := Copied(0, moving, []source.ReplicaSize{size("a", 1, 1, 80), size("a", 1, 2, 80), size("a", 1, 3, 20)})
	if total != 20 || by[source.PartitionRef{Topic: "a", Partition: 1}] != 20 {
		t.Errorf("total %d by %v", total, by)
	}
	// Two arrive: their sizes add up, against the bytes of both.
	moving = []store.MoveItem{movingItem("a", 1, []int32{1}, []int32{2, 3}, 200)}
	if total, _, _ := Copied(0, moving, []source.ReplicaSize{size("a", 1, 2, 30), size("a", 1, 3, 50)}); total != 80 {
		t.Errorf("two arrivals: %d", total)
	}
}

func TestCopiedIsBoundedByTheBytesOfThePartition(t *testing.T) {
	moving := []store.MoveItem{movingItem("a", 0, []int32{1}, []int32{2}, 100)}
	total, by, _ := Copied(0, moving, []source.ReplicaSize{size("a", 0, 2, 5000)})
	if total != 100 || by[source.PartitionRef{Topic: "a", Partition: 0}] != 100 {
		t.Errorf("a replica larger than planned: %d %v", total, by)
	}
}

func TestCopiedWithNoSizeRead(t *testing.T) {
	moving := []store.MoveItem{movingItem("a", 0, []int32{1}, []int32{2}, 100)}
	total, by, known := Copied(40, moving, nil)
	if known || total != 40 || by[source.PartitionRef{Topic: "a", Partition: 0}] != 0 {
		t.Errorf("no size: %d %v %v", total, by, known)
	}
	// Sizes were read, but the replica that arrives has none yet: known, and nothing copied.
	total, _, known = Copied(40, moving, []source.ReplicaSize{size("a", 0, 1, 100)})
	if !known || total != 40 {
		t.Errorf("replica not there yet: %d %v", total, known)
	}
}

func TestReceivers(t *testing.T) {
	moving := []store.MoveItem{
		movingItem("a", 0, []int32{1}, []int32{2}, 1),
		movingItem("a", 1, []int32{1, 2}, []int32{3, 2}, 1),
		movingItem("b", 0, []int32{1, 2}, []int32{2, 1}, 0), // a change of order: nobody receives
		movingItem("b", 1, []int32{4}, []int32{3}, 1),
	}
	got := Receivers(moving)
	if len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Errorf("receivers: %v", got)
	}
	if len(Receivers(nil)) != 0 {
		t.Errorf("nothing moves")
	}
}

// A partition whose arriving broker was never read has no copied bytes at all: not zero. A replica not there yet on a broker
// that was read has nothing: zero.
func TestCopiedOfAnUnreadReplicaIsAbsent(t *testing.T) {
	moving := []store.MoveItem{movingItem("a", 0, []int32{1}, []int32{2}, 100), movingItem("a", 1, []int32{1}, []int32{3}, 100)}
	_, by, _ := Copied(0, moving, []source.ReplicaSize{size("b", 0, 2, 50), size("a", 1, 1, 100)})
	if n, ok := by[source.PartitionRef{Topic: "a", Partition: 0}]; !ok || n != 0 {
		t.Errorf("a replica not there yet: %d %v", n, ok)
	}
	if n, ok := by[source.PartitionRef{Topic: "a", Partition: 1}]; ok {
		t.Errorf("a broker not read: %d", n)
	}
}

// One of the two arriving brokers not read: the partition has no figure, and the receiver that was not read is named.
func TestCopiedWithOneArrivingBrokerUnread(t *testing.T) {
	moving := []store.MoveItem{movingItem("a", 0, []int32{1}, []int32{2, 3}, 200)}
	sizes := []source.ReplicaSize{size("a", 0, 2, 50)}
	total, by, known := Copied(0, moving, sizes)
	if _, ok := by[source.PartitionRef{Topic: "a", Partition: 0}]; ok || total != 50 || !known {
		t.Errorf("total %d by %v known %v", total, by, known)
	}
	if got := Unread(moving, sizes); got[2] || !got[3] {
		t.Errorf("unread receivers: %v", got)
	}
}
