package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// The labels of the diagnosis in English: none may remain in French.
var englishLabels = []string{"Problem", "Group", "Groups", "State", "Lag", "Total lag", "Trend (6 h)", "Most behind", "Partitions without member",
	"What to look at", "Without leader", "Below min.insync.replicas", "Out of sync", "Under-replicated", "Readers", "Reason", "Reassignments", "Replays", "Host", "Since"}

// wordsOf cuts a text into words; englishWord are the small words of English
// that no French sentence has.
var (
	wordsOf     = regexp.MustCompile(`[\p{L}\p{N}_]+`)
	englishWord = map[string]bool{"the": true, "of": true, "and": true, "is": true, "are": true, "to": true, "with": true, "that": true, "its": true, "it": true,
		"by": true, "from": true, "no": true, "on": true, "in": true, "has": true, "have": true, "then": true, "or": true, "not": true}
)

// inFrench checks that a text is French: no English word, no formatting error.
func inFrench(t *testing.T, what, text string) {
	t.Helper()
	for _, w := range wordsOf.FindAllString(text, -1) {
		if englishWord[w] {
			t.Errorf("%s is not French (%q): %q", what, w, text)
		}
	}
	if strings.Contains(text, "%!") {
		t.Errorf("%s is badly formatted: %q", what, text)
	}
}

// diagnosisInFrench checks every string of a diagnosis.
func diagnosisInFrench(t *testing.T, name string, d store.Diagnosis) {
	t.Helper()
	inFrench(t, name+" summary", d.Summary)
	for _, f := range d.Facts {
		for _, en := range englishLabels {
			if f.Label == en {
				t.Errorf("%s: label %q is English", name, f.Label)
			}
		}
		inFrench(t, name+" "+f.Label, f.Value)
	}
	for _, l := range d.Links {
		for _, en := range englishLabels {
			if l.Label == en {
				t.Errorf("%s: link %q is English", name, l.Label)
			}
		}
	}
}

func TestFrenchFigures(t *testing.T) {
	for _, tc := range []struct {
		n    int64
		want string
	}{{0, "0"}, {7, "7"}, {999, "999"}, {1000, "1 000"}, {59077, "59 077"}, {12345678, "12 345 678"}, {-1500, "-1 500"}} {
		if got := frInt(tc.n); got != tc.want {
			t.Errorf("frInt(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
	if got := frInt(int32(1234)); got != "1 234" {
		t.Errorf("frInt(int32) = %q", got)
	}
	for f, want := range map[float64]string{0: "0,0", 29.8: "29,8", 1234.56: "1 234,6", -3.25: "-3,2"} {
		if got := frDec(f); got != want {
			t.Errorf("frDec(%v) = %q, want %q", f, got, want)
		}
	}
	if frPlural(0, "membre", "membres") != "membre" || frPlural(1, "membre", "membres") != "membre" || frPlural(2, "membre", "membres") != "membres" {
		t.Error("French plural: 0 and 1 are singular")
	}
	if got := durationDays(2*86400+4*3600, "j"); got != "2 j 4 h" {
		t.Errorf("duration in days: %q", got)
	}
	if got := duration(2*86400 + 4*3600); got != "2 d 4 h" {
		t.Errorf("duration in English: %q", got)
	}
	if got := lowerFirst("État Stable"); got != "état Stable" {
		t.Errorf("lowerFirst: %q", got)
	}
}

// The diagnosis of an alert is in the language of the comment: its summary, its
// labels and its values, whatever the kind of problem, the figures as the French
// interface writes them.
func TestAlertDiagnosisFrench(t *testing.T) {
	b := demoProblems(t)
	ctx := context.Background()
	dg := b.cat.AlertDiagnoser(b.clk.Now).In("fr")
	diagnose := func(iss diag.Issue) store.Diagnosis {
		t.Helper()
		d, err := dg.Diagnose(ctx, "prod", iss)
		if err != nil {
			t.Fatal(err)
		}
		diagnosisInFrench(t, iss.ID, d)
		return d
	}

	// A group stopped with a lag.
	iss := b.issue("stopped_with_lag")
	d := diagnose(iss)
	lag := frInt(iss.Counts.Lag)
	if want := fmt.Sprintf("Le consumer group reporting-batch est arrêté avec %s messages en attente. Aucun membre n’est connecté et %s messages attendent : rien ne lit, le retard ne peut que croître.", lag, lag); d.Summary != want {
		t.Errorf("summary %q, want %q", d.Summary, want)
	}
	if f := fact(t, d.Facts, "Groupe"); f.Value != "reporting-batch" || f.Link != "/c/prod/g/reporting-batch" {
		t.Errorf("group: %+v", f)
	}
	if f := fact(t, d.Facts, "État"); f.Value != "Vide, 0 membre" {
		t.Errorf("state: %+v", f)
	}
	if f := fact(t, d.Facts, "Retard"); f.Value != lag+" messages" || !strings.Contains(f.Value, " ") {
		t.Errorf("lag: %+v, want %s messages with a narrow no-break space", f, lag)
	}
	if f := fact(t, d.Facts, "Tendance (6 h)"); !strings.HasPrefix(f.Value, "croissante") {
		t.Errorf("trend: %+v", f)
	}
	if f := fact(t, d.Facts, "Où regarder"); !strings.HasPrefix(f.Value, "Relancer les consommateurs.") {
		t.Errorf("remedy: %+v", f)
	}
	if len(d.Links) != 2 || d.Links[0].Label != "Problème" || d.Links[1].Label != "Groupe" {
		t.Errorf("links: %+v", d.Links)
	}

	// A lag that grows: the topic most behind, the delay in French.
	iss = b.issue("growing_lag")
	d = diagnose(iss)
	if want := "Le consumer group clickstream-agg prend de plus en plus de retard : " + frInt(iss.Counts.Lag) + " messages en attente. Sur clickstream, "; !strings.HasPrefix(d.Summary, want) || !strings.Contains(d.Summary, " msg/s produits et ") {
		t.Errorf("summary %q, want it to start with %q", d.Summary, want)
	}
	if f := fact(t, d.Facts, "État"); f.Value != "Stable, 1 membre" {
		t.Errorf("state: %+v", f)
	}
	if f := fact(t, d.Facts, "Le plus en retard"); !strings.HasPrefix(f.Value, "clickstream : ") || !strings.Contains(f.Value, " messages, ") || !strings.HasSuffix(f.Value, " de retard") ||
		f.Link != "/c/prod/g/clickstream-agg/t/clickstream" {
		t.Errorf("most behind: %+v", f)
	}
	// One member: its machine is named, as on the screens, and no consumer is to be added.
	if f := fact(t, d.Facts, "Où regarder"); !strings.HasPrefix(f.Value, "Regarder la machine ") || strings.Contains(f.Value, "consommateurs") {
		t.Errorf("remedy: %+v", f)
	}

	// A topic: the problem, its partitions, its cause.
	iss = b.issue("under_min_isr")
	d = diagnose(iss)
	if want := "Partitions sous min.insync.replicas : 3 (topic payments.audit). Son facteur de réplication (1) est inférieur à min.insync.replicas (2)"; !strings.HasPrefix(d.Summary, want) {
		t.Errorf("summary %q, want it to start with %q", d.Summary, want)
	}
	if f := fact(t, d.Facts, "Partitions"); f.Value != "3, réplication 1, min.insync.replicas 2" {
		t.Errorf("partitions: %+v", f)
	}
	if f := fact(t, d.Facts, "Sous min.insync.replicas"); f.Value != "3" {
		t.Errorf("below min ISR: %+v", f)
	}
	if f := fact(t, d.Facts, "Où regarder"); !strings.Contains(f.Value, "action Facteur de réplication") {
		t.Errorf("remedy: %+v", f)
	}
	// Several topics: the tool spoke of the first one, and the summary says which.
	several := iss
	several.Total, several.Items = 2, []diag.Item{{Name: "payments.audit", Value: 3}, {Name: "orders", Value: 1}}
	d = diagnose(several)
	if want := "Partitions sous min.insync.replicas : 3 (2 topics). Le pire, payments.audit : son facteur de réplication (1)"; !strings.HasPrefix(d.Summary, want) {
		t.Errorf("several topics: %q, want it to start with %q", d.Summary, want)
	}
	if f := fact(t, d.Facts, "Topics"); !strings.HasPrefix(f.Value, "2, les plus touchés d’abord : payments.audit (3), orders (1)") {
		t.Errorf("topics: %+v", f)
	}
	if d = diagnose(b.issue("exposed_machine")); d.Summary != "Le topic hot-events serait arrêté par la perte d’une machine. La perte d’une machine laisserait certaines partitions avec moins de 2 réplicas : elles n’accepteraient plus d’écriture." {
		t.Errorf("exposed machine: %q", d.Summary)
	}
	if d = diagnose(b.issue("no_reader")); d.Summary != "3 topics contiennent des données qu’aucun consumer group ne lit." {
		t.Errorf("no reader: %q", d.Summary)
	}

	// Whatever the problem of the cluster.
	var is struct {
		Items []diag.Issue `json:"items"`
	}
	b.apiGet("/clusters/prod/issues", &is)
	for _, iss := range is.Items {
		if d := diagnose(iss); len(d.Facts) == 0 {
			t.Errorf("%s: no figure", iss.ID)
		}
	}
}

// The problems that no diagnostic tool covers are worded in French from the
// problem itself, with the numbers as the French interface writes them.
func TestAlertDiagnosisFrenchFromTheProblem(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: small\n")
	dg := b.cat.AlertDiagnoser(b.clk.Now).In("fr")
	ctx := context.Background()
	for _, tc := range []struct {
		name    string
		iss     diag.Issue
		summary string
		facts   map[string]string
	}{
		{"broker", diag.Issue{ID: "broker_lost:4", Kind: diag.KindBrokerLost, Subject: "4", Total: 2, Counts: diag.Counts{Partitions: 12345, Offline: 2, UnderReplicated: 12343},
			Focus: diag.Focus{Machine: "kafka-b"}, Items: []diag.Item{{Name: "orders", Value: 12000}, {Name: "billing", Value: 345}}},
			// The map of this bench has no reading yet: the host is the one the problem names.
			"Le broker 4 est perdu ; partitions touchées : 12 345. Sur la machine kafka-b. Partitions sans leader : 2.",
			map[string]string{"Machine": "kafka-b", "Sans leader": "2", "Sous-répliquées": "12 343", "Topics": "orders (12 000 partitions), billing (345 partitions)"}},
		{"rack", diag.Issue{ID: "rack_lost:r1", Kind: diag.KindRackLost, Subject: "r1", Total: 5, Counts: diag.Counts{Brokers: 4, Partitions: 80, UnderMinISR: 3},
			Items: []diag.Item{{Name: "a", Value: 40}, {Name: "b", Value: 20}, {Name: "c", Value: 10}, {Name: "d", Value: 5}, {Name: "e", Value: 5}}},
			"Le rack r1 est perdu ; partitions touchées : 80. Partitions sous min.insync.replicas : 3 (écritures acks=all refusées).",
			map[string]string{"Rack": "r1, les 4 brokers sont tous perdus", "Sous min.insync.replicas": "3", "Topics": "a (40 partitions), b (20 partitions), c (10 partitions), d (5 partitions) et 1 autre"}},
		{"machine", diag.Issue{ID: "machine_lost:kafka-b", Kind: diag.KindMachineLost, Subject: "kafka-b", Total: 1, Counts: diag.Counts{Brokers: 3, Partitions: 1, UnderMinISR: 1},
			Items: []diag.Item{{Name: "orders", Value: 1}}},
			"La machine kafka-b est perdue ; partitions touchées : 1. Partitions sous min.insync.replicas : 1 (écritures acks=all refusées).",
			map[string]string{"Machine": "kafka-b, les 3 brokers sont tous perdus", "Sous min.insync.replicas": "1", "Topics": "orders (1 partition)"}},
		{"late replicas", diag.Issue{ID: "replicas_out_of_isr:2", Kind: diag.KindOutOfISR, Subject: "2", Total: 1, Counts: diag.Counts{Partitions: 5, UnderReplicated: 5},
			Focus: diag.Focus{Brokers: []int32{2}}, Items: []diag.Item{{Name: "orders", Value: 5}}},
			"Partitions avec un réplica hors ISR : 5 (topic orders).",
			map[string]string{"Brokers": "2", "Sous-répliquées": "5"}},
		{"reassignment", diag.Issue{ID: "reassignment", Kind: diag.KindReassignment, Total: 3, Counts: diag.Counts{Partitions: 9}, Items: []diag.Item{{Name: "a", Value: 4}, {Name: "b", Value: 3}, {Name: "c", Value: 2}}},
			"Une réassignation est en cours ; partitions en mouvement : 9 (3 topics).", map[string]string{"Partitions": "9", "Topics": "a (4), b (3), c (2)"}},
		{"disk", diag.Issue{ID: "disk_full", Kind: diag.KindDiskFull, Total: 2, Items: []diag.Item{{Name: "3", Value: 97}, {Name: "7", Value: 88}}},
			"2 disques sont presque pleins.",
			map[string]string{"Broker 3": "97 % occupé", "Broker 7": "88 % occupé"}},
		{"disk of one", diag.Issue{ID: "disk_full", Kind: diag.KindDiskFull, Total: 1, Items: []diag.Item{{Name: "3", Value: 97}}},
			"Le disque du broker 3 est presque plein.", map[string]string{"Broker 3": "97 % occupé"}},
		{"imbalance", diag.Issue{ID: "disk_imbalance", Kind: diag.KindDiskImbalance, Total: 1, Items: []diag.Item{{Name: "1", Value: 90}, {Name: "2", Value: 40}}},
			"Les disques des brokers sont très inégalement remplis.", map[string]string{"Broker 1": "90 % occupé"}},
		{"collection", diag.Issue{ID: "collection_failed", Kind: diag.KindCollectionFailed, Subject: "all brokers down"},
			"Koncierge ne peut pas lire le cluster.", map[string]string{"Raison": "all brokers down"}},
		{"partial", diag.Issue{ID: "collection_partial", Kind: diag.KindCollectionPartial, Subject: "timeout"},
			"Une partie du cluster n’a pas pu être lue.", map[string]string{"Raison": "timeout"}},
		{"storage", diag.Issue{ID: "storage_failed", Kind: diag.KindStorageFailed, Subject: "disk full"},
			"Koncierge ne peut pas écrire son historique.", map[string]string{"Raison": "disk full"}},
		{"paused", diag.Issue{ID: "move_paused", Kind: diag.KindMovePaused, Subject: "broker_lost"},
			"Une réassignation est en pause.", map[string]string{"Raison": "broker_lost"}},
		{"paused by a refusal", diag.Issue{ID: "move_paused", Kind: diag.KindMovePaused, Subject: "kafka:INVALID_REPLICA_ASSIGNMENT"},
			"Une réassignation est en pause.", map[string]string{"Raison": "Kafka a refusé (INVALID_REPLICA_ASSIGNMENT)"}},
		{"group without position", diag.Issue{ID: "group_no_position", Kind: diag.KindGroupNoPosition, Total: 1, Items: []diag.Item{{Name: "billing", Value: 1, Topics: topicsPtr("orders")}}},
			"Le consumer group billing a des membres affectés au topic orders, qui reçoit des messages, et n’a commité aucune position dessus. Redémarrez les consommateurs du consumer group : un client qui redémarre redemande le topic au broker. Un consommateur qui ne commite jamais par choix est signalé aussi.",
			map[string]string{"Groupe": "billing", "Topics sans position": "orders"}},
		{"replay paused", diag.Issue{ID: "replay_paused", Kind: diag.KindReplayPaused, Subject: "operator"},
			"Un rejeu de messages est en pause.", map[string]string{"Raison": "operator"}},
		{"reading incomplete", diag.Issue{ID: "reading_incomplete", Kind: diag.KindReadingIncomplete, Reading: &diag.ReadingInfo{Topics: 4, Partitions: 16000, Broker: i32(2)}},
			"La lecture du cluster est incomplète : il manque 16\u202f000 partitions de 4 topics, que le broker 2 connaît encore. Les actions calculées sur tout le cluster sont refusées.",
			map[string]string{"Topics manquants": "4", "Partitions manquantes": "16\u202f000", "Broker qui les connaît": "2"}},
		{"reading in doubt", diag.Issue{ID: "reading_incomplete", Kind: diag.KindReadingIncomplete, Reading: &diag.ReadingInfo{Topics: 1, Partitions: 1}},
			"La lecture du cluster est incomplète : il manque 1 partition de 1 topic, et aucun autre broker n’a pu dire ce que le cluster contient. Les actions calculées sur tout le cluster sont refusées.",
			map[string]string{"Topics manquants": "1", "Partitions manquantes": "1"}},
		{"first reading unconfirmed", diag.Issue{ID: "reading_incomplete", Kind: diag.KindReadingIncomplete, Reading: &diag.ReadingInfo{}},
			"La lecture du cluster n’a pu être confirmée par aucun autre broker. Les actions calculées sur tout le cluster sont refusées.", map[string]string{}},
		{"exposed", diag.Issue{ID: "exposed_rack", Kind: diag.KindExposedRack, Total: 1, Items: []diag.Item{{Name: "ghost", Value: 1}}},
			"Le topic ghost serait arrêté par la perte d’un rack.", map[string]string{}},
		{"exposed several", diag.Issue{ID: "exposed_broker", Kind: diag.KindExposedBroker, Total: 3, Items: []diag.Item{{Name: "a"}, {Name: "b"}, {Name: "c"}}},
			"3 topics seraient arrêtés par la perte d’un broker.", map[string]string{}},
		{"retention", diag.Issue{ID: "retention_risk", Kind: diag.KindRetentionRisk, Total: 2, Counts: diag.Counts{Lag: 4200}, Items: []diag.Item{{Name: "ghost", Value: 3000, Overrun: 2}, {Name: "spook", Value: 1200, Overrun: 1}}},
			"2 consumer groups sont rattrapés par la rétention : des messages non lus sont en train d’être supprimés.",
			map[string]string{"Groupes": "ghost, spook", "Retard total": "4 200"}},
		{"retention near", diag.Issue{ID: "retention_risk", Kind: diag.KindRetentionRisk, Total: 2, Counts: diag.Counts{Lag: 4200}, Items: []diag.Item{{Name: "ghost", Value: 3000}, {Name: "spook", Value: 1200}}},
			"2 consumer groups sont menacés par la rétention : des messages non lus approchent de leur suppression, ou sont déjà supprimés.",
			map[string]string{"Groupes": "ghost, spook", "Retard total": "4 200"}},
		{"retention, one of the two caught", diag.Issue{ID: "retention_risk", Kind: diag.KindRetentionRisk, Total: 2, Counts: diag.Counts{Lag: 4200}, Items: []diag.Item{{Name: "ghost", Value: 3000, Overrun: 2}, {Name: "spook", Value: 1200}}},
			"2 consumer groups sont menacés par la rétention : des messages non lus approchent de leur suppression, ou sont déjà supprimés.",
			map[string]string{"Groupes": "ghost, spook", "Retard total": "4 200"}},
		// The group has left since the problem was read: the problem's own figures.
		{"group gone", diag.Issue{ID: "stopped_with_lag", Kind: diag.KindStoppedWithLag, Total: 1, Counts: diag.Counts{Lag: 12}, Items: []diag.Item{{Name: "ghost", Value: 12}}},
			"Le consumer group ghost est arrêté avec 12 messages en attente.", map[string]string{"Groupes": "ghost", "Retard total": "12"}},
		{"growing several gone", diag.Issue{ID: "growing_lag", Kind: diag.KindGrowingLag, Total: 10, Counts: diag.Counts{Lag: 123456}, Items: []diag.Item{{Name: "a"}, {Name: "b"}}},
			"10 consumer groups prennent de plus en plus de retard : 123 456 messages en attente.", map[string]string{"Groupes": "a, b et 8 autres", "Retard total": "123 456"}},
		{"late several gone", diag.Issue{ID: "group_late", Kind: diag.KindGroupLate, Total: 2, Counts: diag.Counts{Lag: 4200}, Items: []diag.Item{{Name: "ghost"}, {Name: "spook"}}},
			"2 consumer groups sont en retard : le plus ancien message non lu a plus de 5 minutes ; messages en attente : 4 200.", map[string]string{"Groupes": "ghost, spook", "Retard total": "4 200"}},
	} {
		d, err := dg.Diagnose(ctx, "prod", tc.iss)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if d.Summary != tc.summary {
			t.Errorf("%s: summary %q, want %q", tc.name, d.Summary, tc.summary)
		}
		diagnosisInFrench(t, tc.name, d)
		got := map[string]string{}
		for _, f := range d.Facts {
			got[f.Label] = f.Value
		}
		for label, want := range tc.facts {
			if got[label] != want {
				t.Errorf("%s: %s = %q, want %q (all: %v)", tc.name, label, got[label], want, got)
			}
		}
		if len(d.Links) == 0 || d.Links[0].Label != "Problème" || !strings.HasPrefix(d.Links[0].Path, "/c/prod?focus=") {
			t.Errorf("%s: links %+v", tc.name, d.Links)
		}
	}
	// A kind that nothing words is told by its code, in both languages.
	if d, _ := dg.Diagnose(ctx, "prod", diag.Issue{ID: "x", Kind: "weird_kind"}); d.Summary != "weird kind." {
		t.Errorf("unknown kind: %q", d.Summary)
	}
}

// The tools of the panel and of the MCP server speak English; only a call that
// asks for French (the diagnosis of the alerts) gets the evidence and the remedy
// in French, for the same causes.
func TestDiagnoseToolsStayEnglish(t *testing.T) {
	b := demoProblems(t)
	ctx := context.Background()
	call := func(lang string) map[string]any {
		out, err := b.cat.Run(ctx, Env{User: operator, Now: b.clk.Now(), Loc: time.UTC, Lang: lang}, "diagnose_group", json.RawMessage(`{"group":"reporting-batch"}`))
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	first := func(m map[string]any) map[string]any { return m["causes"].([]any)[0].(map[string]any) }
	en, none, fr := first(b.run("diagnose_group", `{"group":"reporting-batch"}`)), first(call("")), first(call("fr"))
	for _, c := range []map[string]any{en, none} {
		if c["cause"] != "stopped" || !strings.HasPrefix(c["evidence"].(string), "No member is connected and ") || !strings.HasPrefix(c["remedy"].(string), "Start the consumers again.") {
			t.Errorf("the tool must answer in English: %v", c)
		}
	}
	if fr["cause"] != "stopped" || fr["plan_tool"] != "plan_offsets_reset" || !strings.HasPrefix(fr["evidence"].(string), "Aucun membre n’est connecté et ") || !strings.HasPrefix(fr["remedy"].(string), "Relancer les consommateurs.") {
		t.Errorf("French: %v", fr)
	}
	// The diagnoser that is not told a language, or an unknown one, speaks English.
	for _, lang := range []string{"", "en", "de"} {
		d, err := b.cat.AlertDiagnoser(b.clk.Now).In(lang).Diagnose(ctx, "prod", b.issue("stopped_with_lag"))
		if err != nil || !strings.HasPrefix(d.Summary, "Group reporting-batch stopped with ") {
			t.Errorf("language %q: %q %v", lang, d.Summary, err)
		}
	}
}

// Every cause of the diagnostic tools has its evidence and its remedy in French,
// with the same code, in the same order, as in English.
func TestDiagnoseCausesInFrench(t *testing.T) {
	end := t0.UnixMilli()
	e := t0.Unix()
	series := map[string]any{"points": []any{
		map[string]any{"T": e - 21600, "V": 100000}, map[string]any{"T": e - 3600, "V": 100000}, map[string]any{"T": e, "V": 90000}}}
	group := func(state string, members int, lag int64, total int) map[string]any {
		return map[string]any{"at": end, "summary": map[string]any{"state": state, "members": members, "lag": lag}, "positions_total": total,
			"positions": []any{
				map[string]any{"topic": "a", "partition": 0, "lag": 60000, "member": "m1"},
				map[string]any{"topic": "a", "partition": 1, "lag": 300},
				map[string]any{"topic": "b", "partition": 1, "lag": 100, "member": "m1"},
			},
			"readings": []any{
				map[string]any{"topic": "a", "rate": 10, "lag": 89900, "delay": 200000, "growing": true,
					// What the page serves for it: the diagnosis says that catch-up, it makes none of its own.
					"catchup": map[string]any{"state": "never", "topic": "a", "read": 10.0, "produced": 50.0}},
				map[string]any{"topic": "b", "lag": 100, "lost": true},
				map[string]any{"topic": "c", "lag": 50, "retention_risk": true},
			}}
	}
	base := func(g map[string]any) map[string]any {
		return map[string]any{"/clusters/c/groups/g": g, "/clusters/c/issues": map[string]any{"items": []any{}}, "/clusters/c/series": series,
			"/clusters/c/topics/a": map[string]any{"summary": map[string]any{"partitions": 12, "rate": 50}}}
	}
	part := func(leader int32, replicas, isr []int32, adding ...int32) map[string]any {
		return map[string]any{"id": 0, "leader": leader, "replicas": replicas, "isr": isr, "adding": adding}
	}
	three := []int32{1, 2, 3}
	// topic is a topic of the cluster c, whose brokers 1 to 3 are on one machine
	// (crowded) or on a machine each.
	topic := func(replication int, parts []any, readers []any, crowded bool) map[string]any {
		on := func(name string, ids ...int) any {
			var bs []any
			for _, id := range ids {
				bs = append(bs, map[string]any{"id": id})
			}
			return map[string]any{"name": name, "brokers": bs}
		}
		machines := []any{on("m1", 1), on("m2", 2), on("m3", 3), on("m4", 4)}
		if crowded {
			machines = []any{on("m1", 1, 2, 3), on("m2", 4)}
		}
		return map[string]any{
			"/clusters/c/topics/t":        map[string]any{"at": end, "summary": map[string]any{"partitions": len(parts), "replication": replication, "min_isr": 2}, "partitions": parts},
			"/clusters/c/topics/t/groups": map[string]any{"items": readers},
			"/clusters/c/issues":          map[string]any{"items": []any{}},
			"/clusters/c/map":             map[string]any{"racks": []any{map[string]any{"name": "r1", "machines": machines}}},
		}
	}
	stable := []any{part(1, three, three), part(2, three, three), part(3, three, three)}
	late := []any{map[string]any{"group": "g1", "members": 0, "lag": 500}, map[string]any{"group": "g2", "members": 2, "lag": 100, "growing": true}}
	for _, tc := range []struct {
		name, tool, args string
		bodies           map[string]any
		want             []string
	}{
		{"group, a page of the positions", "diagnose_group", `{"cluster":"c","group":"g"}`, base(group("PreparingRebalance", 2, 90000, 36000)),
			[]string{"rebalancing", "partitions_without_member", "one_partition_behind", "messages_lost", "retention_risk", "slower_than_producers", "catching_up"}},
		{"group, all the positions", "diagnose_group", `{"cluster":"c","group":"g"}`, base(group("Stable", 2, 90000, 3)),
			[]string{"partitions_without_member"}},
		{"group stopped", "diagnose_group", `{"cluster":"c","group":"g"}`, base(group("Empty", 0, 90000, 3)), []string{"stopped"}},
		{"group fine", "diagnose_group", `{"cluster":"c","group":"g"}`, map[string]any{
			"/clusters/c/groups/g": map[string]any{"at": end, "summary": map[string]any{"state": "Stable", "members": 1, "lag": 0}}, "/clusters/c/issues": map[string]any{"items": []any{}}},
			[]string{"nothing_abnormal"}},
		{"topic in trouble", "diagnose_topic", `{"cluster":"c","topic":"t"}`, topic(3, []any{
			part(-1, three, nil), part(1, three, []int32{1}), part(1, three, []int32{1, 2}), part(1, three, three), part(1, three, three), part(1, three, three),
			part(1, three, three), part(1, three, three, 4)}, late, true),
			[]string{"partitions_offline", "under_min_isr", "replicas_out_of_sync", "exposed_machine", "leaders_unbalanced", "reader_late", "moving"}},
		{"topic of one copy", "diagnose_topic", `{"cluster":"c","topic":"t"}`, topic(1, []any{part(1, []int32{1}, []int32{1}), part(2, []int32{2}, []int32{2})}, nil, false),
			[]string{"under_min_isr", "single_copy", "no_reader"}},
		{"topic with its leaders elsewhere", "diagnose_topic", `{"cluster":"c","topic":"t"}`, topic(3, []any{
			part(2, three, three), part(2, three, three), part(1, three, three), part(1, three, three), part(1, three, three)},
			[]any{map[string]any{"group": "g1", "members": 1, "lag": 0}}, false),
			[]string{"leaders_not_preferred"}},
		{"topic fine", "diagnose_topic", `{"cluster":"c","topic":"t"}`, topic(3, stable, []any{map[string]any{"group": "g1", "members": 1, "lag": 0}}, false),
			[]string{"nothing_abnormal"}},
	} {
		run := func(lang string) []map[string]any {
			out, err := New(&fakeAPI{bodies: tc.bodies}).Run(context.Background(), Env{Now: t0, Lang: lang}, tc.tool, json.RawMessage(tc.args))
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			var m struct {
				Causes []map[string]any `json:"causes"`
			}
			if err := json.Unmarshal(out, &m); err != nil {
				t.Fatal(err)
			}
			return m.Causes
		}
		en, fr := run(""), run("fr")
		if len(en) != len(fr) {
			t.Fatalf("%s: %d causes in English, %d in French", tc.name, len(en), len(fr))
		}
		seen := map[string]bool{}
		for i := range en {
			code := en[i]["cause"].(string)
			seen[code] = true
			if fr[i]["cause"] != code || fr[i]["plan_tool"] != en[i]["plan_tool"] {
				t.Errorf("%s: cause %d is %v in French, %s in English", tc.name, i, fr[i]["cause"], code)
			}
			for _, k := range []string{"evidence", "remedy"} {
				if fr[i][k] == en[i][k] {
					t.Errorf("%s: %s of %s is not translated: %q", tc.name, k, code, fr[i][k])
				}
				inFrench(t, tc.name+" "+code+" "+k, fr[i][k].(string))
			}
		}
		for _, code := range tc.want {
			if !seen[code] {
				t.Errorf("%s: no cause %s among %v", tc.name, code, seen)
			}
		}
	}
}
