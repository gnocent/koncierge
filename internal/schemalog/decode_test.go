package schemalog

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type line struct {
	Partition int32   `json:"p"`
	Offset    int64   `json:"o"`
	TimeMs    int64   `json:"ts"`
	Key       string  `json:"k"`
	Value     *string `json:"v"`
}

func load(t *testing.T, file string) []Record {
	t.Helper()
	f, err := os.Open("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []Record
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var l line
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		r := Record{Offset: l.Offset, TimeMs: l.TimeMs, Key: []byte(l.Key)}
		if l.Value != nil {
			r.Value = []byte(*l.Value)
		}
		out = append(out, r)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

type fact struct {
	typ, subject string
	version      int
	deleted      bool
	gone         bool
	value        string
	upTo         int
}

func facts(t *testing.T, file string) (got []fact, changes []Change, skipped map[string]int) {
	t.Helper()
	skipped = map[string]int{}
	for _, r := range load(t, file) {
		c, skip := Decode(r)
		if skip != "" {
			skipped[skip]++
			continue
		}
		changes = append(changes, c)
		got = append(got, fact{c.Type, c.Subject, c.Version, c.Deleted, c.Gone, c.Value, c.UpTo})
	}
	return
}

// Every fact of the scenario is found in the records Confluent 7.9.1 wrote, in the order it was played, and nothing else.
func TestDecodeConfluent(t *testing.T) {
	got, changes, skipped := facts(t, "confluent-7.9.1.jsonl")
	want := []fact{
		{TypeSchema, "orders-value", 1, false, false, "", 0},
		{TypeSchema, "orders-value", 2, false, false, "", 0},
		{TypeSchema, "orders-value", 3, false, false, "", 0},
		{TypeSchema, "payments-value", 1, false, false, "", 0},
		{TypeLevel, "orders-value", 0, false, false, "FULL", 0},
		{TypeLevel, "", 0, false, false, "BACKWARD_TRANSITIVE", 0},
		{TypeMode, "", 0, false, false, "READONLY", 0},
		{TypeMode, "", 0, false, false, "READWRITE", 0},
		{TypeLevel, "orders-value", 0, false, true, "", 0}, // the level of the subject removed
		{TypeSchema, "orders-value", 2, true, false, "", 0},
		{TypeSchema, "orders-value", 1, true, false, "", 0},
		{TypeSchema, "orders-value", 1, false, true, "", 0}, // for good
		{TypeDeleteSubject, "payments-value", 0, false, false, "", 1},
		{TypeSchema, "payments-value", 1, false, true, "", 0},
		{TypeSchema, ":.ctx1:orders-value", 1, false, false, "", 0},
		{TypeSchema, "orders-value", 4, false, false, "", 0},
	}
	if len(got) != len(want) {
		t.Fatalf("%d facts, want %d:\n%+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("fact %d: %+v, want %+v", i, got[i], want[i])
		}
	}
	if skipped[SkipNoop] != 2 || skipped[SkipContext] != 1 || len(skipped) != 2 {
		t.Errorf("counted and left: %v", skipped)
	}
	v1 := changes[0]
	if v1.ID != 1 || v1.SchemaType != "AVRO" || !strings.Contains(v1.Schema, `"name":"Order"`) || v1.Exact || v1.TimeMs == 0 {
		t.Errorf("%+v", v1)
	}
	// the rewrite carries the same id as the version it deletes, and a later date
	if changes[9].ID != 2 || changes[9].TimeMs <= changes[1].TimeMs {
		t.Errorf("%+v", changes[9])
	}
	if ctx, name := SplitContext(changes[14].Subject); ctx != ".ctx1" || name != "orders-value" {
		t.Errorf("%q %q", ctx, name)
	}
}

// Karapace writes the same facts, with an empty value for a deletion, "subject": null for the global ones, no context record, and refused the mode.
func TestDecodeKarapace(t *testing.T) {
	got, _, skipped := facts(t, "karapace-6.2.4.jsonl")
	want := []fact{
		{TypeSchema, "orders-value", 1, false, false, "", 0},
		{TypeSchema, "orders-value", 2, false, false, "", 0},
		{TypeSchema, "orders-value", 3, false, false, "", 0},
		{TypeSchema, "payments-value", 1, false, false, "", 0},
		{TypeLevel, "orders-value", 0, false, false, "FULL", 0},
		{TypeLevel, "", 0, false, false, "BACKWARD_TRANSITIVE", 0},
		{TypeMode, "", 0, false, false, "READWRITE", 0},
		{TypeLevel, "orders-value", 0, false, true, "", 0},
		{TypeSchema, "orders-value", 2, true, false, "", 0},
		{TypeSchema, "orders-value", 1, true, false, "", 0},
		{TypeSchema, "orders-value", 1, false, true, "", 0},
		{TypeDeleteSubject, "payments-value", 0, false, false, "", 1},
		{TypeSchema, "payments-value", 1, false, true, "", 0},
		{TypeSchema, ":.ctx1:orders-value", 1, false, false, "", 0},
		{TypeSchema, "orders-value", 4, false, false, "", 0},
	}
	if len(got) != len(want) {
		t.Fatalf("%d facts, want %d:\n%+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("fact %d: %+v, want %+v", i, got[i], want[i])
		}
	}
	if len(skipped) != 0 {
		t.Errorf("%v", skipped)
	}
}

// A record that is not what its type says is counted, never invented; a createTs, when a registry writes one, dates the version.
func TestDecodeOddRecords(t *testing.T) {
	for name, r := range map[string]Record{
		"not json":     {Key: []byte(`nope`)},
		"unknown type": {Key: []byte(`{"keytype":"FUTURE","magic":3}`), Value: []byte(`{}`)},
		"assoc":        {Key: []byte(`{"keytype":"ASSOC","magic":0}`), Value: []byte(`{}`)},
		"no version":   {Key: []byte(`{"keytype":"SCHEMA","subject":"s","magic":1}`), Value: []byte(`{}`)},
		"bad value":    {Key: []byte(`{"keytype":"CONFIG","magic":0}`), Value: []byte(`[1`)},
	} {
		if c, skip := Decode(r); skip == "" {
			t.Errorf("%s: read as %+v", name, c)
		}
	}
	c, skip := Decode(Record{TimeMs: 5000, Key: []byte(`{"keytype":"SCHEMA","subject":"s","version":2,"magic":1}`),
		Value: []byte(`{"subject":"s","version":2,"id":9,"schemaType":"PROTOBUF","schema":"x","references":[{"name":"a.proto","subject":"a","version":1}],"deleted":true,"createTs":1000}`)})
	if skip != "" || c.TimeMs != 5000 || c.Exact || c.CreatedMs != 1000 || !c.Deleted || c.SchemaType != "PROTOBUF" || len(c.References) != 1 || c.References[0].Subject != "a" {
		t.Errorf("%+v %s", c, skip)
	}
	// a version registered carries its own date; the rewrite that deletes it is dated by the record, not by that date
	c, _ = Decode(Record{TimeMs: 5000, Key: []byte(`{"keytype":"SCHEMA","subject":"s","version":2,"magic":1}`),
		Value: []byte(`{"subject":"s","version":2,"id":9,"schema":"x","deleted":false,"createTs":1000}`)})
	if c.TimeMs != 1000 || !c.Exact || c.CreatedMs != 1000 {
		t.Errorf("%+v", c)
	}
	c, _ = Decode(Record{Key: []byte(`{"keytype":"CLEAR_SUBJECT","subject":"s","magic":0}`), Value: []byte(`{"subject":"s"}`)})
	if c.Type != TypeClearSubject || c.Subject != "s" {
		t.Errorf("%+v", c)
	}
}
