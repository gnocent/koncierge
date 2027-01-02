package kafkaclient

import (
	"context"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// An account that may Describe the cluster lists every group, and is refused each one that it may not Describe: by its coordinator,
// before any offset is asked for. That is a right that is missing, not a failure. A coordinator that does not know is a failure.
func TestTheGroupsRefusedAreARightThatIsMissing(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		code  int16
		state string
		want  string
	}{
		"refused": {kerr.GroupAuthorizationFailed.Code, CheckDenied, "1 of 1 groups refused, first billing"},
		"failed":  {kerr.InvalidRequest.Code, CheckFailed, "INVALID_REQUEST"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fc, cl := fake(t)
			fc.ControlKey(int16(kmsg.ListGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
				fc.KeepControl()
				resp := req.ResponseKind().(*kmsg.ListGroupsResponse)
				g := kmsg.NewListGroupsResponseGroup()
				g.Group, g.ProtocolType, g.GroupState = "billing", "consumer", "Stable"
				resp.Groups = append(resp.Groups, g)
				return resp, nil, true
			})
			fc.ControlKey(int16(kmsg.FindCoordinator), func(req kmsg.Request) (kmsg.Response, error, bool) {
				fc.KeepControl()
				r, resp := req.(*kmsg.FindCoordinatorRequest), req.ResponseKind().(*kmsg.FindCoordinatorResponse)
				resp.ErrorCode, resp.NodeID = tc.code, -1
				for _, key := range r.CoordinatorKeys {
					c := kmsg.NewFindCoordinatorResponseCoordinator()
					c.Key, c.ErrorCode, c.NodeID = key, tc.code, -1
					resp.Coordinators = append(resp.Coordinators, c)
				}
				return resp, nil, true
			})
			l := checkLine(t, cl.Check(context.Background()), "commits")
			if l.State != tc.state || !strings.Contains(l.Detail, tc.want) {
				t.Errorf("%q %q, want %q holding %q", l.State, l.Detail, tc.state, tc.want)
			}
		})
	}
}
