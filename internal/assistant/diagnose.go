package assistant

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"koncierge/internal/diag"

	"koncierge/internal/source"
)

// The diagnostic tools answer in one call "why is this group late, since
// when, what to do" and "what is wrong with this topic, what to do", where a
// model would chain the detail, the history, the problems and the guide, a
// round each. They deduce causes from the figures of the API and give, for
// each, its remedy, the plan tool that fits and the sheet of the guide.

func diagnoseTools() []*Tool {
	return []*Tool{
		{
			Name: "diagnose_group",
			Description: "Why a consumer group is late, since when, and what to do, in one call: its state and members, its lag " +
				"and how it moved over 6 hours, produced against read rate on each topic with the time to catch up, partitions " +
				"without member or holding most of the lag, recent rebalances, the problems that name it; first the verdict of " +
				"the consumer group, the one word the screens give it (retention, stuck, stopped, hot_partition, slow, unsettled, healthy, idle, unknown) " +
				"with its proofs; then the causes deduced, each with its remedy, the plan tool that fits and its sheet of the guide, given in full. The first call " +
				"for \"why is this consumer group late?\", \"since when?\", \"what can I do about it?\".",
			Params: object([]string{"group"}, map[string]any{"cluster": argCluster, "group": prop("string", "Name of the consumer group."), "at": argAt,
				"open": prop("boolean", "Also open the flow of the consumer group for the person (that of its reading when it reads one topic), in this same call.")}),
			run: diagnoseGroup,
		},
		{
			Name: "diagnose_topic",
			Description: "What is wrong with a topic and what to do, in one call: partitions without leader, under their minimum " +
				"ISR or out of sync, exposure to the loss of a rack, a machine or a broker, a single copy, leaders unbalanced or " +
				"not on their preferred broker, readers late, a reassignment running; then the causes deduced, each with its " +
				"remedy, the plan tool that fits and its sheet of the guide, given in full. The first call for \"is this topic " +
				"safe?\", \"what should I do about this topic?\".",
			Params: object([]string{"topic"}, map[string]any{"cluster": argCluster, "topic": prop("string", "Name of the topic."), "at": argAt, "open": argOpen}),
			run:    diagnoseTopic,
		},
	}
}

// finding is a cause deduced from the figures, with what to do about it.
type finding struct {
	Cause    string `json:"cause"`
	Evidence string `json:"evidence"`
	Remedy   string `json:"remedy"`
	Plan     string `json:"plan_tool,omitempty"`
	Sheet    string `json:"guide_sheet"`
}

// sheet names, as in guide/.
const (
	sheetLag       = "lag"
	sheetGroups    = "groups"
	sheetISR       = "isr"
	sheetLost      = "lost"
	sheetExposure  = "exposure"
	sheetPlacement = "placement"
	sheetMoves     = "reassignment"
)

// withSheets writes the title of each sheet into the findings, and returns
// the first two sheets they name, in full.
func withSheets(fs []finding) []map[string]string {
	var out []map[string]string
	seen := map[string]bool{}
	for i := range fs {
		for _, s := range sheets {
			if s.Name != fs[i].Sheet {
				continue
			}
			fs[i].Sheet = s.Title
			if !seen[s.Name] && len(out) < 2 {
				out = append(out, map[string]string{"title": s.Title, "text": s.Text})
			}
			seen[s.Name] = true
		}
	}
	return out
}

// fitGuide leaves out the text of the sheets that a diagnosis has no room for, the last first: its causes come before them,
// each names its sheet, and the tool guide gives it.
func fitGuide(ans map[string]any) map[string]any {
	guide, _ := ans["guide"].([]map[string]string)
	for i := len(guide) - 1; i >= 0; i-- {
		if b, err := json.Marshal(ans); err != nil || len(b) <= MaxResult {
			break
		}
		guide[i] = map[string]string{"title": guide[i]["title"], "text": "Left out for want of room: ask the tool guide for it."}
	}
	return ans
}

// groupKinds are the problems about consumer groups; brokerKinds those
// about brokers or Koncierge itself: neither names a topic.
var (
	groupKinds  = []string{"stopped_with_lag", "growing_lag", "group_late", "retention_risk", "group_stuck", "group_no_position", "group_rebalancing", "group_emptied", "group_coordinator_lost", "members_unbalanced", "eager_rebalances", "group_member_lagging"}
	brokerKinds = []string{"broker_mute", "log_dir_offline", "disk_full", "disk_imbalance", "collection_failed", "collection_partial", "cluster_changed", "reading_incomplete", "storage_failed", "move_paused", "replay_paused", "connector_failed", "connect_unreachable", "connector_dlq", "connect_worker_unusable", "connect_tasks_unassigned", "metadata_log_unreadable", "quorum_unreadable",
		"agent_silent", "host_agent_silent", "request_threads_saturated", "network_threads_saturated", "host_disk_full", "disk_saturation", "host_disk_saturation", "cert_expiring", "controllers_active"}
)

// naming keeps the problems that name an object, a group or a topic.
func naming(items []issue, name string, group bool) []issue {
	var out []issue
	for _, it := range items {
		if it.Kind == "rule_crossed" && len(it.Focus.Groups)+len(it.Focus.Topics) == 0 {
			continue // a threshold on brokers or hosts names no topic nor group
		}
		isGroup := slices.Contains(groupKinds, it.Kind) || (it.Kind == "rule_crossed" && len(it.Focus.Groups) > 0)
		if isGroup != group || slices.Contains(brokerKinds, it.Kind) {
			continue
		}
		listed := slices.Contains(it.Focus.Groups, name) || slices.Contains(it.Focus.Topics, name)
		for _, raw := range it.Items {
			var obj struct{ Name string }
			if !listed && json.Unmarshal(raw, &obj) == nil && obj.Name == name {
				listed = true
			}
		}
		if listed {
			out = append(out, it)
		}
	}
	return out
}

// problem is a problem that names the object diagnosed, with its link.
type problem struct {
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Link     string `json:"link"`
}

func (x *exec) problems(id string, items []issue, q url.Values) []problem {
	out := []problem{}
	for _, it := range items {
		lq := url.Values{"focus": {it.ID}}
		if v := q.Get("at"); v != "" {
			lq.Set("at", v)
		}
		out = append(out, problem{it.Kind, it.Severity, x.link("/c/"+esc(id), lq)})
	}
	return out
}

// fr words a cause in French when the call is French (the diagnosis of the
// alerts): the evidence and the remedy replace the English ones, which the
// tools of the panel keep. Each cause is worded in both languages where it is
// deduced, so that a change of one is seen with the other.
func (x *exec) fr(f finding, evidence, remedy string) finding {
	if x.env.Lang == "fr" {
		f.Evidence, f.Remedy = evidence, remedy
	}
	return f
}

// duration writes seconds for a reader: 40 s, 12 min, 3 h 20 min, 2 d 4 h.
func duration(s float64) string { return durationDays(s, "d") }

// durationDays is duration with the letter of the days (j in French).
func durationDays(s float64, day string) string {
	switch d := int64(math.Round(s)); {
	case d < 90:
		return fmt.Sprintf("%d s", d)
	case d < 5400:
		return fmt.Sprintf("%d min", (d+30)/60)
	case d < 2*86400:
		return fmt.Sprintf("%d h %d min", d/3600, d%3600/60)
	default:
		return fmt.Sprintf("%d %s %d h", d/86400, day, d%86400/3600)
	}
}

func diagnoseGroup(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	name := a.str("group")
	if name == "" {
		return nil, fmt.Errorf("group is required")
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	var g struct {
		At      int64 `json:"at"`
		Summary struct {
			State   string `json:"state"`
			Type    string `json:"type"`
			Members int    `json:"members"`
			Lag     *int64 `json:"lag"`
			// Lost: how many messages of Lag the retention deleted before they were read; nil when not known.
			Lost *int64 `json:"lost"`
			// LagUnreadable: a share group whose lag the broker did not give; its lag is then unknown, not 0.
			LagUnreadable string `json:"lag_unreadable"`
			// Behind: the age of the oldest message not read; said here for a share group, which has no other figure of it.
			Behind *ageIn `json:"behind"`
			// CatchUp is when the page says the group catches up (diag.CatchUp), said as it is.
			CatchUp *catchUpIn `json:"catchup"`
			coordination
			// Verdict is what the API says of the group; the diagnosis begins with it. Absent from an API that
			// does not give one, which the diagnosis then deduces its causes for as it always did.
			Verdict *apiVerdict `json:"verdict"`
			// Rebalances says whether the count of the proof of the rebalances is a minimum.
			Rebalances *diag.RebalanceSummary `json:"rebalances"`
			Stops      bool                   `json:"stops"`
			Protocol   string                 `json:"protocol"`
		} `json:"summary"`
		// One page of the positions, the most behind: the lag of each topic is that of its readings.
		Positions []struct {
			Topic     string `json:"topic"`
			Partition int32  `json:"partition"`
			Lag       *int64 `json:"lag"`
			Member    string `json:"member"`
		} `json:"positions"`
		PositionsTotal int `json:"positions_total"`
		Readings       []struct {
			Topic   string  `json:"topic"`
			Rate    float64 `json:"rate"`
			Lag     int64   `json:"lag"`
			Delay   float64 `json:"delay"`
			Growing bool    `json:"growing"`
			Lost    bool    `json:"lost"`
			AtRisk  bool    `json:"retention_risk"`
			// CatchUp is the catch-up the page serves for this reading: the diagnosis says it, it makes none of its own.
			CatchUp *catchUpIn `json:"catchup"`
		} `json:"readings"`
	}
	if err := x.get("/clusters/"+esc(id)+"/groups/"+esc(name), q, &g); err != nil {
		return nil, err
	}
	// A share group holds its positions at the broker: no member holds a partition for itself, no speed of
	// consumption is measured, and no action on its offsets is proposed.
	share := g.Summary.Type == "share"
	link := url.Values{}
	if v := q.Get("at"); v != "" {
		link.Set("at", v)
	}
	end := g.At
	if end <= 0 {
		end = x.env.Now.UnixMilli()
	}
	// The lag of the summary is known live only; at a date, that of its readings.
	var lag int64
	if g.Summary.Lag != nil {
		lag = *g.Summary.Lag
	} else {
		for _, r := range g.Readings {
			lag += r.Lag
		}
	}
	stopped := !g.Summary.reads(g.Summary.Members)

	// How the lag moved over 6 hours, at the 5-minute step.
	type point struct {
		At  string `json:"at"`
		Lag int64  `json:"lag"`
	}
	trend := map[string]any{}
	direction := "unknown"
	var s struct {
		Points []struct{ T, V int64 } `json:"points"`
	}
	sq := url.Values{"kind": {"group_total"}, "key": {name}, "step": {"300"}, "from": {fmt.Sprint(end - 6*3600*1000)}, "to": {fmt.Sprint(end)}}
	if err := x.get("/clusters/"+esc(id)+"/series", sq, &s); err == nil && len(s.Points) > 0 {
		pts := s.Points
		last := pts[len(pts)-1]
		// The value an hour before the last point, or the first one (said as a fact: the direction is not read from it).
		hourAgo := pts[0]
		for _, p := range pts {
			if p.T <= last.T-3600 {
				hourAgo = p
			}
		}
		low := pts[0]
		for _, p := range pts {
			if p.V <= low.V {
				low = p
			}
		}
		direction = lagDirection(g.Summary.CatchUp, pts[0].V, last.V, (last.T-pts[0].T)*1000)
		trend["lag_6h_ago"] = point{x.date(pts[0].T * 1000), pts[0].V}
		trend["lag_1h_ago"] = point{x.date(hourAgo.T * 1000), hourAgo.V}
		trend["lowest"] = point{x.date(low.T * 1000), low.V}
		// The lowest point is where the rise began, unless it is the first
		// point kept: then it began before.
		switch {
		case direction != "growing" || low.T >= last.T:
		case low.T > pts[0].T:
			trend["growing_since"] = x.date(low.T * 1000)
		default:
			trend["growing_since_before"] = x.date(pts[0].T * 1000)
		}
	}
	trend["direction"] = direction

	// Each topic: produced against read, most behind first.
	sort.SliceStable(g.Readings, func(i, j int) bool { return g.Readings[i].Lag > g.Readings[j].Lag })
	type reading struct {
		Topic    string      `json:"topic"`
		Lag      int64       `json:"lag"`
		Growing  bool        `json:"lag_growing,omitempty"`
		Delay    float64     `json:"delay_s"`
		Read     float64     `json:"read_msg_s"`
		Produced *float64    `json:"produced_msg_s,omitempty"`
		CatchUp  *catchUpOut `json:"catch_up,omitempty"`
		Behind   *float64    `json:"falls_behind_msg_s,omitempty"`
		Link     string      `json:"link"`
	}
	var fs []finding
	readings := []reading{}
	// The date at which the collector saw a lag grow is when its window of
	// samples turned, often long after the rise began: the 5-minute points
	// say since when, not it.
	var lost, atRisk []string
	for _, r := range g.Readings {
		if r.Lost {
			lost = append(lost, r.Topic)
		} else if r.AtRisk {
			atRisk = append(atRisk, r.Topic)
		}
	}
	// Some topics, then how many more: a group stopped over a weekend may
	// have lost messages on hundreds.
	some := func(list []string) string {
		s := strings.Join(top(list, 5), ", ")
		if len(list) > 5 {
			s += fmt.Sprintf(" and %d more", len(list)-5)
		}
		return s
	}
	someFR := func(list []string) string {
		s := strings.Join(top(list, 5), ", ")
		if n := len(list) - 5; n > 0 {
			s += fmt.Sprintf(" et %s %s", frInt(n), frPlural(n, "autre", "autres"))
		}
		return s
	}
	v := g.Summary.Verdict // the causes it covers are its proofs, not deduced again
	v.erased(g.Summary.Lost)
	v.atLeast(g.Summary.Rebalances)
	if len(lost) > 0 && v == nil {
		erased, erasedInFR := "", ""
		if n := g.Summary.Lost; n != nil && *n > 0 {
			erased, erasedInFR = " "+erasedEN(*n), " "+erasedFR(*n)
		}
		fs = append(fs, x.fr(finding{"messages_lost", fmt.Sprintf("On %d topics (%s), its position stands before the start of the log: the retention deleted messages it had not read.", len(lost), some(lost)) + erased,
			"Those messages are gone. To read what is left, a reset to earliest (the consumer group stopped); then catch up faster than the retention.", "plan_offsets_reset", sheetLag},
			fmt.Sprintf("Sur %s %s (%s), sa position est avant le début du log : la rétention a supprimé des messages qu’il n’avait pas lus.", frInt(len(lost)), frPlural(len(lost), "topic", "topics"), someFR(lost))+erasedInFR,
			"Ces messages sont perdus. Pour lire ce qui reste, remettre le consumer group au début du log (consumer group arrêté) ; puis rattraper le retard plus vite que la rétention."))
	}
	var slow memberAdvice // what the page of a topic advises for the group
	for i, r := range g.Readings {
		if i == 5 {
			break
		}
		o := reading{Topic: r.Topic, Lag: r.Lag, Growing: r.Growing, Delay: round(r.Delay), Read: round(r.Rate),
			Link: x.link("/c/"+esc(id)+"/g/"+esc(name)+"/t/"+esc(r.Topic), link)}
		// The catch-up and its base are the ones the page serves (diag.CatchUp), the production among them: the topic is
		// asked for its partitions only, its own last two readings are another production.
		o.CatchUp = r.CatchUp.out()
		var read, p float64
		if c := r.CatchUp; c != nil && c.Read != nil && c.Produced != nil {
			read, p = *c.Read, *c.Produced
			o.Produced = c.Produced
		}
		if slow.Code == "" {
			var t struct {
				Advice []memberAdvice `json:"advice"`
			}
			x.get("/clusters/"+esc(id)+"/topics/"+esc(r.Topic), q, &t)
			slow = adviceOfMembers(t.Advice, name)
		}
		if c := r.CatchUp; !stopped && !share && c != nil && c.State == "never" && c.Read != nil && c.Produced != nil && read < p*0.95 {
			d := round(p - read)
			o.Behind = &d
			fs = append(fs, x.fr(finding{"slower_than_producers",
				fmt.Sprintf("On %s, %.1f msg/s produced and %.1f read: the consumer group falls %.1f msg/s further behind.", r.Topic, p, read, d),
				slow.remedy(false),
				"", sheetLag},
				fmt.Sprintf("Sur %s, %s msg/s produits et %s lus : le consumer group prend %s msg/s de retard de plus.", r.Topic, frDec(p), frDec(read), frDec(d)),
				slow.remedy(true)))
		}
		readings = append(readings, o)
	}

	// The partitions: without member, or one holding most of the lag. The page
	// holds the most behind: the worst one is there, the count is theirs.
	partial := g.PositionsTotal > len(g.Positions)
	unassigned := 0
	var top struct {
		topic     string
		partition int32
		lag       int64
		member    string
	}
	var counted int
	for _, p := range g.Positions {
		if p.Member == "" && !share {
			unassigned++
		}
		if p.Lag != nil {
			counted++
			if *p.Lag > top.lag {
				top.topic, top.partition, top.lag, top.member = p.Topic, p.Partition, *p.Lag, p.Member
			}
		}
	}

	// The rebalances of 6 hours: the changes of state or of members that the captures deduce (two events
	// for one rebalance), or the rebalances that the stream of __consumer_offsets read, one event each
	// (a cluster that reads it has those in place of the other two).
	var ev struct {
		Items []struct {
			Type    string `json:"type"`
			Subject string `json:"subject"`
			// Counted: the server's own rule says whether it is a rebalance to count (never a baseline).
			Details struct {
				Counted *bool `json:"counted"`
			} `json:"details"`
		} `json:"items"`
	}
	changes, rebalanced := 0, 0
	eq := url.Values{"subject": {name}, "types": {"group_state_changed,group_members_changed,group_rebalanced"},
		"from": {fmt.Sprint(end - 6*3600*1000)}, "to": {fmt.Sprint(end)}, "limit": {"500"}}
	if x.get("/clusters/"+esc(id)+"/events", eq, &ev) == nil {
		for _, e := range ev.Items {
			if e.Subject != name {
				continue
			}
			switch e.Type {
			case "group_state_changed", "group_members_changed":
				changes++
			case "group_rebalanced":
				if e.Details.Counted != nil && *e.Details.Counted {
					rebalanced++
				}
			}
		}
	}

	var is issues
	if err := x.get("/clusters/"+esc(id)+"/issues", q, &is); err != nil {
		return nil, err
	}
	named := naming(is.Items, name, true)

	// The causes, the most decisive first.
	switch {
	case v != nil && stopped && lag > 0:
		// Nobody reads and messages wait: the verdict says which (stopped, not judged, indeterminate).
	case stopped && lag > 0 && g.Summary.notJudged():
		// A view at a date, where the API judges no manual group, or a live one before the first capture: nothing says it is stopped.
		evidence, evidenceFR := fmt.Sprintf("It assigns its partitions itself (no member in Kafka) and %d messages wait, but it is not judged yet: Koncierge has not read its positions yet.", lag),
			fmt.Sprintf("Il affecte lui-même ses partitions (aucun membre dans Kafka) et %s messages attendent, mais il n’est pas encore jugé : Koncierge n’a pas encore lu ses positions.", frInt(lag))
		remedy, remedyFR := "Ask again in a minute.", "Interroger à nouveau dans une minute."
		if q.Get("at") != "" {
			evidence = fmt.Sprintf("It assigns its partitions itself (no member in Kafka) and %d messages wait, but whether it ran is not judged at this date: the history does not keep the instants of its commits.", lag)
			evidenceFR = fmt.Sprintf("Il affecte lui-même ses partitions (aucun membre dans Kafka) et %s messages attendent, mais on ne juge pas à cette date s’il tournait : l’historique ne garde pas les instants de ses commits.", frInt(lag))
			remedy, remedyFR = "Ask for the consumer group now (without a date) to see whether it runs; at this date its lag is all there is to say.", "Interroger le consumer group maintenant (sans date) pour savoir s’il tourne ; à cette date, seul son retard est connu."
		}
		fs = append([]finding{x.fr(finding{"manual_not_judged", evidence, remedy, "", sheetLag}, evidenceFR, remedyFR)}, fs...)
	case stopped && lag > 0 && g.Summary.manual():
		// It never has a member: what says it is stopped is that its commits do not move (or are not seen to).
		evidence, evidenceFR := fmt.Sprintf("It assigns its partitions itself (no member in Kafka) and its commits do not show it reading (%s): %d messages wait.", g.Summary.Active, lag),
			fmt.Sprintf("Il affecte lui-même ses partitions (aucun membre dans Kafka) et ses commits ne le montrent pas en train de lire (%s) : %s messages attendent.", frActive(g.Summary.Active), frInt(lag))
		if g.Summary.Indiscernible {
			evidence += " Judged on one reading every 15 s: a consumer that stopped, one that is stuck and one that commits rarely look alike."
			evidenceFR += " Jugé sur une lecture toutes les 15 s : un consommateur arrêté, un consommateur bloqué et un qui commite rarement se ressemblent."
		}
		fs = append([]finding{x.fr(finding{"stopped_manual", evidence,
			"Check the application that runs it (it is not visible to Kafka). If the messages waiting are not needed, a reset skips them, but only once the application is stopped: it would write its positions again.",
			"plan_offsets_reset", sheetLag},
			evidenceFR,
			"Vérifier l’application qui le fait tourner (Kafka ne la voit pas). Si les messages en attente sont inutiles, une remise à zéro les saute, mais seulement une fois l’application arrêtée : elle réécrirait ses positions.")}, fs...)
	case stopped && lag > 0:
		fs = append([]finding{x.fr(finding{"stopped", fmt.Sprintf("No member is connected and %d messages wait: nothing reads, the lag can only grow.", lag),
			"Start the consumers again. If the messages waiting are not needed, a reset to latest (or to a date) skips them; the consumer group must stay stopped while it runs.",
			"plan_offsets_reset", sheetLag},
			fmt.Sprintf("Aucun membre n’est connecté et %s messages attendent : rien ne lit, le retard ne peut que croître.", frInt(lag)),
			"Relancer les consommateurs. Si les messages en attente sont inutiles, remettre le consumer group à la fin du log (ou à une date) les saute ; le consumer group doit rester arrêté pendant l’opération.")}, fs...)
	case v.has("rebalancing_often"): // the verdict says it, with the count the API makes
	case g.Summary.State == "PreparingRebalance" || g.Summary.State == "CompletingRebalance" || changes >= 3 || (g.Summary.Rebalances != nil && g.Summary.Rebalances.Over):
		evidence, evidenceFR := fmt.Sprintf("State %s, %d changes of state or members in 6 hours: while it rebalances, the consumer group reads nothing.", g.Summary.State, changes),
			fmt.Sprintf("État %s, %s %s d’état ou de membres en 6 heures : pendant qu’il se rééquilibre, le consumer group ne lit rien.", frState(g.Summary.State), frInt(changes), frPlural(changes, "changement", "changements"))
		if rebalanced > 0 { // read in the stream: each one is a rebalance, with its date
			evidence = fmt.Sprintf("State %s, %d rebalances in 6 hours: while it rebalances, the consumer group reads nothing.", g.Summary.State, rebalanced)
			evidenceFR = fmt.Sprintf("État %s, %s %s en 6 heures : pendant qu’il se rééquilibre, le consumer group ne lit rien.", frState(g.Summary.State), frInt(rebalanced), frPlural(rebalanced, "rééquilibrage", "rééquilibrages"))
		}
		// Kafka gives no protocol outside the state Stable: Stops false then says nothing. A group is said to move partitions
		// without stopping everyone only when its assignor is known cooperative or its protocol is the one of KIP-848; with none
		// known, nothing is said of whether it keeps reading.
		switch cooperative := g.Summary.Protocol == "cooperative-sticky" || g.Summary.Type == "consumer"; {
		case g.Summary.Stops:
		case cooperative:
			evidence = strings.Replace(evidence, ": while it rebalances, the consumer group reads nothing.", ": the consumer group moves partitions without stopping everyone.", 1)
			evidenceFR = strings.Replace(evidenceFR, " : pendant qu’il se rééquilibre, le consumer group ne lit rien.", " : le consumer group déplace des partitions sans arrêter tout le monde.", 1)
		default:
			evidence = strings.Replace(evidence, ": while it rebalances, the consumer group reads nothing.", ".", 1)
			evidenceFR = strings.Replace(evidenceFR, " : pendant qu’il se rééquilibre, le consumer group ne lit rien.", ".", 1)
		}

		fs = append(fs, x.fr(finding{"rebalancing", evidence,
			"Look for consumers that restart or leave (crashes, deployments, processing longer than max.poll.interval.ms).", "", sheetGroups},
			evidenceFR,
			"Chercher les consommateurs qui redémarrent ou qui partent (plantages, déploiements, traitement plus long que max.poll.interval.ms)."))
	}
	if unassigned > 0 && !stopped {
		said := fmt.Sprintf("%d partitions it has positions on are assigned to no member: their lag grows.", unassigned)
		saidFR := fmt.Sprintf("Partitions assignées à aucun membre, parmi celles où il a des positions : %s ; leur retard croît.", frInt(unassigned))
		if partial {
			said = fmt.Sprintf("Among the %d most behind of the %d partitions it has positions on, %d are assigned to no member: their lag grows.", len(g.Positions), g.PositionsTotal, unassigned)
			saidFR = fmt.Sprintf("Partitions assignées à aucun membre : %s parmi les %s plus en retard, sur les %s où il a des positions ; leur retard croît.", frInt(unassigned), frInt(len(g.Positions)), frInt(g.PositionsTotal))
		}
		fs = append(fs, x.fr(finding{"partitions_without_member", said,
			"Check the subscription of the consumers: a member that no longer subscribes to a topic leaves its partitions behind.", "", sheetGroups},
			saidFR, "Vérifier l’abonnement des consommateurs : un membre qui ne s’abonne plus à un topic laisse ses partitions sans lecteur."))
	}
	if v == nil && counted >= 3 && lag > 0 && float64(top.lag) > 0.5*float64(lag) {
		who, whoFR := "", ""
		if top.member != "" {
			who, whoFR = ", read by "+top.member, ", lue par "+top.member
		}
		fs = append(fs, x.fr(finding{"one_partition_behind", fmt.Sprintf("Partition %d of %s holds %d%% of the lag%s.", top.partition, top.topic, top.lag*100/lag, who),
			"A slow consumer or a key that weighs more than the others: look at the member that reads it, and at the spread of the keys.", "", sheetLag},
			fmt.Sprintf("La partition %d de %s porte %d %% du retard%s.", top.partition, top.topic, top.lag*100/lag, whoFR),
			"Un consommateur lent ou une clé plus lourde que les autres : regarder le membre qui la lit, et la répartition des clés."))
	}
	if len(atRisk) > 0 && v == nil {
		fs = append(fs, x.fr(finding{"retention_risk", fmt.Sprintf("On %d topics (%s), its delay comes close to the retention: messages may be deleted before being read.", len(atRisk), some(atRisk)),
			"Catch up quickly. If those messages are not needed, a reset to latest or to a date skips them (the consumer group stopped).", "plan_offsets_reset", sheetLag},
			fmt.Sprintf("Sur %s %s (%s), son retard approche de la rétention : des messages peuvent être supprimés avant d’être lus.", frInt(len(atRisk)), frPlural(len(atRisk), "topic", "topics"), someFR(atRisk)),
			"Rattraper vite le retard. Si ces messages sont inutiles, remettre le consumer group à la fin du log ou à une date les saute (consumer group arrêté)."))
	}
	if direction == "shrinking" && !stopped {
		fs = append(fs, x.fr(finding{"catching_up", fmt.Sprintf("The lag went from %d to %d in the last hour: the consumer group reads faster than produced.", trend["lag_1h_ago"].(point).Lag, lag),
			"Nothing to do but let it catch up, unless the retention is at risk.", "", sheetLag},
			fmt.Sprintf("Le retard est passé de %s à %s en une heure : le consumer group lit plus vite qu’il n’est produit.", frInt(trend["lag_1h_ago"].(point).Lag), frInt(lag)),
			"Rien à faire que le laisser rattraper son retard, sauf si la rétention est menacée."))
	}
	if v != nil {
		// The causes of the verdict come first, the decisive one first.
		readBy := func(topic string, partition int64) string {
			for _, p := range g.Positions {
				if p.Topic == topic && int64(p.Partition) == partition {
					return p.Member
				}
			}
			return ""
		}
		// What the figures of a topic told already (slower_than_producers, topic by topic, with by how much
		// the group falls behind) is not told twice.
		told := map[string]bool{}
		for _, f := range fs {
			told[f.Cause] = true
		}
		fs = append(v.findings(x, end, q.Get("at") != "", readBy, slow, told), fs...)
	}
	// The age is the only sign of a share group whose lag does not grow: its verdict is not "nothing abnormal".
	if share && v.has("oldest_unread") && !slices.ContainsFunc(fs, func(f finding) bool { return f.Cause == "slower_than_producers" }) {
		i := slices.IndexFunc(v.Proofs, func(p apiProof) bool { return p.Code == "oldest_unread" })
		fs = append([]finding{x.fr(finding{"share_oldest_unread", x.sentence(v.Proofs[i], end),
			"Add members: several members of a share group read the same partition. Or look at why the application acknowledges late.", "", sheetGroups},
			x.sentence(v.Proofs[i], end),
			"Ajouter des membres : plusieurs membres d’un share group lisent la même partition. Ou chercher pourquoi l’application acquitte tard.")}, fs...)
	}
	if len(fs) == 0 {
		nothing := x.fr(finding{"nothing_abnormal", fmt.Sprintf("Lag %d, %s, and the consumer group keeps up with what is produced.", lag, direction),
			"Nothing to do.", "", sheetLag},
			fmt.Sprintf("Retard %s, tendance %s, et le consumer group suit ce qui est produit.", frInt(lag), frTrend(direction)),
			"Rien à faire.")
		if v != nil {
			if said := v.quiet(x, end); said != "" {
				nothing.Evidence = said // what the verdict says of a consumer group that is up to date, catching up or idle
			}
		}
		fs = append(fs, nothing)
	}
	if share {
		fs = withoutOffsetsActions(x, fs, g.Summary.Members)
	}
	guide := withSheets(fs)
	flow := url.Values{"view": {"flow"}}
	if v := link.Get("at"); v != "" {
		flow.Set("at", v)
	}
	// Its flow at the closest zoom: that of its reading when it reads one topic.
	screen := "/c/" + esc(id) + "/g/" + esc(name)
	if len(g.Readings) == 1 {
		screen += "/t/" + esc(g.Readings[0].Topic)
	}
	flowLink := x.link(screen, flow)
	// Highlighted, the flow of a group that reads several topics is on its
	// Description (the sankey): its Activity has no flow to light.
	if len(g.Readings) != 1 && !share {
		flow.Set("view", "description")
	}
	flow.Set("hl", "flow")
	note := "The causes are deduced from the figures above; give the evidence with the figures, and the link of the screens."
	if partial {
		note += fmt.Sprintf(" partitions_without_member counts among the %d most behind of the %d partitions the consumer group has positions on.", len(g.Positions), g.PositionsTotal)
	}
	ans := map[string]any{
		"cluster": id, "group": name, "at": x.date(g.At), "state": g.Summary.State, "members": g.Summary.Members, "lag": lag,
		"lag_trend_6h": trend, "topics_most_behind": readings, "topics_read": len(g.Readings),
		"partitions_without_member": unassigned, "rebalances_6h": changes + rebalanced,
		"problems": x.problems(id, named, q), "causes": fs, "guide": guide,
		"note": note,
		"link": x.link("/c/"+esc(id)+"/g/"+esc(name), link), "flow_link": flowLink,
	}
	g.Summary.into(ans)
	// The count the page of the group serves, and its own threshold: below it a rebalance is a fact, never a cause.
	if rb := g.Summary.Rebalances; rb != nil {
		ans["rebalances_1h"] = map[string]any{"count": rb.Count, "restarts": rb.Restarts, "at_least": rb.AtLeast, "over_threshold": rb.Over}
	}
	if c := g.Summary.CatchUp.out(); c != nil {
		ans["catch_up"] = c
	}
	if g.Summary.Type != "" {
		ans["type"] = g.Summary.Type
	}
	if share {
		ans["note"] = ans["note"].(string) + shareNote
		g.Summary.Behind.into(ans)
		if g.Summary.LagUnreadable != "" {
			ans["lag"], ans["lag_unreadable"] = nil, g.Summary.LagUnreadable
		}
	}
	if v != nil {
		ans["verdict"] = v.out(x, end)
	}
	return fitGuide(opening(a, ans, x.link(screen, flow))), nil
}

func diagnoseTopic(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	name := a.str("topic")
	if name == "" {
		return nil, fmt.Errorf("topic is required")
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	var t struct {
		At      int64 `json:"at"`
		Summary struct {
			Partitions  int      `json:"partitions"`
			Replication int      `json:"replication"`
			MinISR      int      `json:"min_isr"`
			Unreachable bool     `json:"min_unreachable"` // the minimum is above the copies on brokers that bound it to them (3.7 and later)
			Internal    bool     `json:"internal"`
			Rate        *float64 `json:"rate"`
			End         *int64   `json:"end"`
		} `json:"summary"`
		Partitions []struct {
			ID       int32   `json:"id"`
			Leader   int32   `json:"leader"`
			Replicas []int32 `json:"replicas"`
			ISR      []int32 `json:"isr"`
			Need     int32   `json:"need"` // what the partition needs in sync, as the server judges it
			Size     int64   `json:"size"`
			Adding   []int32 `json:"adding"`
			Removing []int32 `json:"removing"`
		} `json:"partitions"`
	}
	base := "/clusters/" + esc(id) + "/topics/" + esc(name)
	if err := x.get(base, q, &t); err != nil {
		return nil, err
	}
	var readers struct {
		Items []struct {
			Group   string `json:"group"`
			Members int    `json:"members"`
			Lag     int64  `json:"lag"`
			Growing bool   `json:"growing"`
			coordination
		} `json:"items"`
	}
	if err := x.get(base+"/groups", q, &readers); err != nil {
		return nil, err
	}
	var is issues
	if err := x.get("/clusters/"+esc(id)+"/issues", q, &is); err != nil {
		return nil, err
	}
	named := naming(is.Items, name, false)
	link := url.Values{}
	if v := q.Get("at"); v != "" {
		link.Set("at", v)
	}

	minISR := max(t.Summary.MinISR, 1)
	type trouble struct {
		Partition int32   `json:"partition"`
		Leader    int32   `json:"leader"`
		Replicas  []int32 `json:"replicas"`
		ISR       []int32 `json:"isr"`
	}
	var offline, underMin, outOfSync, notPreferred, waiting int
	bad := []trouble{}
	leaders := map[int32]int{}
	brokers := map[int32]bool{}
	for _, p := range t.Partitions {
		for _, r := range p.Replicas {
			brokers[r] = true
		}
		short := (source.Partition{Replicas: p.Replicas, ISR: p.ISR, Adding: p.Adding}).UnderReplicated()
		switch {
		case p.Leader < 0:
			offline++
		case int32(len(p.ISR)) < cmp.Or(p.Need, int32(minISR)):
			underMin++
		case short:
			outOfSync++
		}
		if p.Leader < 0 || short {
			if len(bad) < 10 {
				bad = append(bad, trouble{p.ID, p.Leader, p.Replicas, p.ISR})
			}
		}
		if p.Leader >= 0 {
			leaders[p.Leader]++
			switch (source.Partition{Leader: p.Leader, Replicas: p.Replicas, ISR: p.ISR, Adding: p.Adding, Removing: p.Removing}).Away() {
			case source.AwayFixable:
				notPreferred++
			case source.AwayWaiting:
				notPreferred++
				waiting++
			}
		}
	}

	// Where each broker stands, to judge the topic itself rather than look
	// for it among the first objects of a problem, cut at fifty.
	var m struct {
		Racks []struct {
			Name     string `json:"name"`
			Machines []struct {
				Name    string `json:"name"`
				Brokers []struct {
					ID   int32 `json:"id"`
					Lost bool  `json:"lost"`
				} `json:"brokers"`
			} `json:"machines"`
		} `json:"racks"`
	}
	if err := x.get("/clusters/"+esc(id)+"/map", q, &m); err != nil {
		return nil, err
	}
	rackOf, machineOf, gone := map[int32]string{}, map[int32]string{}, map[int32]bool{}
	racks, machines := map[string]bool{}, map[string]bool{}
	for _, r := range m.Racks {
		racks[r.Name] = true
		for _, mc := range r.Machines {
			machines[mc.Name] = true
			for _, br := range mc.Brokers {
				rackOf[br.ID], machineOf[br.ID], gone[br.ID] = r.Name, mc.Name, br.Lost
			}
		}
	}
	// The exposure as the problems judge it: on the replicas, not the ISR,
	// the partitions moving set aside; the worst level wins.
	exposedTo := func(replicas []int32, domain func(int32) string) bool {
		for _, r := range replicas {
			same := 0
			for _, o := range replicas {
				if domain(o) == domain(r) {
					same++
				}
			}
			if len(replicas)-same < minISR {
				return true
			}
		}
		return false
	}
	level, lost, moving := "", false, 0
	for _, p := range t.Partitions {
		for _, r := range p.Replicas {
			lost = lost || gone[r]
		}
		if len(p.Adding)+len(p.Removing) > 0 {
			moving++
			continue
		}
		switch {
		case len(rackOf) > 1 && len(p.Replicas)-1 < minISR:
			level = "broker"
		case level != "broker" && len(machines) > 1 && exposedTo(p.Replicas, func(b int32) string { return machineOf[b] }):
			level = "machine"
		case level == "" && len(racks) > 1 && !racks[""] && exposedTo(p.Replicas, func(b int32) string { return rackOf[b] }):
			level = "rack"
		}
	}

	var fs []finding
	if offline > 0 {
		sheet := sheetISR
		if lost {
			sheet = sheetLost
		}
		fs = append(fs, x.fr(finding{"partitions_offline", fmt.Sprintf("%d partitions have no leader: writing and reading them fail.", offline),
			"Bring back the brokers that hold their replicas; an unclean election would lose the messages not copied.", "", sheet},
			fmt.Sprintf("Partitions sans leader : %s ; l’écriture et la lecture y échouent.", frInt(offline)),
			"Remettre en service les brokers qui portent leurs réplicas ; une élection non propre perdrait les messages non copiés."))
	}
	if t.Summary.Unreachable {
		fs = append(fs, x.fr(finding{"min_unreachable", fmt.Sprintf("min.insync.replicas (%d) is above its replication factor (%d): the brokers bound it to its copies, so no write is refused for it, but the setting cannot be held as it is.", minISR, t.Summary.Replication),
			"Bring min.insync.replicas back to the number of copies it can hold, or raise the replication factor, from the topic screen.", "", sheetISR},
			fmt.Sprintf("min.insync.replicas (%s) est supérieur à son facteur de réplication (%s) : les brokers le ramènent au nombre de copies, aucune écriture n’est refusée pour cela, mais le réglage ne peut pas être tenu tel quel.", frInt(minISR), frInt(t.Summary.Replication)),
			"Ramener min.insync.replicas au nombre de copies qu’il peut tenir, ou augmenter le facteur de réplication, depuis l’écran du topic."))
	}
	switch {
	case underMin > 0 && t.Summary.Replication < minISR && !t.Summary.Unreachable:
		fs = append(fs, x.fr(finding{"under_min_isr", fmt.Sprintf("Its replication factor (%d) is below min.insync.replicas (%d): producers with acks=all are always refused, on its %d partitions.", t.Summary.Replication, minISR, underMin),
			"Raise the replication factor to at least min.insync.replicas from the topic screen (action Replication), or lower min.insync.replicas in its configuration.", "", sheetISR},
			fmt.Sprintf("Son facteur de réplication (%s) est inférieur à min.insync.replicas (%s) : les producteurs en acks=all sont toujours refusés (partitions touchées : %s).", frInt(t.Summary.Replication), frInt(minISR), frInt(underMin)),
			"Porter le facteur de réplication à min.insync.replicas au moins depuis l’écran du topic (action Facteur de réplication), ou abaisser min.insync.replicas dans sa configuration."))
	case underMin > 0:
		fs = append(fs, x.fr(finding{"under_min_isr", fmt.Sprintf("%d partitions have fewer replicas in sync than min.insync.replicas (%d): producers with acks=all are refused.", underMin, minISR),
			"Bring back the replicas out of sync: a broker lost, slow, or with a full disk.", "", sheetISR},
			fmt.Sprintf("%s %s moins de réplicas à jour que min.insync.replicas (%s) : les producteurs en acks=all sont refusés.", frInt(underMin), frPlural(underMin, "partition a", "partitions ont"), frInt(minISR)),
			"Ramener les réplicas hors ISR : broker perdu, lent, ou au disque plein."))
	}
	if outOfSync > 0 {
		fs = append(fs, x.fr(finding{"replicas_out_of_sync", fmt.Sprintf("%d partitions have a replica out of sync: one more failure and they may stop.", outOfSync),
			"Look at the broker that holds the late replicas (lost, disk, network); they come back in sync by themselves once it keeps up.", "", sheetISR},
			fmt.Sprintf("%s %s un réplica hors ISR : une panne de plus peut les arrêter.", frInt(outOfSync), frPlural(outOfSync, "partition a", "partitions ont")),
			"Regarder le broker qui porte les réplicas en retard (perdu, disque, réseau) ; ils se resynchronisent seuls dès qu’il suit."))
	}
	if t.Summary.Replication == 1 {
		fs = append(fs, x.fr(finding{"single_copy", "One copy of each partition: losing its broker makes the partition unavailable, and its data may be lost.",
			"Raise the replication factor (3 is usual) from the topic screen, action Replication.", "", sheetExposure},
			"Une seule copie de chaque partition : perdre son broker la rend indisponible, et ses données peuvent être perdues.",
			"Augmenter le facteur de réplication (3 est l’usage) depuis l’écran du topic, action Facteur de réplication."))
	}
	if level != "" && t.Summary.Replication > 1 {
		of := frLoss[level] // "d’un broker", "d’une machine", "d’un rack"
		fs = append(fs, x.fr(finding{"exposed_" + level, fmt.Sprintf("Losing one %s would leave some partitions with fewer than %d replicas: they would stop accepting writes.", level, minISR),
			fmt.Sprintf("Move copies so that each partition spans more than one %s, or raise the replication factor.", level), "plan_move", sheetExposure},
			fmt.Sprintf("La perte %s laisserait certaines partitions avec moins de %s %s : elles n’accepteraient plus d’écriture.", of, frInt(minISR), frPlural(minISR, "réplica", "réplicas")),
			fmt.Sprintf("Déplacer des copies pour que chaque partition couvre plus %s, ou augmenter le facteur de réplication.", of)))
	}
	// Leaders: a broker that leads far more than its share.
	if n := len(t.Partitions); n >= 4 && len(brokers) > 1 {
		fair := float64(n) / float64(len(brokers))
		var hot int32
		most := 0
		for b, c := range leaders {
			if c > most || (c == most && b < hot) {
				hot, most = b, c
			}
		}
		if float64(most) >= 1.5*fair && float64(most)-fair >= 2 {
			fs = append(fs, x.fr(finding{"leaders_unbalanced", fmt.Sprintf("Broker %d leads %d of the %d partitions, for a fair share of %.1f: it carries most of the traffic.", hot, most, n, fair),
				"Balance the leaders over the brokers (nothing is copied).", "plan_leaders", sheetPlacement},
				fmt.Sprintf("Le broker %d est leader de %s des %s partitions, pour une part équitable de %s : il porte l’essentiel du trafic.", hot, frInt(most), frInt(n), frDec(fair)),
				"Répartir les leaders entre les brokers (rien n’est copié)."))
		} else if notPreferred*5 >= n && notPreferred >= 2 {
			en, fr := "", ""
			if waiting > 0 {
				en = fmt.Sprintf(", of which %d wait for their preferred broker", waiting)
				fr = fmt.Sprintf(", dont %s attendent leur broker", frInt(waiting))
			}
			fixable := notPreferred - waiting
			find := finding{"leaders_not_preferred", fmt.Sprintf("%d of the %d partitions are led by another broker than their preferred one%s.", notPreferred, n, en),
				"Elect the preferred leaders again.", "plan_leaders", sheetPlacement}
			frAdvice := "Relancer l’élection des leaders préférés."
			if fixable == 0 { // an election has no effect before the preferred brokers are back in sync
				find.Remedy, find.Plan, frAdvice = "Wait for the preferred brokers to be back in sync: an election would change nothing.", "", "Attendre que les brokers préférés soient de nouveau synchronisés : une élection ne changerait rien."
			}
			fs = append(fs, x.fr(find,
				fmt.Sprintf("%s des %s partitions ne sont pas menées par leur broker préféré%s.", frInt(notPreferred), frInt(n), fr), frAdvice))
		}
	}
	type reader struct {
		Group   string `json:"group"`
		Members int    `json:"members"`
		Lag     int64  `json:"lag"`
		Growing bool   `json:"lag_growing,omitempty"`
		Link    string `json:"link"`
	}
	sort.SliceStable(readers.Items, func(i, j int) bool { return readers.Items[i].Lag > readers.Items[j].Lag })
	rs := []reader{}
	for _, r := range readers.Items {
		if len(rs) == 10 {
			break
		}
		rs = append(rs, reader{r.Group, r.Members, r.Lag, r.Growing, x.link("/c/"+esc(id)+"/g/"+esc(r.Group)+"/t/"+esc(name), link)})
		if r.Growing || (!r.reads(r.Members) && r.Lag > 0) {
			state, stateFR := "its lag grows", "son retard croît"
			if !r.reads(r.Members) {
				state, stateFR = "it is stopped", "il est arrêté"
			}
			fs = append(fs, x.fr(finding{"reader_late", fmt.Sprintf("Group %s is %d messages behind and %s.", r.Group, r.Lag, state),
				"diagnose_group says why and what to do.", "", sheetLag},
				fmt.Sprintf("Le consumer group %s a %s %s de retard et %s.", r.Group, frInt(r.Lag), frPlural(r.Lag, "message", "messages"), stateFR),
				"diagnose_group dit pourquoi et que faire."))
		}
	}
	if moving > 0 {
		fs = append(fs, x.fr(finding{"moving", fmt.Sprintf("A reassignment is moving %d of its partitions.", moving), "Follow it on the reassignments screen (moves tool).", "", sheetMoves},
			fmt.Sprintf("Une réassignation déplace %s de ses partitions.", frInt(moving)), "La suivre sur l’écran des réassignations (outil moves)."))
	}
	// As the problem judges it: a topic ever written, its end known live only.
	if len(readers.Items) == 0 && !t.Summary.Internal && (t.Summary.End == nil || *t.Summary.End > 0) {
		fs = append(fs, x.fr(finding{"no_reader", "It holds data that no consumer group reads.", "If nothing should read it any more, it may be deleted from the topic screen; otherwise check its consumers.", "", sheetGroups},
			"Il contient des données qu’aucun consumer group ne lit.", "Si plus rien ne doit le lire, il peut être supprimé depuis l’écran du topic ; sinon, vérifier ses consommateurs."))
	}
	if len(fs) == 0 {
		fs = append(fs, x.fr(finding{"nothing_abnormal", fmt.Sprintf("Every partition has its leader and its %d replicas in sync, and no problem names it.", t.Summary.Replication),
			"Nothing to do.", "", sheetPlacement},
			fmt.Sprintf("Chaque partition a son leader et ses %s réplicas synchronisés, et aucun problème ne le nomme.", frInt(t.Summary.Replication)),
			"Rien à faire."))
	}
	lead := map[string]int{}
	for b, c := range leaders {
		lead[strconv.Itoa(int(b))] = c
	}
	ans := map[string]any{
		"cluster": id, "topic": name, "at": x.date(t.At), "partitions": t.Summary.Partitions, "replication": t.Summary.Replication,
		"min_isr": t.Summary.MinISR, "partitions_offline": offline, "partitions_under_min_isr": underMin, "partitions_out_of_sync": outOfSync,
		"partitions_in_trouble": bad, "leaders_per_broker": lead, "readers_most_behind": rs, "readers_total": len(readers.Items),
		"problems": x.problems(id, named, q), "causes": fs, "guide": withSheets(fs),
		"note": "The causes are deduced from the figures above; give the evidence with the figures, and the link of the screens.",
		"link": x.link("/c/"+esc(id)+"/t/"+esc(name), link),
	}
	if t.Summary.Rate != nil {
		ans["produced_msg_s"] = round(*t.Summary.Rate)
	}
	return fitGuide(opening(a, ans, ans["link"].(string))), nil
}

// frActive words what the commits of a manual group say of it.
func frActive(a string) string {
	switch a {
	case "active":
		return "actif"
	case "inactive":
		return "inactif"
	case "unknown":
		return "indéterminé"
	}
	return a
}

// shareNote says what a share group is to whoever diagnoses it: the broker holds its positions.
const shareNote = " This is a share group (type share): the broker holds its positions and counts its lag (the messages not acknowledged); " +
	"Koncierge does not change them, so no reset, alignment, transfer, deletion, cleaning or restoration is proposed or prepared for it." +
	" The age of its oldest message is an estimate, acknowledgements arriving in any order."

// ageIn is the age of the oldest message not read, as the page of a group serves it (ms).
type ageIn struct {
	Age  int64 `json:"age"`
	Open bool  `json:"open"`
}

// into says the age in an answer; nothing when it is not dated, which is not 0.
func (a *ageIn) into(ans map[string]any) {
	if a == nil {
		return
	}
	ans["oldest_unread_s"] = float64(a.Age) / 1000
	if a.Open {
		ans["oldest_unread_at_least"] = true
	}
}

// withoutOffsetsActions takes the actions on offsets out of the causes of a share group, whose positions Koncierge does
// not change: no plan tool, and the remedy that told of a reset is that of a group that has no position to reset.
func withoutOffsetsActions(x *exec, fs []finding, members int) []finding {
	out := make([]finding, len(fs))
	for i, f := range fs {
		if f.Plan == "plan_offsets_reset" && f.Cause == "retention_risk" && members > 0 {
			// Its members run: what is left is to acknowledge faster.
			f.Plan = ""
			f.Remedy = "Acknowledge faster, by adding members, or lengthen the retention of the topic. Koncierge does not reset a share group: the broker holds its positions."
			if x.env.Lang == "fr" {
				f.Remedy = "Acquitter plus vite, en ajoutant des membres, ou allonger la rétention du topic. Koncierge ne remet pas à zéro un share group : le broker tient ses positions."
			}
		}
		if f.Plan == "plan_offsets_reset" {
			f.Plan = ""
			switch {
			case x.env.Lang == "fr":
				f.Remedy = "Relancer les consommateurs. Koncierge ne remet pas à zéro un share group : le broker tient ses positions."
			default:
				f.Remedy = "Start the consumers again. Koncierge does not reset a share group: the broker holds its positions."
			}
		}
		out[i] = f
	}
	return out
}

// lagDirection is the direction of the lag of a group: the slope its page serves (catch-up), the same words as the screens;
// without one (a date, a share group), the change of the series over the window of 6 hours against what is produced, 5 % of
// it being noise, and against the lag when the production is not known.
func lagDirection(c *catchUpIn, first, last, spanMs int64) string {
	if c != nil {
		switch c.Trend {
		case "rising":
			return "growing"
		case "falling":
			return "shrinking"
		case "stable":
			return "steady"
		}
	}
	change := float64(last - first)
	noise := float64(max(last, first)) / 20
	if c != nil && c.Produced != nil && *c.Produced > 0 && spanMs > 0 {
		change, noise = change/(float64(spanMs)/1000), *c.Produced/20
	}
	switch {
	case change > noise && change > 0:
		return "growing"
	case -change > noise && change < 0:
		return "shrinking"
	}
	return "steady"
}
