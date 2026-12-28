package sim

import "time"

// The preset sante is what the health screens of a broker and of a machine show, played over a day: twelve brokers on three
// racks, one machine a rack, whose broker 3 writes nine times what the others do, broker 5 stops for a quarter of an hour
// and comes back with a setting changed, the disk of broker 9 passes 85 %, the agent of broker 10 falls silent and broker 11
// stops for good. Forty replicas also move to broker 6, and broker 7 falls behind for three minutes without stopping.
const (
	// SanteHot takes in all on broker SanteBusy.
	SanteHot     = "events.hot"
	SanteMoved   = "ledger.entries"
	SanteBusy    = int32(3)
	SanteTaking  = int32(6)
	SanteSlow    = int32(7)
	SanteStopped = int32(5)
	SanteFilling = int32(9)
	SanteMuted   = int32(10)
	SanteGone    = int32(11)
	// SanteSetting is the key that broker SanteStopped comes back with changed, from 168 to 72.
	SanteSetting = "log.retention.hours"

	santeGoneAt  = 2 * time.Hour
	santeMoveAt  = 6 * time.Hour
	santeSlowAt  = 18 * time.Hour
	santeSlowFor = 3 * time.Minute
	santeMoves   = 40
	santeStopAt  = 10 * time.Hour
	santeStopFor = 14 * time.Minute
	santeMuteAt  = 13 * time.Hour
)

// santeBase spreads eleven partitions on each leader, their followers in turn among the others, so that the leaders of a
// broker that stops are shared out and no broker takes them all.
func santeBase() [][]int32 {
	var out [][]int32
	for l := range int32(12) {
		var others []int32
		for o := range int32(12) {
			if o != l {
				others = append(others, 1+o)
			}
		}
		for k, o := range others {
			out = append(out, []int32{1 + l, o, others[(k+1)%len(others)]})
		}
	}
	return out
}

// santeLedger is the replicas of the partitions that move, none on the brokers that stop or take them.
func santeLedger() [][]int32 {
	pool := []int32{1, 2, 4, 8, 12}
	out := make([][]int32, santeMoves)
	for p := range out {
		out[p] = []int32{pool[p%5], pool[(p+1)%5], pool[(p+2)%5]}
	}
	return out
}

func santeSpec() Spec {
	return Spec{
		Seed:          59,
		DiskPerBroker: 400 << 30,
		Runs:          true,
		// The data of a broker is where the node_exporter of its machine says it is.
		DirsByBroker: true,
		BrokerConfig: map[string]string{SanteSetting: "168"},
		Topics: []TopicSpec{
			{Name: "__consumer_offsets", Partitions: 12, Compact: true, Internal: true},
			{Name: "events.base", Assignment: santeBase(), Even: true, RateMsgsPerSec: 1200, MsgBytes: 1024},
			{Name: SanteHot, Assignment: [][]int32{{SanteBusy, 1, 6}, {SanteBusy, 7, 2}, {SanteBusy, 8, 4}}, Even: true, RateMsgsPerSec: 800, MsgBytes: 1024},
			// A single copy that nothing writes to: it holds broker 9 just under its objective, which the day's traffic passes.
			{Name: "exports.archive", Assignment: [][]int32{{SanteFilling}}, MinISR: 1, Messages: 299 << 10, MsgBytes: 1 << 20, Retention: 30 * 24 * time.Hour},
			{Name: SanteMoved, Assignment: santeLedger(), Messages: 4000, MsgBytes: 1024},
		},
		Groups: []GroupSpec{{Name: "events-indexer", Topics: []string{"events.base", SanteHot}, Members: 3}},
		Script: Script{
			{santeGoneAt, func(c *Cluster) { _ = c.StopBroker(SanteGone) }},
			{santeMoveAt, func(c *Cluster) {
				for p, r := range santeLedger() {
					_ = c.Reassign(SanteMoved, int32(p), []int32{r[0], r[1], SanteTaking})
				}
			}},
			{santeStopAt, func(c *Cluster) { _ = c.StopBroker(SanteStopped) }},
			{santeStopAt + santeStopFor, func(c *Cluster) {
				_ = c.SetBrokerConfig(SanteStopped, SanteSetting, "72")
				_ = c.StartBroker(SanteStopped, DirsSame)
			}},
			{santeMuteAt, func(c *Cluster) { c.SetAgentSilent(SanteMuted, true) }},
			{santeSlowAt, func(c *Cluster) { _ = c.ShrinkISR(SanteSlow, 12, santeSlowFor) }},
		},
	}
}
