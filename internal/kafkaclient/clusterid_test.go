package kafkaclient

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"
)

// ClusterID gives the id the metadata give, by a request that asks for no topic (an empty list, not a null one,
// which means every topic), in a cycle as outside.
func TestClusterIDAsksNoTopic(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V4_4_0())
	want, err := cl.Metadata(context.Background())
	if err != nil || want.ClusterID == "" {
		t.Fatalf("metadata: %q, %v", want.ClusterID, err)
	}
	var asked, null atomic.Int32
	fc.ControlKey(int16(kmsg.Metadata), func(kreq kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		asked.Add(1)
		if kreq.(*kmsg.MetadataRequest).Topics == nil {
			null.Add(1)
		}
		return nil, nil, false
	})
	for _, ctx := range []context.Context{context.Background(), Cycle(context.Background())} {
		got, err := cl.ClusterID(ctx)
		if err != nil || got != want.ClusterID {
			t.Errorf("the id: %q, %v (the metadata give %q)", got, err, want.ClusterID)
		}
	}
	if asked.Load() != 2 || null.Load() != 0 {
		t.Errorf("%d requests for the metadata, %d of them for every topic", asked.Load(), null.Load())
	}
}
