package clusters

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// unthrottleOutcome is the result of a removal of throttles. Status is "done" when everything that could be removed is, "partial"
// when Kafka refused some objects, "unknown" when the connection was cut and the final reading could not tell what became of an
// answer lost: Unknown counts those objects, NotSent the brokers that were not written because the topics were cut.
type unthrottleOutcome struct {
	Status  string          `json:"status"`
	Removed int             `json:"removed"`
	Skipped int             `json:"skipped"`
	Refused []cancelRefusal `json:"refused"`
	Unknown int             `json:"unknown"`
	NotSent int             `json:"not_sent"`
	Error   string          `json:"error,omitempty"`
	// UnknownObjects and NotSentObjects name the objects of Unknown and NotSent (topic:name, broker:id).
	UnknownObjects []string `json:"unknown_objects,omitempty"`
	NotSentObjects []string `json:"not_sent_objects,omitempty"`
}

func (o *unthrottleOutcome) refusedN() int {
	n := 0
	for _, r := range o.Refused {
		n += r.N
	}
	return n
}

// Partial says that a removal which Kafka took in part, or did not answer, is neither done nor failed.
func (o *unthrottleOutcome) Partial() *partialEnd {
	if o.Status == "done" {
		return nil
	}
	return &partialEnd{State: o.Status, Error: o.Error, Warning: &note{Code: "partial_unthrottle", Detail: fmt.Sprintf(
		"%d throttles removed, %d refused, %d with no answer, %d not sent",
		o.Removed, o.refusedN(), o.Unknown, o.NotSent)}}
}

// unthrottleRun removes the throttles read at the preview: the lists of the topics first, the rates of the brokers then (a failure
// halfway leaves a rate that applies to nothing, not a list that throttles with no rate). What Kafka refuses is counted per
// object; an answer lost is settled by reading the object again (the key is gone: removed; else: no answer, said as such), and
// a cut connection stops the sending.
func (c *Cluster) unthrottleRun(set unthrottleSet) func(context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		out := &unthrottleOutcome{Status: "done", Refused: []cancelRefusal{}, Skipped: set.View.Clean + set.View.Gone + len(set.View.Default)}
		if len(set.Topics) > 0 {
			topics := make(map[string]source.TopicThrottle, len(set.Topics))
			for _, t := range set.Topics {
				topics[t] = source.TopicThrottle{}
			}
			err := c.src.ThrottleTopics(ctx, topics)
			refused := map[string]error{}
			var tr *kafkaclient.TopicsRefused
			if errors.As(err, &tr) {
				refused = tr.Topics
			}
			for _, t := range set.Topics {
				if e, bad := refused[t]; bad {
					groupRefusal(&out.Refused, "topic:"+t, e)
				}
			}
			out.Removed += len(set.Topics) - len(refused)
			if _, only := err.(*kafkaclient.TopicsRefused); err != nil && !only {
				// Lost: which topics were written?
				var left []string
				for _, t := range set.Topics {
					if _, bad := refused[t]; !bad {
						left = append(left, t)
					}
				}
				byTopic, _ := c.readConfigs(ctx, left, nil)
				for _, t := range left {
					r := byTopic[t]
					l, _ := configValueOf(r.entries, source.ThrottleKeys[2])
					f, _ := configValueOf(r.entries, source.ThrottleKeys[3])
					if r.err != nil || l != "" || f != "" {
						out.Removed--
						out.Unknown++
						out.UnknownObjects = append(out.UnknownObjects, "topic:"+t)
					}
				}
				out.Status, out.Error = "unknown", err.Error()
				out.NotSent = len(set.Brokers)
				for _, id := range set.Brokers {
					out.NotSentObjects = append(out.NotSentObjects, "broker:"+strconv.Itoa(int(id)))
				}
				return out.finish()
			}
		}
		if len(set.Brokers) > 0 {
			err := c.src.ThrottleBrokers(ctx, set.Brokers, 0)
			refused := map[int32]error{}
			var br *kafkaclient.BrokersRefused
			if errors.As(err, &br) {
				refused = br.Brokers
			}
			var left []int32
			for _, id := range set.Brokers {
				if e, bad := refused[id]; bad {
					groupRefusal(&out.Refused, "broker:"+strconv.Itoa(int(id)), e)
				} else {
					left = append(left, id)
				}
			}
			out.Removed += len(left)
			if _, only := err.(*kafkaclient.BrokersRefused); err != nil && !only {
				_, byBroker := c.readConfigs(ctx, nil, left)
				for _, id := range left {
					r := byBroker[id]
					if r.err != nil || slices.ContainsFunc(source.ThrottleKeys[:2], func(key string) bool {
						v, from := configValueOf(r.entries, key)
						return v != "" && from != source.ConfigDynamicDefault
					}) {
						out.Removed--
						out.Unknown++
						out.UnknownObjects = append(out.UnknownObjects, "broker:"+strconv.Itoa(int(id)))
					}
				}
				out.Status, out.Error = "unknown", err.Error()
			}
		}
		return out.finish()
	}
}

// finish settles the status of a removal and turns "nothing removed, something refused" into an error.
func (o *unthrottleOutcome) finish() (any, error) {
	if o.Status == "done" && o.refusedN() > 0 {
		o.Status = "partial"
	}
	if o.Removed == 0 && o.Unknown == 0 && o.Skipped == 0 && o.refusedN() > 0 {
		return o, &allRefused{Gesture: "removal of throttles", Refused: o.Refused, Result: o}
	}
	return o, nil
}
