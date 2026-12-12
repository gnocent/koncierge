package alerts

import (
	"context"
	"strings"
	"testing"
)

// An address that does not parse, or a target that refuses, leaves no address and no value of a header
// in the error, which goes to the log and to the audit.
func TestAWebhookErrorNamesNeitherTheAddressNorAHeaderValue(t *testing.T) {
	hdr := map[string]string{"X-Token": "VALUE-OF-THE-TOKEN"}
	for name, target := range map[string]string{
		"does not parse":  "http://exa mple.local/hooks/PATH-SECRET?token=QUERY-SECRET",
		"control byte":    "http://example.local/\x7fPATH-SECRET?token=QUERY-SECRET",
		"refuses to dial": "http://127.0.0.1:1/PATH-SECRET?token=QUERY-SECRET",
	} {
		err := postWebhook(context.Background(), target, hdr, Notification{})
		if err == nil {
			t.Fatalf("%s: no error", name)
		}
		for _, secret := range []string{"PATH-SECRET", "QUERY-SECRET", "VALUE-OF-THE-TOKEN"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: the error holds %s: %v", name, secret, err)
			}
		}
	}
}
