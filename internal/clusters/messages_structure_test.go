package clusters

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	kshape "koncierge/internal/shape"
)

type structureIn struct {
	Items []struct {
		Offset      int64    `json:"offset"`
		Shape       *int     `json:"shape"`
		ShapeMasked []string `json:"shape_masked"`
	} `json:"items"`
	Structure *struct {
		Fields []struct {
			Path  []string `json:"path"`
			Genre string   `json:"genre"`
		} `json:"fields"`
		Shapes  [][]int `json:"shapes"`
		Changes []struct {
			Offset  int64 `json:"offset"`
			From    int   `json:"from"`
			To      int   `json:"to"`
			Added   []int `json:"added"`
			Retyped []struct {
				Path     []string `json:"path"`
				From, To []string
			} `json:"retyped"`
		} `json:"changes"`
		Odd struct {
			Messages int `json:"messages"`
			Median   int `json:"median"`
			Big      []struct {
				Offset int64 `json:"offset"`
				Size   int   `json:"size"`
			} `json:"big"`
		} `json:"odd"`
		TooMany bool `json:"too_many"`
	} `json:"structure"`
}

func (m *maskRig) structure(p *person, topic string, offset int64, query string) (structureIn, string) {
	m.t.Helper()
	_, body := m.table(p, "messages", topic, offset, query)
	var s structureIn
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		m.t.Fatal(err)
	}
	return s, body
}

// The page says the shapes of its messages and where the shape changes: here a text that becomes an object, and a field that appears.
func TestStructureSaysWhereTheShapeChanges(t *testing.T) {
	m := newMaskRig(t)
	at := m.produce("hot-events", "k", []byte(`{"id":1,"date":"2026-01-01"}`))
	m.produce("hot-events", "k", []byte(`{"id":2,"date":"2026-01-02"}`))
	m.produce("hot-events", "k", []byte(`{"id":3,"date":{"day":"2026-01-03"}}`))
	m.produce("hot-events", "k", []byte(`{"id":4,"date":{"day":"x"},"extra":null}`))
	s, _ := m.structure(m.carol, "hot-events", at, "")
	if s.Structure == nil || len(s.Items) != 4 {
		t.Fatalf("no structure: %+v", s)
	}
	var sh []string
	for _, it := range s.Items {
		if it.Shape == nil {
			t.Fatalf("offset %d has no shape", it.Offset)
		}
		sh = append(sh, fmt.Sprint(*it.Shape))
	}
	if sh[0] != sh[1] || sh[1] == sh[2] || sh[2] == sh[3] {
		t.Errorf("shapes %v: the first two are the same, the others differ", sh)
	}
	ch := s.Structure.Changes
	if len(ch) != 2 || ch[0].Offset != at+2 || ch[1].Offset != at+3 {
		t.Fatalf("changes %+v", ch)
	}
	if len(ch[0].Retyped) != 1 || strings.Join(ch[0].Retyped[0].Path, ".") != "date" || fmt.Sprint(ch[0].Retyped[0].From, ch[0].Retyped[0].To) != "[text] [object]" {
		t.Errorf("retyped %+v", ch[0].Retyped)
	}
}

// A size ten times the median is odd, on twenty messages at least.
func TestStructureOddSize(t *testing.T) {
	m := newMaskRig(t)
	at := m.produce("hot-events", "k", []byte(`{"v":"a"}`))
	for i := 1; i < 20; i++ {
		m.produce("hot-events", "k", []byte(`{"v":"b"}`))
	}
	big := m.produce("hot-events", "k", []byte(`{"v":"`+strings.Repeat("x", 400)+`"}`))
	s, _ := m.structure(m.carol, "hot-events", at, "")
	o := s.Structure.Odd
	if o.Messages != 21 || o.Median != 9 || len(o.Big) != 1 || o.Big[0].Offset != big {
		t.Errorf("odd %+v", o)
	}
	short, _ := m.structure(m.carol, "hot-events", at, "&limit=19")
	if len(short.Structure.Odd.Big) != 0 {
		t.Errorf("under twenty messages nothing is abnormal: %+v", short.Structure.Odd)
	}
}

// The structure is neither on a bare reading nor on the export.
func TestStructureNotOnBareNorExport(t *testing.T) {
	m := newMaskRig(t)
	at := m.produce("hot-events", "k", []byte(`{"a":1}`))
	for _, q := range []struct{ route, query string }{{"messages", "&bare=true"}, {"messages/export", ""}} {
		_, body := m.table(m.carol, q.route, "hot-events", at, q.query)
		if strings.Contains(body, `"structure"`) || strings.Contains(body, `"shape"`) {
			t.Errorf("%s: %s", q.route, body)
		}
	}
}

// A masked caller sees the genre masked on the fields the masking covers, whatever they hold, and no value of the form; the exempted sees
// the genres.
func TestStructureMaskedFieldsAreOfTheGenreMasked(t *testing.T) {
	m := newMaskRig(t)
	at := m.produce("orders", "k", m.encode("orders", customerJSON))
	masked, body := m.structure(m.alice, "orders", at, "&limit=1")
	genre := map[string]string{}
	for _, f := range masked.Structure.Fields {
		genre[strings.Join(f.Path, ".")] = f.Genre
	}
	if genre["customer.email"] != "masked" || genre["customer.name"] != "text" {
		t.Errorf("masked caller: %v", genre)
	}
	if strings.Contains(body, "zorglub") {
		t.Errorf("a value in the structure: %s", body)
	}
	clear, _ := m.structure(m.carol, "orders", at, "&limit=1")
	for _, f := range clear.Structure.Fields {
		if f.Genre == "masked" {
			t.Errorf("exempted: %v", f)
		}
	}
}

// Past 1 MiB the forms are not given (too_many), and no message names a shape; what is odd stays.
func TestStructureTooManyForms(t *testing.T) {
	var items []messageOut
	for i := range 300 {
		f := kshape.Form{}
		for j := range 200 {
			// Paths in a tree of 40 names per level: an object of more than 50 names is folded into one.
			n := (i*211 + j) % 64000
			f.Fields = append(f.Fields, kshape.Field{Path: []string{fmt.Sprint(n / 1600), fmt.Sprint(n / 40 % 40), fmt.Sprint(n % 40)}, Genre: kshape.Text})
		}
		items = append(items, messageOut{Partition: 0, Offset: int64(i), form: &f, Value: shownValue{Size: 5}})
	}
	st := structureOf(items)
	if !st.TooMany || len(st.Fields) != 0 || len(st.Shapes) != 0 || st.Odd.Messages != 300 {
		t.Errorf("too many: %+v", st.TooMany)
	}
	for _, it := range items {
		if it.Shape != nil || it.form != nil {
			t.Fatal("a message names a shape of a structure that is not given")
		}
	}
	if structureOf(nil) != nil {
		t.Error("no message, no structure")
	}
}

// The structure leaks nothing of what the masking hides, whatever the method: under hash the e-mail is of the genre masked, and a list that
// a hash covers is one masked field without the fields of its elements, whatever they hold (a text, an object, a null).
func TestStructureHashAndListLeakNothing(t *testing.T) {
	key := filepath.Join(t.TempDir(), "hash.key")
	if err := os.WriteFile(key, []byte("0123456789abcdef0123456789abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newMaskRigYAML(t, fmt.Sprintf(`
auth:
  mode: local
masking:
  hash_key_file: %s
  rules:
    - {name: pii-hash, topics: [audit-log], fields: [value.customer.email, value.tags], method: hash, category: pii}
    - {name: pii-all, topics: [clickstream], fields: [value.customer.email, value.items], method: all, category: pii}
  exempt:
    users: [carol]
clusters:
  - {id: demo, sim: small, schema_registry: {sim: true}}
`, key))
	for _, c := range []struct {
		topic, list string
		whole       bool // the list is hidden whole, whatever the method
	}{{"audit-log", "tags", true}, {"clickstream", "items", true}} {
		at := m.produce(c.topic, "k", []byte(`{"customer":{"email":"zorglub@example.com","name":"Dupont"},"`+c.list+`":["secret-a",{"zip":"75001"}]}`))
		m.produce(c.topic, "k", []byte(`{"customer":{"email":"zorglub@example.com","name":"Dupont"},"`+c.list+`":[null,12,[true]]}`))
		s, body := m.structure(m.alice, c.topic, at, "&limit=2")
		genre := map[string]string{}
		for _, f := range s.Structure.Fields {
			genre[strings.Join(f.Path, ".")] = f.Genre
		}
		if genre["customer.email"] != "masked" || (c.whole && genre[c.list] != "masked") || genre["customer.name"] != "text" {
			t.Errorf("%s: %v", c.topic, genre)
		}
		for p := range genre {
			if c.whole && strings.HasPrefix(p, c.list+".") {
				t.Errorf("%s: a field of a hidden list: %s", c.topic, p)
			}
		}
		if c.whole && (s.Items[0].Shape == nil || s.Items[1].Shape == nil || *s.Items[0].Shape != *s.Items[1].Shape) {
			t.Errorf("%s: what the list holds changes the shape: %+v", c.topic, s.Items)
		}
		for _, leak := range []string{"zorglub", "secret-a", "75001", "zip", "h:"} {
			if strings.Contains(body[strings.Index(body, `"structure"`):], leak) {
				t.Errorf("%s: %q in the structure", c.topic, leak)
			}
		}
	}
}
