package diag

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"

	"koncierge/internal/source"
)

// TopicAdviceFacts is what the advice of one topic rests on, beside the Input.
type TopicAdviceFacts struct {
	Topic *source.Topic
	// Status is what TopicStateOf says of the topic, on the same Input.
	Status TopicStatus
	// Past is a date in the past; Stale a reading too old to advise on; Incomplete one that did not see everything.
	Past, Stale, Incomplete bool
	// QuorumLost says that nothing can be moved, elected or configured.
	QuorumLost bool
	// Silent says that SilentTopics names it.
	Silent bool
	// Connectors gives the connector of a group, as "connect/name".
	Connectors map[string]string
	// Unbalanced names the groups whose load is judged unevenly shared between their members.
	Unbalanced map[string]bool
	// Written gives what is written to a partition (msg/s), and Reads, by group, what is collected of its reading of each
	// one: what the members of a late group are judged on.
	Written func(topic string, p int32) (float64, bool)
	Reads   map[string]func(topic string, p int32) PartitionRead
	// RuleBroken lists the partitions whose replicas break the rule of the racks.
	RuleBroken []int32
	// Heavy lists the partitions that stand out by what is produced, the heaviest first, and HeavyShare what they carry.
	Heavy      []int32
	HeavyShare float64
	// UserTopic says that its nature is that of a user; Bytes counts all its copies, nil when not read.
	UserTopic, Compacted bool
	Bytes                *int64
	Team                 string
	// Rate is what was produced into it over the last hour and Usual what is at this hour, msg/s; nil when not known.
	Rate, Usual *float64
}

// The codes of a topic, in the order of their table.
const (
	codeOffline = iota
	codeUnderMinISR
	codeExtendRetention
	codeRestartReader
	codeRepairConnector
	codeAddMembers
	codeLookMachine
	codeLookMembers
	codeUnderReplicated
	codeWatch
	codeReaderStopped
	codeNoReader
	codeRackRule
	codeHeavy
	codeLeadersAway
)

// heavyNamed bounds the partitions that heavy names.
const heavyNamed = 3

// TopicAdvice gives the pill of a topic and what to do about it, the gravest first; nil when it is not judged (a past
// date, an old reading, nothing measured), which never means that there is nothing to do.
func TopicAdvice(in Input, f TopicAdviceFacts) (ObjectState, []Advice) {
	code := f.Status.State
	if f.Status.Late && code != TopicOffline && code != TopicUnderMinISR {
		code = TopicLate
		if f.Status.LiveReaders == 0 {
			code = TopicAbandoned
		}
	}
	if f.Past {
		return ObjectState{Level: topicLevel(code), Code: code}, nil
	}
	all := topicCopies(f, in.Topology.MinBounded())
	all = append(all, topicReaders(in, f)...)
	all = append(all, topicShape(f)...)
	worst, said := keep(all)

	// The pill never says better than the worst of the codes.
	switch {
	case worst == StateBad && topicLevel(code) != StateBad:
		code = TopicLate
	case worst == StateWarn && topicLevel(code) != StateBad && topicLevel(code) != StateWarn:
		code = TopicWatch
	}
	state := ObjectState{Level: topicLevel(code), Code: code}
	if f.Stale || code == TopicUnmeasured {
		return state, nil
	}
	// "Nothing to do" is not established on a reading that did not see everything.
	if f.Incomplete && len(said) == 0 {
		return state, nil
	}
	if code == TopicOK && !f.Incomplete && !slices.ContainsFunc(all, func(j judged) bool { return j.rank != codeLeadersAway }) {
		state.Calm = CalmNow
		if f.Rate != nil && f.Usual != nil && asUsual(*f.Rate, *f.Usual) {
			state.Calm = CalmUsual
		}
	}
	return state, said
}

// asUsual is the rule of every screen (web/src/lib/usual.ts): less than 25 % away from the usual, rounded to the percent, or both under
// 1 msg/s, where a gap is noise. Nothing written is never « as usual ».
func asUsual(rate, usual float64) bool {
	if rate <= 0 || usual <= 0 {
		return false
	}
	return rate < 1 && usual < 1 || math.Round(math.Abs(rate-usual)/usual*100) < 25
}

func topicLevel(code string) string {
	switch code {
	case TopicOffline, TopicUnderMinISR, TopicLate, TopicAbandoned:
		return StateBad
	case TopicUnderReplicated, TopicWatch:
		return StateWarn
	case TopicOK:
		return StateOK
	}
	return StateMute
}

// topicCopies judges the partitions without a leader and the replicas out of the ISR.
func topicCopies(f TopicAdviceFacts, bounded bool) []judged {
	var safe, lost, safeOn, lostOn, short, shortOn, behindOn []int32
	leading := map[int32]bool{}
	copies := 0
	for _, p := range f.Topic.Partitions {
		if p.Leader < 0 {
			var holders []int32
			for _, b := range p.Replicas {
				if slices.Contains(p.ISR, b) || slices.Contains(p.ELR, b) {
					holders = append(holders, b)
				}
			}
			if len(holders) > 0 {
				safe, safeOn = append(safe, p.ID), append(safeOn, holders...)
			} else {
				lost, lostOn = append(lost, p.ID), append(lostOn, p.Replicas...)
			}
			continue
		}
		leading[p.Leader] = true
		var out []int32
		for _, b := range p.Replicas {
			if !slices.Contains(p.ISR, b) && !slices.Contains(p.Adding, b) {
				out = append(out, b)
			}
		}
		copies += len(out)
		behindOn = append(behindOn, out...)
		if f.Topic.MinISR > 0 && p.Health(f.Topic.MinISR, bounded).UnderMin {
			short, shortOn = append(short, p.ID), append(shortOn, out...)
		}
	}
	var all []judged
	add := func(level string, rank int, a Advice) { all = append(all, judged{a, level, rank}) }
	if len(safe) > 0 {
		add(StateBad, codeOffline, Advice{Code: "offline", Partitions: ascending(safe), Brokers: unique(safeOn), Safe: true})
	}
	if len(lost) > 0 {
		// No replica left to take over: among the brokers of these partitions, those that lead nothing are the ones down.
		down := slices.DeleteFunc(slices.Clone(lostOn), func(b int32) bool { return leading[b] })
		if len(down) == 0 {
			down = lostOn
		}
		add(StateBad, codeOffline, Advice{Code: "offline", Partitions: ascending(lost), Brokers: unique(down)})
	}
	if len(short) > 0 {
		add(StateBad, codeUnderMinISR, Advice{Code: "under_min_isr", Partitions: ascending(short), Brokers: unique(shortOn)})
	} else if copies > 0 {
		add(StateWarn, codeUnderReplicated, Advice{Code: "under_replicated", Copies: copies, Brokers: unique(behindOn)})
	}
	return all
}

func ascending(ids []int32) []int32 {
	slices.Sort(ids)
	return ids
}

func unique(ids []int32) []int32 { return slices.Compact(ascending(slices.Clone(ids))) }

// topicReaders gives one thing to do for each group that reads the topic and needs it, the most behind first.
func topicReaders(in Input, f TopicAdviceFacts) []judged {
	name := f.Topic.Name
	pairs := slices.Clone(TopicPairs(in)[name])
	age := func(p TopicPair) int64 {
		if p.Behind == nil {
			return -1
		}
		return p.Behind.Age()
	}
	slices.SortStableFunc(pairs, func(a, b TopicPair) int {
		return cmp.Or(cmp.Compare(age(b), age(a)), cmp.Compare(b.Lag, a.Lag), cmp.Compare(a.Group, b.Group))
	})
	var all []judged
	done := map[string]bool{}
	var stopped *Advice
	stoppedLevel := ""
	for _, p := range pairs {
		if done[p.Group] {
			continue
		}
		done[p.Group] = true
		a := Advice{Group: p.Group}
		if connector, ok := f.Connectors[p.Group]; ok {
			a.Connect, a.Connector, _ = strings.Cut(connector, "/")
		}
		atRisk := p.Positioned && AtRisk(p.GroupLag)
		bad := slices.Contains(f.Status.Bad, p.Group)
		level, rank := StateBad, 0
		switch {
		case p.Live && atRisk && !f.QuorumLost:
			a.Code, rank = "extend_retention", codeExtendRetention
			a.Connect, a.Connector = "", ""
			if p.Behind != nil {
				ms := p.Behind.Age()
				a.AgeMs = &ms
			}
			if p.Retention > 0 {
				kept := int64(p.Retention)
				a.KeptMs = &kept
			}
		case bad && !p.Live && f.Status.LiveReaders == 0:
			j := in.JudgementOf(in.Topology.Group(p.Group))
			a.Since = cmp.Or(j.LastAdvance, in.Activity[p.Group].LastAdvance)
			if a.Connector != "" {
				a.Code, rank = "repair_connector", codeRepairConnector
				break
			}
			a.Code, rank = "restart_reader", codeRestartReader
			// A group that may be running unseen is never said to be deleted.
			a.Unsure = j.Indiscernible || j.Active == ActivityUnknown || in.GroupsMissing || f.Incomplete
			a.Erased = p.Lost || atRisk
		case p.Live && (bad || atRisk):
			// Nothing can be configured without a quorum: a group that the retention catches is only looked at.
			rank = lookAtMembers(in, f, p.Group, atRisk, &a)
		case !p.Live && p.Positioned && p.Unreadable == "" && p.Lag > 0 &&
			(!p.Abandoned || f.Status.LiveReaders == 0 && watched(p)):
			// A stopped reader is named, beside living ones too: the first is the most behind, the others are counted.
			if stopped != nil {
				stopped.N++
				continue
			}
			j := in.JudgementOf(in.Topology.Group(p.Group))
			a.Code, a.Since = "reader_stopped", cmp.Or(j.LastAdvance, in.Activity[p.Group].LastAdvance)
			a.Unsure = j.Indiscernible || j.Active == ActivityUnknown || in.GroupsMissing || f.Incomplete
			stopped = &a
			// Beside a living reader it does not change the state.
			if f.Status.LiveReaders == 0 && watched(p) {
				stoppedLevel = StateWarn
			}
			continue
		case p.Live && f.Status.State == TopicWatch && watched(p):
			a = Advice{Code: "watch", Group: p.Group}
			if p.Behind != nil {
				ms := p.Behind.Age()
				a.AgeMs = &ms
			}
			level, rank = StateWarn, codeWatch
		default:
			continue
		}
		all = append(all, judged{a, level, rank})
	}
	if stopped != nil {
		all = append(all, judged{*stopped, stoppedLevel, codeReaderStopped})
	}
	if f.Status.State == TopicWatch && f.Silent {
		all = append(all, judged{Advice{Code: "watch", Silent: true}, StateWarn, codeWatch})
	}
	return all
}

// watched says that a reader is what makes its topic to watch.
func watched(p TopicPair) bool {
	if !p.Positioned || p.Unreadable != "" {
		return false
	}
	l := p.GroupLag
	l.Abandoned = false
	_, st := judge(l, p.Live)
	return st == StateWarn
}

// lookAtMembers judges a living group that reads late, on all it reads, as its own page does: add members when all of
// them are late by the same share, look at the machine that is behind when not, else look at them.
func lookAtMembers(in Input, f TopicAdviceFacts, group string, atRisk bool, a *Advice) int {
	a.Code = "look_members"
	read, written, known, _ := groupPace(in, group)
	if known && written > 0 {
		switch {
		case read < 0.99*written:
			a.Pace = "slower"
		case read > 1.05*written:
			a.Pace = "faster"
		default:
			a.Pace = "same"
		}
	}
	g := in.Topology.Group(group)
	if g == nil || f.Written == nil || f.Reads[group] == nil {
		return codeLookMembers
	}
	short, slow := judgeMembers(g, f.Written, f.Reads[group])
	if slow != nil {
		a.Code, a.Pace, a.Host, a.Share = "look_machine", "", slow.host, slow.share
		return codeLookMachine
	}
	if !short || !known || a.Pace != "slower" || atRisk || f.Unbalanced[group] {
		return codeLookMembers
	}
	n := in.MembersNeedOf(g, 0)
	if n == nil {
		return codeLookMembers
	}
	a.Code, a.Members, a.Need, a.Capped, a.Cap, a.By = "add_members", n.Members, n.Need, n.Capped, n.Cap, n.By
	return codeAddMembers
}

// slowHost is the machine that holds the members behind; share is what it reads of what is written to it, nil when nothing is.
type slowHost struct {
	host  string
	share *float64
}

// judgeMembers applies to the members of a group the rule of the advice of its page (lagAdvice, groupFacts.ts): every one
// late by the same share says that there are not enough of them (short); otherwise the machine with the most unread messages
// is named. Neither when a measure is missing, or when that machine reads as much as is written to it.
func judgeMembers(g *source.Group, written func(string, int32) (float64, bool), at func(string, int32) PartitionRead) (short bool, slow *slowHost) {
	b := MemberBalance(g, written)
	AddMemberLags(&b, g, at)
	type sums struct {
		lag       int64
		read, got float64
		late      bool
	}
	hosts := map[string]*sums{}
	var all sums
	var shares []float64
	allLate := true
	for i, m := range b.Members {
		h := CleanHost(g.Members[i].ClientHost)
		if hosts[h] == nil {
			hosts[h] = &sums{}
		}
		if m.Partitions == 0 {
			continue
		}
		if m.Rate == nil || m.Read == nil || m.Lag == nil || m.BehindMs == nil {
			return false, nil
		}
		late := *m.BehindMs >= DelayWarn*1000
		allLate = allLate && late
		for _, s := range []*sums{hosts[h], &all} {
			s.lag, s.read, s.got, s.late = s.lag+*m.Lag, s.read+*m.Read, s.got+*m.Rate, s.late || late
		}
		if *m.Rate > 0 {
			shares = append(shares, *m.Read / *m.Rate)
		}
	}
	if !all.late || slowTopicOnly(g, written, at) {
		return false, nil
	}
	if allLate && len(g.Members) > 1 && all.read > 0 && all.got > 0 && slices.Max(shares)-slices.Min(shares) < 0.15 {
		return all.read < 0.99*all.got, nil
	}
	var worst string
	var most *sums
	for _, h := range slices.Sorted(maps.Keys(hosts)) {
		if s := hosts[h]; s.late && (most == nil || s.lag > most.lag) {
			worst, most = h, s
		}
	}
	switch {
	case most.got <= 0:
		return false, &slowHost{host: worst}
	case most.read >= most.got:
		return false, nil
	}
	share := most.read / most.got
	return false, &slowHost{host: worst, share: &share}
}

// slowTopicOnly says that whole topics are late while their readers keep up with the rest of what they hold: neither the
// members nor their machines are at fault, as the page of the group says.
func slowTopicOnly(g *source.Group, written func(string, int32) (float64, bool), at func(string, int32) PartitionRead) bool {
	var lateRead, lateGot, fineRead, fineGot float64
	lateTopics, fineTopics := map[string]bool{}, map[string]bool{}
	for _, m := range g.Members {
		late, fine := 0, 0
		for topic, ps := range m.Assigned {
			for _, p := range ps {
				po := at(topic, p)
				var read float64
				if po.Read != nil {
					read = *po.Read
				}
				got, _ := written(topic, p)
				if po.BehindMs != nil && *po.BehindMs >= DelayWarn*1000 {
					late, lateRead, lateGot, lateTopics[topic] = late+1, lateRead+read, lateGot+got, true
				} else {
					fine, fineRead, fineGot, fineTopics[topic] = fine+1, fineRead+read, fineGot+got, true
				}
			}
		}
		// A member with everything late is at fault.
		if late > 0 && fine == 0 {
			return false
		}
	}
	for topic := range lateTopics {
		if fineTopics[topic] {
			return false
		}
	}
	return len(lateTopics) > 0 && fineRead >= 0.95*fineGot && (lateRead == 0 || lateRead < 0.95*lateGot)
}

// topicShape judges what does not change the state: nobody reading, the racks, the heavy partitions, the leaders.
func topicShape(f TopicAdviceFacts) []judged {
	var all []judged
	add := func(rank int, a Advice) { all = append(all, judged{a, "", rank}) }
	if f.Status.State == TopicNoReader && f.UserTopic {
		add(codeNoReader, Advice{Code: "no_reader", Compacted: f.Compacted, Bytes: f.Bytes, Team: f.Team})
	}
	if len(f.RuleBroken) > 0 && !f.QuorumLost {
		add(codeRackRule, Advice{Code: "rack_rule", Partitions: f.RuleBroken})
	}
	if len(f.Heavy) > 0 {
		share := f.HeavyShare
		add(codeHeavy, Advice{Code: "heavy", Partitions: f.Heavy[:min(len(f.Heavy), heavyNamed)], Share: &share})
	}
	var away []int32
	for _, p := range f.Topic.Partitions {
		if p.Away() == source.AwayFixable {
			away = append(away, p.ID)
		}
	}
	// Leaders read in part may be stale: no election is proposed on them.
	if len(away) > 0 && !f.QuorumLost && !f.Incomplete {
		add(codeLeadersAway, Advice{Code: "leaders_away", Partitions: ascending(away)})
	}
	return all
}
