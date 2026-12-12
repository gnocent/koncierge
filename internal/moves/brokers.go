package moves

import (
	"context"
	"slices"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// BrokerLoad is what a job still asks of one broker.
type BrokerLoad struct {
	Broker int32 `json:"broker"`
	// ReceiveBytes is what the broker has still to receive: the partitions of the job, waiting or in progress, that arrive on it,
	// minus what was copied. SendBytes is what it has still to send as the leader of those partitions, which is who serves the copy.
	ReceiveBytes int64 `json:"receive_bytes"`
	SendBytes    int64 `json:"send_bytes"`
	// Receiving and Giving are the moves sent that have not ended: a replica coming to the broker, a replica taken from it. They
	// are what a lot counts against the number of moves at once.
	Receiving int `json:"receiving"`
	Giving    int `json:"giving"`
}

// BrokerLoads works out, broker by broker, what the partitions of a job still to do (items in the state pending or moving; the
// others are left out) ask of it. byPartition gives what each partition in progress has copied (Copied); a copy is taken as shared
// evenly by the replicas that arrive. A partition whose leader is not known in the capture, or the capture itself, leaves its bytes
// to send out of any broker: sendUnknown adds them up. A change of order copies nothing and takes no place. The brokers are
// sorted; one with nothing to do is not listed. Pure: nothing is asked of the cluster.
func BrokerLoads(items []store.MoveItem, byPartition map[source.PartitionRef]int64, topo *source.Topology) (loads []BrokerLoad, sendUnknown int64) {
	by := map[int32]*BrokerLoad{}
	of := func(id int32) *BrokerLoad {
		l := by[id]
		if l == nil {
			l = &BrokerLoad{Broker: id}
			by[id] = l
		}
		return l
	}
	for _, it := range items {
		if (it.State != store.ItemPending && it.State != store.ItemMoving) || reordered(it) {
			continue
		}
		var added, removed []int32
		for _, id := range it.After {
			if !slices.Contains(it.Before, id) {
				added = append(added, id)
			}
		}
		for _, id := range it.Before {
			if !slices.Contains(it.After, id) {
				removed = append(removed, id)
			}
		}
		left := max(0, it.Bytes-byPartition[refOf(it)])
		for _, id := range added {
			l := of(id)
			l.ReceiveBytes += left / int64(len(added))
			if it.State == store.ItemMoving {
				l.Receiving++
			}
		}
		if it.State == store.ItemMoving {
			for _, id := range removed {
				of(id).Giving++
			}
		}
		if len(added) == 0 || left == 0 {
			continue
		}
		if leader := leaderOf(topo, it); leader >= 0 {
			of(leader).SendBytes += left
		} else {
			sendUnknown += left
		}
	}
	loads = make([]BrokerLoad, 0, len(by))
	for _, l := range by {
		loads = append(loads, *l)
	}
	slices.SortFunc(loads, func(a, b BrokerLoad) int { return int(a.Broker) - int(b.Broker) })
	return loads, sendUnknown
}

// leaderOf gives the leader of the partition of a move in a capture; -1 when the capture or the partition is not there, or has no leader.
func leaderOf(topo *source.Topology, it store.MoveItem) int32 {
	if topo == nil {
		return -1
	}
	tp := topo.Topic(it.Topic)
	if tp == nil {
		return -1
	}
	for i := range tp.Partitions {
		if tp.Partitions[i].ID == it.Partition {
			return max(-1, tp.Partitions[i].Leader)
		}
	}
	return -1
}

// Loads reads the loads of a job from the last capture and the items of the job: nothing is asked of the cluster. It is empty for
// a job that is over.
func (r *Runner) Loads(ctx context.Context, job store.MoveJob, byPartition map[source.PartitionRef]int64) (loads []BrokerLoad, sendUnknown int64, err error) {
	if !job.Active() {
		return nil, 0, nil
	}
	var items []store.MoveItem
	for _, state := range []string{store.ItemPending, store.ItemMoving} {
		got, err := r.st.MoveItems(ctx, job.ID, state, 1<<30, 0)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, got...)
	}
	loads, sendUnknown = BrokerLoads(items, byPartition, r.latest())
	return loads, sendUnknown, nil
}
