package moves

import (
	"context"
	"testing"

	"koncierge/internal/store"
)

// An election alone is given only to a first replica in sync, read now: out of the ISR it fails (first_not_in_sync) and nobody
// is elected; in sync it goes.
func TestAnElectionOnAFirstOutOfTheISRFails(t *testing.T) {
	for name, c := range map[string]struct {
		isr []int32
		err string
	}{"in sync": {[]int32{2, 1, 3}, ""}, "out of sync": {[]int32{1, 3}, "first_not_in_sync"}} {
		t.Run(name, func(t *testing.T) {
			r := &Runner{src: replicasRead{replicas: []int32{2, 1, 3}, isr: c.isr}}
			it := store.MoveItem{Topic: "t", Before: []int32{2, 1, 3}, After: []int32{2, 1, 3}}
			if !it.Election() {
				t.Fatal("not an election")
			}
			kept, failed, err := r.unchangedLive(context.Background(), []store.MoveItem{it})
			if err != nil {
				t.Fatal(err)
			}
			if c.err == "" && (len(kept) != 1 || len(failed) != 0) || c.err != "" && (len(kept) != 0 || len(failed) != 1 || failed[0].Error != c.err) {
				t.Errorf("kept %+v failed %+v", kept, failed)
			}
		})
	}
}
