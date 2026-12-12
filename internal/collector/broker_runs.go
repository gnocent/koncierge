package collector

import (
	"koncierge/internal/kafkaclient"
	"koncierge/internal/metalog"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// runsOf turns the records of the runs that a capture took into facts, in the order of the log (the lists keep it;
// the brokers are told in the order of their ids, which no one relies on).
func runsOf(lists map[int32]*metaList) []source.BrokerRun {
	var out []source.BrokerRun
	for _, l := range lists {
		for _, r := range l.all() {
			ch := r.Change
			run := source.BrokerRun{Broker: ch.BrokerID, At: ch.TimeMs, Epoch: ch.BrokerEpoch}
			switch {
			case ch.Type == metalog.TypeRegisterBroker:
				run.Kind = source.BrokerRunRegistered
				if ch.RunKnown {
					run.Incarnation = kafkaclient.TopicIDString(ch.Incarnation)
					for _, d := range ch.LogDirs {
						run.Dirs = append(run.Dirs, kafkaclient.TopicIDString(d))
					}
				}
			case ch.Type == metalog.TypeUnregisterBroker || ch.Fenced == 1:
				run.Kind = source.BrokerRunFenced
			case ch.Fenced == -1:
				run.Kind = source.BrokerRunUnfenced
			case ch.Shutdown == 1:
				run.Kind = source.BrokerRunShutdown
			default:
				continue
			}
			out = append(out, run)
		}
	}
	return out
}

// brokerFacts groups the facts by broker, in the order they come (the order of the log, kept by the lists: a date can be
// out of order, a clock being what it is), and keeps the first isolement of each epoch: Kafka 4.4 fences a stopped broker twice in one epoch, and
// the second says nothing more. ShutdownAt and FencedAt are the first of each in the window. Nil when there are none.
func brokerFacts(runs []source.BrokerRun) map[int32]store.BrokerFacts {
	if len(runs) == 0 {
		return nil
	}
	out := map[int32]store.BrokerFacts{}
	fenced := map[[2]int64]bool{} // broker, epoch
	for _, r := range runs {
		f := out[r.Broker]
		switch r.Kind {
		case source.BrokerRunFenced:
			if k := [2]int64{int64(r.Broker), r.Epoch}; fenced[k] {
				continue
			} else {
				fenced[k] = true
			}
			if f.FencedAt == 0 {
				f.FencedAt, f.FencedEpoch = r.At, r.Epoch
			}
		case source.BrokerRunUnfenced:
			delete(fenced, [2]int64{int64(r.Broker), r.Epoch}) // a fencing after it is a new departure, not a second one
		case source.BrokerRunShutdown:
			if f.ShutdownAt == 0 {
				f.ShutdownAt = r.At
			}
		}
		f.Runs = append(f.Runs, r)
		out[r.Broker] = f
	}
	return out
}
