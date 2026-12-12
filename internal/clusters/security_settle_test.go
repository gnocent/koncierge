package clusters

import (
	"context"
	"testing"
	"time"
)

// A reading of the security serves for securityTTL, but not one made in the
// moments after a change: the brokers may not have applied it yet (an IP quota
// made on Kafka 3.9.2 was read back without itself), and the reading would hide
// it for the whole TTL.
func TestReadingsAfterAChangeAreNotKept(t *testing.T) {
	now := time.Unix(1_000, 0)
	var o readOnce[int]
	reads := 0
	get := func() int {
		return o.get(context.Background(), func() time.Time { return now }, func(context.Context) (int, error) {
			reads++
			return reads, nil
		}).val
	}
	if a, b := get(), get(); a != 1 || b != 1 {
		t.Fatalf("a reading is kept: %d, %d", a, b)
	}
	o.forget(now.Add(securitySettle))
	if a, b := get(), get(); a != 2 || b != 3 {
		t.Errorf("readings made while the change settles are not kept: %d, %d", a, b)
	}
	now = now.Add(securitySettle)
	if a, b := get(), get(); a != 4 || b != 4 {
		t.Errorf("a reading made once it has settled is kept: %d, %d", a, b)
	}
	now = now.Add(securityTTL)
	if a := get(); a != 5 {
		t.Errorf("a reading is kept for the TTL only: %d", a)
	}
}
