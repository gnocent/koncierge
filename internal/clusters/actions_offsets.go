package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/offsets"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// planOffsets computes the offset actions with the logic of kcg.
func (h *handlers) planOffsets(ctx context.Context, c *Cluster, topo *source.Topology, b actionBody) (*prepared, error) {
	var done []offsets.Change
	// fromDelete says that the entry restored is the deletion of a group.
	var fromDelete bool
	topics, groupNames := b.Topics, []string{}
	addGroup := func(names ...string) {
		for _, n := range names {
			if n != "" {
				groupNames = append(groupNames, n)
			}
		}
	}
	// Several groups at once: named topics only, a thousand groups never
	// changed by mistake on every topic they read.
	many := len(b.Groups) > 0
	if many {
		switch {
		case b.Kind != actOffsetsAlign && b.Kind != actOffsetsDelete:
			return nil, api.BadRequest("groups apply to an alignment or a deletion of offsets")
		case b.Group != "":
			return nil, api.BadRequest("group or groups, not both")
		case len(topics) == 0:
			return nil, api.BadRequest("topics are required with groups")
		}
	}
	switch b.Kind {
	case actOffsetsRestore:
		entry, err := h.s.Store().AuditByID(ctx, b.AuditID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, api.NotFound("unknown entry of the journal")
		}
		if err != nil {
			return nil, err
		}
		// A failed action may have gone part of the way.
		// The deletion of a group too: done, failed, or left "started" alone when its entry could not be completed. Its changes are
		// the positions the group held, which the restoration writes again, and so makes the group again.
		fromDelete = entry.Action == "action."+actGroupDelete || entry.Action == "action.failed."+actGroupDelete || entry.Action == "action.started."+actGroupDelete
		offsetAction := strings.HasPrefix(entry.Action, "action.offsets.") || strings.HasPrefix(entry.Action, "action.failed.offsets.") || fromDelete
		if !strings.HasPrefix(entry.Target, c.Cfg.ID+"/") || !offsetAction {
			return nil, api.BadRequest("this entry of the journal cannot be restored")
		}
		var d struct {
			Changes []offsets.Change `json:"changes"`
		}
		if err := json.Unmarshal(entry.Details, &d); err != nil || len(d.Changes) == 0 {
			return nil, api.BadRequest("this entry of the journal holds no offsets")
		}
		done = d.Changes
		seen := map[string]bool{}
		for _, ch := range done {
			if !seen[ch.Topic] {
				seen[ch.Topic] = true
				topics = append(topics, ch.Topic)
			}
			addGroup(ch.Group)
		}
	case actOffsetsClean:
		if len(topics) == 0 {
			return nil, api.BadRequest("topics are required")
		}
		groupNames = topo.GroupNames()
	case actOffsetsAlign:
		if (b.Group == "" && !many) || b.Source == "" {
			return nil, api.BadRequest("group and source are required")
		}
		addGroup(b.Group, b.Source)
		addGroup(b.Groups...)
	case actOffsetsTransfer:
		// The source is the group looked at; the target may be a new one.
		if b.Group == "" || b.Source == "" || b.Topic == "" {
			return nil, api.BadRequest("group, source and topic are required")
		}
		if topo.Group(b.Source) == nil {
			return nil, api.NotFound("unknown group: " + b.Source)
		}
		topics = []string{b.Topic}
		addGroup(b.Group, b.Source)
	default:
		if b.Group == "" && !many {
			return nil, api.BadRequest("group is required")
		}
		addGroup(b.Group)
		addGroup(b.Groups...)
	}
	// A share group holds its positions at the broker: no action on offsets applies to it, and the
	// preview says so instead of promising a change that the execution cannot make. A cleaning
	// reaches every group, which holds no commit of a share group: only those it names count.
	targeted := groupNames
	if b.Kind == actOffsetsClean {
		targeted = append([]string{b.Group}, b.Groups...)
	}
	if err := refuseShareGroups(topo, targeted...); err != nil {
		return nil, err
	}
	if isGroupGesture(b) || fromDelete {
		if err := refuseStreamsGroups(topo, targeted...); err != nil {
			return nil, err
		}
	}
	// A reset or a jump by partitions takes the topics of its parts, and those partitions only.
	var chosen map[source.PartitionRef]bool
	if len(b.Parts) > 0 {
		var err error
		if topics, chosen, err = partsScope(topo, b.Parts); err != nil {
			return nil, err
		}
	}
	var typed map[string]map[int32]int64
	// The topics that the positions name, which the plan takes in when it has no topic of its own: positions alone are
	// the plan, and over a target they never take the other topics of the plan out of it.
	var typedTopics []string
	if len(b.Positions) > 0 {
		var err error
		if typed, typedTopics, err = positionsScope(topo, b, topics, chosen); err != nil {
			return nil, err
		}
		if b.To == "positions" && len(topics) == 0 {
			topics, typedTopics = typedTopics, nil
		}
	}
	var first *source.OffsetsSample
	if len(topics) == 0 {
		// The topics the group reads, and those of its source.
		var err error
		first, err = c.src.Offsets(ctx, []string{}, groupNames)
		if err != nil {
			return nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
		}
		seen := map[string]bool{}
		for _, g := range groupNames {
			for t := range first.Commits[g] {
				if !seen[t] {
					seen[t] = true
					topics = append(topics, t)
				}
			}
		}
		for _, name := range typedTopics {
			if !seen[name] {
				seen[name] = true
				topics = append(topics, name)
			}
		}
		sort.Strings(topics)
		// No commit anywhere: no topic, which the second reading must not take
		// for every topic of the cluster.
		if topics == nil {
			topics = []string{}
		}
	}
	sample, err := c.src.Offsets(ctx, topics, groupNames)
	if err != nil {
		return nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
	}
	var parts []offsets.Partition
	// The partitions whose start or end did not come (a leader being elected,
	// a broker that did not answer): their bounds would pass for 0, and a
	// reset to earliest or latest would write 0.
	unread := map[source.PartitionRef]bool{}
	for _, name := range topics {
		tp := topo.Topic(name)
		if tp == nil {
			if b.Kind == actOffsetsRestore {
				continue // Restore says which partition is gone
			}
			return nil, api.NotFound("unknown topic: " + name)
		}
		for i := range tp.Partitions {
			id := tp.Partitions[i].ID
			if chosen != nil && !chosen[source.PartitionRef{Topic: name, Partition: id}] {
				continue
			}
			// A reset on some partitions only is judged on those: the bounds of the others (a step beyond their end)
			// are none of its business.
			if b.Kind == actOffsetsReset && len(b.Only) > 0 && !slices.Contains(b.Only, id) {
				continue
			}
			start, okStart := sample.Start[name][id]
			end, okEnd := sample.End[name][id]
			if !okStart || !okEnd {
				unread[source.PartitionRef{Topic: name, Partition: id}] = true
			}
			parts = append(parts, offsets.Partition{Topic: name, Partition: id, Start: start, End: end})
		}
	}
	groups := make([]offsets.Group, 0, len(groupNames))
	for _, name := range groupNames {
		g := offsets.Group{Name: name, Offsets: sample.Commits[name]}
		if st := topo.Group(name); st != nil {
			g.State = st.State
		}
		groups = append(groups, g)
	}
	state := offsets.NewState(parts, groups)
	p := &prepared{plan: planOut{Reversible: true}}
	if b.Fresh {
		freshChecks(p, topo, sample, b)
	}
	refuse := func(err error) {
		var rf *offsets.Refusal
		if !errors.As(err, &rf) {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "offsets_refused", Detail: err.Error()})
			return
		}
		// The reason and its names let the interface say it in its language; the detail stays English.
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "offsets_refused", Detail: rf.Error(), Reason: rf.Reason, Names: namesOf(rf.Names)})
		for _, part := range rf.Parts {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "offsets_refused", Detail: part.Error(), Reason: part.Reason, Names: namesOf(part.Names)})
		}
	}
	var changes []offsets.Change
	// The partitions of a reset to a date that the cluster gave no offset for.
	var missing []string
	// bounds says that the plan reads the start or the end of the partitions.
	bounds := b.Kind == actOffsetsReset || b.Kind == actOffsetsSkip
	switch b.Kind {
	case actOffsetsReset:
		p.plan.Target = b.Group
		if strings.HasPrefix(b.To, "shift:") {
			n, err := parseShift(b.To)
			if err != nil {
				return nil, err
			}
			sh, err := state.Shift(b.Group, n)
			if err != nil {
				refuse(err)
			} else {
				changes = sh.Changes
				if len(sh.Bounded) > 0 {
					p.plan.Warnings = append(p.plan.Warnings, note{Code: "shift_bounded", Detail: firstFive(sh.Bounded), Names: namesOf(sh.Bounded)})
				}
				if len(sh.Left) > 0 {
					p.plan.Warnings = append(p.plan.Warnings, note{Code: "shift_no_position", Detail: firstFive(sh.Left), Names: namesOf(sh.Left)})
				}
			}
		} else if ms, ok := strings.CutPrefix(b.To, "date:"); ok {
			at, err := strconv.ParseInt(ms, 10, 64)
			if err != nil {
				return nil, api.BadRequest("date:<ms> expected")
			}
			// Only the partitions asked: the others are not listed for nothing.
			scope := parts
			if len(b.Only) > 0 {
				scope = nil
				for _, part := range parts {
					if slices.Contains(b.Only, part.Partition) {
						scope = append(scope, part)
					}
				}
			}
			to, err := offsetsAfter(ctx, c.src, scope, at)
			if err != nil {
				return nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
			}
			// A partition without an answer is not left as it is in silence.
			for _, part := range scope {
				if _, ok := to[part.Topic][part.Partition]; !ok {
					unread[source.PartitionRef{Topic: part.Topic, Partition: part.Partition}] = true
					missing = append(missing, fmt.Sprintf("%s/%d", part.Topic, part.Partition))
				}
			}
			changes = state.AlignTo(b.Group, to)
		} else if b.To == "positions" {
			// Only the positions given move.
			if typed == nil {
				return nil, api.BadRequest("positions is required with to: positions")
			}
			if err := state.CheckWithin(typed); err != nil {
				refuse(err)
			} else {
				changes = state.AlignTo(b.Group, typed)
			}
		} else if b.To == "" {
			return nil, api.BadRequest("to is required")
		} else if changes, err = state.Align(b.To, b.Group); err != nil {
			refuse(err)
		}
		// Lines modified by hand replace those of the target for their partitions.
		if typed != nil && b.To != "positions" && len(p.plan.Blockers) == 0 {
			if err := state.CheckWithin(typed); err != nil {
				refuse(err)
			} else {
				changes = state.Override(b.Group, changes, typed)
			}
		}
	case actOffsetsSkip:
		p.plan.Target = b.Group
		changes, err = planSkip(b, state, typed, p, refuse, topo)
		if err != nil {
			return nil, err
		}
	case actOffsetsAlign:
		p.plan.Target = b.Group
		to := b.Group
		if many {
			// Every group named but the source, a group without any offset on
			// the topics being left alone: what the logic calls all.
			p.plan.Target, to = strings.Join(topics, ","), "all"
		}
		// A group may be named like an offset or a keyword ("100", "latest"):
		// when it exists, the source is that group, not a position of the log.
		_, isGroup := sample.Commits[b.Source]
		if lookAlike(b.Source) && (isGroup || topo.Group(b.Source) != nil) {
			switch {
			case many:
				p.plan.Blockers = append(p.plan.Blockers, note{Code: "source_ambiguous", Detail: b.Source})
			case b.Source == b.Group:
				refuse(offsets.SameGroup(b.Group))
			case len(sample.Commits[b.Source]) == 0:
				refuse(offsets.NoOffsets(b.Source))
			default:
				changes = state.AlignTo(b.Group, sample.Commits[b.Source])
			}
		} else {
			// earliest, latest or an offset read the bounds of the log.
			_, numeric := strconv.ParseInt(b.Source, 10, 64)
			bounds = b.Source == "earliest" || b.Source == "latest" || numeric == nil
			if changes, err = state.Align(b.Source, to); err != nil {
				refuse(err)
			}
		}
	case actOffsetsDelete:
		p.plan.Target = b.Group
		p.plan.Destructive, p.plan.Confirm = true, b.Group
		if many {
			// The groups of a topic erased at once: the topic is typed again.
			p.plan.Target, p.plan.Confirm = strings.Join(topics, ","), topics[0]
		}
		changes = state.Delete(b.Only)
	case actOffsetsClean:
		p.plan.Target = strings.Join(topics, ",")
		p.plan.Destructive, p.plan.Confirm = true, topics[0]
		var warnings []*offsets.Refusal
		if changes, warnings, err = state.Clean(b.Keep); err != nil {
			refuse(err)
		}
		for _, w := range warnings {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "offsets_warning", Detail: w.Error(), Reason: w.Reason, Names: namesOf(w.Names)})
		}
	case actOffsetsRestore:
		p.plan.Target = "journal:" + strconv.FormatInt(b.AuditID, 10)
		if changes, err = state.Restore(done); err != nil {
			var rf *offsets.Refusal
			if fromDelete && errors.As(err, &rf) && rf.Reason == "partitions_gone" {
				// A partition gone since the deletion: the group would be made again without it, which the preview does not offer.
				p.plan.Blockers = append(p.plan.Blockers, note{Code: "restore_partitions_gone", Detail: firstFive(rf.Names), Names: namesOf(rf.Names)})
			} else {
				refuse(err)
			}
		}
		// The group made again is written over what it holds now: what was committed since is overwritten.
		if fromDelete {
			for _, g := range groupNames {
				if len(sample.Commits[g]) > 0 {
					p.plan.Warnings = append(p.plan.Warnings, note{Code: "restore_overwrites", Detail: g})
				}
			}
		}
	case actOffsetsTransfer:
		p.plan.Target = b.Group
		if b.Erase {
			p.plan.Destructive, p.plan.Confirm = true, b.Source
		}
		if changes, err = state.Transfer(b.Source, b.Group, b.Erase); err != nil {
			refuse(err)
		}
		// A source that reads moves on: what is copied is where it stands at
		// the execution. Erasing it is refused below, like any active group.
		if !b.Erase {
			for _, g := range state.Active([]offsets.Change{{Group: b.Source}}) {
				p.plan.Warnings = append(p.plan.Warnings, note{Code: "source_active", Detail: g})
			}
		}
		rows := transferRows(topo.Topic(b.Topic), sample, b.Source, b.Group)
		p.plan.After = transferView{Source: b.Source, Target: b.Group, Topic: b.Topic, Erase: b.Erase, Partitions: rows}
		// Where the source has no offset, the target keeps its own, maybe old.
		var bare []string
		for _, r := range rows {
			if r.Source == nil {
				bare = append(bare, strconv.Itoa(int(r.Partition)))
			}
		}
		if len(bare) > 0 {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "source_missing", Detail: firstFive(bare)})
		}
	}
	if b.Kind == actOffsetsReset && len(b.Only) > 0 {
		only := map[int32]bool{}
		for _, id := range b.Only {
			only[id] = true
		}
		kept := changes[:0]
		for _, ch := range changes {
			if only[ch.Partition] {
				kept = append(kept, ch)
			}
		}
		changes = kept
	}
	if len(changes) == 0 && len(p.plan.Blockers) == 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "no_change"})
	}
	for _, g := range state.Active(changes) {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "group_active", Detail: g})
	}
	// The group of a sink of Kafka Connect: the note says which connector it is and in what state, for the interface to tell
	// the person to stop it from its page (a connector that is stopped has no member, one that is paused keeps them).
	seenGroup := map[string]bool{}
	for _, ch := range changes {
		if seenGroup[ch.Group] {
			continue
		}
		seenGroup[ch.Group] = true
		if s, ok := c.sinkOfGroup(ch.Group); ok {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "connector_group", Detail: s.connector, Names: namesOf([]string{ch.Group, s.connect, s.connector, s.state})})
		}
	}
	// A group with no member that its commits say still reads (it assigns its partitions itself) is
	// not refused by Kafka, and rewrites what is written here at its next commit: a warning, not a
	// block, the judgement may be wrong.
	manual := c.coll.ManualActivity()
	still := map[string]bool{}
	for _, ch := range changes {
		if !still[ch.Group] && diag.ManualReads(topo.Group(ch.Group), manual) {
			still[ch.Group] = true
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "group_reads_still", Detail: ch.Group})
		}
	}
	if unread := unreadGroups(topo, groupNames, first, sample); len(unread) > 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "group_unread", Detail: firstFive(unread)})
	}
	// A cleaning keeps one group per topic out of all the groups, and a coordinator that did not answer hides some of
	// them from the topology: a group that is not listed is not in unread, and it may be the one that should be kept, or the one still reading.
	if b.Kind == actOffsetsClean && topo.GroupsIncomplete {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "groups_incomplete"})
	}
	// A reset or an alignment does not write where the log was not read.
	if bounds {
		// Their changes would show a position computed from nothing: they
		// leave the preview, the blocker names them.
		blind := missing
		kept := changes[:0]
		for _, ch := range changes {
			if unread[source.PartitionRef{Topic: ch.Topic, Partition: ch.Partition}] {
				blind = append(blind, fmt.Sprintf("%s/%d", ch.Topic, ch.Partition))
			} else {
				kept = append(kept, ch)
			}
		}
		changes = kept
		if len(blind) > 0 {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "offsets_unread", Detail: firstFive(blind)})
		}
	}
	if b.Fresh && strings.HasPrefix(b.To, "date:") {
		freshDateCovers(p, parts, changes)
	}
	var back []string
	for _, ch := range changes {
		if ch.Backward() {
			back = append(back, fmt.Sprintf("%s %s/%d %d > %d", ch.Group, ch.Topic, ch.Partition, ch.Old, ch.New))
		}
	}
	if len(back) > 0 && b.Kind != actOffsetsRestore {
		n := note{Code: "offsets_backward", Detail: strings.Join(back[:min(len(back), 5)], ", ")}
		if b.Force {
			p.plan.Warnings = append(p.plan.Warnings, n)
		} else {
			p.plan.Blockers = append(p.plan.Blockers, n)
		}
	}
	guardStreams(c, topo, b, p)
	p.plan.Changes = changes
	if coversArrivals(b) {
		p.basis = coveredArrivals(b, changes, typed)
	}
	if b.Fresh {
		p.basis = freshBasis{Absent: topo.Group(b.Group) == nil && len(sample.Commits[b.Group]) == 0, Arrivals: p.basis}
	}
	p.run = func(ctx context.Context) (any, error) {
		rec := &writeRecorder{Source: c.src, began: c.coll.WritingOffsets}
		defer func() { p.wrote, p.attempted, p.failed, p.unknown = rec.groups, rec.attempted, rec.failed, rec.unknown }()
		if b.Kind == actOffsetsTransfer {
			return nil, applyTransfer(ctx, rec, changes, b.Group)
		}
		return nil, applyOffsets(ctx, rec, changes)
	}
	return p, nil
}

// lookAlike says that a name reads as a position of the log for the logic of
// the offsets: an offset, or a keyword.
func lookAlike(name string) bool {
	switch name {
	case "earliest", "latest", "oldest", "newest":
		return true
	}
	_, err := strconv.ParseInt(name, 10, 64)
	return err == nil
}

// offsetsAfterer lists the first offsets at or after a date of whole topics
// in one request, which the Kafka source does; the simulator answers by
// partition.
type offsetsAfterer interface {
	OffsetsAfter(ctx context.Context, topics []string, ms int64) (map[string]map[int32]int64, error)
}

// offsetsAfter gives the first offset at or after ms of each partition, the
// partitions without an answer left out: one listing for every topic when
// the source can, else one request a partition.
func offsetsAfter(ctx context.Context, src source.Source, parts []offsets.Partition, ms int64) (map[string]map[int32]int64, error) {
	to := map[string]map[int32]int64{}
	if len(parts) == 0 {
		return to, nil
	}
	if lister, ok := src.(offsetsAfterer); ok {
		var topics []string
		for _, p := range parts {
			if len(topics) == 0 || topics[len(topics)-1] != p.Topic {
				topics = append(topics, p.Topic)
			}
		}
		all, err := lister.OffsetsAfter(ctx, uniq(topics), ms)
		if err != nil {
			return nil, err
		}
		for _, p := range parts {
			// -1 is an answer kadm could not complete (its second round, for
			// the end offset, lost a broker): to the offsets it would mean
			// none, and a commit deleted. Absent, it blocks the plan instead.
			if o, ok := all[p.Topic][p.Partition]; ok && o >= 0 {
				if to[p.Topic] == nil {
					to[p.Topic] = map[int32]int64{}
				}
				to[p.Topic][p.Partition] = o
			}
		}
		return to, nil
	}
	for _, p := range parts {
		o, err := src.OffsetAfter(ctx, p.Topic, p.Partition, ms)
		if err != nil {
			return nil, err
		}
		if o < 0 {
			continue
		}
		if to[p.Topic] == nil {
			to[p.Topic] = map[int32]int64{}
		}
		to[p.Topic][p.Partition] = o
	}
	return to, nil
}

// unreadGroups names the groups of an action whose commits did not come in a
// reading, or which a coordinator that did not answer may hide from the
// topology: their offsets would pass for none, a step back would pass for a
// first commit, and the journal would keep nothing to restore.
func unreadGroups(topo *source.Topology, names []string, samples ...*source.OffsetsSample) []string {
	var out []string
	for _, name := range names {
		missed := topo.GroupUnread(name) && topo.Group(name) == nil
		for _, s := range samples {
			if s != nil {
				_, failed := s.GroupErrors[name]
				missed = missed || failed
			}
		}
		if missed && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// firstFive names the first five of a list, and says when there are more.
func firstFive(list []string) string {
	if len(list) > 5 {
		return strings.Join(list[:5], ", ") + ", …"
	}
	return strings.Join(list, ", ")
}

// transferView is what a transfer does, partition by partition.
type transferView struct {
	Source     string        `json:"source"`
	Target     string        `json:"target"`
	Topic      string        `json:"topic"`
	Erase      bool          `json:"erase"`
	Partitions []transferRow `json:"partitions"`
}

// transferRow is one partition of a transfer: where the source stands, where
// the target stands, where the target will stand; nil without an offset.
type transferRow struct {
	Partition int32  `json:"partition"`
	Source    *int64 `json:"source"`
	Target    *int64 `json:"target"`
	After     *int64 `json:"after"`
}

// transferRows lists every partition of the topic of a transfer: a partition
// where the source has no offset keeps the one of the target.
func transferRows(tp *source.Topic, sample *source.OffsetsSample, from, to string) []transferRow {
	rows := make([]transferRow, 0, len(tp.Partitions))
	at := func(group string, id int32) *int64 {
		if o, ok := sample.Commits[group][tp.Name][id]; ok {
			return &o
		}
		return nil
	}
	for _, p := range tp.Partitions {
		r := transferRow{Partition: p.ID, Source: at(from, p.ID), Target: at(to, p.ID)}
		r.After = r.Source
		if r.After == nil {
			r.After = r.Target
		}
		rows = append(rows, r)
	}
	return rows
}

// applyTransfer writes the copies of a transfer, then the deletions only when
// every copy went through: a failed copy never leaves the topic without its
// reader.
func applyTransfer(ctx context.Context, src source.Source, changes []offsets.Change, target string) error {
	var copies, deletions []offsets.Change
	for _, ch := range changes {
		if ch.Group == target {
			copies = append(copies, ch)
		} else {
			deletions = append(deletions, ch)
		}
	}
	if err := applyOffsets(ctx, src, copies); err != nil {
		return err
	}
	return applyOffsets(ctx, src, deletions)
}

// applyOffsets writes a plan group by group: commits, then deletions. Nothing
// makes it atomic across groups: the error names the group, and the journal
// holds what to restore.
func applyOffsets(ctx context.Context, src source.Source, changes []offsets.Change) error {
	commits := map[string]map[string]map[int32]int64{}
	deletes := map[string]map[string][]int32{}
	var order []string
	for _, ch := range changes {
		if commits[ch.Group] == nil {
			order = append(order, ch.Group)
			commits[ch.Group] = map[string]map[int32]int64{}
			deletes[ch.Group] = map[string][]int32{}
		}
		if ch.New == offsets.None {
			deletes[ch.Group][ch.Topic] = append(deletes[ch.Group][ch.Topic], ch.Partition)
			continue
		}
		if commits[ch.Group][ch.Topic] == nil {
			commits[ch.Group][ch.Topic] = map[int32]int64{}
		}
		commits[ch.Group][ch.Topic][ch.Partition] = ch.New
	}
	var errs []error
	for _, g := range order {
		if len(commits[g]) > 0 {
			if err := src.OffsetsCommit(ctx, g, commits[g]); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		if len(deletes[g]) > 0 {
			if err := src.OffsetsDelete(ctx, g, deletes[g]); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}
