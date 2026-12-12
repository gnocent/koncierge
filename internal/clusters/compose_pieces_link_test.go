package clusters

import "testing"

// The screens added in v34 (versions, spread, one connector) are photographed like the others; a path outside the list is refused.
func TestThePhotoLinkTakesTheScreensOfV34(t *testing.T) {
	for _, link := range []string{"/c/a/versions?at=1", "/c/a/spread", "/c/a/connect/main/audit-sink?win=1h"} {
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
