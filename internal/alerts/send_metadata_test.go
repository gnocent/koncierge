package alerts

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"koncierge/internal/netsafe"
)

func TestAWebhookToAMetadataAddressIsRefusedWithoutConnection(t *testing.T) {
	for name, headers := range map[string]map[string]string{"no headers": nil, "headers": {"X-Key": "secret"}} {
		err := postBody(context.Background(), "http://169.254.169.254/latest/", headers, []byte("{}"))
		if !errors.Is(err, netsafe.ErrForbidden) || strings.Contains(err.Error(), "169.254") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The dial itself refuses too (a name resolved to link-local): the client without the literal check.
func TestTheClientsDialRefusesAMetadataAddress(t *testing.T) {
	for _, c := range []*http.Client{sameOrigin, noFollow} {
		_, err := c.Get("http://169.254.169.254/")
		if !errors.Is(err, netsafe.ErrForbidden) {
			t.Errorf("%v", err)
		}
	}
}

func TestALoopbackWebhookIsStillServed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { w.WriteHeader(200) }))
	defer srv.Close()
	if err := postBody(context.Background(), srv.URL, nil, []byte("{}")); err != nil {
		t.Fatal(err)
	}
}
