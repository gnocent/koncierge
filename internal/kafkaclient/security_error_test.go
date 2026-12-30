package kafkaclient

import (
	"errors"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
)

// The error of a security request keeps the code of Kafka behind its text, and the text does not change.
func TestSecurityErrorKeepsTheCode(t *testing.T) {
	msg := "not allowed here"
	err := securityError("create ACL", kerr.PolicyViolation, &msg)
	var ke *kerr.Error
	if !errors.As(err, &ke) || ke != kerr.PolicyViolation {
		t.Fatalf("no code behind: %v", err)
	}
	if want := "create ACL: " + kerr.PolicyViolation.Error() + ": " + msg; err.Error() != want {
		t.Errorf("text: %q, want %q", err.Error(), want)
	}
}
