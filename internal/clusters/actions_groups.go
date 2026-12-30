package clusters

import (
	"context"
	"net/http"
	"slices"
	"sort"
	"strconv"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/offsets"
	"koncierge/internal/source"
)

// The two gestures that act on a group itself (v30, lot B2b): deleting it, and removing one of its static members. Like the
// others they are plans: nothing is written to compute them, what runs is what the preview showed, and the fingerprint covers
// what they depend on.

// groupDeleteView is what the preview of a deletion says, besides the positions it erases (the changes of the plan).
type groupDeleteView struct {
	Group string `json:"group"`
	State string `json:"state"`
	// Topics are the topics the group holds positions on, with what each of the three issues would cost there.
	Topics    []groupDeleteTopic `json:"topics"`
	Positions int                `json:"positions"`
	// LastCommit and LastMember are the last commit and the last reading with a member that Koncierge saw (ms), absent when none.
	LastCommit *int64 `json:"last_commit,omitempty"`
	LastMember *int64 `json:"last_member,omitempty"`
	// RetentionMinutes is offsets.retention.minutes as a broker says it. Kafka erases the positions of a group that stays empty that
	// long; ExpiresAt estimates when (ms): from the last reading with a member, the date it became empty being known no better.
	RetentionMinutes *int64 `json:"offsets_retention_minutes,omitempty"`
	ExpiresAt        *int64 `json:"expires_at,omitempty"`
	// Earliest, Latest and None are what an application of this group that starts again would meet, by its auto.offset.reset
	// (which Kafka does not say): earliest reads again every message of the log, latest leaves the messages it had not read, none
	// stops with an error on each of the partitions.
	Earliest int64 `json:"earliest_messages"`
	Latest   int64 `json:"latest_messages"`
	None     int   `json:"none_partitions"`
}

type groupDeleteTopic struct {
	Topic      string `json:"topic"`
	Partitions int    `json:"partitions"`
	Earliest   int64  `json:"earliest_messages"`
	Latest     int64  `json:"latest_messages"`
}

// groupDeleteBasis is what the fingerprint of a deletion covers besides its positions (the changes): the state of the group, and
// how many members it has.
type groupDeleteBasis struct {
	State   string
	Members int
}

// planGroupDelete previews the deletion of a group: it has no member, and is neither a share group nor a group of the streams type;
// the name is typed again. The positions it erases are the changes of the plan, kept in the journal (the entry "started" is written
// before the deletion), where offsets.restore reads them to make the group again.
func (h *handlers) planGroupDelete(ctx context.Context, c *Cluster, topo *source.Topology, b actionBody) (*prepared, error) {
	if b.Group == "" {
		return nil, api.BadRequest("group is required")
	}
	g := topo.Group(b.Group)
	if g == nil {
		return nil, api.NotFound("unknown group: " + b.Group)
	}
	if err := refuseShareGroups(topo, b.Group); err != nil {
		return nil, err
	}
	if err := refuseStreamsGroups(topo, b.Group); err != nil {
		return nil, err
	}
	first, err := c.src.Offsets(ctx, []string{}, []string{b.Group})
	if err != nil {
		return nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
	}
	var topics []string
	for t := range first.Commits[b.Group] {
		topics = append(topics, t)
	}
	sort.Strings(topics)
	sample := first
	if len(topics) > 0 {
		if sample, err = c.src.Offsets(ctx, topics, []string{b.Group}); err != nil {
			return nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
		}
	}
	var parts []offsets.Partition
	var unread []string
	for _, name := range topics {
		tp := topo.Topic(name)
		if tp == nil {
			continue // a position on a topic that is gone: it is erased with the group, and has no log to count
		}
		for i := range tp.Partitions {
			id := tp.Partitions[i].ID
			start, okStart := sample.Start[name][id]
			end, okEnd := sample.End[name][id]
			if _, held := sample.Commits[b.Group][name][id]; held && (!okStart || !okEnd) {
				unread = append(unread, name+"/"+strconv.Itoa(int(id)))
			}
			parts = append(parts, offsets.Partition{Topic: name, Partition: id, Start: start, End: end})
		}
	}
	state := offsets.NewState(parts, []offsets.Group{{Name: b.Group, State: g.State, Offsets: sample.Commits[b.Group]}})
	changes := state.Delete(nil)

	p := &prepared{plan: planOut{Target: b.Group, Destructive: true, Confirm: b.Group, Reversible: true}}
	if len(g.Members) > 0 || g.State == "" || (g.State != "Empty" && g.State != "Dead") {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "group_active", Detail: b.Group + " (" + g.State + ")"})
	}
	if g.Undescribed {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "group_unread", Detail: b.Group})
	}
	if len(unread) > 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "offsets_unread", Detail: firstFive(unread), Names: namesOf(unread)})
	}
	// A group that assigns its partitions itself has no member for Kafka, and what it commits next makes it again.
	if diag.ManualReads(g, c.coll.ManualActivity()) {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "group_reads_still", Detail: b.Group})
	}
	// What an application of this group does when it finds none depends on its auto.offset.reset, which Kafka does not say.
	p.plan.Warnings = append(p.plan.Warnings, note{Code: "auto_reset_unknown", Detail: b.Group})
	guardStreams(c, topo, b, p)

	view := &groupDeleteView{Group: b.Group, State: g.State, Positions: len(changes), Topics: []groupDeleteTopic{}}
	act := c.groupActivity(b.Group)
	view.LastCommit, view.LastMember = act.LastCommit, act.LastMember
	if mins, ok := c.offsetsRetentionMinutes(ctx, topo); ok {
		view.RetentionMinutes = &mins
		if act.LastMember != nil {
			at := *act.LastMember + mins*60_000
			view.ExpiresAt = &at
		}
	}
	at := map[string]int{} // the place of each topic in view.Topics
	for _, ch := range changes {
		i, ok := at[ch.Topic]
		if !ok {
			i = len(view.Topics)
			at[ch.Topic] = i
			view.Topics = append(view.Topics, groupDeleteTopic{Topic: ch.Topic})
		}
		start, end := sample.Start[ch.Topic][ch.Partition], sample.End[ch.Topic][ch.Partition]
		view.Topics[i].Partitions++
		view.Topics[i].Earliest += max(end-start, 0)
		view.Topics[i].Latest += max(end-ch.Old, 0)
	}
	for _, t := range view.Topics {
		view.Earliest += t.Earliest
		view.Latest += t.Latest
		view.None += t.Partitions
	}
	p.plan.Changes = changes
	p.plan.After = view
	p.basis = groupDeleteBasis{State: g.State, Members: len(g.Members)}
	// The positions are in the entry that precedes the writing: the journal then holds them whatever happens to the deletion.
	p.extra = map[string]any{"changes": changes}
	p.runAudited = func(ctx context.Context, _ int64) (any, error) {
		rec := &writeRecorder{Source: c.src, began: c.coll.WritingOffsets}
		defer func() { p.wrote, p.attempted, p.failed, p.unknown = rec.groups, rec.attempted, rec.failed, rec.unknown }()
		return nil, rec.GroupDelete(ctx, b.Group)
	}
	return p, nil
}

// offsetsRetentionMinutes reads offsets.retention.minutes of a broker of the cluster: the setting that makes Kafka erase the
// positions of a group that stays empty. It is read where the plan is made (a broker answers a DescribeConfigs); false when
// no broker tells it.
func (c *Cluster) offsetsRetentionMinutes(ctx context.Context, topo *source.Topology) (int64, bool) {
	for _, br := range topo.Brokers {
		entries, err := c.src.BrokerConfig(ctx, br.ID)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.Key == "offsets.retention.minutes" {
				if n, err := strconv.ParseInt(e.Value, 10, 64); err == nil && n > 0 {
					return n, true
				}
			}
		}
		return 0, false
	}
	return 0, false
}

// memberRemoveView is what the preview of a removal says: the member, the partitions it frees, the members that stay and what
// the declared session timeout of the member is (a fact, no countdown: Kafka tells no last heartbeat).
type memberRemoveView struct {
	Group  string             `json:"group"`
	Member removedMember      `json:"member"`
	Stays  []removedMemberRow `json:"stays"`
	// Empty says that the member is the last one: the group becomes empty (its positions stay).
	Empty bool `json:"empty"`
	// SessionTimeoutMs is the session timeout the member declared when it joined (classic groups), absent when not known.
	SessionTimeoutMs *int32 `json:"session_timeout_ms,omitempty"`
	// StalledSince is the date (ms) of the last advance that the stream saw on a partition of the member, when none of them has advanced
	// since: "its partitions no longer advance since". Absent when the stream does not hold the group, saw no advance on them, or one
	// advanced a moment ago. It says what the positions did, not whether the member is alive.
	StalledSince *int64 `json:"stalled_since,omitempty"`
}

type removedMember struct {
	ID         string           `json:"id"`
	InstanceID string           `json:"instance_id"`
	ClientID   string           `json:"client_id,omitempty"`
	ClientHost string           `json:"client_host"`
	Parts      []AssignmentPart `json:"parts"`
	Partitions int              `json:"partitions"`
}

type removedMemberRow struct {
	ID         string `json:"id"`
	InstanceID string `json:"instance_id,omitempty"`
	ClientHost string `json:"client_host"`
	Partitions int    `json:"partitions"`
}

// memberRemoveBasis is what the fingerprint of a removal covers besides the request: the identity of the member now (a member that
// came back under another identifier changes it, and the plan is stale), its machine, its partitions, and how many members stay.
type memberRemoveBasis struct {
	CurrentID  string
	Instance   string
	ClientHost string
	Parts      []AssignmentPart
	Members    int
}

// seemsAliveWithin is the time within which a commit on one of the partitions of a member says that it still reads.
const seemsAliveWithin = 2 * 60_000

// planGroupRemoveMember previews the removal of a static member: LeaveGroup with its identifier and its instance as the preview
// read them, so that Kafka itself refuses (FENCED_INSTANCE_ID) a member that came back under another identifier. It moves no
// position and no message; every other member of the group rebalances.
func (h *handlers) planGroupRemoveMember(ctx context.Context, c *Cluster, topo *source.Topology, b actionBody) (*prepared, error) {
	switch {
	case b.Group == "":
		return nil, api.BadRequest("group is required")
	case b.Instance == "":
		return nil, api.BadRequest("instance is required: only a static member is removed this way")
	case b.Member == "":
		return nil, api.BadRequest("member is required: its identifier as the preview reads it")
	}
	g := topo.Group(b.Group)
	if g == nil {
		return nil, api.NotFound("unknown group: " + b.Group)
	}
	if err := refuseShareGroups(topo, b.Group); err != nil {
		return nil, err
	}
	if err := refuseStreamsGroups(topo, b.Group); err != nil {
		return nil, err
	}
	p := &prepared{plan: planOut{Target: b.Group + "/" + b.Instance}}
	var at *source.Member
	for i := range g.Members {
		if g.Members[i].InstanceID == b.Instance {
			at = &g.Members[i]
		}
	}
	if at == nil || g.Undescribed {
		code := "member_unknown"
		if g.Undescribed {
			code = "group_unread"
		}
		p.plan.Blockers = append(p.plan.Blockers, note{Code: code, Detail: b.Instance})
		return p, nil
	}
	view := &memberRemoveView{Group: b.Group, Empty: len(g.Members) == 1, Stays: []removedMemberRow{}}
	view.Member = removedMember{ID: at.ID, InstanceID: at.InstanceID, ClientID: at.ClientID, ClientHost: at.ClientHost, Parts: partsOf(at.Assigned)}
	for _, part := range view.Member.Parts {
		view.Member.Partitions += len(part.Partitions)
	}
	for _, m := range g.Members {
		if m.ID == at.ID {
			continue
		}
		n := 0
		for _, ids := range m.Assigned {
			n += len(ids)
		}
		view.Stays = append(view.Stays, removedMemberRow{ID: m.ID, InstanceID: m.InstanceID, ClientHost: m.ClientHost, Partitions: n})
	}
	if ms, ok := c.coll.SessionTimeouts(b.Group)[at.ID]; ok {
		view.SessionTimeoutMs = &ms
	}
	// Since when its partitions stand still, as far as the stream of commits saw it (no countdown, no "absent since": Kafka tells none).
	if adv := c.coll.PartitionAdvances(b.Group); adv != nil {
		var last int64
		for topic, ids := range at.Assigned {
			for _, id := range ids {
				last = max(last, adv[source.PartitionRef{Topic: topic, Partition: id}])
			}
		}
		if last > 0 && c.clk.Now().UnixMilli()-last > seemsAliveWithin {
			view.StalledSince = &last
		}
	}
	// Its partitions still advance: the member may be alive, and its application will join again at once.
	if cm := c.coll.GroupCommits(b.Group, maxCommitRows); cm.Source == "stream" {
		now := c.clk.Now().UnixMilli()
		for _, co := range cm.Partitions {
			if now-co.At <= seemsAliveWithin && slices.Contains(at.Assigned[co.Topic], co.Partition) {
				p.plan.Warnings = append(p.plan.Warnings, note{Code: "member_seems_alive", Detail: b.Instance})
				break
			}
		}
	}
	// The whole group rebalances; its positions and its messages are not touched.
	p.plan.Warnings = append(p.plan.Warnings, note{Code: "group_rebalances", Detail: b.Group})
	if view.Empty {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "group_becomes_empty", Detail: b.Group})
	}
	p.plan.After = view
	p.basis = memberRemoveBasis{CurrentID: at.ID, Instance: at.InstanceID, ClientHost: at.ClientHost, Parts: view.Member.Parts, Members: len(g.Members)}
	// The identifier of the request is not the one of the instance: it is unknown, as a preview, an execution and an approval all say,
	// 409 and nothing sent to Kafka (which would refuse it, FENCED_INSTANCE_ID, after the request was consumed). Only a plan that the
	// cluster has left behind, the member having come back since it was seen, is told stale by its fingerprint, which no longer matches.
	if at.ID != b.Member {
		p.plan.Kind, p.request = b.Kind, b // what prepare sets next, so that the fingerprint of now is the one it will give
		if b.seen == "" || b.seen == fingerprint(p) {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "member_unknown", Detail: b.Instance})
		}
	}
	p.run = func(ctx context.Context) (any, error) {
		return nil, sent(c.src.MemberRemove(ctx, b.Group, b.Member, b.Instance), kerr.UnknownMemberID)
	}
	return p, nil
}
