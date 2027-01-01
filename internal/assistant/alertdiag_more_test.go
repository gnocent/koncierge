package assistant

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
)

// kindsOfTheAlerts reads the kinds that the screen of the alerts names, from its translations.
func kindsOfTheAlerts(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("../../web/src/lib/i18n/alerts.ts")
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, m := range regexp.MustCompile(`(?m)^\s*'alerts\.kind\.([a-z_0-9]+)':`).FindAllStringSubmatch(string(b), -1) {
		if !strings.Contains(string(b[:strings.Index(string(b), "export const en")]), m[0]) {
			continue
		}
		kinds = append(kinds, m[1])
	}
	if len(kinds) < 50 {
		t.Fatalf("%d kinds read: the reading of the translations is broken", len(kinds))
	}
	return kinds
}

// No kind of problem is worded by its own name ("brokers versions mixed").
func TestEveryKindHasItsSentence(t *testing.T) {
	b := demoProblems(t)
	ctx := context.Background()
	for _, kind := range kindsOfTheAlerts(t) {
		for _, n := range []int{1, 2} {
			iss := diag.Issue{ID: kind, Kind: kind, Total: n, Counts: diag.Counts{Partitions: n, Brokers: n}}
			if kind != diag.KindRegistryUnreachable {
				for i := 0; i < n; i++ {
					iss.Items = append(iss.Items, diag.Item{Name: []string{"alpha", "beta"}[i], Value: 3})
				}
			}
			for _, lang := range []string{"en", "fr"} {
				d, err := b.cat.AlertDiagnoser(b.clk.Now).In(lang).Diagnose(ctx, "prod", iss)
				if err != nil {
					t.Fatal(err)
				}
				if bare := strings.ReplaceAll(kind, "_", " ") + "."; strings.HasPrefix(d.Summary, bare) {
					t.Errorf("%s (%d, %s): the sentence is the name of the kind: %q", kind, n, lang, d.Summary)
				}
			}
		}
	}
}

func items(names ...string) []diag.Item {
	var out []diag.Item
	for _, n := range names {
		out = append(out, diag.Item{Name: n})
	}
	return out
}

// The sentences of the problems that had none, one object or several, in both languages.
func TestMoreSentences(t *testing.T) {
	for _, tc := range []struct {
		iss    diag.Issue
		en, fr string
	}{
		{diag.Issue{Kind: diag.KindBrokersVersionsMixed, Total: 3}, "The 3 brokers do not all run the same version.", "Les 3 brokers ne tournent pas tous dans la même version."},
		{diag.Issue{Kind: diag.KindControllersActive, Total: 2}, "2 controllers active at once, instead of one.", "2 contrôleurs actifs en même temps, au lieu d’un seul."},
		{diag.Issue{Kind: diag.KindEagerRebalances, Total: 1, Items: items("orders")}, "Consumer group orders rebalances often, and its assignor stops every member at each rebalance.", "Le consumer group orders se rééquilibre souvent, et son assignor arrête tous les membres à chaque rééquilibrage."},
		{diag.Issue{Kind: diag.KindEagerRebalances, Total: 1200, Items: items("orders", "pay")}, "1200 consumer groups rebalance often, and their assignor stops every member at each rebalance.", "1\u202f200 consumer groups se rééquilibrent souvent, et leur assignor arrête tous les membres à chaque rééquilibrage."},
		{diag.Issue{Kind: diag.KindFutureTimestamp, Total: 1, Counts: diag.Counts{Partitions: 1}, Items: items("orders")}, "1 partition holds a message dated in the future (topic orders).", "1 partition contient un message daté dans le futur (topic orders)."},
		{diag.Issue{Kind: diag.KindFutureTimestamp, Total: 1, Counts: diag.Counts{Partitions: 4}, Items: items("orders")}, "4 partitions hold a message dated in the future (topic orders).", "4 partitions contiennent un message daté dans le futur (topic orders)."},
		{diag.Issue{Kind: diag.KindFutureTimestamp, Total: 2, Counts: diag.Counts{Partitions: 5}, Items: items("a", "b")}, "5 partitions hold a message dated in the future (2 topics).", "5 partitions contiennent un message daté dans le futur (2 topics)."},
		{diag.Issue{Kind: diag.KindGroupCoordinatorLost, Total: 1, Items: items("orders")}, "Consumer group orders has no reachable coordinator.", "Le consumer group orders n’a plus de coordinateur joignable."},
		{diag.Issue{Kind: diag.KindGroupCoordinatorLost, Total: 2, Items: items("a", "b")}, "2 consumer groups have no reachable coordinator.", "2 consumer groups n’ont plus de coordinateur joignable."},
		{diag.Issue{Kind: diag.KindGroupEmptied, Total: 1, Items: items("orders")}, "Consumer group orders was emptied of its members.", "Le consumer group orders s’est vidé de ses membres."},
		{diag.Issue{Kind: diag.KindGroupEmptied, Total: 2, Items: items("a", "b")}, "2 consumer groups were emptied of their members.", "2 consumer groups se sont vidés de leurs membres."},
		{diag.Issue{Kind: diag.KindLeadershipAway, Total: 1, Counts: diag.Counts{Partitions: 1}, Items: items("7")}, "1 leader is still held by a broker set aside.", "1 leader est encore tenu par un broker mis de côté."},
		{diag.Issue{Kind: diag.KindLeadershipAway, Total: 1, Counts: diag.Counts{Partitions: 12}, Items: items("7")}, "12 leaders are still held by brokers set aside.", "12 leaders sont encore tenus par des brokers mis de côté."},
		{diag.Issue{Kind: diag.KindLeadershipAway, Subject: "unknown"}, "Leaders still held by brokers set aside: count unknown.", "Leaders encore tenus par des brokers mis de côté : compte inconnu."},
		{diag.Issue{Kind: diag.KindLeadersNotPreferred, Counts: diag.Counts{Partitions: 1}}, "1 partition is led by another broker than its preferred one.", "1 partition est menée par un autre broker que son préféré."},
		{diag.Issue{Kind: diag.KindLeadersNotPreferred, Counts: diag.Counts{Partitions: 30}}, "30 partitions are led by another broker than their preferred one.", "30 partitions sont menées par un autre broker que leur préféré."},
		{diag.Issue{Kind: diag.KindMembersUnbalanced, Total: 1, Items: items("orders")}, "The members of consumer group orders share the partitions unevenly.", "Les membres du consumer group orders se partagent mal les partitions."},
		{diag.Issue{Kind: diag.KindMembersUnbalanced, Total: 3, Items: items("a", "b")}, "The members of 3 consumer groups share the partitions unevenly.", "Les membres de 3 consumer groups se partagent mal les partitions."},
		{diag.Issue{Kind: diag.KindRegistryUnreachable, Total: 1}, "The Schema Registry is unreachable.", "Le registre de schémas est injoignable."},
		{diag.Issue{Kind: diag.KindRegistryUnreachable, Total: 1, Subject: "503"}, "The Schema Registry answers but is unusable (HTTP 503).", "Le registre de schémas répond mais il est inutilisable (HTTP 503)."},
		{diag.Issue{Kind: diag.KindRegistryUnreachable, Total: 1, Subject: diag.RegistryNotStarted}, "The Schema Registry is not started: its client could not be built.", "Le registre de schémas n’est pas démarré : son client n’a pas pu être construit."},
		{diag.Issue{Kind: diag.KindStreamsNotCompacted, Total: 1, Items: items("app-store")}, "State topic app-store of a Streams application is never compacted.", "Le topic d’état app-store d’une application Streams n’est jamais compacté."},
		{diag.Issue{Kind: diag.KindStreamsNotCompacted, Total: 2, Items: items("a", "b")}, "2 state topics of Streams applications are never compacted.", "2 topics d’état d’applications Streams ne sont jamais compactés."},
		{diag.Issue{Kind: diag.KindStreamsNotPurged, Total: 1, Items: items("app-rep")}, "The start of repartition topic app-rep does not move while its end advances.", "Le début du topic de repartition app-rep ne bouge pas alors que sa fin avance."},
		{diag.Issue{Kind: diag.KindStreamsNotPurged, Total: 2, Items: items("a", "b")}, "2 repartition topics whose start does not move while their end advances.", "2 topics de repartition dont le début ne bouge pas alors que la fin avance."},
		{diag.Issue{Kind: diag.KindStreamsSingleCopy, Total: 1, Items: items("app-store")}, "State topic app-store of a Streams application has a single copy.", "Le topic d’état app-store d’une application Streams n’a qu’une copie."},
		{diag.Issue{Kind: diag.KindStreamsSingleCopy, Total: 2, Items: items("a", "b")}, "2 state topics of Streams applications have a single copy.", "2 topics d’état d’applications Streams n’ont qu’une copie."},
	} {
		if got := headline(tc.iss); got != tc.en {
			t.Errorf("%s en: %q, want %q", tc.iss.Kind, got, tc.en)
		}
		if got := headlineFR(tc.iss); got != tc.fr {
			t.Errorf("%s fr: %q, want %q", tc.iss.Kind, got, tc.fr)
		}
		inFrench(t, tc.iss.Kind, headlineFR(tc.iss))
	}
}

// The facts of the problems that had the generic ones: no list of "Topics" that are brokers or consumer groups.
func TestEveryKindHasItsFacts(t *testing.T) {
	b := demoProblems(t)
	ctx := context.Background()
	for _, kind := range kindsOfTheAlerts(t) {
		for _, n := range []int{1, 2} {
			iss := diag.Issue{ID: kind, Kind: kind, Total: n, Counts: diag.Counts{Partitions: n, Brokers: n}}
			if kind != diag.KindRegistryUnreachable {
				iss.Items = items("alpha", "beta")[:n]
			}
			for _, lang := range []string{"en", "fr"} {
				d, err := b.cat.AlertDiagnoser(b.clk.Now).In(lang).Diagnose(ctx, "prod", iss)
				if err != nil {
					t.Fatal(err)
				}
				for _, f := range d.Facts {
					if (f.Label == "Topics") && diag.ItemsOf(kind) != diag.ItemsTopics {
						t.Errorf("%s (%d, %s): %q lists objects that are not topics: %+v", kind, n, lang, f.Label, f)
					}
				}
			}
		}
	}
}

func factsOf(t *testing.T, lang string, iss diag.Issue) (string, map[string]string, map[string]string) {
	t.Helper()
	d, err := (&Catalogue{}).AlertDiagnoser(func() time.Time { return time.Unix(1_700_000_000, 0) }).In(lang).Diagnose(context.Background(), "prod", iss)
	if err != nil {
		t.Fatal(err)
	}
	if lang == "fr" {
		diagnosisInFrench(t, iss.Kind, d)
	}
	vals, links := map[string]string{}, map[string]string{}
	for _, f := range d.Facts {
		vals[f.Label] = f.Value
		links[f.Label] = f.Link
	}
	return d.Summary, vals, links
}

// The figures of each problem, in both languages, with the link that opens the object.
func TestMoreFacts(t *testing.T) {
	rel := func(b int32, line, patch string) diag.BrokerRelease {
		return diag.BrokerRelease{Broker: b, Line: line, Patch: patch}
	}
	rels := []diag.BrokerRelease{rel(10, "4.0", "4.0.1"), rel(11, "4.0", "4.0.1"), rel(12, "3.9", "3.9.2"), rel(13, "4.0", "4.0.1"), rel(14, "4.0", "4.0.1")}
	conf := 2.4
	for _, tc := range []struct {
		name  string
		iss   diag.Issue
		lang  string
		facts map[string]string
		links map[string]string
	}{
		{"versions en", diag.Issue{Kind: diag.KindBrokersVersionsMixed, Total: 5, Releases: rels}, "en",
			map[string]string{"On 4.0.1": "4 brokers", "On 3.9.2": "broker 12"}, nil},
		{"versions fr", diag.Issue{Kind: diag.KindBrokersVersionsMixed, Total: 3, Releases: rels[:3]}, "fr",
			map[string]string{"En 4.0.1": "brokers 10, 11", "En 3.9.2": "broker 12"}, nil},
		{"controllers", diag.Issue{Kind: diag.KindControllersActive, Total: 2, Items: items("1", "2")}, "fr",
			map[string]string{"Contrôleurs": "1, 2"}, map[string]string{"Contrôleurs": ""}},
		{"agent silent", diag.Issue{Kind: diag.KindAgentSilent, Total: 2, Items: items("3", "4")}, "en",
			map[string]string{"Brokers": "3, 4"}, map[string]string{"Brokers": "/c/prod/b/3"}},
		{"host agent silent", diag.Issue{Kind: diag.KindHostAgentSilent, Total: 1, Items: items("h1")}, "fr",
			map[string]string{"Machines": "h1"}, map[string]string{"Machines": "/c/prod/m/h1"}},
		{"threads", diag.Issue{Kind: diag.KindThreadsSaturated, Total: 1, Items: []diag.Item{{Name: "3", Value: 12}}}, "fr",
			map[string]string{"Broker 3": "12 % d’inactivité"}, map[string]string{"Broker 3": "/c/prod/b/3"}},
		{"network threads", diag.Issue{Kind: diag.KindNetworkThreadsSaturated, Total: 1, Items: []diag.Item{{Name: "3", Value: 12}}}, "en",
			map[string]string{"Broker 3": "12% idle"}, nil},
		{"host disk full", diag.Issue{Kind: diag.KindHostDiskFull, Total: 1, Items: []diag.Item{{Name: "h1 /data", Value: 92}}}, "fr",
			map[string]string{"h1 /data": "92 % occupé"}, map[string]string{"h1 /data": "/c/prod/m/h1"}},
		{"not preferred", diag.Issue{Kind: diag.KindLeadersNotPreferred, Total: 1, Counts: diag.Counts{Partitions: 12}, Items: []diag.Item{{Name: "3", Value: 12}}}, "en",
			map[string]string{"Broker 3": "12 partitions to give back to it"}, map[string]string{"Broker 3": "/c/prod/b/3"}},
		{"not preferred fr", diag.Issue{Kind: diag.KindLeadersNotPreferred, Total: 1, Counts: diag.Counts{Partitions: 12}, Items: []diag.Item{{Name: "3", Value: 12}}}, "fr",
			map[string]string{"Broker 3": "12 partitions à lui rendre"}, nil},
		{"leadership away", diag.Issue{Kind: diag.KindLeadershipAway, Total: 1, Counts: diag.Counts{Partitions: 4}, Focus: diag.Focus{Brokers: []int32{2, 5}}, Items: []diag.Item{{Name: "41", Value: 4}}}, "en",
			map[string]string{"Brokers": "2, 5"}, map[string]string{"Brokers": "/c/prod/moves"}},
		{"eager", diag.Issue{Kind: diag.KindEagerRebalances, Total: 1, Items: []diag.Item{{Name: "orders", Value: 14}}}, "fr",
			map[string]string{"Rééquilibrages en 24 h": "orders (14)"}, nil},
		{"unbalanced fr", diag.Issue{Kind: diag.KindMembersUnbalanced, Total: 1, Items: []diag.Item{{Name: "orders", Value: 240, Reading: &conf, Cause: "assignment"}}}, "fr",
			map[string]string{"orders": "le plus chargé porte 2,4 fois sa part, un meilleur partage existe"}, map[string]string{"orders": "/c/prod/g/orders"}},
		{"unbalanced en", diag.Issue{Kind: diag.KindMembersUnbalanced, Total: 1, Items: []diag.Item{{Name: "orders", Value: 240, Reading: &conf, Cause: "assignment"}}}, "en",
			map[string]string{"orders": "the busiest carries 2.4 times its share, a better split exists"}, nil},
		{"emptied", diag.Issue{Kind: diag.KindGroupEmptied, Total: 2, Items: items("a", "b")}, "fr",
			map[string]string{"Consumer groups": "a, b"}, map[string]string{"Consumer groups": "/c/prod/g/a"}},
		{"future", diag.Issue{Kind: diag.KindFutureTimestamp, Total: 1, Counts: diag.Counts{Partitions: 2}, Items: []diag.Item{{Name: "orders", Value: 1_800_000_000_000}}}, "en",
			map[string]string{"Partitions": "2", "Topics": "orders"}, map[string]string{"Topics": "/c/prod/t/orders"}},
		{"registry", diag.Issue{Kind: diag.KindRegistryUnreachable, Total: 1, Detail: "connection refused"}, "fr",
			map[string]string{"Raison": "connection refused"}, nil},
	} {
		_, facts, links := factsOf(t, tc.lang, tc.iss)
		for k, want := range tc.facts {
			if got, ok := facts[k]; !ok || got != want {
				t.Errorf("%s: fact %q = %q (present %v), want %q; all: %v", tc.name, k, got, ok, want, facts)
			}
		}
		for k, want := range tc.links {
			if links[k] != want {
				t.Errorf("%s: link of %q = %q, want %q", tc.name, k, links[k], want)
			}
		}
	}
}
