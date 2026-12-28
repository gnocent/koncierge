package clusters

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type cellIn struct {
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	Count     *int   `json:"count"`
	Truncated bool   `json:"truncated"`
}

type tableIn struct {
	Items []struct {
		Offset int64             `json:"offset"`
		Cells  map[string]cellIn `json:"cells"`
	} `json:"items"`
	Columns []struct {
		Path  string `json:"path"`
		Count int    `json:"count"`
	} `json:"columns"`
	ColumnsCut bool `json:"columns_cut"`
}

func (t tableIn) paths() []string {
	var out []string
	for _, c := range t.Columns {
		out = append(out, fmt.Sprintf("%s:%d", c.Path, c.Count))
	}
	return out
}

// table reads a page of the partition 0 as the person.
func (m *maskRig) table(p *person, route, topic string, offset int64, query string) (tableIn, string) {
	m.t.Helper()
	status, out := p.do("GET", fmt.Sprintf("/api/v1/clusters/demo/topics/%s/%s?partition=0&offset=%d%s", topic, route, offset, query), nil)
	if status != 200 {
		m.t.Fatalf("%s: %d %.200s", topic, status, out)
	}
	var t tableIn
	if err := json.Unmarshal([]byte(out), &t); err != nil {
		m.t.Fatal(err)
	}
	return t, out
}

// The columns of the table are the fields of the decoded values read: the leaves of the tree in dotted
// notation, the most frequent first (the order of appearance among the equals, which is the order of the
// schema where every message has every field); an array is one cell that counts its elements and is
// opened in the JSON view; each message gives the cell of the columns it has, a field that it has not is
// not there.
func TestMessagesTableColumnsComeFromTheDecodedTree(t *testing.T) {
	m := newMaskRig(t)
	at := m.produce("hot-events", "k", []byte(`{"a":1,"b":{"c":"x","d":[1,2]},"z":{}}`))
	m.produce("hot-events", "k", []byte(`{"b":{"c":"y"},"e":true,"a":null}`))
	m.produce("hot-events", "k", []byte(`{"a":2.50}`))
	m.produce("hot-events", "k", []byte(`plain text`))
	m.produce("hot-events", "k", []byte(`[1,2]`))
	tbl, _ := m.table(m.alice, "messages", "hot-events", at, "&limit=5")
	if got, want := fmt.Sprint(tbl.paths()), "[a:3 b.c:2 b.d:1 z:1 e:1]"; got != want {
		t.Errorf("columns %s, want %s", got, want)
	}
	c := tbl.Items[0].Cells
	if len(c) != 4 || c["a"] != (cellIn{Kind: "number", Text: "1"}) || c["b.c"] != (cellIn{Kind: "string", Text: "x"}) ||
		c["z"] != (cellIn{Kind: "object", Text: "{}"}) || c["b.d"].Kind != "array" || c["b.d"].Count == nil || *c["b.d"].Count != 2 {
		t.Errorf("cells of the first: %+v", c)
	}
	if c := tbl.Items[1].Cells; c["a"].Kind != "null" || c["e"] != (cellIn{Kind: "bool", Text: "true"}) || len(c) != 3 {
		t.Errorf("cells of the second: %+v", c)
	}
	if c := tbl.Items[2].Cells; c["a"].Text != "2.50" || len(c) != 1 {
		t.Errorf("cells of the third: %+v", c)
	}
	for _, i := range []int{3, 4} { // not an object: no field to draw, the JSON view has it
		if len(tbl.Items[i].Cells) != 0 {
			t.Errorf("message %d: cells %+v", i, tbl.Items[i].Cells)
		}
	}
}

// Decoded by the registry the fields are in the order of the schema, and for a caller who is masked the
// cells are what he reads.
func TestMessagesTableOfADecodedValueIsMasked(t *testing.T) {
	m := newMaskRig(t)
	at := m.produce("orders", "k", m.encode("orders", customerJSON))
	clear, _ := m.table(m.carol, "messages", "orders", at, "&limit=1")
	if got, want := fmt.Sprint(clear.paths()), "[id:1 customer.email:1 customer.name:1]"; got != want {
		t.Errorf("columns %s, want %s", got, want)
	}
	if e := clear.Items[0].Cells["customer.email"].Text; e != "zorglub@example.com" {
		t.Errorf("exempted: %q", e)
	}
	masked, body := m.table(m.alice, "messages", "orders", at, "&limit=1")
	if e := masked.Items[0].Cells["customer.email"].Text; e == "" || strings.Contains(e, "zorglub") || strings.Contains(body, `"text":"zorglub`) {
		t.Errorf("masked: %q", e)
	}
}

// A value that is cut for the display gives no cell (the table says it is cut), a long text is cut in
// its cell, and the columns are bounded: more fields than that are counted as cut.
func TestMessagesTableIsBounded(t *testing.T) {
	m := newMaskRig(t)
	big := m.produce("hot-events", "k", []byte(`{"pad":"`+strings.Repeat("x", 100<<10)+`"}`))
	m.produce("hot-events", "k", []byte(`{"long":"`+strings.Repeat("y", 2000)+`"}`))
	var wide strings.Builder
	wide.WriteString("{")
	for i := 0; i < 300; i++ {
		if i > 0 {
			wide.WriteString(",")
		}
		fmt.Fprintf(&wide, `"f%03d":%d`, i, i)
	}
	wide.WriteString("}")
	m.produce("hot-events", "k", []byte(wide.String()))
	tbl, _ := m.table(m.alice, "messages", "hot-events", big, "&limit=3")
	if len(tbl.Items[0].Cells) != 0 {
		t.Errorf("a value cut for the display has cells: %d", len(tbl.Items[0].Cells))
	}
	if l := tbl.Items[1].Cells["long"]; len(l.Text) != 512 || !l.Truncated || l.Kind != "string" {
		t.Errorf("a long text: %d bytes, truncated %v", len(l.Text), l.Truncated)
	}
	if len(tbl.Columns) != 200 || !tbl.ColumnsCut || len(tbl.Items[2].Cells) != 200 {
		t.Errorf("%d columns, cut %v, %d cells", len(tbl.Columns), tbl.ColumnsCut, len(tbl.Items[2].Cells))
	}
}

// The export gives neither cells nor columns: the file it feeds draws its own from the value, and they would
// count in the 50 MiB that cap it. The page keeps them, and a topic of text gives none.
func TestMessagesTableIsNotOnTheExport(t *testing.T) {
	m := newMaskRig(t)
	at := m.produce("hot-events", "k", []byte(`{"a":1}`))
	m.produce("hot-events", "k", []byte(`{"b":2}`))
	tbl, body := m.table(m.alice, "messages/export", "hot-events", at, "")
	if len(tbl.Items) != 2 || len(tbl.Columns) != 0 || strings.Contains(body, `"cells"`) || strings.Contains(body, `"columns"`) {
		t.Errorf("the export has cells or columns: %s", body)
	}
	if tbl, _ = m.table(m.alice, "messages", "hot-events", at, ""); fmt.Sprint(tbl.paths()) != "[a:1 b:1]" || tbl.Items[1].Cells["b"].Text != "2" {
		t.Errorf("the page lost its columns: %s", tbl.paths())
	}
	at = m.produce("hot-events", "k", []byte(`only text`))
	if tbl, body = m.table(m.alice, "messages", "hot-events", at, "&limit=1"); len(tbl.Columns) != 0 || strings.Contains(body, `"cells"`) || strings.Contains(body, `"columns"`) {
		t.Errorf("text: %s", body)
	}
}

// The live tail draws the same cells as the reading of a page, from the masked tree, with and without a
// filter (its two ways of sending a message), and with the same bounds.
func TestTailCarriesTheCellsOfAPage(t *testing.T) {
	for _, query := range []string{"", "?key=K"} {
		m := newMaskRig(t)
		var at int64
		got := m.tailed(m.alice, query, func() {
			at = m.produce("audit-log", "K1", []byte(`{"customer":{"email":"zorglub@example.com","name":"Dupont"},"n":1}`))
			m.produce("audit-log", "K2", []byte(`{"long":"`+strings.Repeat("y", 2000)+`"}`))
		})
		if len(got) != 2 {
			t.Fatalf("%q: %d messages", query, len(got))
		}
		page := m.page(m.alice, "audit-log", at, "")
		if a, b := fmt.Sprint(got[0].Cells), fmt.Sprint(page[0].Cells); len(got[0].Cells) != 3 || a != b {
			t.Errorf("%q: cells of the tail %s, of the page %s", query, a, b)
		}
		if sent, _ := json.Marshal(got[0]); strings.Contains(string(sent), "zorglub") {
			t.Errorf("%q: in the clear: %s", query, sent)
		}
		if l := got[1].Cells["long"]; len(l.Text) != maxCell || !l.Truncated {
			t.Errorf("%q: a long text: %d bytes, truncated %v", query, len(l.Text), l.Truncated)
		}
	}
}
