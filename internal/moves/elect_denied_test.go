package moves

import (
	"context"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

type noElect struct{ source.Source }

func (noElect) LeadersElect(context.Context, []source.PartitionRef) (map[source.PartitionRef]error, error) {
	return nil, kerr.ClusterAuthorizationFailed
}

// F3a review 2, N6: a refused authorization on the elections fails their items; the job ends instead of trying again forever.
func TestElectionsRefusedForTheRightFailTheirItems(t *testing.T) {
	k := newRig(t, busy)
	items := k.electing("t", 2)
	k.r.src = noElect{k.c}
	id := k.start(items)
	j := k.run(id)
	failed, err := k.st.MoveItems(k.ctx, id, store.ItemFailed, 1000, 0)
	if j.State != store.MoveDone || err != nil || len(failed) != len(items) {
		t.Fatalf("%s: %d failed items of %d: %v", j.State, len(failed), len(items), err)
	}
}
