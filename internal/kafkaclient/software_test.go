package kafkaclient

import (
	"context"
	"sync"
	"testing"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// Koncierge says "koncierge" and its version in the ApiVersions that its client sends (KIP-511), by an option of the client.
func TestTheClientAnnouncesItsName(t *testing.T) {
	fc, cl := fake(t)
	var mu sync.Mutex
	var name, version string
	fc.ControlKey(int16(kmsg.ApiVersions), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.ApiVersionsRequest)
		mu.Lock()
		if r.ClientSoftwareName != "" {
			name, version = r.ClientSoftwareName, r.ClientSoftwareVersion
		}
		mu.Unlock()
		return nil, nil, false
	})
	if _, err := cl.Metadata(context.Background()); err != nil {
		t.Log(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if name != "koncierge" || version == "" {
		t.Errorf("announced %q %q", name, version)
	}
}

func TestSoftwareVersionIsCleanedForTheProtocol(t *testing.T) {
	cases := map[string]string{"dev": "dev", "v29-I1-base-7-gaa68735c-dirty": "v29-I1-base-7-gaa68735c-dirty", "1.2+build 3": "1.2-build-3", "": "unknown", "+": "unknown", "-x.": "x"}
	for in, want := range cases {
		if got := softwareVersion(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
