package moves

import (
	"koncierge/internal/store"
)

// Brokers lists the brokers that carry the rate of some moves: the ones they read from or write to, never all those of the cluster
// (job.Brokers).
func Brokers(items []store.MoveItem) []int32 { return involved(items) }
