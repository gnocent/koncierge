package assistant

import (
	"strings"
	"testing"
)

// What is not read comes before « some are already so ».
func TestLossUnreadBeforeAlready(t *testing.T) {
	for want, e := range map[string]lossAnswer{
		"minimum ISR of some topics": {OfflineBefore: 1, MinUnknown: 1},
		"the quorum is not read":     {OfflineBefore: 1, QuorumUnread: true},
		"partitions of some topics":  {UnderReplicated: 1, TopicsUnread: 3},
		"but some are already so":    {OfflineBefore: 1},
	} {
		if got := e.answer()["verdict"].(string); !strings.Contains(got, want) {
			t.Errorf("%q: %q", want, got)
		}
	}
}
