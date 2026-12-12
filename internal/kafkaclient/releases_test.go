package kafkaclient

import (
	"context"
	"testing"

	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"
)

func answerWith(level int16) *kmsg.ApiVersionsResponse {
	av := kmsg.NewPtrApiVersionsResponse()
	av.Version = 4
	f := kmsg.NewApiVersionsResponseSupportedFeature()
	f.Name, f.MinVersion, f.MaxVersion = MetadataVersionFeature, 1, level
	av.SupportedFeatures = append(av.SupportedFeatures, f)
	return av
}

// The release is the line of the upper bound of metadata.version, 21 is 3.9, 25 is 4.0, 33 is 4.4.
func TestReleaseIsTheLineOfTheUpperBoundOfTheMetadataVersion(t *testing.T) {
	t.Parallel()
	for level, want := range map[int16]string{21: "3.9", 25: "4.0", 33: "4.4"} {
		r, err := releaseOf(7, answerWith(level))
		if err != nil || r.Broker != 7 || r.Line != want || r.Source != ReleaseFeatures || r.MetadataVersion == "" {
			t.Errorf("level %d: %+v, %v (want line %s)", level, r, err, want)
		}
	}
}

// A level that has no name is not read as a line: the guess on the requests takes over, and says nothing when it is not one line.
func TestReleaseOfAnUnnamedLevelFallsBackToTheGuess(t *testing.T) {
	t.Parallel()
	av := kmsg.NewPtrApiVersionsResponse()
	av.Version = 4
	f := kmsg.NewApiVersionsResponseSupportedFeature()
	f.Name, f.MaxVersion = MetadataVersionFeature, 99
	av.SupportedFeatures = append(av.SupportedFeatures, f)
	r, err := releaseOf(1, av)
	if err != nil || r.Source == ReleaseFeatures || r.MetadataVersion != "" {
		t.Errorf("an unnamed level read as a name: %+v, %v", r, err)
	}
}

// An answer with an error code is an error, not a release.
func TestReleaseOfARefusedAnswerIsAnError(t *testing.T) {
	t.Parallel()
	av := answerWith(21)
	av.ErrorCode = 35 // UNSUPPORTED_VERSION
	if _, err := releaseOf(1, av); err == nil {
		t.Error("a refused answer gave a release")
	}
}

// One broker that does not answer has its own error; the others are read, in the order asked.
func TestReleasesIsolateTheBrokerThatSaysNothing(t *testing.T) {
	t.Parallel()
	_, cl := featuresClient(t, kversion.V3_9_0())
	ids := []int32{0, 99, 2}
	got := cl.Releases(context.Background(), ids)
	if len(got) != 3 {
		t.Fatalf("%d releases for 3 brokers", len(got))
	}
	for i, r := range got {
		if r.Broker != ids[i] {
			t.Errorf("release %d is broker %d, want %d", i, r.Broker, ids[i])
		}
	}
	if got[1].Err == nil {
		t.Errorf("broker 99 has no error: %+v", got[1])
	}
	for _, i := range []int{0, 2} {
		if got[i].Err != nil || got[i].Line != "3.9" {
			t.Errorf("broker %d: %+v, want line 3.9", got[i].Broker, got[i])
		}
	}
}
