package brokermetrics

import (
	"os"
	"testing"
)

// TestWriteJolokiaRequest writes the body that the Jolokia reader posts, for
// banc-consoles/collect/record.sh, which records the real answers of the agents:
//
//	KC_JOLOKIA_REQUEST_OUT=/tmp/request.json go test -run TestWriteJolokiaRequest ./internal/brokermetrics/
func TestWriteJolokiaRequest(t *testing.T) {
	out := os.Getenv("KC_JOLOKIA_REQUEST_OUT")
	if out == "" {
		t.Skip("KC_JOLOKIA_REQUEST_OUT is not set")
	}
	if err := os.WriteFile(out, JolokiaRequest(), 0o644); err != nil {
		t.Fatal(err)
	}
}
