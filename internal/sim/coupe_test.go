package sim

import (
	"context"
	"testing"
	"time"
)

// The preset coupe answers for a minute and then no more: the collection fails on a cluster it had read.
func TestThePresetCoupeStopsAnswering(t *testing.T) {
	c, clk := preset(t, "coupe")
	clk.Advance(CoupeAfter - time.Second)
	read(t, c)
	sample(t, c)
	clk.Advance(time.Second)
	ctx := context.Background()
	_, err := c.Topology(ctx)
	mustFail(t, err, "no answer")
	_, err = c.Offsets(ctx, nil, nil)
	mustFail(t, err, "no answer")
	_, err = c.ClusterID(ctx)
	mustFail(t, err, "no answer")
}
