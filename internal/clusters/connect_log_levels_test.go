package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/connect"
)

func lg(pairs ...string) []connect.Logger {
	var out []connect.Logger
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, connect.Logger{Name: pairs[i], Level: pairs[i+1]})
	}
	return out
}

func TestConnectLogLevelsEffective(t *testing.T) {
	v39 := lg("root", "INFO", "org.apache.kafka.connect", "WARN")
	for name, want := range map[string]string{"root": "INFO", "org.apache.kafka.connect": "WARN", "org.apache.kafka.connect.runtime.Worker": "WARN", "org.other.X": "INFO", "org.apache.kafka.connectx": "INFO"} {
		if got, ok := effectiveLevel(v39, name); !ok || got != want {
			t.Errorf("%s: %q %v, want %q", name, got, ok, want)
		}
	}
	if _, ok := effectiveLevel(lg("a.b", "INFO"), "c.d"); ok {
		t.Error("nothing listed above: not known")
	}
}

func TestConnectLogLevelsOwn(t *testing.T) {
	// 4.x: every logger is listed at its effective level.
	v4 := lg("root", "INFO", "a", "WARN", "a.b", "WARN", "a.b.c", "DEBUG", "a.b.c.d", "DEBUG", "a.x", "ERROR", "ab", "TRACE")
	got := ownLevels(v4, "a")
	names := ""
	for _, l := range got {
		names += l.Name + " "
	}
	if names != "a.x a.b.c " {
		t.Errorf("own levels: %q (a.b equals its ancestor, a.b.c.d equals its parent, ab is no descendant)", names)
	}
	if n := len(ownLevels(v4, "root")); n != 4 {
		t.Errorf("under root: %d", n)
	}
	// 3.9: only explicit levels, a grandchild that differs from its parent is kept.
	if got := ownLevels(lg("root", "INFO", "a", "WARN", "a.b.c", "DEBUG"), "a"); len(got) != 1 || got[0].Name != "a.b.c" {
		t.Errorf("3.9: %+v", got)
	}
	var many []connect.Logger
	many = append(many, connect.Logger{Name: "root", Level: "INFO"})
	for i := range maxOwnLevels + 1 {
		many = append(many, connect.Logger{Name: fmt.Sprintf("a.c%02d", i), Level: "DEBUG"})
	}
	if n := len(ownLevels(many, "a")); n != maxOwnLevels+1 {
		t.Errorf("51 own levels: %d", n)
	}
}

func TestConnectLogLevelsOverlapFingerprintRevert(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"a.b", "a.b", true}, {"a", "a.b.c", true}, {"a.b", "a", true}, {"root", "x.y", true}, {"a.b", "a.c", false}, {"a", "ab", false}} {
		if loggersOverlap(c.a, c.b) != c.want {
			t.Errorf("overlap %s %s", c.a, c.b)
		}
	}
	if addressesFingerprint([]string{"http://b", "http://a"}) != addressesFingerprint([]string{"http://a", "http://b"}) || addressesFingerprint([]string{"http://a"}) == addressesFingerprint([]string{"http://b"}) {
		t.Error("fingerprint: order does not count, addresses do")
	}
	for read, want := range map[string]string{"DEBUG": revertWrite, "INFO": revertWrite, "TRACE": revertChanged} {
		if got := revertConduct(read, "DEBUG", "INFO"); got != want {
			t.Errorf("revert %s: %s", read, got)
		}
	}
}
