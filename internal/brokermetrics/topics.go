package brokermetrics

import (
	"context"
	"sort"
	"sync"

	"koncierge/internal/promtext"
)

// MaxTopics is how many topics are asked of a broker in one reading.
const MaxTopics = 50

// TopicCount holds the cumulative counters that a broker keeps for the partitions it leads
// of one topic, since its start: the messages and the bytes received, and the produce
// requests, one per partition written (a batch each).
type TopicCount struct {
	Messages, Bytes, Lots float64
}

// The per-topic counters: the name of the MBean (attribute Count) and of the series that the
// Kafka example of the jmx_exporter project exports for it, with the label topic. The rules file
// of Koncierge has them as lines to uncomment.
const (
	topicMessagesMBean = topicMetrics + "MessagesInPerSec,topic="
	topicBytesMBean    = topicMetrics + "BytesInPerSec,topic="
	topicLotsMBean     = topicMetrics + "TotalProduceRequestsPerSec,topic="

	topicMessagesSeries = "kafka_server_brokertopicmetrics_messagesin_total"
	topicBytesSeries    = "kafka_server_brokertopicmetrics_bytesin_total"
	topicLotsSeries     = "kafka_server_brokertopicmetrics_totalproducerequests_total"
)

// TopicReader is a Reader that can also read the counters of some topics. The counters
// come in Sample.Topics; a failure of that reading never makes the reading fail, it is in
// Sample.TopicsProblem. The topics are at most MaxTopics, the others are ignored.
type TopicReader interface {
	Reader
	ReadTopics(ctx context.Context, e Endpoint, topics []string) (Sample, error)
}

// ValidTopic says whether a topic can be named in an MBean without quoting: Kafka only allows
// letters, digits, '.', '_' and '-' in a topic name.
func ValidTopic(t string) bool {
	if t == "" || len(t) > 249 {
		return false
	}
	for _, r := range t {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// cleanTopics gives the topics to ask: valid, without duplicate, sorted, at most MaxTopics.
func cleanTopics(topics []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range topics {
		if ValidTopic(t) && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	sort.Strings(out)
	if len(out) > MaxTopics {
		out = out[:MaxTopics]
	}
	return out
}

// topicSet is what a reading of the counters gathers, a counter at a time.
type topicSet map[string]*[3]*float64

func (s topicSet) put(topic string, i int, v float64) {
	if !valid(v) {
		return
	}
	p := s[topic]
	if p == nil {
		p = new([3]*float64)
		s[topic] = p
	}
	p[i] = &v
}

// counts keeps the topics for which the three counters are known.
func (s topicSet) counts() map[string]TopicCount {
	var out map[string]TopicCount
	for t, p := range s {
		if p[0] == nil || p[1] == nil || p[2] == nil {
			continue
		}
		if out == nil {
			out = map[string]TopicCount{}
		}
		out[t] = TopicCount{*p[0], *p[1], *p[2]}
	}
	return out
}

// ReadAllTopics reads every endpoint like ReadAll, asking of each the topics it is given
// (by the key of the endpoint) when its reader can read them.
func ReadAllTopics(ctx context.Context, r Reader, endpoints map[int32]Endpoint, topics map[int32][]string, concurrency int) map[int32]Result {
	tr, ok := r.(TopicReader)
	if !ok {
		return ReadAll(ctx, r, endpoints, concurrency)
	}
	if concurrency <= 0 {
		concurrency = promtext.DefaultConcurrency
	}
	out := make(map[int32]Result, len(endpoints))
	var mu sync.Mutex
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for id, e := range endpoints {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				mu.Lock()
				out[id] = Result{Err: ctx.Err()}
				mu.Unlock()
				return
			}
			var s Sample
			var err error
			if len(topics[id]) > 0 {
				s, err = tr.ReadTopics(ctx, e, topics[id])
			} else {
				s, err = tr.Read(ctx, e)
			}
			mu.Lock()
			out[id] = Result{Sample: s, Err: err}
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}
