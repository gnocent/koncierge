package clusters

import (
	"strings"
	"testing"
)

// A target_cluster on an action that is not a replay is refused before any lock is taken: an
// invented id does not add a lock to the table, nor does it wait on one.
func TestAnInventedTargetClusterIsRefusedBeforeAnyLock(t *testing.T) {
	r := newCrossRig(t, crossOpts{})
	const invented = "no-such-cluster-9f3"
	body := actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1, TargetCluster: invented}
	status, out := r.execute(r.olga, "a", body, planIn{Fingerprint: "x"})
	if status != 400 || !strings.Contains(out, "target_cluster") {
		t.Fatalf("execute: %d %s", status, out)
	}
	actionLocks.Range(func(k, _ any) bool {
		if k == invented {
			t.Errorf("a lock was made for %q", invented)
		}
		return true
	})
}
