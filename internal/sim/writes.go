package sim

import "time"

// WritesReplay is how long before the present the preset writes starts (sim_replay): 8 days and 6 hours, of which the disk of
// broker 5 is slow for the last 2 h 40.
const WritesReplay = 8*24*time.Hour + 6*time.Hour

const (
	// writesSlowBroker is the broker whose disk becomes slow, writesSlowFor how long before the end of the replay it does, and what
	// it adds at the leader and makes the other leaders wait for the copies (ms).
	writesSlowBroker             = int32(5)
	writesSlowFor                = 2*time.Hour + 40*time.Minute
	writesSlowLeader, writesWait = 25.0, 60.0
)

// writesAssignment places the n partitions of a topic on the 12 brokers of three racks so that those that hold a copy with broker 5 are
// led by eight others (1 to 4 and 6 to 9), broker 5 leading one in nine itself, and brokers 10 to 12 never share a partition with it.
func writesAssignment(n int) [][]int32 {
	with := []int32{5, 1, 2, 3, 4, 6, 7, 8, 9}
	out := make([][]int32, n)
	for i := range out {
		lead := with[i%len(with)]
		other := with[1+(i+3)%8]
		if other == lead {
			other = with[1+(i+4)%8]
		}
		if lead == 5 {
			out[i] = []int32{5, other, with[1+(i+5)%8]}
			if out[i][2] == other {
				out[i][2] = with[1+(i+6)%8]
			}
			continue
		}
		out[i] = []int32{lead, 5, other}
	}
	return out
}

// writesAround places partitions on the brokers but 5, brokers 10 to 12 among them.
func writesAround(n int) [][]int32 {
	ids := []int32{1, 2, 3, 4, 6, 7, 8, 9, 10, 11, 12}
	out := make([][]int32, n)
	for i := range out {
		out[i] = []int32{ids[i%11], ids[(i+4)%11], ids[(i+7)%11]}
	}
	return out
}

// writesSpec is a small cluster of 12 brokers on three racks for the screens of the writes: five topics (a large one of 700 bytes
// at 4.3 messages a batch, logs of 10 KiB at one a batch, one already well grouped, a very slow one, and what a group reads) and the
// disk of broker 5, which becomes slow 2 h 40 before the end of WritesReplay. Eight brokers share partitions that are written with it,
// three none. Nothing is generated, so that a replay of the whole time stays short.
func writesSpec() Spec {
	age := WritesReplay + 2*24*time.Hour
	return Spec{
		Seed: 5,
		Topics: []TopicSpec{
			{Name: "__consumer_offsets", Assignment: [][]int32{{10, 11, 12}, {1, 2, 3}, {4, 6, 7}}, Compact: true, Internal: true},
			{Name: "web.events.v1", Assignment: writesAssignment(48), RateMsgsPerSec: 600, MsgBytes: 700, PerBatch: 4.3, Age: age, Even: true},
			{Name: "logs.application.v1", Assignment: writesAssignment(24), RateMsgsPerSec: 240, MsgBytes: 10 << 10, PerBatch: 1, Age: age, Even: true},
			{Name: "orders.grouped.v1", Assignment: writesAround(12), RateMsgsPerSec: 300, MsgBytes: 500, PerBatch: 60, Age: age, Even: true},
			{Name: "payments.trickle.v1", Assignment: writesAssignment(6), RateMsgsPerSec: 3, MsgBytes: 1000, PerBatch: 1, Age: age, Even: true},
		},
		Groups: []GroupSpec{{Name: "logs-indexer-consumer", Topics: []string{"logs.application.v1"}, Members: 2}},
		Script: Script{{WritesReplay - writesSlowFor, func(c *Cluster) { c.SetSlowDisk(writesSlowBroker, writesSlowLeader, writesWait) }}},
	}
}
