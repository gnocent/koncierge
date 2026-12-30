package alerts

import "testing"

// A digest that carried events with its alerts, given up, is a message lost of the kind event, titled by its events alone; its
// alerts stay counted by their episodes, as they are for a digest of alerts.
func TestAMixedDigestGivenUpLosesItsEventsToo(t *testing.T) {
	n := Notification{Phase: PhaseDigest, Cluster: "a", Severity: "severe", Digest: &Digest{
		List:   []DigestEntry{{Episode: 1}, {Episode: 2}},
		Events: []DigestEvent{{Rule: "topic_created", N: 3}, {Rule: "acl_changed", N: 2}, {Rule: "broker_joined", N: 1}},
	}}
	kind, title := n.lost()
	if kind != "event" || title != "topic_created 3 and 2 others" {
		t.Errorf("lost: %q %q", kind, title)
	}
	if got := n.Episodes(); len(got) != 2 {
		t.Errorf("alerts still named by their episodes: %v", got)
	}
	n.Digest.Events = n.Digest.Events[:1]
	if _, title = n.lost(); title != "topic_created 3" {
		t.Errorf("one rule: %q", title)
	}
	n.Digest.Events = nil
	if kind, _ = n.lost(); kind != "" {
		t.Errorf("alerts only: %q", kind)
	}
}
