package sim

import (
	"fmt"
	"time"
)

// LogsReplay is how long before the present the preset logs starts (sim_replay): 8 days and 6 hours, of which the answers of broker 7
// are late for the last 2 h 40.
const LogsReplay = 8*24*time.Hour + 6*time.Hour

const (
	// logsLateBroker is the broker whose answers to the writes leave late, logsLateFor how long before the end of the replay they do,
	// and by how much (ms).
	logsLateBroker = int32(7)
	logsLateFor    = 2*time.Hour + 40*time.Minute
	logsLateMs     = 45.0
)

// logsApps are the applications whose logs have a topic of their own.
var logsApps = []string{"payments-api", "checkout", "search", "identity", "catalog", "inventory", "shipping", "notifications", "billing",
	"recommendations", "gateway", "fraud-check", "profile", "reviews", "pricing", "loyalty", "returns", "mailer", "cart", "media",
	"geo", "audit", "scheduler", "support-portal", "reporting"}

// logsAssignment places the n partitions of a topic on the 12 brokers, three copies on three racks (a step of 4 changes rack), so that
// every broker leads the same number of them over the whole cluster (from is where the topic starts).
func logsAssignment(n, from int) [][]int32 {
	out := make([][]int32, n)
	for i := range out {
		l := (from + i) % 12
		out[i] = []int32{int32(l + 1), int32((l+4)%12 + 1), int32((l+8)%12 + 1)}
	}
	return out
}

// logsSpec is a small cluster of 12 brokers on three racks for the screens of the writes with many alike topics: 25 logs of one message
// a batch (from 1.2 to 3.8 messages a second a partition), two well grouped topics, a group that reads five of the logs, and the answers
// of broker 7 that leave 45 ms late for the last 2 h 40 of LogsReplay. The logs are kept a day, so that the disks do not fill. Nothing
// is generated, so that a replay of the whole time stays short.
func logsSpec() Spec {
	age := LogsReplay + 2*24*time.Hour
	topics := []TopicSpec{{Name: "__consumer_offsets", Assignment: [][]int32{{10, 11, 12}, {1, 2, 3}, {4, 6, 7}}, Compact: true, Internal: true}}
	var read []string
	for i, app := range logsApps {
		name := fmt.Sprintf("logs.%s.v1", app)
		if i%5 == 0 {
			read = append(read, name)
		}
		topics = append(topics, TopicSpec{Name: name, Assignment: logsAssignment(24, i*5), RateMsgsPerSec: 30 + 2.5*float64(i),
			MsgBytes: int64(10<<10 + ((i*7)%9-4)*60), PerBatch: 1, Age: age, Even: true, Retention: 24 * time.Hour})
	}
	topics = append(topics,
		TopicSpec{Name: "orders.v1", Assignment: logsAssignment(12, 3), RateMsgsPerSec: 300, MsgBytes: 500, PerBatch: 60, Age: age, Even: true},
		TopicSpec{Name: "metrics.gauge.v1", Assignment: logsAssignment(24, 8), RateMsgsPerSec: 500, MsgBytes: 300, PerBatch: 40, Age: age, Even: true})
	return Spec{
		Seed:   7,
		Topics: topics,
		Groups: []GroupSpec{{Name: "logs-indexer", Topics: read, Members: 2}},
		Script: Script{{LogsReplay - logsLateFor, func(c *Cluster) { c.SetLateAnswers(logsLateBroker, logsLateMs) }}},
	}
}
