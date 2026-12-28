package diag

import (
	"slices"
	"strings"
	"testing"
)

func TestKafkaLines(t *testing.T) {
	all := []string{"4.0", "4.1", "4.2", "4.3", "4.4"}
	for _, tc := range []struct {
		line      string
		zookeeper bool
		want      []string
		why       string
	}{
		{"3.2", false, nil, NextsTooOld},
		{"3.3", false, all, ""},
		{"3.9", false, all, ""},
		{"4.0", false, all[1:], ""},
		{"4.4", false, nil, ""},
		{"3.9", true, nil, NextsZooKeeper},
		{"", false, nil, NextsUnread},
	} {
		nexts, why := NextKafkaLines(tc.line, tc.zookeeper)
		var got []string
		for _, l := range nexts {
			got = append(got, l.Line)
		}
		if !slices.Equal(got, tc.want) || why != tc.why {
			t.Errorf("%q, zookeeper %v: %v %q", tc.line, tc.zookeeper, got, why)
		}
	}
	for _, l := range kafkaLines {
		for _, f := range append(slices.Clone(l.Opens), l.Brings...) {
			if !strings.HasPrefix(f.URL, "https://kafka.apache.org/") {
				t.Errorf("%s %s: no source", l.Line, f.ID)
			}
		}
		if !strings.HasPrefix(l.URL, "https://kafka.apache.org/") {
			t.Errorf("%s: no source", l.Line)
		}
	}
	// What the documentation does not say is not said.
	if l, ok := KafkaLineOf("4.1"); !ok || l.Back != nil {
		t.Errorf("4.1: %+v", l)
	}
	if l, ok := KafkaLineOf("4.2"); !ok || l.Back == nil || !*l.Back {
		t.Errorf("4.2: %+v", l)
	}
	if _, ok := KafkaLineOf("3.9"); ok {
		t.Error("3.9 is not in the table")
	}
}

// What is said of a target counts every line crossed from the finalised one, not the target's own row.
func TestKafkaPath(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		opens    int
		back     *bool
		ok       bool
	}{
		{"3.9", "4.2", 2, &no, true},
		{"3.9", "4.1", 2, &no, true},
		{"4.0", "4.2", 0, nil, true},
		{"4.0", "4.3", 0, &no, true},
		{"4.1", "4.2", 0, &yes, true},
		{"4.2", "4.2", 0, nil, false},
		{"4.2", "3.9", 0, nil, false},
		{"", "4.2", 0, nil, false},
		{"3.9", "5.0", 0, nil, false},
	} {
		got, ok := KafkaPath(tc.from, tc.to)
		if ok != tc.ok || len(got.Opens) != tc.opens || (got.Back == nil) != (tc.back == nil) || (got.Back != nil && *got.Back != *tc.back) {
			t.Errorf("%s to %s: %v %+v", tc.from, tc.to, ok, got)
		}
	}
}
