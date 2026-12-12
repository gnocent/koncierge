package main

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"
)

var durationRe = regexp.MustCompile(`\((\d+(\.\d+)?(ns|µs|ms|s|m))+\)`)

// featuresLine gives the line of check that tells the features, durations aside.
func featuresLine(t *testing.T, v *kversion.Versions, mute bool) string {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "t"), kfake.MaxVersions(v))
	if err != nil {
		t.Fatal(err)
	}
	defer fc.Close()
	if mute {
		// The hand-written ApiVersions requests (client "unknown") are lost; the connection of the client, which announces itself, is not.
		fc.ControlKey(int16(kmsg.ApiVersions), func(req kmsg.Request) (kmsg.Response, error, bool) {
			fc.KeepControl()
			r := req.(*kmsg.ApiVersionsRequest)
			if r.ClientSoftwareVersion != "unknown" {
				return nil, nil, false
			}
			return nil, errors.New("refused"), true // the broker drops the connection
		})
	}
	_, out := checkRun(t, fmt.Sprintf("  - id: feat\n    bootstrap: [%s]\n    messages: {enabled: false}\n", fc.ListenAddrs()[0]))
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "ok      features") || strings.Contains(l, "features   ") {
			return durationRe.ReplaceAllString(l, "(DURATION)")
		}
	}
	t.Fatalf("no features line in\n%s", out)
	return ""
}

// The line tells the finalized features, metadata.version first with the name of its level, then
// the others by name; a feature at level 0 is not listed.
func TestCheckTellsTheFinalizedFeatures(t *testing.T) {
	got := featuresLine(t, kversion.V4_4_0(), false)
	want := "  ok      features               metadata.version 33 (4.4-IV2), eligible.leader.replicas.version 1, group.version 1, kraft.version 1, share.version 2, streams.version 1, transaction.version 2 (DURATION)"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// A 3.9 cluster has no feature of Kafka 4.x (kfake adds its kraft.version).
func TestCheckTellsNoFeatureOf4xOnKafka39(t *testing.T) {
	got := featuresLine(t, kversion.V3_9_0(), false)
	want := "  ok      features               metadata.version 21 (3.9-IV0), kraft.version 1 (DURATION)"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// A request that fails is a failed line with its cause, and the check goes on.
func TestCheckFailsTheFeaturesLineWithItsCause(t *testing.T) {
	got := featuresLine(t, kversion.V4_4_0(), true)
	if !strings.HasPrefix(got, "  failed  features") || !strings.Contains(got, "api versions") {
		t.Errorf("got %q", got)
	}
}
