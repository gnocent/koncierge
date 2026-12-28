package clusters

import "testing"

// The screens added in v34 (versions, spread, one connector) are photographed like the others; a path outside the list is refused.
func TestThePhotoLinkTakesTheScreensOfV34(t *testing.T) {
	for _, link := range []string{"/c/a/versions?at=1", "/c/a/spread", "/c/a/cleanup", "/c/a/connect/main/audit-sink?win=1h"} {
		if _, err := remakeLink(link, []string{"a"}); err != nil {
			t.Errorf("%s: %v", link, err)
		}
	}
	for _, link := range []string{"/c/a/connect/main", "/c/b/versions", "/c/a/nowhere"} {
		if _, err := remakeLink(link, []string{"a"}); err == nil {
			t.Errorf("%s: accepted", link)
		}
	}
}

// The checks of the configuration (0.52) are photographed with the check that is open, and nothing else of the address.
func TestThePhotoLinkOfTheChecksKeepsTheOpenCheckOnly(t *testing.T) {
	for link, want := range map[string]string{
		"/c/a/checks": "/c/a/checks",
		"/c/a/checks?control=listeners_differ&value=X": "/c/a/checks?control=listeners_differ",
		"/c/a/checks?control=Bad%20Word":               "/c/a/checks",
		"/c/a/spread?control=listeners_differ":         "/c/a/spread",
	} {
		if got, err := remakeLink(link, []string{"a"}); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", link, got, err, want)
		}
	}
	if _, err := remakeLink("/c/b/checks", []string{"a"}); err == nil {
		t.Error("the checks of a cluster that is not of the photo: accepted")
	}
}

// The page of the health keeps the cluster that is read, when it is one of the photo.
func TestThePhotoLinkOfTheHealthKeepsTheClusterRead(t *testing.T) {
	for link, want := range map[string]string{
		"/koncierge/health?cluster=a":                 "/koncierge/health?cluster=a",
		"/koncierge/health?cluster=b&source=metadata": "/koncierge/health",
		"/koncierge/rights?cluster=a":                 "/koncierge/rights",
	} {
		if got, err := remakeLink(link, []string{"a"}); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", link, got, err, want)
		}
	}
}
