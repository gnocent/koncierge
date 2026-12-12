package assistant

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"koncierge/internal/diag"
	"koncierge/internal/sim"
	"koncierge/internal/store"
)

// diagScreen is the shape of the addresses of the screens that a diagnosis may
// lead to (web/src/lib/router.svelte.ts).
var diagScreen = regexp.MustCompile(`^/c/[^/?]+(/(rack/[^/]+|m/[^/]+|b/[0-9]+|t/[^/]+|g/[^/]+(/t/[^/]+)?|moves|alerts|flow|org|journal|events|compare))?(\?.*)?$`)

// lostBounds checks what an alert can hold of a diagnosis, and that every link of
// it leads to a screen.
func lostBounds(t *testing.T, name string, d store.Diagnosis) {
	t.Helper()
	if len(d.Facts) > 8 || len(d.Links) > 8 || utf8.RuneCountInString(d.Summary) > 300 {
		t.Errorf("%s: %d facts, %d links, a summary of %d characters", name, len(d.Facts), len(d.Links), utf8.RuneCountInString(d.Summary))
	}
	for _, f := range d.Facts {
		if utf8.RuneCountInString(f.Value) > 300 {
			t.Errorf("%s: %s is %d characters", name, f.Label, utf8.RuneCountInString(f.Value))
		}
		if f.Link != "" && !diagScreen.MatchString(f.Link) {
			t.Errorf("%s: the link of %s leads nowhere: %q", name, f.Label, f.Link)
		}
	}
	for _, l := range d.Links {
		if !diagScreen.MatchString(l.Path) {
			t.Errorf("%s: the link %s leads nowhere: %q", name, l.Label, l.Path)
		}
	}
}

// labelsOf lists the labels of the facts, in order.
func labelsOf(facts []store.Fact) []string {
	out := make([]string, len(facts))
	for i, f := range facts {
		out[i] = f.Label
	}
	return out
}

// linksOf lists the labels and the paths of the links, as "label path".
func linksOf(links []store.Link) []string {
	out := make([]string, len(links))
	for i, l := range links {
		out[i] = l.Label + " " + l.Path
	}
	return out
}

// lostBench is a small cluster whose brokers the test stops: the simulator takes
// the place of the one the registry made.
func lostBench(t *testing.T) (*bench, *sim.Cluster) {
	t.Helper()
	b := newBench(t, "clusters:\n  - id: prod\n    sim: small\n")
	s, err := sim.New("small", b.clk)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := b.reg.Get("prod")
	c.Collector().SetSource(s)
	return b, s
}

// apiBroker and apiTopology are what the map says of the placement, for the oracle.
type apiBroker struct {
	ID   int32 `json:"id"`
	Lost bool  `json:"lost"`
}

type apiTopology struct {
	Racks []struct {
		Name     string `json:"name"`
		Machines []struct {
			Name    string      `json:"name"`
			Brokers []apiBroker `json:"brokers"`
		} `json:"machines"`
	} `json:"racks"`
}

// of gives the rack and the host of a broker, and the brokers of the host that
// are lost, with its size.
func (m apiTopology) of(id int32) (rack, machine string, lost []int32, total int) {
	for _, r := range m.Racks {
		for _, mc := range r.Machines {
			if !slices.ContainsFunc(mc.Brokers, func(b apiBroker) bool { return b.ID == id }) {
				continue
			}
			for _, b := range mc.Brokers {
				total++
				if b.Lost {
					lost = append(lost, b.ID)
				}
			}
			slices.Sort(lost)
			return r.Name, mc.Name, lost, total
		}
	}
	return "", "", nil, 0
}

// worstTopics gives, from the list of topics of the API, the topics in trouble
// that have a replica on one of the brokers, worst first, as the diagnosis words
// them in English.
func (b *bench) worstTopics(ids ...int32) (entries []string, first string) {
	b.t.Helper()
	var list struct {
		Items []topicItem `json:"items"`
	}
	b.apiGet("/clusters/prod/topics?internal=true&sort=problems&desc=true&limit=1000", &list)
	var hit []topicItem
	for _, tp := range list.Items {
		if tp.Offline+tp.UnderMinISR+tp.UnderReplicated > 0 && slices.ContainsFunc(tp.Brokers, func(x int32) bool { return slices.Contains(ids, x) }) {
			hit = append(hit, tp)
		}
	}
	slices.SortFunc(hit, func(a, c topicItem) int {
		return cmp.Or(cmp.Compare(c.Offline, a.Offline), cmp.Compare(c.UnderMinISR, a.UnderMinISR), cmp.Compare(c.UnderReplicated, a.UnderReplicated), cmp.Compare(a.Name, c.Name))
	})
	for _, tp := range hit {
		var parts []string
		if tp.Offline > 0 {
			parts = append(parts, fmt.Sprintf("%d without leader", tp.Offline))
		}
		if tp.UnderMinISR > 0 {
			parts = append(parts, fmt.Sprintf("%d below min ISR", tp.UnderMinISR))
		}
		if tp.UnderReplicated > 0 {
			parts = append(parts, fmt.Sprintf("%d under-replicated", tp.UnderReplicated))
		}
		entries = append(entries, fmt.Sprintf("%s (%s)", tp.Name, strings.Join(parts, ", ")))
	}
	if len(hit) > 0 {
		first = hit[0].Name
	}
	return entries, first
}

// A broker that is lost, with one of its neighbours of the host: the host and the
// rack with their screens, since when, the partitions without a leader and those
// that refuse writes, the topics that suffer most, what to look at; and each of
// them is what the API says.
func TestLostBrokerDiagnosis(t *testing.T) {
	b, s := lostBench(t)
	b.collect(4)
	s.BrokerDown(1)
	s.BrokerDown(2)
	b.collect(6)
	ctx := context.Background()
	iss := b.issue("broker_lost:1")
	if iss.Counts.Offline == 0 || iss.Counts.UnderMinISR == 0 || iss.Counts.UnderReplicated == 0 || iss.Since == 0 {
		t.Fatalf("the scenario has changed: %+v", iss)
	}
	var m apiTopology
	b.apiGet("/clusters/prod/map", &m)
	rack, machine, gone, size := m.of(1)
	if machine == "" || len(gone) != 2 || size < 3 {
		t.Fatalf("the scenario has changed: %s %s %v %d", rack, machine, gone, size)
	}
	entries, worst := b.worstTopics(1)
	if len(entries) < 5 {
		t.Fatalf("the scenario has changed: %v", entries)
	}
	ago := b.clk.Now().Sub(time.UnixMilli(iss.Since))

	// In English.
	d, err := b.cat.AlertDiagnoser(b.clk.Now).Diagnose(ctx, "prod", iss)
	if err != nil {
		t.Fatal(err)
	}
	lostBounds(t, "en", d)
	wantSummary := fmt.Sprintf("Broker 1 is lost; partitions affected: %d. On host %s, rack %s, down for %s. Partitions without a leader: %d, below min.insync.replicas: %d (writes with acks=all are refused).",
		iss.Counts.Partitions, machine, rack, duration(ago.Seconds()), iss.Counts.Offline, iss.Counts.UnderMinISR)
	if d.Summary != wantSummary {
		t.Errorf("summary %q, want %q", d.Summary, wantSummary)
	}
	if f := fact(t, d.Facts, "Host"); f.Value != fmt.Sprintf("%s, %d of %d brokers lost (1, 2)", machine, len(gone), size) || f.Link != "/c/prod/m/"+machine {
		t.Errorf("host: %+v", f)
	}
	if f := fact(t, d.Facts, "Rack"); f.Value != rack || f.Link != "/c/prod/rack/"+rack {
		t.Errorf("rack: %+v", f) // a rack of a single host says nothing more than the host
	}
	if f := fact(t, d.Facts, "Since"); f.Value != fmt.Sprintf("%s (%s ago)", time.UnixMilli(iss.Since).UTC().Format("2006-01-02 15:04 MST"), duration(ago.Seconds())) {
		t.Errorf("since: %+v", f)
	}
	for label, want := range map[string]int{"Without leader": iss.Counts.Offline, "Below min.insync.replicas": iss.Counts.UnderMinISR, "Under-replicated": iss.Counts.UnderReplicated} {
		if f := fact(t, d.Facts, label); f.Value != fmt.Sprint(want) {
			t.Errorf("%s: %q, the API says %d", label, f.Value, want)
		}
	}
	// The topics, worst first: the figures of the list of the API, four of them.
	topics := fact(t, d.Facts, "Topics")
	if want := strings.Join(entries[:4], ", ") + fmt.Sprintf(" and %d more", len(entries)-4); topics.Value != want || topics.Link != "/c/prod/t/"+worst {
		t.Errorf("topics: %+v, want %q", topics, want)
	}
	if f := fact(t, d.Facts, "What to look at"); !strings.HasPrefix(f.Value, "Restart the broker and check its host") || !strings.Contains(f.Value, "an unclean election is a last resort") ||
		!strings.Contains(f.Value, "reassign its partitions (Reassignments)") {
		t.Errorf("remedy: %+v", f)
	}
	wantLinks := []string{"Problem /c/prod?focus=broker_lost%3A1", "Broker 1 /c/prod/b/1", "Host " + machine + " /c/prod/m/" + machine, "Rack " + rack + " /c/prod/rack/" + rack, "Reassignments /c/prod/moves"}
	if got := linksOf(d.Links); !slices.Equal(got, wantLinks) {
		t.Errorf("links %q, want %q", got, wantLinks)
	}

	// In French: the same figures, the same links, French words.
	d, err = b.cat.AlertDiagnoser(b.clk.Now).In("fr").Diagnose(ctx, "prod", iss)
	if err != nil {
		t.Fatal(err)
	}
	lostBounds(t, "fr", d)
	diagnosisInFrench(t, "broker lost", d)
	wantSummary = fmt.Sprintf("Le broker 1 est perdu ; partitions touchées : %s. Sur la machine %s, rack %s, hors service depuis %s. Partitions sans leader : %d, sous min.insync.replicas : %d (écritures acks=all refusées).",
		frInt(iss.Counts.Partitions), machine, rack, durationDays(ago.Seconds(), "j"), iss.Counts.Offline, iss.Counts.UnderMinISR)
	if d.Summary != wantSummary {
		t.Errorf("summary %q, want %q", d.Summary, wantSummary)
	}
	if f := fact(t, d.Facts, "Machine"); f.Value != fmt.Sprintf("%s, %d brokers perdus sur %d (1, 2)", machine, len(gone), size) || f.Link != "/c/prod/m/"+machine {
		t.Errorf("host: %+v", f)
	}
	if f := fact(t, d.Facts, "Depuis"); !strings.HasSuffix(f.Value, fmt.Sprintf("(il y a %s)", durationDays(ago.Seconds(), "j"))) {
		t.Errorf("since: %+v", f)
	}
	if f := fact(t, d.Facts, "Sans leader"); f.Value != fmt.Sprint(iss.Counts.Offline) {
		t.Errorf("without leader: %+v", f)
	}
	if f := fact(t, d.Facts, "Topics"); !strings.HasPrefix(f.Value, strings.NewReplacer("without leader", "sans leader", "below min ISR", "sous min ISR", "under-replicated", "sous-répliquées").Replace(entries[0])) {
		t.Errorf("topics: %+v", f)
	}
	if f := fact(t, d.Facts, "Où regarder"); !strings.HasPrefix(f.Value, "Relancer le broker") || !strings.Contains(f.Value, "dernier recours") {
		t.Errorf("remedy: %+v", f)
	}
	if got := linksOf(d.Links); got[2] != "Machine "+machine+" /c/prod/m/"+machine || got[4] != "Réassignations /c/prod/moves" {
		t.Errorf("links %q", got)
	}
}

// A host that is lost, on the simulator: the problem says the host is lost, with
// its brokers, its rack and since when; there is no broker to link to.
func TestLostMachineDiagnosis(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: demo\n")
	b.collect(14) // the host kafka-b stops at 2 minutes
	ctx := context.Background()
	iss := b.issue("machine_lost:kafka-b")
	if iss.Counts.Brokers != 4 || iss.Counts.UnderReplicated == 0 || iss.Since == 0 {
		t.Fatalf("the scenario has changed: %+v", iss)
	}
	var m apiTopology
	b.apiGet("/clusters/prod/map", &m)
	rack, machine, gone, size := m.of(iss.Focus.Brokers[0])
	if machine != "kafka-b" || len(gone) != size {
		t.Fatalf("the scenario has changed: %s %s %v %d", rack, machine, gone, size)
	}
	entries, worst := b.worstTopics(iss.Focus.Brokers...)
	ago := b.clk.Now().Sub(time.UnixMilli(iss.Since))

	d, err := b.cat.AlertDiagnoser(b.clk.Now).Diagnose(ctx, "prod", iss)
	if err != nil {
		t.Fatal(err)
	}
	lostBounds(t, "en", d)
	wantSummary := fmt.Sprintf("Host kafka-b is lost; partitions affected: %d. 4 brokers, rack %s, down for %s. Partitions under-replicated: %d (still served, but one more failure could stop some).",
		iss.Counts.Partitions, rack, duration(ago.Seconds()), iss.Counts.UnderReplicated)
	if d.Summary != wantSummary {
		t.Errorf("summary %q, want %q", d.Summary, wantSummary)
	}
	if f := fact(t, d.Facts, "Host"); f.Value != "kafka-b, all 4 brokers lost (5, 6, 7, 8)" || f.Link != "/c/prod/m/kafka-b" {
		t.Errorf("host: %+v", f)
	}
	if f := fact(t, d.Facts, "Rack"); f.Value != rack {
		t.Errorf("rack: %+v", f)
	}
	if f := fact(t, d.Facts, "Under-replicated"); f.Value != fmt.Sprint(iss.Counts.UnderReplicated) {
		t.Errorf("under-replicated: %+v", f)
	}
	for _, label := range []string{"Without leader", "Below min.insync.replicas"} {
		for _, f := range d.Facts {
			if f.Label == label {
				t.Errorf("%s said of a loss that has none: %+v", label, f)
			}
		}
	}
	if f := fact(t, d.Facts, "Topics"); f.Link != "/c/prod/t/"+worst || !strings.HasPrefix(f.Value, strings.Join(entries[:4], ", ")) {
		t.Errorf("topics: %+v, the API says %q", f, entries)
	}
	if f := fact(t, d.Facts, "What to look at"); !strings.HasPrefix(f.Value, "Check the host") || strings.Contains(f.Value, "unclean") {
		t.Errorf("remedy: %+v", f) // nothing is without a leader: no word on elections
	}
	wantLinks := []string{"Problem /c/prod?focus=machine_lost%3Akafka-b", "Host kafka-b /c/prod/m/kafka-b", "Rack " + rack + " /c/prod/rack/" + rack, "Reassignments /c/prod/moves"}
	if got := linksOf(d.Links); !slices.Equal(got, wantLinks) {
		t.Errorf("links %q, want %q", got, wantLinks)
	}

	d, err = b.cat.AlertDiagnoser(b.clk.Now).In("fr").Diagnose(ctx, "prod", iss)
	if err != nil {
		t.Fatal(err)
	}
	lostBounds(t, "fr", d)
	diagnosisInFrench(t, "machine lost", d)
	if !strings.HasPrefix(d.Summary, fmt.Sprintf("La machine kafka-b est perdue ; partitions touchées : %s. 4 brokers, rack %s, hors service depuis ", frInt(iss.Counts.Partitions), rack)) {
		t.Errorf("summary %q", d.Summary)
	}
	if f := fact(t, d.Facts, "Machine"); f.Value != "kafka-b, les 4 brokers sont tous perdus (5, 6, 7, 8)" {
		t.Errorf("host: %+v", f)
	}
}

// cannedMap and the like give the answers of the API for a lost broker, without
// a simulator, so that the cases the simulator cannot play can be.
type canned = map[string]any

func cannedBrokers(lost bool, ids ...int) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = canned{"id": id, "lost": lost}
	}
	return out
}

// cannedMap places 4 brokers on each host: m1 and m2 in the rack r1, m3 in r2.
// lostIDs says which are lost.
func cannedMap(lostIDs ...int) canned {
	host := func(name string, first int) canned {
		var bs []any
		for id := first; id < first+4; id++ {
			bs = append(bs, canned{"id": id, "lost": slices.Contains(lostIDs, id)})
		}
		return canned{"name": name, "brokers": bs}
	}
	return canned{"racks": []any{
		canned{"name": "r1", "machines": []any{host("m1", 10), host("m2", 20)}},
		canned{"name": "r2", "machines": []any{host("m3", 30)}},
	}}
}

func cannedTopic(name string, off, min, under int, brokers ...int) canned {
	return canned{"name": name, "partitions": 50, "offline": off, "under_min_isr": min, "under_replicated": under, "brokers": brokers}
}

// cannedTopics answers the list of the topics in trouble, worst first.
func cannedTopics(items ...canned) canned {
	list := make([]any, len(items))
	for i, it := range items {
		list[i] = it
	}
	return canned{"total": len(items), "items": list}
}

// diagnoseCanned diagnoses a problem on the canned answers of the API.
func diagnoseCanned(t *testing.T, lang string, bodies map[string]any, iss diag.Issue) store.Diagnosis {
	t.Helper()
	d, err := New(&fakeAPI{bodies: bodies}).AlertDiagnoser(func() time.Time { return t0 }).In(lang).Diagnose(context.Background(), "prod", iss)
	if err != nil {
		t.Fatal(err)
	}
	lostBounds(t, lang+" "+iss.ID, d)
	if lang == "fr" {
		diagnosisInFrench(t, iss.ID, d)
	}
	return d
}

// brokerTen is the problem of the loss of broker 10, on the host m1.
func brokerTen() diag.Issue {
	return diag.Issue{ID: "broker_lost:10", Kind: diag.KindBrokerLost, Severity: diag.Severe, Subject: "10", Total: 3,
		Focus:  diag.Focus{Machine: "m1", Brokers: []int32{10}},
		Counts: diag.Counts{Brokers: 1, Partitions: 85, Offline: 2, UnderMinISR: 8, UnderReplicated: 70},
		Items:  []diag.Item{{Name: "orders", Value: 40}, {Name: "payments", Value: 30}, {Name: "__consumer_offsets", Value: 15}},
		Since:  t0.Add(-12 * time.Minute).UnixMilli()}
}

// Two brokers of a host of four are lost, the consumers' offsets are stopped: the
// topics come worst first, the internal topic that the clients feel before them
// with what they feel; eight facts, the last of which is what to look at.
func TestLostBrokerOnCannedAnswers(t *testing.T) {
	bodies := map[string]any{
		"/clusters/prod/map": cannedMap(10, 11),
		"/clusters/prod/topics": cannedTopics(
			cannedTopic("__consumer_offsets", 2, 3, 20, 10, 11, 12, 20, 21),
			cannedTopic("__transaction_state", 0, 0, 20, 10, 20, 30),
			cannedTopic("orders", 0, 5, 12, 10, 20),
			cannedTopic("elsewhere", 0, 0, 3, 20, 30), // not on the lost broker
			cannedTopic("payments", 1, 0, 2, 10, 30),
			cannedTopic("clean", 0, 0, 0, 10)), // the end of the topics in trouble
	}
	d := diagnoseCanned(t, "", bodies, brokerTen())
	want := "Broker 10 is lost; partitions affected: 85. On host m1, rack r1, down for 12 min. " +
		"Partitions without a leader: 2, below min.insync.replicas: 8 (writes with acks=all are refused). Consumers cannot commit offsets."
	if d.Summary != want {
		t.Errorf("summary %q, want %q", d.Summary, want)
	}
	if got, want := labelsOf(d.Facts), []string{"Host", "Rack", "Since", "Without leader", "Below min.insync.replicas", "Under-replicated", "Topics", "What to look at"}; !slices.Equal(got, want) {
		t.Errorf("facts %q, want %q", got, want)
	}
	if f := fact(t, d.Facts, "Host"); f.Value != "m1, 2 of 4 brokers lost (10, 11)" || f.Link != "/c/prod/m/m1" {
		t.Errorf("host: %+v", f)
	}
	if f := fact(t, d.Facts, "Rack"); f.Value != "r1, 2 of 8 brokers lost" || f.Link != "/c/prod/rack/r1" {
		t.Errorf("rack: %+v", f)
	}
	if f := fact(t, d.Facts, "Since"); f.Value != "2026-10-26 11:48 UTC (12 min ago)" {
		t.Errorf("since: %+v", f)
	}
	// payments leads the others: a topic without leader goes before the one that only refuses writes.
	wantTopics := "__consumer_offsets (2 without leader, 3 below min ISR, 20 under-replicated; consumers cannot commit), payments (1 without leader, 2 under-replicated), " +
		"orders (5 below min ISR, 12 under-replicated), __transaction_state (20 under-replicated)"
	if f := fact(t, d.Facts, "Topics"); f.Value != wantTopics || f.Link != "/c/prod/t/__consumer_offsets" {
		t.Errorf("topics: %+v", f)
	}
	if f := fact(t, d.Facts, "What to look at"); !strings.Contains(f.Value, "Leaderless partitions wait for a replica") {
		t.Errorf("remedy: %+v", f)
	}

	// The transactions too, when their topic stops, and the consumers when it only refuses writes.
	bodies["/clusters/prod/topics"] = cannedTopics(cannedTopic("__consumer_offsets", 0, 3, 20, 10), cannedTopic("__transaction_state", 4, 0, 4, 10, 11))
	d = diagnoseCanned(t, "", bodies, brokerTen())
	if !strings.HasSuffix(d.Summary, " Consumers cannot commit offsets; transactions are blocked.") {
		t.Errorf("summary %q", d.Summary)
	}
	if f := fact(t, d.Facts, "Topics"); f.Value != "__transaction_state (4 without leader, 4 under-replicated; transactions blocked), __consumer_offsets (3 below min ISR, 20 under-replicated; consumers cannot commit)" {
		t.Errorf("topics: %+v", f)
	}

	// An internal topic that is only under-replicated is not blocked, and is not told so.
	bodies["/clusters/prod/topics"] = cannedTopics(cannedTopic("__consumer_offsets", 0, 0, 12, 10), cannedTopic("orders", 0, 0, 3, 10))
	d = diagnoseCanned(t, "", bodies, brokerTen())
	if strings.Contains(d.Summary, "commit") || strings.Contains(fact(t, d.Facts, "Topics").Value, "cannot") {
		t.Errorf("an internal topic that still serves: %q %+v", d.Summary, fact(t, d.Facts, "Topics"))
	}

	// More than four topics: four are named, the others counted.
	var many []canned
	for i := 0; i < 7; i++ {
		many = append(many, cannedTopic(fmt.Sprintf("t%d", i), 0, 0, 10-i, 10))
	}
	bodies["/clusters/prod/topics"] = cannedTopics(many...)
	d = diagnoseCanned(t, "", bodies, brokerTen())
	if f := fact(t, d.Facts, "Topics"); f.Value != "t0 (10 under-replicated), t1 (9 under-replicated), t2 (8 under-replicated), t3 (7 under-replicated) and 3 more" {
		t.Errorf("topics: %+v", f)
	}
}

// The same case in French.
func TestLostBrokerOnCannedAnswersInFrench(t *testing.T) {
	bodies := map[string]any{
		"/clusters/prod/map": cannedMap(10, 11),
		"/clusters/prod/topics": cannedTopics(
			cannedTopic("__consumer_offsets", 2, 3, 20, 10, 11, 12),
			cannedTopic("__transaction_state", 0, 4, 20, 10),
			cannedTopic("orders", 0, 0, 12, 10, 20)),
	}
	d := diagnoseCanned(t, "fr", bodies, brokerTen())
	want := "Le broker 10 est perdu ; partitions touchées : 85. Sur la machine m1, rack r1, hors service depuis 12 min. " +
		"Partitions sans leader : 2, sous min.insync.replicas : 8 (écritures acks=all refusées). Les consommateurs ne peuvent plus valider leurs offsets ; transactions bloquées."
	if d.Summary != want {
		t.Errorf("summary %q, want %q", d.Summary, want)
	}
	if got, want := labelsOf(d.Facts), []string{"Machine", "Rack", "Depuis", "Sans leader", "Sous min.insync.replicas", "Sous-répliquées", "Topics", "Où regarder"}; !slices.Equal(got, want) {
		t.Errorf("facts %q, want %q", got, want)
	}
	if f := fact(t, d.Facts, "Machine"); f.Value != "m1, 2 brokers perdus sur 4 (10, 11)" {
		t.Errorf("host: %+v", f)
	}
	if f := fact(t, d.Facts, "Rack"); f.Value != "r1, 2 brokers perdus sur 8" {
		t.Errorf("rack: %+v", f)
	}
	if f := fact(t, d.Facts, "Depuis"); f.Value != "2026-10-26 11:48 UTC (il y a 12 min)" {
		t.Errorf("since: %+v", f)
	}
	wantTopics := "__consumer_offsets (2 sans leader, 3 sous min ISR, 20 sous-répliquées ; validation des offsets impossible), " +
		"__transaction_state (4 sous min ISR, 20 sous-répliquées ; transactions bloquées), orders (12 sous-répliquées)"
	if f := fact(t, d.Facts, "Topics"); f.Value != wantTopics {
		t.Errorf("topics: %+v", f)
	}
	if f := fact(t, d.Facts, "Où regarder"); !strings.Contains(f.Value, "une élection non propre, dernier recours, perd des messages") || !strings.Contains(f.Value, "(Réassignations)") {
		t.Errorf("remedy: %+v", f)
	}
}

// When the other brokers of the host are lost too, the summary says the host is
// lost; when those of the rack are, the rack; a cluster of one rack has no rack
// lost.
func TestLostBrokerWithItsNeighbours(t *testing.T) {
	topics := cannedTopics(cannedTopic("orders", 0, 0, 12, 10))
	for _, tc := range []struct {
		name    string
		lost    []int
		fr      bool
		whole   string // the sentence that says what is lost whole
		host    string // the fact of the host
		missing string // a sentence that must not be there
	}{
		{"host", []int{10, 11, 12, 13}, false, "Host m1 is lost as a whole (4 brokers).", "m1, all 4 brokers lost (10, 11, 12, 13)", "Rack r1 is lost"},
		{"host in French", []int{10, 11, 12, 13}, true, "La machine m1 est perdue en entier (4 brokers).", "m1, les 4 brokers sont tous perdus (10, 11, 12, 13)", "Le rack r1 est perdu"},
		{"rack", []int{10, 11, 12, 13, 20, 21, 22, 23}, false, "Rack r1 is lost as a whole (8 brokers).", "m1, all 4 brokers lost (10, 11, 12, 13)", "Host m1 is lost"},
		{"rack in French", []int{10, 11, 12, 13, 20, 21, 22, 23}, true, "Le rack r1 est perdu en entier (8 brokers).", "m1, les 4 brokers sont tous perdus (10, 11, 12, 13)", "La machine m1 est perdue"},
		{"half the host", []int{10, 11}, false, "", "m1, 2 of 4 brokers lost (10, 11)", "lost as a whole"},
	} {
		lang := ""
		if tc.fr {
			lang = "fr"
		}
		d := diagnoseCanned(t, lang, map[string]any{"/clusters/prod/map": cannedMap(tc.lost...), "/clusters/prod/topics": topics}, brokerTen())
		if tc.whole != "" && !strings.Contains(d.Summary, " "+tc.whole+" ") {
			t.Errorf("%s: the summary does not say %q: %q", tc.name, tc.whole, d.Summary)
		}
		if strings.Contains(d.Summary, tc.missing) {
			t.Errorf("%s: the summary says %q: %q", tc.name, tc.missing, d.Summary)
		}
		label := "Host"
		if tc.fr {
			label = "Machine"
		}
		if f := fact(t, d.Facts, label); f.Value != tc.host {
			t.Errorf("%s: host %q, want %q", tc.name, f.Value, tc.host)
		}
	}

	// One rack in all: it is not a rack lost, whatever it holds.
	one := canned{"racks": []any{canned{"name": "r1", "machines": []any{
		canned{"name": "m1", "brokers": cannedBrokers(true, 10, 11)}, canned{"name": "m2", "brokers": cannedBrokers(true, 20, 21)}}}}}
	d := diagnoseCanned(t, "", map[string]any{"/clusters/prod/map": one, "/clusters/prod/topics": topics}, brokerTen())
	if strings.Contains(d.Summary, "Rack") || !strings.Contains(d.Summary, "Host m1 is lost as a whole (2 brokers).") {
		t.Errorf("one rack: %q", d.Summary)
	}
}

// A rack lost: the rack, its hosts, its brokers; no host to link to.
func TestLostRackDiagnosis(t *testing.T) {
	all := []int{10, 11, 12, 13, 20, 21, 22, 23}
	ids := make([]int32, len(all))
	for i, id := range all {
		ids[i] = int32(id)
	}
	iss := diag.Issue{ID: "rack_lost:r1", Kind: diag.KindRackLost, Severity: diag.Severe, Subject: "r1", Total: 2, Focus: diag.Focus{Rack: "r1", Brokers: ids},
		Counts: diag.Counts{Brokers: 8, Partitions: 300, UnderMinISR: 20, UnderReplicated: 280}, Items: []diag.Item{{Name: "orders", Value: 200}, {Name: "payments", Value: 100}},
		Since: t0.Add(-3 * time.Minute).UnixMilli()}
	bodies := map[string]any{"/clusters/prod/map": cannedMap(all...), "/clusters/prod/topics": cannedTopics(cannedTopic("orders", 0, 20, 100, 10, 20), cannedTopic("payments", 0, 0, 100, 11))}
	d := diagnoseCanned(t, "", bodies, iss)
	want := "Rack r1 is lost; partitions affected: 300. 8 brokers on 2 hosts, down for 3 min. Partitions below min.insync.replicas: 20 (writes with acks=all are refused)."
	if d.Summary != want {
		t.Errorf("summary %q, want %q", d.Summary, want)
	}
	if got, want := labelsOf(d.Facts), []string{"Rack", "Since", "Below min.insync.replicas", "Under-replicated", "Topics", "What to look at"}; !slices.Equal(got, want) {
		t.Errorf("facts %q, want %q", got, want)
	}
	if f := fact(t, d.Facts, "Rack"); f.Value != "r1, all 8 brokers lost" || f.Link != "/c/prod/rack/r1" {
		t.Errorf("rack: %+v", f)
	}
	if f := fact(t, d.Facts, "What to look at"); !strings.HasPrefix(f.Value, "Check the rack") || !strings.Contains(f.Value, "reassign their partitions") {
		t.Errorf("remedy: %+v", f)
	}
	if got, want := linksOf(d.Links), []string{"Problem /c/prod?focus=rack_lost%3Ar1", "Rack r1 /c/prod/rack/r1", "Reassignments /c/prod/moves"}; !slices.Equal(got, want) {
		t.Errorf("links %q, want %q", got, want)
	}
	d = diagnoseCanned(t, "fr", bodies, iss)
	if !strings.HasPrefix(d.Summary, "Le rack r1 est perdu ; partitions touchées : 300. 8 brokers sur 2 machines, hors service depuis 3 min.") {
		t.Errorf("summary %q", d.Summary)
	}
}

// Without the API (the map and the topics unreadable), the diagnosis keeps what
// the problem itself says: the host it names, its counts, its topics.
func TestLostBrokerWithoutTheMapNorTheTopics(t *testing.T) {
	iss := brokerTen()
	iss.Items = []diag.Item{{Name: "orders", Value: 40}, {Name: "payments", Value: 1}}
	iss.Total = 2
	d := diagnoseCanned(t, "", map[string]any{}, iss)
	want := "Broker 10 is lost; partitions affected: 85. On host m1, down for 12 min. Partitions without a leader: 2, below min.insync.replicas: 8 (writes with acks=all are refused)."
	if d.Summary != want {
		t.Errorf("summary %q, want %q", d.Summary, want)
	}
	if got, want := labelsOf(d.Facts), []string{"Host", "Since", "Without leader", "Below min.insync.replicas", "Under-replicated", "Topics", "What to look at"}; !slices.Equal(got, want) {
		t.Errorf("facts %q, want %q", got, want)
	}
	if f := fact(t, d.Facts, "Host"); f.Value != "m1" {
		t.Errorf("host: %+v", f)
	}
	if f := fact(t, d.Facts, "Topics"); f.Value != "orders (40 partitions), payments (1 partition)" {
		t.Errorf("topics: %+v", f)
	}

	// Nothing at all is known of the loss: only the broker is told, and no figure is made up.
	d = diagnoseCanned(t, "", map[string]any{}, diag.Issue{ID: "broker_lost:7", Kind: diag.KindBrokerLost, Subject: "7"})
	if d.Summary != "Broker 7 is lost; partitions affected: 0. No partition is stopped or under-replicated yet." {
		t.Errorf("summary %q", d.Summary)
	}
	if got, want := labelsOf(d.Facts), []string{"What to look at"}; !slices.Equal(got, want) {
		t.Errorf("facts %q, want %q", got, want)
	}
}

// Long names must not push the summary past what an alert keeps: the sentences
// that matter least are left out whole, never cut in the middle of one.
func TestLostSummaryFitsWhatAnAlertKeeps(t *testing.T) {
	topics := cannedTopics(cannedTopic("__consumer_offsets", 2, 3, 20, 10), cannedTopic("__transaction_state", 1, 1, 1, 10))
	for _, tc := range []struct {
		name                     string
		size                     int // characters of the names of the host and of the rack
		whole, where, felt, rest bool
	}{
		{"short names", 5, true, true, true, true},
		{"long names", 30, false, true, true, true},
		{"very long names", 70, false, false, true, true},
	} {
		host, rack := strings.Repeat("h", tc.size), strings.Repeat("r", tc.size)
		pair := func(name string, first int) canned {
			return canned{"name": name, "brokers": cannedBrokers(true, first, first+1)}
		}
		racks := canned{"racks": []any{
			canned{"name": rack, "machines": []any{pair(host, 10), pair("other", 20)}},
			canned{"name": "r2", "machines": []any{canned{"name": "m3", "brokers": cannedBrokers(false, 30, 31)}}}}}
		iss := brokerTen()
		iss.Focus.Machine = host
		d := diagnoseCanned(t, "", map[string]any{"/clusters/prod/map": racks, "/clusters/prod/topics": topics}, iss)
		t.Logf("%s, %d characters: %s", tc.name, utf8.RuneCountInString(d.Summary), d.Summary)
		for sentence, want := range map[string]bool{
			"Broker 10 is lost; partitions affected: 85.":               true,
			"Partitions without a leader: 2, below min.insync.replicas": tc.rest,
			"On host " + host:    tc.where,
			"is lost as a whole": tc.whole,
			"Consumers cannot commit offsets; transactions are blocked.": tc.felt,
		} {
			if strings.Contains(d.Summary, sentence) != want {
				t.Errorf("%s: %q should be there: %v, in %q", tc.name, sentence, want, d.Summary)
			}
		}
		if !strings.HasSuffix(d.Summary, ".") || utf8.RuneCountInString(d.Summary) > 300 {
			t.Errorf("%s: a summary of %d characters: %q", tc.name, utf8.RuneCountInString(d.Summary), d.Summary)
		}
	}
}

func TestOneBrokerLostIsSingularInFrench(t *testing.T) {
	d := &diagnosing{fr: true}
	if got := d.within("m1", 3, 1, nil); got != "m1, 1 broker perdu sur 3" {
		t.Fatalf("within = %q", got)
	}
	if got := d.within("m1", 3, 2, nil); got != "m1, 2 brokers perdus sur 3" {
		t.Fatalf("within = %q", got)
	}
}
