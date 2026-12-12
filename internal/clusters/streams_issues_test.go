package clusters

import (
	"context"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/series"
	"koncierge/internal/store"
	"koncierge/internal/streams"
)

func TestStreamsChecksOnlyJudgeTheCertainApplications(t *testing.T) {
	c := &Cluster{}
	facts := streamsFacts{Topics: map[string]streams.TopicFacts{
		"a-store-changelog": {Replicas: 1, CleanupPolicy: "delete"},
		"b-store-changelog": {Replicas: 1, CleanupPolicy: "delete"},
		"a-ok-changelog":    {Replicas: 3, CleanupPolicy: "compact,delete"},
	}}
	apps := []streams.Application{
		{Name: "a", Confidence: streams.Certain, Stores: []streams.Store{{Changelog: "a-store-changelog"}, {Changelog: "a-ok-changelog"}}},
		{Name: "b", Confidence: streams.Probable, Stores: []streams.Store{{Changelog: "b-store-changelog"}}},
	}
	out := c.streamsChecksOf(context.Background(), apps, facts, 1_000_000)
	if len(out[diag.KindStreamsSingleCopy]) != 1 || out[diag.KindStreamsSingleCopy][0].Name != "a-store-changelog" ||
		len(out[diag.KindStreamsNotCompacted]) != 1 || len(out[diag.KindStreamsNotPurged]) != 0 {
		t.Fatalf("%+v", out)
	}
}

func TestStreamsIssuesWaitForTheFirstPass(t *testing.T) {
	c := &Cluster{}
	if got := c.streamsIssues(diag.Input{}); got != nil {
		t.Fatalf("before the first pass: %+v", got)
	}
	c.streamsMemo.last = &streamsReport{Checks: map[string][]diag.StreamsTopic{diag.KindStreamsNotCompacted: {{Name: "x-changelog"}}}}
	got := c.streamsIssues(diag.Input{})
	if len(got) != 1 || got[0].Kind != diag.KindStreamsNotCompacted || got[0].Severity != diag.Info {
		t.Fatalf("%+v", got)
	}
}

func TestEachPointFromLeavesOutWhatReachesBackBeforeTheWindow(t *testing.T) {
	b := series.Block{Start: 100, Step: 10, Vals: []int64{1, series.Missing, 3, 4}}
	var got []int64
	eachPointFrom(b, 120, func(at, v int64) { got = append(got, at, v) })
	if len(got) != 4 || got[0] != 120 || got[1] != 3 || got[2] != 130 || got[3] != 4 {
		t.Fatalf("%v", got)
	}
}

func TestStreamsTopicsOfEventsNamesTheTopicOfAPartition(t *testing.T) {
	got := streamsTopicsOfEvents([]store.Event{{Subject: "app-repartition/3"}, {Subject: "other/with/slash/0"}, {Subject: "nopartition"}})
	if len(got) != 2 || !got["app-repartition"] || !got["other/with/slash"] {
		t.Fatalf("%v", got)
	}
}

func TestStreamsStillWholeNeedsAStartForEveryPartition(t *testing.T) {
	const from, to = int64(1000000), int64(1000000 + 86400)
	span := &startSpan{first: from, last: to, lo: 7, hi: 7}
	sizes := []float64{1, 2 << 30}
	if s, _ := streamsStillWhole(map[string]*startSpan{"t/0": span}, 2, from, to, sizes, 1); s != 0 {
		t.Fatalf("a partition without a start: %d", s)
	}
	if s, g := streamsStillWhole(map[string]*startSpan{"t/0": span, "t/1": span}, 2, from, to, sizes, 1); s != streams.StuckAfterMs || g == 0 {
		t.Fatalf("every partition covered: (%d, %d)", s, g)
	}
}

func TestStreamsKeepSinceDoesNotSlideWithThePass(t *testing.T) {
	k := diag.KindStreamsNotPurged
	prev := map[string][]diag.StreamsTopic{k: {{Name: "a-repartition", Since: 1_000}}}
	cur := map[string][]diag.StreamsTopic{k: {{Name: "a-repartition", Since: 5_000}, {Name: "b-repartition", Since: 5_000}}}
	streamsKeepSince(cur, prev)
	if cur[k][0].Since != 1_000 || cur[k][1].Since != 5_000 {
		t.Fatalf("a known problem keeps its date, a new one takes its own: %+v", cur[k])
	}
}

func TestStreamsKeepSinceTakesTheDateOfTheOpenEpisodeAfterARestart(t *testing.T) {
	k := diag.KindStreamsNotPurged
	prev := streamsEpisodeDatesOf([]store.Episode{
		{Kind: k, Opened: 1_000, Items: []string{"a-repartition"}},
		{Kind: "other", Opened: 10, Items: []string{"b-repartition"}},
	})
	cur := map[string][]diag.StreamsTopic{k: {{Name: "a-repartition", Since: 5_000}, {Name: "b-repartition", Since: 5_000}}}
	streamsKeepSince(cur, prev)
	if cur[k][0].Since != 1_000 || cur[k][1].Since != 5_000 {
		t.Fatalf("the topic of an open episode keeps the date of the base, another kind does not count: %+v", cur[k])
	}
}

// An episode of several topics gives no date to any: it opened with the first, and a topic that entered today is not "since 10 days".
func TestStreamsEpisodeDatesOnlyTellTheDateOfAnEpisodeOfOneTopic(t *testing.T) {
	k := diag.KindStreamsNotPurged
	got := streamsEpisodeDatesOf([]store.Episode{
		{Kind: k, Opened: 1_000, Items: []string{"a-repartition"}},
		{Kind: diag.KindStreamsSingleCopy, Opened: 10, Items: []string{"b-changelog", "c-changelog"}},
	})
	if len(got[k]) != 1 || got[k][0].Since != 1_000 || len(got[diag.KindStreamsSingleCopy]) != 0 {
		t.Fatalf("dates of the episodes: %+v", got)
	}
}
