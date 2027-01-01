package alerts

import (
	"mime"
	"net/mail"
	"strings"
	"testing"

	"koncierge/internal/store"
)

const (
	t1230  = int64(1767123672000) // 2025-12-30T19:41:12Z
	t1230b = int64(1767122879000) // 2025-12-30T19:27:59Z
)

func rulePlain() Notification {
	return Notification{Cluster: "kafka-dense-01", Kind: "rule_crossed", Severity: "warn", Subject: "retard-commandes", Phase: PhaseStart,
		Since: t1230, At: t1230 + 120000, Total: 4, Lang: "fr", Scope: "group",
		Items: []string{"iot.metrics-app-0014", "iot.orders-app-0015", "iot.sync-app-0022", "logistics.events-app-0009"},
		Diagnosis: &Diagnosis{Summary: "La règle retard-commandes est franchie : …", Facts: []Fact{{Label: "Règle", Value: "retard-commandes : …"}, {Label: "x", Value: "1"}},
			Plain: nil},
		Plain: &store.Plain{Summary: "Plus de 500 messages de retard pendant 2 min, sur 4 consumer groups.", Facts: []Fact{
			{Label: "iot.metrics-app-0014", Value: "6 088 528 messages"}, {Label: "iot.orders-app-0015", Value: "1 030 019 messages"},
			{Label: "iot.sync-app-0022", Value: "580 342 messages"}, {Label: "logistics.events-app-0009", Value: "5 419 messages"}}}}
}

// The two mails of the mock-up, word for word.
func TestTheClearTextIsTheOneOfTheMockUp(t *testing.T) {
	got := rulePlain().clearBody()
	want := `[À surveiller] kafka-dense-01 : Seuil franchi, retard-commandes (4 consumer groups)
Plus de 500 messages de retard pendant 2 min, sur 4 consumer groups.
- iot.metrics-app-0014 : 6 088 528 messages
- iot.orders-app-0015 : 1 030 019 messages
- iot.sync-app-0022 : 580 342 messages
- logistics.events-app-0009 : 5 419 messages

Depuis le 30/12 à 19:41 UTC`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	versions := Notification{Cluster: "kafka-upgrade-01", Kind: "brokers_versions_mixed", Severity: "warn", Phase: PhaseStart, Since: t1230b, At: t1230b + 1000,
		Total: 12, Items: []string{"1", "2", "3", "4", "5"}, Lang: "fr",
		Diagnosis: &Diagnosis{Summary: "Les 12 brokers ne tournent pas tous dans la même version.", Facts: []Fact{{Label: "En 4.0", Value: "11 brokers"}, {Label: "En 3.9", Value: "broker 12"}}}}
	want = `[À surveiller] kafka-upgrade-01 : Brokers de versions différentes (12 brokers)
Les 12 brokers ne tournent pas tous dans la même version.
- En 4.0 : 11 brokers
- En 3.9 : broker 12

Depuis le 30/12 à 19:27 UTC`
	if got := versions.clearBody(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestTheClearTextByPhaseAndLanguage(t *testing.T) {
	start := rulePlain()
	en := start
	en.Lang = "en"
	en.Plain = &store.Plain{Summary: "More than 500 messages behind for 2 min, on 4 consumer groups.", Facts: []Fact{{Label: "iot.metrics-app-0014", Value: "6,088,528 messages"}}}
	end := start
	end.Phase, end.At = PhaseEnd, t1230+3600000
	endEN := en
	endEN.Phase, endEN.At = PhaseEnd, t1230+3600000
	comment := start
	comment.Phase, comment.Comment = PhaseComment, &Comment{Model: "qwen", Text: "Le [broker 11](/c/prod/b/11) [hors service] après [orders](/c/prod/t/orders?at=1)."}
	commentEN := en
	commentEN.Phase, commentEN.Comment = PhaseComment, &Comment{Model: "qwen", Text: "The deploy."}
	linked := Notification{Cluster: "c", Kind: "group_late", Severity: "severe", Phase: PhaseStart, Since: t1230, At: t1230, Total: 1, Items: []string{"orders"}, Lang: "fr",
		WasLinked: &WasLinked{ID: "a", Kind: "broker_lost", Subject: "5", Ended: true}}
	linkedEN := linked
	linkedEN.Lang = "en"
	otherYear := start
	otherYear.At = t1230 + 40*24*3600*1000
	oneBroker := Notification{Cluster: "c", Kind: "broker_mute", Severity: "severe", Subject: "7", Phase: PhaseStart, Since: t1230, At: t1230, Total: 1, Items: []string{"7"}, Lang: "en"}
	unknown := Notification{Cluster: "c", Kind: "zz_new", Severity: "info", Subject: "s", Phase: PhaseStart, Since: t1230, At: t1230, Total: 3, Items: []string{"a"}, Lang: "fr"}
	files := Notification{Cluster: "c", Kind: "host_disk_full", Severity: "warn", Phase: PhaseStart, Since: t1230, At: t1230, Total: 3, Items: []string{"h:/a", "h:/b", "h:/c"}, Lang: "fr"}
	trial := Notification{Phase: PhaseTrial, At: t1230, Since: t1230, Lang: "fr"}
	trialEN := trial
	trialEN.Lang = "en"
	cases := []struct {
		name string
		n    Notification
		head string
		has  []string
	}{
		{"start fr", start, "[À surveiller] kafka-dense-01 : Seuil franchi, retard-commandes (4 consumer groups)", []string{"Depuis le 30/12 à 19:41 UTC"}},
		{"start en", en, "[To watch] kafka-dense-01: Threshold crossed, retard-commandes (4 consumer groups)", []string{"More than 500 messages behind", "Since 30/12 at 19:41 UTC"}},
		{"end fr", end, "[Terminé] kafka-dense-01 : Seuil franchi, retard-commandes (4 consumer groups)", []string{"Du 30/12 à 19:41 UTC au 30/12 à 20:41 UTC"}},
		{"end en", endEN, "[Over] kafka-dense-01: Threshold crossed, retard-commandes (4 consumer groups)", []string{"From 30/12 at 19:41 UTC to 30/12 at 20:41 UTC"}},
		{"comment fr", comment, "[À surveiller] kafka-dense-01 : Seuil franchi, retard-commandes (4 consumer groups), commentaire de l’assistant", []string{"Assistant · qwen : Le broker 11 [hors service] après orders."}},
		{"comment en", commentEN, "[To watch] kafka-dense-01: Threshold crossed, retard-commandes (4 consumer groups), assistant comment", []string{"Assistant · qwen: The deploy."}},
		{"linked fr", linked, "[À traiter] c : En retard (orders)", []string{"Coïncide avec Broker perdu 5, terminé"}},
		{"linked en", linkedEN, "[To handle] c: Late (orders)", []string{"Coincides with Broker lost 5, which is over"}},
		{"year", otherYear, "", []string{"Depuis le 30/12/2025 à 19:41 UTC"}},
		{"one broker", oneBroker, "[To handle] c: Broker silent, 7", nil},
		{"unknown kind", unknown, "[Pour info] c : zz_new, s", nil},
		{"file systems", files, "[À surveiller] c : Système de fichiers presque plein", nil},
		{"trial fr", trial, "Koncierge : message d’essai envoyé le 30/12 à 19:41 UTC, ce n’est pas une alerte", nil},
		{"trial en", trialEN, "Koncierge: test message sent on 30/12 at 19:41 UTC, not an alert", nil},
	}
	for _, c := range cases {
		body := c.n.clearBody()
		if c.head != "" && c.n.clearHeadline() != c.head {
			t.Errorf("%s: headline %q, want %q", c.name, c.n.clearHeadline(), c.head)
		}
		for _, s := range c.has {
			if !strings.Contains(body, s) {
				t.Errorf("%s: %q is not in\n%s", c.name, s, body)
			}
		}
		if strings.Contains(body, "rule_crossed") || strings.Contains(body, "Since 2") {
			t.Errorf("%s: a code or an ISO date is said:\n%s", c.name, body)
		}
	}
	if b := trial.clearBody(); b != trial.clearHeadline() {
		t.Errorf("a trial says nothing more than its title: %q", b)
	}
	if !strings.HasPrefix(otherYear.clearBody(), start.clearHeadline()) {
		t.Errorf("the year changes the dates, not the title")
	}
}

// Without its plain text (a message queued before it existed) a threshold says neither its summary nor its rule, but the objects.
func TestAThresholdWithoutPlainSaysTheObjectsOnly(t *testing.T) {
	n := rulePlain()
	n.Plain = nil
	b := n.clearBody()
	if strings.Contains(b, "La règle") || strings.Contains(b, "Règle") || !strings.Contains(b, "- x : 1") {
		t.Errorf("body:\n%s", b)
	}
}

func TestTheLinkStaysTheLastLine(t *testing.T) {
	n := rulePlain()
	n.Link = "https://k.example/c/x/alerts?a=4"
	if !strings.HasSuffix(n.clearText(), "\n"+n.Link) {
		t.Errorf("text: %q", n.clearText())
	}
	// After a list it stands apart: in Markdown it would belong to the last item.
	for text, apart := range map[string]bool{"Two causes:\n- a\n- b": true, "Do:\n1. a\n2. b": true, "Do:\n* a": true, "Do:\n+ a": true, "+3 % in an hour": false, "-3 % in an hour": false, "2.5 MiB/s": false} {
		n := Notification{Cluster: "c", Kind: "comment", Phase: PhaseComment, Lang: "en", Comment: &Comment{Model: "m", Text: text}, Link: n.Link}
		if got := n.clearText(); strings.HasSuffix(got, "\n\n"+n.Link) != apart || !strings.HasSuffix(got, "\n"+n.Link) {
			t.Errorf("text: %q", got)
		}
	}
}

func TestTheCountOfObjectsHasItsThousandsApart(t *testing.T) {
	n := Notification{Kind: "machine_lost", Total: 1234, Items: []string{"a"}}
	if got := n.clearObjects(false); got != "1,234 topics" {
		t.Errorf("en: %q", got)
	}
	if got := n.clearObjects(true); got != "1\u202f234 topics" {
		t.Errorf("fr: %q", got)
	}
}

// The mail says the clear text, its subject as an encoded word, its link last.
func TestTheMailIsTheClearText(t *testing.T) {
	n := rulePlain()
	n.Link = "https://k.example/c/x/alerts?a=4"
	raw := message("a@x", []string{"b@x"}, n)
	m, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	subject := m.Header.Get("Subject")
	if strings.ContainsFunc(subject, func(r rune) bool { return r > 127 }) {
		t.Errorf("subject not encoded: %q", subject)
	}
	if got, _ := new(mime.WordDecoder).DecodeHeader(subject); got != n.sayHeadline() { // what leaves holds the French punctuation (no-break spaces)
		t.Errorf("subject %q, want %q", got, n.sayHeadline())
	}
	if m.Header.Get("MIME-Version") != "1.0" || m.Header.Get("Content-Transfer-Encoding") != "8bit" {
		t.Errorf("headers: %v", m.Header)
	}
	if !strings.HasSuffix(string(raw), "\r\n"+n.Link+"\r\n") || strings.Contains(string(raw), "threshold") {
		t.Errorf("mail: %q", raw)
	}
}

// A start whose instant is not known has no line of date: the epoch is not a date to tell.
func TestAStartWithoutItsInstantSaysNoDate(t *testing.T) {
	for _, lang := range []string{"fr", "en"} {
		n := rulePlain()
		n.Lang, n.Since = lang, 0
		if s := n.clearText(); strings.Contains(s, "1970") || strings.Contains(s, "Since") || strings.Contains(s, "Depuis") {
			t.Errorf("%s: %q", lang, s)
		}
	}
}
