package clusters

// The level shown of an event, worked out in one place: the worst of its severity and of that of the alert that it
// opened, even closed. The severity written does not change: the alert rules on events do not know of this.

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/store"
)

// LevelExpected is the level of a warn or severe event that an operation expected; it wins over the others.
const LevelExpected = "expected"

const (
	// raisedWithin is how long after an event an alert may open and still be its own.
	raisedWithin = 10 * 60 * 1000
	// levelEvents bounds the events read to work out the levels of a window.
	levelEvents = 5000
)

var (
	brokerLeft  = []string{store.EvBrokerLeft}
	groupChange = []string{store.EvGroupStateChanged, store.EvGroupMembersChanged}
	isrShrunk   = []string{store.EvISRShrunk}
	// rareTypes are read first: a large fault writes so many changes of the ISR that they would take the whole reading.
	rareTypes = []string{store.EvBrokerLeft, store.EvBrokerJoined, store.EvBrokerRestarted, store.EvLogDirOffline, store.EvConnectorFailed}
)

// raisedBy gives, for each kind of alert, the types of the events that it states; nil: none. Without it, every event
// for information of an object in alert would take its level. Every kind of the catalogue is written here.
var raisedBy = map[string][]string{
	diag.KindRackLost: brokerLeft, diag.KindMachineLost: brokerLeft, diag.KindBrokerLost: brokerLeft, diag.KindBrokerFenced: brokerLeft,
	diag.KindOffline: {store.EvPartitionOffline}, diag.KindUnderMinISR: isrShrunk, diag.KindOutOfISR: isrShrunk,
	diag.KindLogDirOffline: {store.EvLogDirOffline}, diag.KindConnectorFailed: {store.EvConnectorFailed},
	diag.KindGroupEmptied: groupChange, diag.KindStoppedWithLag: groupChange,

	diag.KindAgentSilent: nil, diag.KindHostAgentSilent: nil, diag.KindGroupStuck: nil, diag.KindGrowingLag: nil, diag.KindGroupLate: nil,
	diag.KindRebalancing: nil, diag.KindGroupNoPosition: nil, diag.KindProducerSilent: nil, diag.KindRuleCrossed: nil,
	diag.KindRetentionRisk: nil, diag.KindGroupCoordinatorLost: nil, diag.KindConnectorDLQ: nil,
	diag.KindBrokerMute: nil, diag.KindLeadersNotPreferred: nil, diag.KindLeadershipAway: nil, diag.KindControllerLost: nil,
	diag.KindThreadsSaturated: nil, diag.KindNetworkThreadsSaturated: nil, diag.KindConnectUnreachable: nil,
	diag.KindMembersUnbalanced: nil, diag.KindMemberLagging: nil, diag.KindEagerRebalances: nil, diag.KindControllersActive: nil,
	diag.KindDiskFull: nil, diag.KindDiskImbalance: nil, diag.KindDiskSaturation: nil, diag.KindHostDiskFull: nil,
	diag.KindHostDiskSaturation: nil, diag.KindCertExpiring: nil, diag.KindBrokersVersionsMixed: nil,
	diag.KindExposedBroker: nil, diag.KindExposedMachine: nil, diag.KindExposedRack: nil, diag.KindMovePaused: nil,
	diag.KindReplayPaused: nil, diag.KindCollectionFailed: nil, diag.KindCollectionPartial: nil, diag.KindStorageFailed: nil,
	diag.KindRegistryUnreachable: nil, diag.KindReassignment: nil, diag.KindNoReader: nil, diag.KindClusterChanged: nil,
	diag.KindReadingIncomplete: nil, diag.KindQuorumUnreadable: nil, diag.KindMetadataLogUnreadable: nil,
	diag.KindFutureTimestamp: nil, diag.KindConnectWorkerUnusable: nil, diag.KindConnectTasksUnassigned: nil,
	diag.KindStreamsSingleCopy: nil, diag.KindStreamsNotCompacted: nil, diag.KindStreamsNotPurged: nil,
}

// Moved is an event whose level is not its severity.
type Moved struct {
	store.EventRef
	At       int64
	Type     string
	From, To string // From: the severity written; To: the level
	Own      bool   // the event carries its own date
}

// Shift is what moves from a severity to a level in a window.
type Shift []Moved

// Filter is the severities and the moved events of a store.EventFilter that keeps the levels given (severe, warn, info,
// expected). No level: no filter.
func (s Shift) Filter(levels []string) ([]string, *store.MovedEvents) {
	if len(levels) == 0 {
		return nil, nil
	}
	m := &store.MovedEvents{}
	for _, e := range s {
		if slices.Contains(levels, e.To) {
			m.In = append(m.In, e.EventRef)
		} else if slices.Contains(levels, e.From) {
			m.Out = append(m.Out, e.EventRef)
		}
	}
	return slices.DeleteFunc(slices.Clone(levels), func(l string) bool { return l == LevelExpected }), m
}

// Apply moves the counts of the cells of [from, to] (History.EventCells, same width and offset): the severity of a moved
// event gives way to its level. The Shift must come from the filter of the cells.
func (s Shift) Apply(cells map[int64]map[string]map[string]int, from, to, width, offset int64) {
	for _, e := range s {
		if e.At < from || e.At > to {
			continue
		}
		bySev := cells[(e.At+offset)/width*width-offset][e.Type]
		if bySev[e.From] == 0 { // left out by the filter of the severities
			continue
		}
		bySev[e.From]--
		bySev[e.To]++
		if bySev[e.From] == 0 {
			delete(bySev, e.From)
		}
	}
}

// levelGroups gives each line of the summed-up journal the worst level of its events and how many of them were
// expected. severities and levels are the filters that the lines were read under.
func levelGroups(rows []eventGroupOut, s Shift, severities, levels []string) {
	for i := range rows {
		g := &rows[i]
		own := g.TsLo == g.TsHi && g.TsLo != 0
		lo, hi := g.TsHi, g.TsHi
		if own {
			lo = g.TsHi - g.TsHi%1000
			hi = lo + 999
		}
		n := map[string]int{store.SevSevere: g.Severe, store.SevWarn: g.Warn, store.SevInfo: g.Count - g.Severe - g.Warn}
		for _, m := range s {
			if m.Type != g.Type || m.Week != g.RefWeek() || m.Own != own || m.At < lo || m.At > hi ||
				len(severities) > 0 && !slices.Contains(severities, m.From) || len(levels) > 0 && !slices.Contains(levels, m.To) {
				continue
			}
			n[m.From]--
			n[m.To]++
		}
		g.Expected = n[LevelExpected]
		for _, level := range []string{store.SevSevere, store.SevWarn, LevelExpected, store.SevInfo} {
			if n[level] > 0 {
				g.Level = level
				break
			}
		}
	}
}

// Expecting is what an operation expects: Is says it of an event of [From, To] (operations.ExpectedAt).
type Expecting struct {
	From, To int64
	Is       func(store.Event) bool
}

type levelHistory interface {
	SearchEvents(ctx context.Context, from, to int64, f store.EventFilter, limit int, before *store.EventCursor) ([]store.Event, *store.EventCursor, error)
}

// LevelsInput is what Levels reads besides the journal.
type LevelsInput struct {
	From, To int64
	Filter   store.EventFilter // the types, the subject and the search of the reading; its severities are not used
	Episodes []store.Episode   // those of the cluster over [From, To+10 min]
	Hosts    config.Hosts      // the machine of a broker
	Expected []Expecting
}

// Levels works out the events of a window whose level is not their severity. partial: more events than one reading takes.
func Levels(ctx context.Context, hist levelHistory, in LevelsInput) (Shift, bool, error) {
	type period struct {
		from, to int64
		types    []string // nil: all
		sevs     []string
	}
	var periods []period
	episodes := []store.Episode{}
	for _, e := range in.Episodes {
		if len(raisedBy[e.Kind]) == 0 || diagRank(e.Severity) == 0 || e.Opened < in.From {
			continue
		}
		episodes = append(episodes, e)
	}
	slices.SortFunc(episodes, func(a, b store.Episode) int { return cmp.Compare(a.Opened, b.Opened) })
	for _, e := range episodes {
		from, to := max(e.Opened-raisedWithin, in.From), min(e.Opened, in.To)
		// A change of the ISR is written warn: an alert of that severity raises none.
		if from > to || (e.Severity == store.SevWarn && slices.Equal(raisedBy[e.Kind], isrShrunk)) {
			continue
		}
		if n := len(periods); n > 0 && from <= periods[n-1].to {
			periods[n-1].to = max(periods[n-1].to, to)
			periods[n-1].types = append(periods[n-1].types, raisedBy[e.Kind]...)
			continue
		}
		periods = append(periods, period{from: from, to: to, types: slices.Clone(raisedBy[e.Kind])})
	}
	for _, x := range in.Expected {
		if from, to := max(x.From, in.From), min(x.To, in.To); from <= to {
			periods = append(periods, period{from: from, to: to, sevs: []string{store.SevWarn, store.SevSevere}})
		}
	}

	var out Shift
	seen := map[store.EventRef]bool{}
	partial := false
	// Each period has its own share, so that one does not take the reading of those that follow.
	share := max(levelEvents/max(len(periods), 1), levelEvents/10)
	for i := range 2 * len(periods) {
		p, rare := periods[i%len(periods)], i < len(periods)
		f := in.Filter
		f.Severities, f.Moved = p.sevs, nil
		var types []string
		if p.types != nil {
			slices.Sort(p.types)
			types = slices.Compact(slices.Clone(p.types))
		}
		limit := share
		if rare {
			limit = levelEvents
			if types == nil {
				types = slices.Clone(rareTypes)
			}
			types = slices.DeleteFunc(types, func(t string) bool { return !slices.Contains(rareTypes, t) })
		} else if types != nil {
			types = slices.DeleteFunc(types, func(t string) bool { return slices.Contains(rareTypes, t) })
		}
		if types != nil && len(f.Types) > 0 {
			types = slices.DeleteFunc(types, func(t string) bool { return !slices.Contains(f.Types, t) })
		}
		if types != nil {
			if len(types) == 0 {
				continue
			}
			f.Types = types
		}
		events, next, err := hist.SearchEvents(ctx, p.from, p.to, f, limit, nil)
		if err != nil {
			return nil, false, err
		}
		partial = partial || next != nil
		for _, ev := range events {
			ref := ev.Ref()
			if seen[ref] {
				continue
			}
			level := raisedLevel(ev, episodes, in.Hosts)
			if (ev.Severity != store.SevInfo || level != store.SevInfo) && slices.ContainsFunc(in.Expected, func(x Expecting) bool { return x.Is(ev) }) {
				level = LevelExpected
			}
			if level != ev.Severity {
				seen[ref] = true
				out = append(out, Moved{EventRef: ref, At: ev.TsHi, Type: ev.Type, From: ev.Severity, To: level, Own: ev.TsLo == ev.TsHi})
			}
		}
	}
	return out, partial, nil
}

func diagRank(severity string) int {
	switch severity {
	case store.SevSevere:
		return 2
	case store.SevWarn:
		return 1
	}
	return 0
}

// raisedLevel is the worst of the severity of an event and of those of the alerts that it opened.
func raisedLevel(ev store.Event, episodes []store.Episode, hosts config.Hosts) string {
	level := ev.Severity
	var place model.Broker
	if ev.Type == store.EvBrokerLeft {
		var d struct {
			Host string `json:"host"`
			Port int32  `json:"port"`
			Rack string `json:"rack"`
		}
		_ = json.Unmarshal(ev.Details, &d) // without details the broker is only its id
		if id, err := strconv.Atoi(ev.Subject); err == nil {
			brokers, _ := model.GroupBrokers([]model.Broker{{ID: int32(id), Host: d.Host, Port: d.Port, Rack: d.Rack}}, hosts)
			place = brokers[0]
		}
	}
	for _, e := range episodes {
		if diagRank(e.Severity) > diagRank(level) && e.Opened >= ev.TsHi && e.Opened <= ev.TsHi+raisedWithin &&
			slices.Contains(raisedBy[e.Kind], ev.Type) && raises(e, ev, place) {
			level = e.Severity
		}
	}
	return level
}

// raises says whether an alert is about the object of an event, or about one that holds it. A cut list of items raises
// the objects that it names only.
func raises(e store.Episode, ev store.Event, place model.Broker) bool {
	named := func(name string) bool { return name != "" && slices.Contains(e.Items, name) }
	switch e.Kind {
	case diag.KindRackLost:
		return place.Rack != "" && place.Rack == e.Subject
	case diag.KindMachineLost:
		return place.Machine != "" && place.Machine == e.Subject
	case diag.KindOffline, diag.KindUnderMinISR, diag.KindOutOfISR: // their subject, when they have one, is a broker
		topic, _, _ := strings.Cut(ev.Subject, "/")
		return named(topic)
	}
	return ev.Subject == e.Subject || named(ev.Subject)
}
