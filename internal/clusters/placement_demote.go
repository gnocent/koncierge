package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"

	"koncierge/internal/placement"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// demoteRequest is what a demotion asked, as its job keeps it: the brokers that the leaders were taken from.
type demoteRequest struct {
	Away []int32 `json:"away"`
}

// planDemote computes a demotion of leaders (placement.leaders with away): the replicas of the partitions that have an
// away broker first or as leader are reordered (nothing is copied) and elected, the others are left and counted. The
// plan is the one seen: a plan kept for the same fingerprint runs, but a partition whose new first replica has left the
// ISR since is left and counted, and never a partition more than the plan showed.
func planDemote(ctx context.Context, c *Cluster, topo *source.Topology, b actionBody) (*prepared, error) {
	pc, err := c.placementOf(ctx, topo)
	if err != nil {
		return nil, err
	}
	p := &prepared{plan: planOut{Target: c.Cfg.ID}}
	// The journal and the chronicle tell this election as a removal of leaders, not as the election of the preferred ones.
	p.extra = map[string]any{"away": b.Away}
	// A journal that cannot be read blocks as everywhere else: nothing is started on what is not known.
	if job, err := c.moves.Active(ctx); err != nil {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "jobs_unknown", Detail: err.Error()})
	} else if job != nil {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "move_job_running", Detail: strconv.FormatInt(job.ID, 10)})
	}
	var unknown []string
	for _, id := range b.Away {
		if i := slices.IndexFunc(pc.Brokers, func(x placement.Broker) bool { return x.ID == id }); i < 0 || pc.Brokers[i].Lost {
			unknown = append(unknown, strconv.Itoa(int(id)))
		}
	}
	if len(unknown) > 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "away_broker_unknown", Detail: joinCSV(unknown)})
	}
	// A new first replica is never taken among the brokers of the demotions still open.
	open, err := c.openDemotions(ctx, topo)
	if err != nil {
		return nil, err
	}
	held := heldBrokers(open)
	byRef := make(map[source.PartitionRef]placement.Partition, len(pc.Partitions))
	for _, x := range pc.Partitions {
		byRef[source.PartitionRef{Topic: x.Topic, Partition: x.ID}] = x
	}
	kept, seen := planKeptFor(c.Cfg.ID, b.seen, pc)
	if !seen {
		d := placement.Demote(pc, b.Away, held)
		kept.moves, kept.refused, kept.elect = d.Moves, d.Left, nil
		for _, r := range d.Elect {
			x := byRef[source.PartitionRef{Topic: r.Topic, Partition: r.Partition}]
			kept.elect = append(kept.elect, keptElect{r.Topic, r.Partition, x.Leader, slices.Clone(x.Replicas)})
		}
	}
	// The fingerprint is that of the plan seen (the moves and the elections with the leader and the replicas they were planned
	// on); what the ISR no longer allows at the execution is left out of what runs only, and counted.
	list, elect, refused := kept.moves, kept.elect, slices.Clone(kept.refused)
	if seen {
		lost := map[int32]bool{}
		for _, x := range pc.Brokers {
			lost[x.ID] = x.Lost
		}
		list = slices.DeleteFunc(slices.Clone(list), func(m placement.Move) bool {
			// A reordering never gives the lead to a broker that an open demotion holds away, even one opened since the preview.
			if !slices.Contains(held, m.To[0]) && slices.Contains(byRef[source.PartitionRef{Topic: m.Topic, Partition: m.Partition}].ISR, m.To[0]) {
				return false
			}
			refused = append(refused, placement.Refusal{Topic: m.Topic, Partition: m.Partition, Reason: placement.ReasonNotInSync})
			return true
		})
		elect = slices.DeleteFunc(slices.Clone(elect), func(e keptElect) bool {
			x := byRef[source.PartitionRef{Topic: e.Topic, Partition: e.Partition}]
			// An election with nothing to do (the first replica leads already, say by the automatic rebalance of Kafka since the
			// preview) is left and counted, never sent.
			// A leader that left the brokers set aside by itself (the rebalance of Kafka) has nothing to be taken from either.
			if x.Leader == x.Replicas[0] || !slices.Contains(b.Away, x.Leader) {
				refused = append(refused, placement.Refusal{Topic: e.Topic, Partition: e.Partition, Reason: placement.ReasonLedAlready})
				return true
			}
			if f := x.Replicas[0]; !lost[f] && !slices.Contains(held, f) && (x.ISR == nil || slices.Contains(x.ISR, f)) {
				return false
			}
			refused = append(refused, placement.Refusal{Topic: e.Topic, Partition: e.Partition, Reason: placement.ReasonNotInSync})
			return true
		})
	}
	// A partition that an open demotion laid down is not taken again by another: it is given back first. The elections alone
	// change no order, and the partitions that the same perimeter still lacks are not in an open demotion any more.
	for _, d := range open {
		n := 0
		for _, m := range list {
			if d.parts[source.PartitionRef{Topic: m.Topic, Partition: m.Partition}] {
				n++
			}
		}
		if n > 0 {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "demotion_overlaps", Detail: strconv.FormatInt(d.Job, 10) + ":" + strconv.Itoa(n)})
		}
	}
	var changed []election
	pseudo := slices.Clone(list)
	for _, e := range elect {
		x := byRef[source.PartitionRef{Topic: e.Topic, Partition: e.Partition}]
		if len(changed) < shownMoves {
			changed = append(changed, election{Topic: e.Topic, Partition: e.Partition, From: x.Leader, To: x.Replicas[0]})
		}
		pseudo = append(pseudo, placement.Move{Topic: e.Topic, Partition: e.Partition, From: x.Replicas, To: x.Replicas})
	}
	view := placementView{Partitions: len(list), Elected: len(elect), Moves: list[:min(len(list), shownMoves)], Elections: changed, Refused: groupRefused(refused)}
	view.Brokers, view.Untouched = touchedOf(pc, placement.Balance(pc, pseudo))
	p.plan.After = view
	// The cluster is asked at the preview and the approval whether it would take the reassignments (the right to alter).
	// The elections are asked as well: a plan of elections alone is validated too.
	all := itemsOf(list)
	for _, e := range elect {
		all = append(all, store.MoveItem{Topic: e.Topic, Partition: e.Partition, Before: e.Replicas, After: e.Replicas})
	}
	c.validateMoves(ctx, p, b, all, 0)
	p.basis = struct {
		Moves []placement.Move
		Elect []keptElect
		Away  []int32
	}{kept.moves, kept.elect, b.Away}
	if len(list)+len(elect) == 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "no_change"})
	}
	if len(refused) > 0 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "demote_left", Detail: strconv.Itoa(len(refused))})
	}
	// Simple information, never blocking (measured at the bench, fact 8): the coordinators of groups and of transactions
	// that an away broker leads are moved with its leaders, and a topic created afterwards may give it leaders again.
	// The two notes about coordinators are said only when an away broker leads some of them.
	groups, txns := coordinatorsLedBy(topo, b.Away)
	if groups > 0 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "demote_coordinators"})
	}
	if txns > 0 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "demote_transactions"})
	}
	p.plan.Warnings = append(p.plan.Warnings, note{Code: "demote_topic_created_later"})
	p.keep = func(fingerprint string) {
		kept.fingerprint = fingerprint
		keepPlan(c.Cfg.ID, kept)
	}
	request, _ := json.Marshal(demoteRequest{Away: b.Away})
	p.run = func(ctx context.Context) (any, error) {
		out := map[string]any{}
		// The job comes first: it is what follows the demotion. Its items are the reorderings, and the partitions that an
		// election alone delivers (same order before and after), so that a demotion of elections only is followed too.
		items := itemsOf(list)
		for _, e := range elect {
			items = append(items, store.MoveItem{Topic: e.Topic, Partition: e.Partition, Before: e.Replicas, After: e.Replicas})
		}
		if len(items) > 0 {
			id, err := c.moves.Start(ctx, store.MoveJob{Kind: b.Kind, Target: p.plan.Target, Actor: b.actor, Request: request}, items, topo)
			if err != nil {
				return out, err
			}
			out["job"] = id
		}
		// The elections are given by the job, after it has read the partition again (replicas and ISR): not from here.
		out["elections"] = len(elect)
		return out, nil
	}
	return p, nil
}

func joinCSV(s []string) string {
	out := ""
	for i, x := range s {
		if i > 0 {
			out += ","
		}
		out += x
	}
	return out
}

// coordinatorsLedBy counts the partitions of the group and of the transaction coordinators that the brokers lead.
func coordinatorsLedBy(topo *source.Topology, brokers []int32) (groups, txns int) {
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		if tp.Name != "__consumer_offsets" && tp.Name != "__transaction_state" {
			continue
		}
		for _, x := range tp.Partitions {
			if !slices.Contains(brokers, x.Leader) {
				continue
			}
			if tp.Name == "__consumer_offsets" {
				groups++
			} else {
				txns++
			}
		}
	}
	return groups, txns
}
