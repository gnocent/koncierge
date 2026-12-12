package metalog

import (
	"regexp"
	"strconv"
	"testing"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// The ApiVersions of the controller listener of the bench (captured on the bench, the
// battery of the CONTROLLER listener, 42 keys), as key:lowest-highest.
const (
	controllers392 = "1:0-17 7:0-3 17:0-1 18:0-4 19:0-7 20:0-6 29:0-3 30:0-3 31:0-3 32:0-4 33:0-2 36:0-2 37:0-3 38:0-3 39:0-2 40:0-2 41:0-3 43:0-2 44:0-1 45:0-0 46:0-0 49:0-1 50:0-0 51:0-0 52:0-1 53:0-1 54:0-1 55:0-2 56:0-3 57:0-1 58:0-0 59:0-1 60:0-1 62:0-4 63:0-1 64:0-0 67:0-0 70:0-0 73:0-0 80:0-0 81:0-0 82:0-0"
	controllers440 = "1:4-18 17:0-1 18:0-5 19:2-7 20:1-6 29:1-3 30:1-3 31:1-3 32:1-4 33:0-2 36:0-2 37:0-3 38:1-3 39:1-2 40:1-2 41:1-3 43:0-2 44:0-1 45:0-1 46:0-0 49:0-1 50:0-0 51:0-0 52:0-2 53:0-1 54:0-1 55:0-2 56:2-3 57:0-2 58:0-0 59:0-1 60:0-2 62:0-4 63:0-2 64:0-0 67:0-0 70:0-0 73:0-0 80:0-1 81:0-0 82:0-0 94:0-0"
)

func versions(spec string) *kmsg.ApiVersionsResponse {
	r := kmsg.NewPtrApiVersionsResponse()
	for _, m := range regexp.MustCompile(`(\d+):(\d+)-(\d+)`).FindAllStringSubmatch(spec, -1) {
		k, _ := strconv.Atoi(m[1])
		lo, _ := strconv.Atoi(m[2])
		hi, _ := strconv.Atoi(m[3])
		r.ApiKeys = append(r.ApiKeys, kmsg.ApiVersionsResponseApiKey{ApiKey: int16(k), MinVersion: int16(lo), MaxVersion: int16(hi)})
	}
	return r
}

// The version is told when franz-go is sure of it, and left out otherwise.
func TestTheVersionOfAControllerIsToldWhenItIsSure(t *testing.T) {
	for name, tc := range map[string]struct{ spec, want string }{
		"3.9 controller":  {controllers392, "v3.9"},
		"4.4 controller":  {controllers440, "v4.4"},
		"a few keys only": {"1:0-16 17:0-1 18:0-3 36:0-2 55:0-2", ""},
		"nothing":         {"", ""},
	} {
		if got := guessVersion(versions(tc.spec)); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
