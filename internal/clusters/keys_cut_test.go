package clusters

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// A long key is cut at the start of a character, and told cut: two long keys that differ after the cut are not shown as the same.
func TestKeysRouteALongKeyIsCutByCharacterAndTold(t *testing.T) {
	m := keysRouteRig(t)
	long := "e" + strings.Repeat("é", 300)
	m.produce("hot-events", long, []byte(`{"id":1}`))
	status, out, body := m.keys(m.alice, "hot-events", "?window=10m")
	if status != 200 || len(out.Keys) != 1 {
		t.Fatalf("%d %s", status, body)
	}
	k := out.Keys[0]
	if !utf8.ValidString(k.Key) || len(k.Key) > keyShownBytes || !k.Truncated {
		t.Errorf("valid %v, %d bytes, truncated %v", utf8.ValidString(k.Key), len(k.Key), k.Truncated)
	}
}
