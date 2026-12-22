package dashboard

import (
	"errors"
	"fmt"
	"testing"
)

func TestRefusalCodes(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code string
	}{
		{"unknown form", Allowed("zzz", ObjTopic, "topic_size", "now"), CodeOther},
		{"unknown window", Allowed("line", ObjTopic, "topic_size", "3d"), CodeWindow},
		{"unknown object", Allowed("line", "zzz", "topic_size", "24h"), CodeObject},
		{"host with the measure of a topic", Allowed("line", ObjHost, "topic_size", "24h"), CodeMeasure},
		{"flow on brokers", Allowed("flow", ObjBroker, "", "now"), CodeObject},
		{"flow with a measure", Allowed("flow", ObjTopic, "topic_size", "now"), CodeMeasure},
		{"flow over time", Allowed("flow", ObjTopic, "", "24h"), CodeWindow},
		{"thread over 15d", Allowed("thread", ObjTopic, "", "15d"), CodeWindow},
		{"partitions on a group", Allowed("partitions", ObjGroup, "", "now"), CodeObject},
		{"matrix over time", Allowed("matrix", ObjGroup, "", "1h"), CodeWindow},
		{"partitions window of a measure", Allowed("partitions", ObjTopic, "topic_rate", "7d"), CodeWindow},
		{"partitions unknown measure", Allowed("partitions", ObjTopic, "group_lag", "24h"), CodeMeasure},
		{"matrix unknown measure", Allowed("matrix", ObjGroup, "group_lag", "now"), CodeMeasure},
		{"saturation of a group with a disk measure", Allowed("saturation", ObjGroup, "broker_disk", "now"), CodeMeasure},
		{"calendar on 1h", Allowed("calendar", ObjTopic, "topic_size", "1h"), CodeWindow},
		{"calendar without series", Allowed("calendar", ObjTopic, TopicGrowth, "7d"), CodeMeasure},
		{"unknown measure", Allowed("line", ObjTopic, "zzz", "24h"), CodeMeasure},
		{"measure of another object", Allowed("line", ObjTopic, "group_lag", "24h"), CodeMeasure},
		{"growth outside bars", Allowed("line", ObjTopic, TopicGrowth, "24h"), CodeMeasure},
		{"growth now", Allowed("bars", ObjTopic, TopicGrowth, "now"), CodeWindow},
		{"cluster measure on a line", Allowed("line", ObjCluster, "cluster_issues", "now"), CodeMeasure},
		{"cluster measure over time", Allowed("indicator", ObjCluster, "cluster_issues", "24h"), CodeWindow},
		{"treemap on brokers", Allowed("treemap", ObjBroker, "broker_disk", "24h"), CodeMeasure},
		{"topology on topics", Allowed("topology", ObjTopic, "topic_size", "now"), CodeObject},
		{"line now", Allowed("line", ObjTopic, "topic_size", "now"), CodeWindow},
		{"too many objects", CheckObjects("line", 9), CodeObjects},
		{"unknown form of objects", CheckObjects("zzz", 1), CodeOther},
		{"a plain error", errors.New("boom"), CodeOther},
		{"wrapped", fmt.Errorf("block %q: %w", "b", Allowed("line", ObjTopic, "topic_size", "3d")), CodeWindow},
	}
	for _, c := range cases {
		if c.err == nil {
			t.Errorf("%s: no error", c.name)
			continue
		}
		if got := CodeOf(c.err).Code; got != c.code {
			t.Errorf("%s: code %q, want %q (%v)", c.name, got, c.code, c.err)
		}
	}
	r := CodeOf(CheckObjects("line", 9))
	if r.Min != 1 || r.Max != 4 || r.N != 9 {
		t.Errorf("objects: %+v", r)
	}
	r = CodeOf(CheckObjects("indicator", 3))
	if r.Error() != "indicator takes 1 object; use sum or max to fold a selection" {
		t.Errorf("text: %q", r.Error())
	}
}
