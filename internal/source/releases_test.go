package source

import (
	"context"
	"testing"

	"github.com/twmb/franz-go/pkg/kversion"
)

// The source reads the release of each broker asked, the silent one apart, and says it is a ReleaseReader; a source that
// is not one is not taken for it.
func TestReleasesOfTheKafkaSourceAreReadPerBroker(t *testing.T) {
	_, k := featuresKafka(t, kversion.V4_0_0())
	rr, ok := ReleasesOf(k)
	if !ok {
		t.Fatal("the Kafka source is not a ReleaseReader")
	}
	got := rr.Releases(context.Background(), []int32{0, 99, 1})
	if len(got) != 3 || got[0].Line != "4.0" || got[2].Line != "4.0" || got[1].Err == nil || got[1].Broker != 99 {
		t.Errorf("releases %+v", got)
	}
	if _, ok := ReleasesOf(struct{}{}); ok {
		t.Error("a value without Releases is a ReleaseReader")
	}
}
