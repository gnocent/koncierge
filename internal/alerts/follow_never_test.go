package alerts

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// A kind that no loss can bring is not tied to a root by the hour; one that a loss brings is.
func TestFollowTiesNoUnrelatedKindByTime(t *testing.T) {
	roots := []store.Episode{{ID: 7, Cluster: "c", Kind: diag.KindBrokerLost, Opened: 1000}}
	want := map[string]int64{
		diag.KindCertExpiring: 0, diag.KindDiskFull: 0, diag.KindCollectionFailed: 0, diag.KindNoReader: 0,
		diag.KindOutOfISR: 7, diag.KindOffline: 7, diag.KindLeadershipAway: 7, diag.KindExposedRack: 7, diag.KindGrowingLag: 7,
	}
	for kind, want := range want {
		if id, _ := Follow(store.Episode{ID: 1, Cluster: "c", Kind: kind, Opened: 2000}, roots); id != want {
			t.Errorf("%s: %d", kind, id)
		}
	}
}
