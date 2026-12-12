package diag

import (
	"testing"
	"time"
)

func TestMixedIssue(t *testing.T) {
	now := time.UnixMilli(10 * 24 * 3600 * 1000)
	h := time.Hour.Milliseconds()
	at := func(ago time.Duration) int64 { return now.UnixMilli() - ago.Milliseconds() }
	same := []BrokerRelease{{1, "4.0", "", 1}, {2, "4.0", "", 2}}
	if _, ok := MixedIssue(same, now); ok {
		t.Error("one line, mixed")
	}
	unknown := []BrokerRelease{{1, "4.0", "", 1}, {2, "", "", 2}}
	if _, ok := MixedIssue(unknown, now); ok {
		t.Error("a version not read counted as a second one")
	}
	young := []BrokerRelease{{1, "3.9", "", at(30 * time.Hour)}, {2, "4.0", "", at(23*time.Hour + 59*time.Minute)}, {3, "4.0", "", at(20 * time.Hour)}}
	iss, ok := MixedIssue(young, now)
	if !ok || iss.Severity != Info || iss.Since != young[1].From || iss.Total != 3 {
		t.Errorf("young mixture: %+v ok=%v (since want %d)", iss, ok, young[1].From)
	}
	old := []BrokerRelease{{1, "3.9", "", 1}, {2, "4.0", "", at(24 * time.Hour)}}
	if iss, _ := MixedIssue(old, now); iss.Severity != Warn {
		t.Errorf("24 h of mixture: %s", iss.Severity)
	}
	_ = h
	patches := []BrokerRelease{{1, "3.9", "3.9.1", 1}, {2, "3.9", "3.9.0", 2}}
	if iss, ok := MixedIssue(patches, now); !ok || iss.Total != 2 {
		t.Errorf("two patches of a line: %+v %v", iss, ok)
	}
	if versionCmp("4.10", "4.9") <= 0 || versionCmp("3.9", "4.0") >= 0 {
		t.Error("versions not compared number by number")
	}
}
