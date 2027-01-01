package kafkaclient

import (
	"context"
	"slices"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// A second opinion is a read of the metadata, asked of a broker other than the one that gave the first reading, to
// tell a cluster that has lost topics from a broker that is late (a broker that lags still serves its old view,
// or a part of it). It asks nothing but metadata, and writes nothing.

// OpinionSample bounds the topics that TopicsAt asks about: more are not asked.
const OpinionSample = 50

// TopicView is what one broker says of one topic asked by name.
type TopicView struct {
	// Known says that the broker describes the topic (no error on it). A broker that does not know it answers
	// UNKNOWN_TOPIC_OR_PARTITION: Known is false and Err nil.
	Known bool
	// ID is the topic ID, "" when the broker gives none (Kafka before 2.8) or does not know the topic.
	ID string
	// Partitions is the number of partitions the broker lists, 0 when it does not know the topic.
	Partitions int
	// Err is any other error on the topic (a right refused, a topic that is not ready): the topic is then neither
	// known nor said gone.
	Err error
}

// OtherBrokers gives at most n of the brokers known by their ID other than first, and, in a cycle, not those set
// aside. They come in order of ID, starting from the one that follows first (and wrapping round), so that the first
// asked is not always the same broker. first nil says that the broker of the first reading is not known (a seed answered): the
// others are then any of the brokers, and none when only one is known, which the first may be. Empty when there is no
// other: no second opinion can be asked, which is not an error.
func (c *Client) OtherBrokers(ctx context.Context, first *int32, n int) []int32 {
	s := muteOf(ctx)
	var out []int32
	known := slices.Sorted(slices.Values(c.known.get()))
	if first == nil && len(known) < 2 {
		return nil // the first may be that one: nothing says there is another
	}
	start := 0
	if first != nil {
		start = max(slices.IndexFunc(known, func(id int32) bool { return id > *first }), 0)
	}
	for i := range known {
		id := known[(start+i)%len(known)]
		if len(out) >= n {
			break
		}
		if first != nil && id == *first {
			continue
		}
		if s != nil && (s.muted(id) || s.isSkipped(id)) {
			continue
		}
		out = append(out, id)
	}
	return out
}

// TopicsAt asks the broker id, and no other, for the metadata of the topics by name (the first OpinionSample of
// them), in a cycle or out of one. It gives what that broker says of each topic asked.
func (c *Client) TopicsAt(ctx context.Context, id int32, names []string) (map[string]TopicView, error) {
	names = names[:min(len(names), OpinionSample)]
	out := make(map[string]TopicView, len(names))
	if len(names) == 0 {
		return out, nil
	}
	req := kmsg.NewPtrMetadataRequest()
	for _, name := range names {
		t := kmsg.NewMetadataRequestTopic()
		t.Topic = kmsg.StringPtr(name)
		req.Topics = append(req.Topics, t)
	}
	req.AllowAutoTopicCreation = false // a topic that is gone is asked about, never made again
	kresp, err := c.askBroker(ctx, id, req, true)
	if err != nil {
		return nil, err
	}
	for _, t := range kresp.(*kmsg.MetadataResponse).Topics {
		if t.Topic == nil {
			continue
		}
		switch e := kerr.ErrorForCode(t.ErrorCode); {
		case e == nil:
			out[*t.Topic] = TopicView{Known: true, ID: TopicIDString(t.TopicID), Partitions: len(t.Partitions)}
		case e == kerr.UnknownTopicOrPartition:
			out[*t.Topic] = TopicView{}
		default:
			out[*t.Topic] = TopicView{Err: e}
		}
	}
	for _, name := range names {
		if _, ok := out[name]; !ok {
			out[name] = TopicView{} // not in the answer: not known by that broker
		}
	}
	return out, nil
}

// PartitionsAt asks the broker id, and no other, for the metadata of every topic and gives the total of the
// partitions it lists: the figure that Metadata gives for the broker that answers it.
func (c *Client) PartitionsAt(ctx context.Context, id int32) (int, error) {
	kresp, err := c.askBroker(ctx, id, kmsg.NewPtrMetadataRequest(), true)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, t := range kresp.(*kmsg.MetadataResponse).Topics {
		if t.Topic != nil {
			total += len(t.Partitions)
		}
	}
	return total, nil
}

// MetadataAt asks the broker id, and no other, for the metadata of every topic, in a cycle or out of one: the
// cluster id and the topics, as that broker says them. The brokers of the answer are not read.
func (c *Client) MetadataAt(ctx context.Context, id int32) (Metadata, error) {
	kresp, err := c.askBroker(ctx, id, kmsg.NewPtrMetadataRequest(), true)
	if err != nil {
		return Metadata{}, err
	}
	resp := kresp.(*kmsg.MetadataResponse)
	out := Metadata{Topics: topicMetas(resp), answeredBy: id, answered: true}
	if resp.ClusterID != nil {
		out.ClusterID = *resp.ClusterID
	}
	return out, nil
}
