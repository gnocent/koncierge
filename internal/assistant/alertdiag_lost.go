package assistant

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"koncierge/internal/diag"
)

// The diagnosis of a loss: a rack, a host or a broker that is gone. It says where
// it was (host and rack, with their screens), since when, how many partitions
// stopped or are in danger, the topics that suffer most, what to look at first;
// and, when the brokers around it are lost too, that the host or the rack is. All
// of it from the figures of the API (the map, the list of topics) and of the
// problem itself, so the same text each time for the same figures. It reads: the
// remedies are what to look at, never something to run.

const (
	// maxSummaryChars is what an alert keeps of a summary (alerts.maxSummary): the
	// sentences that matter least are left out rather than a cut made in one.
	maxSummaryChars = 300
	// maxNamedTopics bounds the topics a diagnosis of a loss names.
	maxNamedTopics = 4
	// maxListedBrokers bounds the brokers of a host that are told by their id.
	maxListedBrokers = 6
	// topicsPage and topicsPages bound the reading of the topics in trouble.
	topicsPage  = 1000
	topicsPages = 3
)

// The internal topics whose loss is felt by the clients before any other.
const (
	consumerOffsets  = "__consumer_offsets"
	transactionState = "__transaction_state"
)

// lostPlace is where the lost brokers of a problem were, and what is left around
// them, as the map says it now.
type lostPlace struct {
	ids           []int32 // the lost brokers of the problem
	machine, rack string  // "" when unknown
	// What the host and the rack hold, and how much of it is lost.
	machineTotal, machineGone int
	machineGoneIDs            []int32
	rackTotal, rackGone       int
	rackMachines, racks       int
}

// hostLost says that all the brokers of the host are lost, and there are several.
func (p lostPlace) hostLost() bool { return p.machineTotal > 1 && p.machineGone == p.machineTotal }

// rackLost says that all the brokers of the rack are lost, on several hosts, in a
// cluster of several racks: what diag.Issues calls a rack lost.
func (p lostPlace) rackLost() bool {
	return p.rack != "" && p.racks > 1 && p.rackMachines > 1 && p.rackTotal > 1 && p.rackGone == p.rackTotal
}

// locate reads the map for the host and the rack of the lost brokers. A map that
// cannot be read leaves what the problem itself names.
func (x *exec) locate(cluster string, iss diag.Issue) lostPlace {
	p := lostPlace{ids: slices.Clone(iss.Focus.Brokers), machine: iss.Focus.Machine, rack: iss.Focus.Rack}
	switch iss.Kind {
	case diag.KindMachineLost:
		p.machine = cmp.Or(p.machine, iss.Subject)
	case diag.KindRackLost:
		p.rack = cmp.Or(p.rack, iss.Subject)
	case diag.KindBrokerLost, diag.KindBrokerFenced:
		if id, err := strconv.ParseInt(iss.Subject, 10, 32); err == nil && len(p.ids) == 0 {
			p.ids = []int32{int32(id)}
		}
	}
	var m struct {
		Racks []struct {
			Name     string `json:"name"`
			Machines []struct {
				Name    string `json:"name"`
				Brokers []struct {
					ID     int32 `json:"id"`
					Lost   bool  `json:"lost"`
					Fenced bool  `json:"fenced"`
				} `json:"brokers"`
			} `json:"machines"`
		} `json:"racks"`
	}
	if x.get("/clusters/"+esc(cluster)+"/map", nil, &m) != nil {
		return p
	}
	p.racks = len(m.Racks)
	// The broker names its host and its rack, the host its rack.
	for _, r := range m.Racks {
		for _, mc := range r.Machines {
			for _, b := range mc.Brokers {
				if ((iss.Kind == diag.KindBrokerLost || iss.Kind == diag.KindBrokerFenced) && len(p.ids) > 0 && b.ID == p.ids[0]) || (iss.Kind == diag.KindMachineLost && mc.Name == p.machine) {
					p.rack, p.machine = r.Name, mc.Name
				}
			}
		}
	}
	for _, r := range m.Racks {
		inRack := p.rack != "" && r.Name == p.rack
		if inRack {
			p.rackMachines = len(r.Machines)
		}
		for _, mc := range r.Machines {
			for _, b := range mc.Brokers {
				// An isolated broker is lost to the map, but it runs: it is not one that is gone.
				gone := b.Lost && !b.Fenced
				if inRack {
					p.rackTotal++
					if gone {
						p.rackGone++
					}
				}
				if p.machine != "" && mc.Name == p.machine {
					p.machineTotal++
					if gone {
						p.machineGone++
						p.machineGoneIDs = append(p.machineGoneIDs, b.ID)
					}
				}
			}
		}
	}
	slices.Sort(p.machineGoneIDs)
	return p
}

// hitTopic is a topic with a replica on a lost broker and a partition in trouble.
// The figures are those of the topic, whichever broker they come from.
type hitTopic struct {
	name            string
	off, min, under int // without leader, below min.insync.replicas, under-replicated
}

// blocking says that the topic has partitions that refuse writes or are stopped.
func (t hitTopic) blocking() bool { return t.off+t.min > 0 }

// hitTopics lists the topics in trouble that have a replica on one of the brokers,
// worst first: the API gives them by their trouble, the most first, and the reading
// stops at the first topic without any. Nothing when the API could not answer.
func (x *exec) hitTopics(cluster string, ids []int32) []hitTopic {
	if len(ids) == 0 {
		return nil
	}
	var out []hitTopic
	for page := 0; page < topicsPages; page++ {
		q := url.Values{"internal": {"true"}, "sort": {"problems"}, "desc": {"true"},
			"limit": {strconv.Itoa(topicsPage)}, "offset": {strconv.Itoa(page * topicsPage)}}
		var list struct {
			Total int         `json:"total"`
			Items []topicItem `json:"items"`
		}
		if x.get("/clusters/"+esc(cluster)+"/topics", q, &list) != nil {
			return nil
		}
		for _, t := range list.Items {
			if t.Offline+t.UnderReplicated+t.UnderMinISR == 0 {
				return rankHit(out)
			}
			if slices.ContainsFunc(t.Brokers, func(b int32) bool { return slices.Contains(ids, b) }) {
				out = append(out, hitTopic{name: t.Name, off: t.Offline, min: t.UnderMinISR, under: t.UnderReplicated})
			}
		}
		if (page+1)*topicsPage >= list.Total {
			break
		}
	}
	return rankHit(out)
}

// rankHit puts first the internal topics whose trouble the clients feel, then the
// topics by the gravity of their trouble: without leader, below min.insync.replicas,
// then merely under-replicated (the order of the exposure of the map).
func rankHit(hit []hitTopic) []hitTopic {
	slices.SortStableFunc(hit, func(a, b hitTopic) int {
		return cmp.Or(cmp.Compare(b.off, a.off), cmp.Compare(b.min, a.min), cmp.Compare(b.under, a.under), cmp.Compare(a.name, b.name))
	})
	felt := func(t hitTopic) bool {
		return (t.name == consumerOffsets || t.name == transactionState) && t.blocking()
	}
	slices.SortStableFunc(hit, func(a, b hitTopic) int {
		switch {
		case felt(a) && !felt(b):
			return -1
		case felt(b) && !felt(a):
			return 1
		}
		return 0
	})
	return hit
}

// blocked says whether the consumers cannot commit and whether the transactions
// are stopped, from the internal topics in trouble.
func blocked(hit []hitTopic) (consumers, transactions bool) {
	for _, t := range hit {
		if t.blocking() {
			consumers = consumers || t.name == consumerOffsets
			transactions = transactions || t.name == transactionState
		}
	}
	return consumers, transactions
}

// upperFirst begins a sentence with a capital.
func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

// lost diagnoses a rack, a host or a broker that is lost, and gives the summary: the
// headline of the problem, then the sentences that fit in what an alert keeps.
func (a *AlertDiagnoser) lost(ctx context.Context, env Env, d *diagnosing, iss diag.Issue, headline string) string {
	x := &exec{c: a.cat, ctx: ctx, env: env}
	p := x.locate(d.cluster, iss)
	hit := x.hitTopics(d.cluster, p.ids)
	c := iss.Counts
	home := "/c/" + esc(d.cluster)
	machineLink, rackLink := "", ""
	if p.machine != "" {
		machineLink = home + "/m/" + esc(p.machine)
	}
	if p.rack != "" {
		rackLink = home + "/rack/" + esc(p.rack)
	}

	// A host or a rack lost whole has all its brokers lost, which the problem says
	// when the map could not.
	if iss.Kind == diag.KindMachineLost && p.machineTotal == 0 {
		p.machineTotal, p.machineGone, p.machineGoneIDs = c.Brokers, c.Brokers, p.ids
	}
	if iss.Kind == diag.KindRackLost && p.rackTotal == 0 {
		p.rackTotal, p.rackGone = c.Brokers, c.Brokers
	}

	// Where it is and since when.
	if iss.Kind != diag.KindRackLost && p.machine != "" {
		d.fact("Host", d.within(p.machine, p.machineTotal, p.machineGone, p.machineGoneIDs), machineLink)
	}
	if p.rack != "" {
		// A rack of a single host would only say again what the host says.
		total, gone := p.rackTotal, p.rackGone
		if iss.Kind != diag.KindRackLost && p.rackMachines < 2 {
			total, gone = 0, 0
		}
		d.fact("Rack", d.within(p.rack, total, gone, nil), rackLink)
	}
	var ago time.Duration
	if iss.Since > 0 {
		since := time.UnixMilli(iss.Since).UTC()
		ago = max(env.Now.Sub(since), 0)
		value := since.Format("2006-01-02 15:04 MST")
		if ago > 0 {
			value += d.say(" ("+duration(ago.Seconds())+" ago)", " (il y a "+durationDays(ago.Seconds(), "j")+")")
		}
		d.fact("Since", value, "")
	}

	// What it costs.
	count := func(label string, n int) {
		if n > 0 {
			d.fact(label, d.num(int64(n)), "")
		}
	}
	count("Without leader", c.Offline)
	count("Below min.insync.replicas", c.UnderMinISR)
	count("Under-replicated", c.UnderReplicated)
	consumers, transactions := blocked(hit)
	if value, link := d.hitFact(hit, iss, home); value != "" {
		d.fact("Topics", value, link)
	}
	d.fact("What to look at", d.remedy(iss.Kind, c.Offline > 0), "")

	// Where to go next.
	if (iss.Kind == diag.KindBrokerLost || iss.Kind == diag.KindBrokerFenced) && len(p.ids) > 0 {
		d.link("Broker "+strconv.Itoa(int(p.ids[0])), home+"/b/"+strconv.Itoa(int(p.ids[0])))
	}
	if iss.Kind != diag.KindRackLost && p.machine != "" {
		d.link(d.label("Host")+" "+p.machine, machineLink)
	}
	if p.rack != "" {
		d.link("Rack "+p.rack, rackLink)
	}
	d.link("Reassignments", home+"/moves")

	// The summary, from the sentences that matter most: the headline and what it
	// costs always; where it is, the host or the rack lost whole, and what the
	// clients feel, while they fit.
	where, whole, impact, felt := d.whereText(iss, p, ago), d.wholeText(iss.Kind, p), d.impactText(c), d.feltText(consumers, transactions)
	for _, variant := range [][]string{{where, whole, impact, felt}, {where, impact, felt}, {impact, felt}, {where, impact}, {impact}} {
		summary := strings.Join(append([]string{headline}, nonEmpty(variant)...), " ")
		if utf8.RuneCountInString(summary) <= maxSummaryChars {
			return summary
		}
	}
	return headline + " " + impact
}

func nonEmpty(list []string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(s string) bool { return s == "" })
}

// within says a host or a rack, and how many of its brokers are lost when several
// are there.
func (d *diagnosing) within(name string, total, gone int, ids []int32) string {
	if total < 2 || gone == 0 {
		return name
	}
	var s string
	if gone == total {
		s = d.say(fmt.Sprintf("all %d brokers lost", total), fmt.Sprintf("les %s brokers sont tous perdus", frInt(total)))
	} else {
		s = d.say(fmt.Sprintf("%d of %d brokers lost", gone, total), fmt.Sprintf("%s %s sur %s", frInt(gone), frPlural(gone, "broker perdu", "brokers perdus"), frInt(total)))
	}
	if len(ids) > 0 {
		list := make([]string, 0, maxListedBrokers+1)
		for i, id := range ids {
			if i == maxListedBrokers {
				list = append(list, "…")
				break
			}
			list = append(list, strconv.Itoa(int(id)))
		}
		s += " (" + strings.Join(list, ", ") + ")"
	}
	return name + ", " + s
}

// hitFact words the topics that suffer most, worst first, the internal topics that
// the clients feel before them; the screen of the first one is its link. Without
// a reading of the topics in trouble, the problem's own list says how many
// partitions of each the lost brokers held.
func (d *diagnosing) hitFact(hit []hitTopic, iss diag.Issue, home string) (value, link string) {
	var parts []string
	var total int
	switch {
	case len(hit) > 0:
		total = len(hit)
		for _, t := range top(hit, maxNamedTopics) {
			parts = append(parts, d.hitEntry(t))
		}
		link = home + "/t/" + esc(hit[0].name)
	case len(iss.Items) > 0:
		total = iss.Total
		for _, it := range top(iss.Items, maxNamedTopics) {
			parts = append(parts, fmt.Sprintf("%s (%s %s)", it.Name, d.num(it.Value), d.say(plural(int(it.Value), "partition", "partitions"), frPlural(it.Value, "partition", "partitions"))))
		}
		link = home + "/t/" + esc(iss.Items[0].Name)
	default:
		return "", ""
	}
	value = strings.Join(parts, ", ")
	if more := total - len(parts); more > 0 {
		value += d.say(fmt.Sprintf(" and %d more", more), fmt.Sprintf(" et %s %s", frInt(more), frPlural(more, "autre", "autres")))
	}
	return value, link
}

// hitEntry says a topic and its trouble: "orders (3 without leader, 5 under-replicated)",
// and for the internal topics that the clients feel, what they feel.
func (d *diagnosing) hitEntry(t hitTopic) string {
	var parts []string
	if t.off > 0 {
		parts = append(parts, d.say(d.num(int64(t.off))+" without leader", d.num(int64(t.off))+" sans leader"))
	}
	if t.min > 0 {
		parts = append(parts, d.say(d.num(int64(t.min))+" below min ISR", d.num(int64(t.min))+" sous min ISR"))
	}
	if t.under > 0 {
		parts = append(parts, d.say(d.num(int64(t.under))+" under-replicated", d.num(int64(t.under))+" "+frPlural(t.under, "sous-répliquée", "sous-répliquées")))
	}
	s := strings.Join(parts, ", ")
	switch {
	case t.name == consumerOffsets && t.blocking():
		s += d.say("; consumers cannot commit", " ; validation des offsets impossible")
	case t.name == transactionState && t.blocking():
		s += d.say("; transactions blocked", " ; transactions bloquées")
	}
	return fmt.Sprintf("%s (%s)", t.name, s)
}

// remedy says in a line what to look at, by what is lost: never an action to run.
// Partitions without a leader are only told to wait for a replica: forcing an
// election is a last resort that loses messages, and is not offered.
func (d *diagnosing) remedy(kind string, leaderless bool) string {
	var s string
	switch kind {
	case diag.KindBrokerFenced:
		// It runs: restarting it is no remedy, and its partitions are not moved while the cut may end.
		s = d.say("Check the network between this broker and the controllers, and its session (its logs: fenced, session timeout); its replicas catch up by themselves when the cut ends.",
			"Vérifier le réseau entre ce broker et les contrôleurs, et sa session (ses journaux : fenced, session timeout) ; ses réplicas se rattrapent seuls quand la coupure cesse.")
		if leaderless {
			s += d.say(" Leaderless partitions wait for a replica to return: an unclean election is a last resort that loses messages.",
				" Les partitions sans leader attendent un réplica ; une élection non propre, dernier recours, perd des messages.")
		}
		return s + d.say(" Do not restart it in haste: restarted while isolated, it becomes lost.", " Ne pas le relancer à la hâte : relancé pendant l’isolement, il devient « perdu ».")
	case diag.KindRackLost:
		s = d.say("Check the rack (power, network) and restart its hosts; their replicas catch up by themselves.",
			"Vérifier le rack (alimentation, réseau) et relancer ses machines ; leurs réplicas se rattrapent seuls.")
	case diag.KindMachineLost:
		s = d.say("Check the host (power, network, system) and restart its brokers; their replicas catch up by themselves.",
			"Vérifier la machine (alimentation, réseau, système) et relancer ses brokers ; leurs réplicas se rattrapent seuls.")
	default:
		s = d.say("Restart the broker and check its host (process, disk, network); its replicas catch up by themselves.",
			"Relancer le broker et vérifier sa machine (processus, disque, réseau) ; ses réplicas se rattrapent seuls.")
	}
	if leaderless {
		s += d.say(" Leaderless partitions wait for a replica to return: an unclean election is a last resort that loses messages.",
			" Les partitions sans leader attendent un réplica ; une élection non propre, dernier recours, perd des messages.")
	}
	if kind == diag.KindBrokerLost {
		return s + d.say(" If it never comes back, reassign its partitions (Reassignments).", " S’il ne revient pas, réassigner ses partitions (Réassignations).")
	}
	return s + d.say(" If they never come back, reassign their partitions (Reassignments).", " S’ils ne reviennent pas, réassigner leurs partitions (Réassignations).")
}

// whereText says what was lost and for how long: "On host kafka-17, rack r2, down for 12 min."
func (d *diagnosing) whereText(iss diag.Issue, p lostPlace, ago time.Duration) string {
	var parts []string
	brokers := max(len(p.ids), iss.Counts.Brokers)
	switch iss.Kind {
	case diag.KindBrokerLost, diag.KindBrokerFenced:
		if p.machine != "" {
			parts = append(parts, d.say("on host "+p.machine, "sur la machine "+p.machine))
		}
	case diag.KindMachineLost:
		// Their number is in the figure of the host: it is not worth a sentence alone.
		if p.rack != "" || ago > 0 {
			parts = append(parts, d.say(fmt.Sprintf("%d brokers", brokers), fmt.Sprintf("%s brokers", frInt(brokers))))
		}
	case diag.KindRackLost:
		if p.rackMachines > 0 || ago > 0 {
			s := d.say(fmt.Sprintf("%d brokers", brokers), fmt.Sprintf("%s brokers", frInt(brokers)))
			if p.rackMachines > 0 {
				s += d.say(fmt.Sprintf(" on %d hosts", p.rackMachines), fmt.Sprintf(" sur %s machines", frInt(p.rackMachines)))
			}
			parts = append(parts, s)
		}
	}
	if p.rack != "" && iss.Kind != diag.KindRackLost {
		parts = append(parts, "rack "+p.rack)
	}
	if ago > 0 && iss.Kind == diag.KindBrokerFenced {
		parts = append(parts, d.say("isolated for "+duration(ago.Seconds()), "isolé depuis "+durationDays(ago.Seconds(), "j")))
	} else if ago > 0 {
		parts = append(parts, d.say("down for "+duration(ago.Seconds()), "hors service depuis "+durationDays(ago.Seconds(), "j")))
	}
	if dep := iss.Departure; dep != nil && iss.Kind != diag.KindBrokerFenced {
		if s := d.departureText(*dep); s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return upperFirst(strings.Join(parts, ", ")) + "."
}

// departureText says how the lost brokers left, only as far as the journal proved it: "left without a controlled
// shutdown". A verdict deduced from the last fetch is said so; unknown says nothing.
func (d *diagnosing) departureText(dep diag.DepartureInfo) string {
	switch dep.How {
	case diag.DepartureClean:
		if dep.HowBy == "fetch" {
			return d.say("clean stop (deduced from the last fetch)", "arrêt propre déduit du dernier fetch")
		}
		return d.say("clean stop", "arrêt propre")
	case diag.DepartureAbrupt:
		return d.say("no controlled shutdown before the departure", "départ sans arrêt contrôlé")
	case diag.DepartureMixed:
		return d.say("departures of different kinds", "départs de natures différentes")
	}
	return ""
}

// wholeText says that the host, or the rack, of a broker that is lost is lost whole.
func (d *diagnosing) wholeText(kind string, p lostPlace) string {
	switch {
	case kind != diag.KindRackLost && p.rackLost():
		return d.say(fmt.Sprintf("Rack %s is lost as a whole (%d brokers).", p.rack, p.rackTotal),
			fmt.Sprintf("Le rack %s est perdu en entier (%s brokers).", p.rack, frInt(p.rackTotal)))
	case kind == diag.KindBrokerLost && p.hostLost():
		return d.say(fmt.Sprintf("Host %s is lost as a whole (%d brokers).", p.machine, p.machineTotal),
			fmt.Sprintf("La machine %s est perdue en entier (%s brokers).", p.machine, frInt(p.machineTotal)))
	}
	return ""
}

// impactText says what the partitions suffer: stopped or refusing writes first.
func (d *diagnosing) impactText(c diag.Counts) string {
	var parts []string
	if c.Offline > 0 {
		parts = append(parts, d.say("without a leader: "+d.num(int64(c.Offline)), "sans leader : "+d.num(int64(c.Offline))))
	}
	if c.UnderMinISR > 0 {
		parts = append(parts, d.say("below min.insync.replicas: "+d.num(int64(c.UnderMinISR))+" (writes with acks=all are refused)",
			"sous min.insync.replicas : "+d.num(int64(c.UnderMinISR))+" (écritures acks=all refusées)"))
	}
	switch {
	case len(parts) > 0:
		return "Partitions " + strings.Join(parts, ", ") + "."
	case c.UnderReplicated > 0:
		return d.say("Partitions under-replicated: "+d.num(int64(c.UnderReplicated))+" (still served, but one more failure could stop some).",
			"Partitions sous-répliquées : "+d.num(int64(c.UnderReplicated))+" (toujours servies, mais une panne de plus pourrait en arrêter).")
	}
	return d.say("No partition is stopped or under-replicated yet.", "Aucune partition n’est arrêtée ni sous-répliquée pour l’instant.")
}

// feltText says what the clients feel of the internal topics in trouble.
func (d *diagnosing) feltText(consumers, transactions bool) string {
	var parts []string
	if consumers {
		parts = append(parts, d.say("consumers cannot commit offsets", "les consommateurs ne peuvent plus valider leurs offsets"))
	}
	if transactions {
		parts = append(parts, d.say("transactions are blocked", "transactions bloquées"))
	}
	if len(parts) == 0 {
		return ""
	}
	return upperFirst(strings.Join(parts, d.say("; ", " ; "))) + "."
}
