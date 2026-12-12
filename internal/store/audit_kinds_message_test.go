package store

import "testing"

// The entries of the composed mail are classified: a gesture of the platform (filtered under its family), and a refusal is a refusal.
func TestClassifyAuditComposedMessage(t *testing.T) {
	for _, a := range []string{"alert.message", "alert.message_export"} {
		if n, f := ClassifyAudit(a, nil); n != NatureGesture || f != FamilyPlatform {
			t.Errorf("%s: %s %s", a, n, f)
		}
	}
	if n, _ := ClassifyAudit("auth.denied", nil); n != NatureDenied {
		t.Errorf("auth.denied: %s", n)
	}
}
