package clusters

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// maxReassigned bounds the partitions that a cancel names, as the panel and the form of the gesture do.
const maxReassigned = diag.OutsideAllPartitions

// reassignedTopic is what a cancel names: the partitions of a topic, each with the target the operator saw (the replicas without
// those that leave). The gesture reads the cluster again and leaves a partition whose target is no longer that one.
type reassignedTopic struct {
	Topic string           `json:"topic"`
	Parts []reassignedPart `json:"parts"`
}

type reassignedPart struct {
	Partition int32   `json:"partition"`
	To        []int32 `json:"to"`
}

// checkReassigned refuses a body that names reassignments where none applies, and a cancel that names none or too many.
func checkReassigned(b actionBody) error {
	if b.Kind != actCancel {
		if b.Reassigned != nil {
			return api.BadRequest("reassigned applies to placement.cancel, not to " + b.Kind)
		}
		return nil
	}
	if b.Topic != "" || len(b.Topics) > 0 || b.Parts != nil || b.Only != nil || b.Job != 0 || b.Rate != 0 || len(b.From) > 0 || len(b.Brokers) > 0 || b.Broker != nil {
		return api.BadRequest("placement.cancel takes the reassignments to cancel (reassigned), nothing else")
	}
	n := 0
	seen := map[string]bool{}
	for _, t := range b.Reassigned {
		if t.Topic == "" || len(t.Parts) == 0 || seen[t.Topic] {
			return api.BadRequest("reassigned names each topic once, with partitions")
		}
		seen[t.Topic] = true
		ids := map[int32]bool{}
		for _, p := range t.Parts {
			if p.Partition < 0 || ids[p.Partition] {
				return api.BadRequest("reassigned names each partition of " + t.Topic + " once")
			}
			ids[p.Partition] = true
		}
		n += len(t.Parts)
	}
	if n == 0 {
		return api.BadRequest("reassigned is empty: name the reassignments to cancel")
	}
	if n > maxReassigned {
		return api.BadRequest("reassigned names " + strconv.Itoa(n) + " partitions: " + strconv.Itoa(maxReassigned) + " at most")
	}
	return nil
}

// cancelBack is a partition that the cancel takes back: where it is now, and where it returns.
type cancelBack struct {
	Partition int32   `json:"partition"`
	Now       []int32 `json:"now"`
	Back      []int32 `json:"back"`
}

type cancelTopicView struct {
	Topic      string       `json:"topic"`
	Partitions int          `json:"partitions"`
	Parts      []cancelBack `json:"parts"`
	// Copied is the bytes already copied that the cancel erases, ToCopy those that the reassignment had to copy; Sized says that
	// both are known (a size not read is not told, and no bar is drawn from it).
	Copied int64 `json:"copied"`
	ToCopy int64 `json:"to_copy"`
	Sized  bool  `json:"sized"`
}

// cancelView is what the preview of a cancel shows.
type cancelView struct {
	// At is the date of the reading of the reassignments that the plan stands on.
	At int64 `json:"at"`
	// Asked counts the partitions named; Partitions those that the cancel takes back, the others being left.
	Asked      int `json:"asked"`
	Partitions int `json:"partitions"`
	// Finished are those that no longer move, Moved those sent elsewhere since they were seen (their target is no longer the
	// one named), Unclean those whose ISR holds only replicas that arrive: reverting could lose messages.
	Finished  int `json:"finished"`
	Moved     int `json:"moved"`
	Unclean   int `json:"unclean"`
	Preferred int `json:"preferred"`
	// Topics shows the first topics; TopicsTotal counts them all.
	Topics      []cancelTopicView `json:"topics"`
	TopicsTotal int               `json:"topics_total"`
	// Left names the first partitions that stay as they are, with the reason (finished, moved or unclean).
	Left []cancelLeft `json:"left,omitempty"`
	// Copied and ToCopy sum those of the topics (all of them, not only the first shown); Sized says that every topic is sized.
	Copied int64 `json:"copied"`
	ToCopy int64 `json:"to_copy"`
	Sized  bool  `json:"sized"`
}

type cancelLeft struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Reason    string `json:"reason"`
}

// cancelSet is what a cancel takes back, read from a capture of the cluster: the partitions, and the view of the preview.
type cancelSet struct {
	Refs []source.PartitionRef
	View cancelView
}

// cancelOf says, on a capture, which of the named reassignments are taken back and which are left, and why. A partition that no
// longer moves, whose target is not the one named, or whose ISR holds none of the replicas it would return to, is left and counted.
func cancelOf(topo *source.Topology, named []reassignedTopic) cancelSet {
	var set cancelSet
	v := &set.View
	v.Topics = []cancelTopicView{}
	sizes := replicaSizesOf(topo, named)
	allSized := true
	for _, t := range named {
		tv := cancelTopicView{Sized: true}
		tp := topo.Topic(t.Topic)
		for _, np := range t.Parts {
			v.Asked++
			ref := source.PartitionRef{Topic: t.Topic, Partition: np.Partition}
			left := func(reason string) {
				switch reason {
				case "finished":
					v.Finished++
				case "moved":
					v.Moved++
				default:
					v.Unclean++
				}
				if len(v.Left) < diag.OutsidePartsPerTopic*3 {
					v.Left = append(v.Left, cancelLeft{t.Topic, np.Partition, reason})
				}
			}
			var p *source.Partition
			if tp != nil {
				for i := range tp.Partitions {
					if tp.Partitions[i].ID == np.Partition {
						p = &tp.Partitions[i]
					}
				}
			}
			if p == nil || len(p.Adding) == 0 && len(p.Removing) == 0 {
				left("finished")
				continue
			}
			target := slices.DeleteFunc(slices.Clone(p.Replicas), func(b int32) bool { return slices.Contains(p.Removing, b) })
			if !slices.Equal(target, np.To) {
				left("moved")
				continue
			}
			back := slices.DeleteFunc(slices.Clone(p.Replicas), func(b int32) bool { return slices.Contains(p.Adding, b) })
			if !slices.ContainsFunc(p.ISR, func(b int32) bool { return slices.Contains(back, b) }) {
				left("unclean")
				continue
			}
			set.Refs = append(set.Refs, ref)
			tv.Partitions++
			if c, n, ok := sizes.copied(ref, p, back); ok {
				tv.Copied += c
				tv.ToCopy += n
			} else {
				tv.Sized = false
			}
			if len(back) > 0 && len(p.Replicas) > 0 && back[0] != p.Replicas[0] {
				v.Preferred++
			}
			if len(tv.Parts) < diag.OutsidePartsPerTopic {
				tv.Parts = append(tv.Parts, cancelBack{Partition: np.Partition, Now: p.Replicas, Back: back})
			}
		}
		if tv.Partitions > 0 {
			tv.Topic = t.Topic
			if !tv.Sized {
				tv.Copied, tv.ToCopy = 0, 0
				allSized = false
			}
			v.Copied += tv.Copied
			v.ToCopy += tv.ToCopy
			v.TopicsTotal++
			v.Topics = append(v.Topics, tv)
		}
	}
	v.Partitions = len(set.Refs)
	v.Sized = allSized && v.Partitions > 0
	slices.SortFunc(v.Topics, func(a, b cancelTopicView) int {
		return cmp.Or(cmp.Compare(b.Partitions, a.Partitions), cmp.Compare(a.Topic, b.Topic))
	})
	if len(v.Topics) > diag.OutsideTopicsShown {
		v.Topics = v.Topics[:diag.OutsideTopicsShown]
	}
	return set
}

// planCancel computes the cancel of reassignments that no job of Koncierge started. The partitions are named by the operator and
// read again here: what finished, moved elsewhere or could lose messages is left and counted, the rest is cancelled. The plan does
// not depend on what is left, so that a partition that finishes in the meantime does not make the preview stale.
func planCancel(ctx context.Context, c *Cluster, topo *source.Topology, b actionBody) (*prepared, error) {
	set := cancelOf(topo, b.Reassigned)
	set.View.At = cmp.Or(topo.MovesAt, topo.At)
	p := &prepared{plan: planOut{Target: c.Cfg.ID, Destructive: true, Confirm: c.Cfg.ID, After: set.View}}
	if job, err := c.moves.Active(ctx); err != nil {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "jobs_unknown", Detail: err.Error()})
	} else if job != nil {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "move_job_running", Detail: strconv.FormatInt(job.ID, 10)})
	}
	// Reassignments read before this reading of the cluster are an old state: cancelling on it could stop another tool's move.
	if topo.MovesUnread || (topo.MovesAt > 0 && topo.MovesAt < b.readFrom) {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "moves_unread", Detail: strconv.FormatInt(topo.MovesAt, 10)})
	} else if !anyMoving(topo) {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "nothing_moving"})
	} else if set.View.Partitions == 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "nothing_to_cancel"})
	}
	v := set.View
	for _, w := range []struct {
		code string
		n    int
	}{{"cancel_changed", v.Finished + v.Moved}, {"cancel_unclean", v.Unclean}, {"cancel_preferred", v.Preferred}} {
		if w.n > 0 {
			n := note{Code: w.code, Detail: strconv.Itoa(w.n)}
			if w.code == "cancel_unclean" {
				n.Names = namesOf(leftNames(v.Left, "unclean"))
			}
			p.plan.Warnings = append(p.plan.Warnings, n)
		}
	}
	if v.Partitions > 0 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "cancel_restarts"})
	}
	c.validateCancel(ctx, p, b)
	p.run = c.cancelRun(b)
	// The entry of the journal is written before the sending and holds every partition asked, not the few that the preview names.
	names := make([]string, len(set.Refs))
	for i, r := range set.Refs {
		names[i] = r.Topic + "/" + strconv.Itoa(int(r.Partition))
	}
	p.journal = map[string]any{"view": set.View, "partitions": names}
	p.runAudited = func(ctx context.Context, _ int64) (any, error) { return p.run(ctx) }
	return p, nil
}

// anyMoving says that the capture shows a reassignment in progress.
func anyMoving(topo *source.Topology) bool {
	for i := range topo.Topics {
		for j := range topo.Topics[i].Partitions {
			if x := &topo.Topics[i].Partitions[j]; len(x.Adding) > 0 || len(x.Removing) > 0 {
				return true
			}
		}
	}
	return false
}

// leftNames lists, as topic/partition, the first partitions left for a reason.
func leftNames(left []cancelLeft, reason string) []string {
	var out []string
	for _, l := range left {
		if l.Reason == reason && len(out) < 3 {
			out = append(out, fmt.Sprintf("%s/%d", l.Topic, l.Partition))
		}
	}
	return out
}

// validateCancel checks the right that a cancel needs, Alter on the cluster, as the preview of a move does: Kafka has no way to
// try a cancel without writing it. A refusal is a blocker, an answer that could not be had a warning.
func (c *Cluster) validateCancel(ctx context.Context, p *prepared, b actionBody) {
	v, ok := c.src.(source.Validator)
	if !b.validate || !ok || len(p.plan.Blockers) > 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, validateBudget)
	defer cancel()
	switch allowed, err := v.AlterAllowed(ctx); {
	case err != nil:
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "not_validated", Detail: err.Error()})
	case !allowed:
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "cluster_would_refuse", Reason: "alter"})
	default:
		p.plan.Validated = &validated{At: c.clk.Now(), Alter: true, Not: []string{"cancel"}}
	}
}

// sizeIndex is the bytes of the replicas of the named topics, as the last reading of the log dirs gave them. Nothing is read more.
type sizeIndex struct {
	at   bool
	gaps map[string]bool
	kept []int32
	by   map[source.PartitionRef]map[int32]int64
}

func replicaSizesOf(topo *source.Topology, named []reassignedTopic) sizeIndex {
	ix := sizeIndex{at: topo.LogDirsAt > 0, kept: topo.LogDirsKept, gaps: map[string]bool{}, by: map[source.PartitionRef]map[int32]int64{}}
	if !ix.at {
		return ix
	}
	want := map[string]bool{}
	for _, t := range named {
		want[t.Topic] = true
	}
	for _, g := range topo.SizeGaps {
		ix.gaps[g] = true
	}
	for _, s := range topo.ReplicaSizes {
		if !want[s.Topic] {
			continue
		}
		ref := source.PartitionRef{Topic: s.Topic, Partition: s.Partition}
		if ix.by[ref] == nil {
			ix.by[ref] = map[int32]int64{}
		}
		ix.by[ref][s.Broker] = max(0, s.Size)
	}
	return ix
}

// copied gives, for a partition that goes back, the bytes copied so far to the replicas that arrive and the bytes it had to copy
// (the size of the replicas that stay, for each replica that arrives). Not known (ok false) when no size was read, a topic has a
// replica in a failed log directory, a broker kept its sizes from before a silence, or no replica that stays has a size.
func (ix sizeIndex) copied(ref source.PartitionRef, p *source.Partition, back []int32) (copied, toCopy int64, ok bool) {
	if !ix.at || ix.gaps[ref.Topic] {
		return 0, 0, false
	}
	got := ix.by[ref]
	var whole int64
	found := false
	for _, b := range back {
		if s, has := got[b]; has {
			whole, found = max(whole, s), true
		}
	}
	if !found {
		return 0, 0, false
	}
	for _, b := range p.Adding {
		if slices.Contains(ix.kept, b) {
			return 0, 0, false
		}
		copied += min(got[b], whole)
		toCopy += whole
	}
	return copied, toCopy, true
}
