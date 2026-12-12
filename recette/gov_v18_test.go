//go:build bench

package recette

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// Criterion 3 of the v18 on a real Kafka, with the masking of the v13 (recette/pass-gov.sh): the filter on a field
// of the value (`field=path=text`), the export and the live tail judge what the caller reads. In gov-json, gov-avro
// and gov-proto (the last two decoded by the registry, with a record nested in the message) the field
// customer.email is masked for auteur and approbateur and in the clear for exempte: the clear address finds
// nothing for auteur and the masked one finds the message, the other way round for exempte, in a page, in an
// export and in the live tail. A field that no rule masks is found by both.

// govTailed is a live tail of one person: the texts of the values that it shows.
type govTailed struct {
	mu    sync.Mutex
	texts []string
}

func (g *govTailed) get() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.texts...)
}

// tail opens the live tail of a topic as the person, with a filter, and reads it in the background.
func (p *govPerson) tail(topic, query string) *govTailed {
	t := p.run.t
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+p.run.s.addr+p.cluster("/topics/"+topic+"/tail?"+query), nil)
	if err != nil {
		t.Fatal(err)
	}
	// The session of the person, without the tap and the timeout of the client of the run: a tail does not end.
	resp, err := (&http.Client{Jar: p.run.c.http.Jar}).Do(req)
	if err != nil {
		t.Fatalf("%s opens the tail of %s: %v", p.name, topic, err)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("%s opens the tail of %s (%s): %d", p.name, topic, query, resp.StatusCode)
	}
	tl := &govTailed{}
	go func() {
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		event := ""
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				event = ""
			case strings.HasPrefix(line, "event: "):
				event = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: ") && event == "":
				var m v18Message
				if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &m) == nil {
					tl.mu.Lock()
					tl.texts = append(tl.texts, m.Value.Text)
					tl.mu.Unlock()
				}
			}
		}
	}()
	return tl
}

// export reads an export of the first partition of a topic as the person.
func (p *govPerson) export(topic, query string) v18Page {
	t := p.run.t
	t.Helper()
	var page v18Page
	path := p.cluster("/topics/" + topic + "/messages/export?partition=0&offset=0&" + query)
	if status := p.run.c.get(path, &page); status != 200 {
		t.Fatalf("%s exports %s (%s): %d", p.name, topic, query, status)
	}
	return page
}

// govFieldAndExportOfTheV18 plays the filter on a masked field, the export and the live tail. The topics hold one
// message each (govCustomer); a second one is written at the end, for the tail.
func govFieldAndExportOfTheV18(t *testing.T, b *secureBench, auteur, exempte *govPerson) {
	t.Logf("--- criterion 3 of the v18: the filter on a masked field, in a page, in an export and in the live tail")
	field := func(v string) string { return v18Query("field", "customer.email="+v) }
	var told []string
	for _, topic := range []string{"gov-json", "gov-avro", "gov-proto"} {
		for _, tc := range []struct {
			who        *govPerson
			filter     string
			want       int
			comment    string
			wantMasked bool
		}{
			{auteur, field(govEmail), 0, "the clear address, masked caller", false},
			{auteur, field(govMasked), 1, "the masked address, masked caller", true},
			{auteur, field("•••"), 1, "a part of the mask", true},
			{auteur, v18Query("field", "customer.email"), 1, "the field alone", true},
			{auteur, v18Query("field", "customer.name=DUPONT"), 1, "a field that no rule masks, the case ignored", true},
			{exempte, field(govEmail), 1, "the clear address, exempted caller", false},
			{exempte, field(govMasked), 0, "the masked address, exempted caller", false},
			{exempte, v18Query("field", "customer.name=dupont"), 1, "a field that no rule masks", false},
		} {
			items := tc.who.messages(topic, "&"+tc.filter)
			if len(items) != tc.want {
				t.Errorf("%s reads %s with field %s (%s): %d messages, wanted %d", tc.who.name, topic, tc.filter, tc.comment, len(items), tc.want)
			}
			for _, m := range items {
				if tc.who == auteur && strings.Contains(m.Value.Text, "jean@") {
					t.Errorf("%s reads the clear address of %s: %s", tc.who.name, topic, m.Value.Text)
				}
			}
		}
		// The export is judged on the same text as the page.
		for _, tc := range []struct {
			who    *govPerson
			filter string
			want   int
		}{{auteur, "", 1}, {auteur, field(govEmail), 0}, {auteur, field(govMasked), 1}, {exempte, field(govEmail), 1}, {exempte, field(govMasked), 0}} {
			p := tc.who.export(topic, tc.filter)
			if len(p.Items) != tc.want || p.Stopped != "end" {
				t.Errorf("%s exports %s with %q: %d messages (stopped %s), wanted %d", tc.who.name, topic, tc.filter, len(p.Items), p.Stopped, tc.want)
			}
			for _, m := range p.Items {
				masked := !strings.Contains(m.Value.Text, govEmail)
				if masked != (tc.who == auteur) || !strings.Contains(m.Value.Text, `"name": "Dupont"`) {
					t.Errorf("%s exports %s: %s", tc.who.name, topic, m.Value.Text)
				}
			}
		}
		told = append(told, topic)
	}
	t.Logf("fact: in %s, field customer.email: for auteur the clear address %s finds 0 messages and the masked one %s finds 1 (a page and an export), for exempte the other way round; customer.name, which no rule masks, is found by both", strings.Join(told, ", "), govEmail, govMasked)

	// The audit trail: one entry messages.export for each export, masked or not as the caller was.
	var trail []struct {
		Actor   string          `json:"actor"`
		Action  string          `json:"action"`
		Details json.RawMessage `json:"details"`
	}
	if status := auteur.run.c.get("/api/v1/audit?limit=500", &trail); status != 200 {
		t.Fatalf("audit: %d", status)
	}
	exports := map[string]int{}
	for _, e := range trail {
		if e.Action != "messages.export" {
			continue
		}
		var d struct {
			Masked bool `json:"masked"`
		}
		json.Unmarshal(e.Details, &d)
		if d.Masked != (e.Actor != "exempte") {
			t.Errorf("an export by %s whose audit says masked=%v: %s", e.Actor, d.Masked, e.Details)
		}
		exports[e.Actor]++
	}
	if exports["auteur"] != 9 || exports["exempte"] != 6 {
		t.Errorf("the audit holds the exports %v, wanted 9 by auteur and 6 by exempte", exports)
	}
	t.Logf("fact: the audit holds one entry messages.export for each export (%v), masked as the caller was", exports)

	// The live tail: the same filters on a message written while the tails run.
	tails := map[string]*govTailed{
		"auteur, no filter":      auteur.tail("gov-json", ""),
		"auteur, clear address":  auteur.tail("gov-json", field(govEmail)),
		"auteur, masked address": auteur.tail("gov-json", field(govMasked)),
		"exempte, clear address": exempte.tail("gov-json", field(govEmail)),
		"exempte, masked":        exempte.tail("gov-json", field(govMasked)),
	}
	time.Sleep(6 * time.Second) // the consumers of the tails reach the end of the log
	live := `{"id":"X2","customer":{"email":"` + govEmail + `","name":"Live"}}`
	if err := b.admin.ProduceSync(context.Background(), &kgo.Record{Topic: "gov-json", Partition: 0, Key: []byte("k2"), Value: []byte(live)}).FirstErr(); err != nil {
		t.Fatalf("produce on gov-json: %v", err)
	}
	waitFor(t, "the tail of auteur without a filter to show the message", 60*time.Second, func() bool { return len(tails["auteur, no filter"].get()) >= 1 })
	time.Sleep(4 * time.Second) // what a filter wrongly lets through arrives as well
	for name, want := range map[string]int{"auteur, no filter": 1, "auteur, clear address": 0, "auteur, masked address": 1, "exempte, clear address": 1, "exempte, masked": 0} {
		got := tails[name].get()
		if len(got) != want {
			t.Errorf("tail of %s: %d messages %q, wanted %d", name, len(got), got, want)
		}
		for _, text := range got {
			if strings.Contains(name, "auteur") && strings.Contains(text, "jean@") {
				t.Errorf("tail of %s: the clear address is shown: %s", name, text)
			}
		}
	}
	t.Logf("fact: a message written while the tails run: auteur's tail shows it masked, with the masked address as the filter (1), nothing with the clear one (0); exempte's tail shows it in the clear with the clear address (1), nothing with the masked one (0)")
}
