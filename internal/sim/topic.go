package sim

import (
	"context"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/source"
)

// Topic reads one topic by its name, as the Kafka source does: nil when there is none. The simulated
// cluster is in this process, so it reads its topology and keeps the topic.
func (c *Cluster) Topic(ctx context.Context, name string) (*source.Topic, error) {
	topo, err := c.Topology(ctx)
	if err != nil {
		return nil, err
	}
	tp := topo.Topic(name)
	if tp != nil && tp.Undescribable {
		return nil, kerr.TopicAuthorizationFailed
	}
	return tp, nil
}
