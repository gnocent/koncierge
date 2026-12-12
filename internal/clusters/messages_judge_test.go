package clusters

import (
	"testing"

	"koncierge/internal/source"
)

// view builds a message as the caller sees it, with no registry: the bytes are what is read.
func asSeen(key, value string, headers ...string) *callerView {
	rec := source.Record{Partition: 1, Offset: 7}
	if key != "-" {
		rec.Key = []byte(key)
	}
	if value != "-" {
		rec.Value = []byte(value)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		rec.Headers = append(rec.Headers, source.Header{Key: headers[i], Value: []byte(headers[i+1])})
	}
	return newCallerView(rec, seen{raw: rec.Key}, seen{raw: rec.Value}, nil)
}

func cond(t *testing.T, on, name, op, value string) *whereCond {
	t.Helper()
	c := &whereCond{On: on, Name: name, Op: op, Value: value}
	if err := c.prepare(); err != nil {
		t.Fatalf("%s %s %s: %v", on, op, value, err)
	}
	return c
}

func TestJudgeCond(t *testing.T) {
	const order = `{"id":"O1","amount":120.5,"customer":{"country":"FR","tags":["vip","new"]},"note":null,"items":[{"sku":"A"},{"sku":"B"}]}`
	for _, tc := range []struct {
		name         string
		v            *callerView
		on, nm, op   string
		value        string
		fits, isJSON bool
	}{
		{"key eq, case ignored", asSeen("Order-1", order), "key", "", "eq", "order-1", true, true},
		{"key eq differs", asSeen("Order-1", order), "key", "", "eq", "order", false, true},
		{"key ne", asSeen("Order-1", order), "key", "", "ne", "order", true, true},
		{"key contains", asSeen("Order-1", order), "key", "", "contains", "DER-", true, true},
		{"key null", asSeen("-", order), "key", "", "null", "", true, true},
		{"empty key is not null", asSeen("", order), "key", "", "null", "", false, true},
		{"value contains the text as shown", asSeen("k", order), "value", "", "contains", `"country"`, true, true},
		{"value fields contain, never the names", asSeen("k", order), "value", "", "fields_contain", "country", false, true},
		{"value fields contain a value", asSeen("k", order), "value", "", "fields_contain", "vip", true, true},
		{"value fields contain, not JSON", asSeen("k", "plain"), "value", "", "fields_contain", "plain", false, false},
		{"field eq crosses the path", asSeen("k", order), "field", "customer.country", "eq", "fr", true, true},
		{"field eq an element of an array", asSeen("k", order), "field", "items.sku", "eq", "b", true, true},
		{"field eq in an array of scalars", asSeen("k", order), "field", "customer.tags", "eq", "new", true, true},
		{"field eq, names ignore the case", asSeen("k", order), "field", "Customer.COUNTRY", "eq", "FR", true, true},
		{"field eq differs", asSeen("k", order), "field", "customer.country", "eq", "de", false, true},
		{"field ne", asSeen("k", order), "field", "customer.country", "ne", "de", true, true},
		{"field ne is true where absent", asSeen("k", order), "field", "nothing", "ne", "de", true, true},
		{"field ne is false when equal", asSeen("k", order), "field", "customer.country", "ne", "fr", false, true},
		{"field gt on a number", asSeen("k", order), "field", "amount", "gt", "100", true, true},
		{"field gt not reached", asSeen("k", order), "field", "amount", "gt", "120.5", false, true},
		{"field gt on a string is no number", asSeen("k", order), "field", "id", "gt", "1", false, true},
		{"field contains", asSeen("k", order), "field", "customer.country", "contains", "F", true, true},
		{"field present", asSeen("k", order), "field", "customer", "present", "", true, true},
		{"field present on null", asSeen("k", order), "field", "note", "present", "", true, true},
		{"field absent", asSeen("k", order), "field", "nothing", "absent", "", true, true},
		{"field absent but there", asSeen("k", order), "field", "note", "absent", "", false, true},
		{"field on a value that is not JSON", asSeen("k", "plain"), "field", "a", "absent", "", false, false},
		{"field ne on a value that is not JSON", asSeen("k", "plain"), "field", "a", "ne", "x", false, false},
		{"header eq", asSeen("k", order, "Trace", "abc"), "header", "trace", "eq", "ABC", true, true},
		{"header ne is true where absent", asSeen("k", order), "header", "trace", "ne", "abc", true, true},
		{"header ne", asSeen("k", order, "trace", "abc"), "header", "trace", "ne", "abc", false, true},
		{"header contains", asSeen("k", order, "trace", "abcdef"), "header", "trace", "contains", "cd", true, true},
		{"header absent", asSeen("k", order, "other", "1"), "header", "trace", "absent", "", true, true},
		{"header present twice", asSeen("k", order, "trace", "a", "trace", "b"), "header", "trace", "eq", "b", true, true},
		{"size ge", asSeen("abc", "defg", "h", "ij"), "message", "", "size_ge", "10", true, true},
		{"size ge not reached", asSeen("abc", "defg", "h", "ij"), "message", "", "size_ge", "11", false, true},
		{"tombstone", asSeen("k", "-"), "message", "", "tombstone", "", true, true},
		{"not a tombstone", asSeen("k", ""), "message", "", "tombstone", "", false, true},
		{"no schema", asSeen("k", order), "message", "", "schema_id", "none", true, true},
		{"a schema by its header", asSeen("k", "\x00\x00\x00\x00\x2a{"), "message", "", "schema_id", "42", true, true},
		{"another schema", asSeen("k", "\x00\x00\x00\x00\x2a{"), "message", "", "schema_id", "43", false, true},
		{"a schema is not none", asSeen("k", "\x00\x00\x00\x00\x2a{"), "message", "", "schema_id", "none", false, true},
		{"undecodable: begins like JSON", asSeen("k", `{"a":`), "message", "", "undecodable", "", true, true},
		{"decodable JSON", asSeen("k", order), "message", "", "undecodable", "", false, true},
		{"plain text is no undecodable", asSeen("k", "hello"), "message", "", "undecodable", "", false, true},
	} {
		c := cond(t, tc.on, tc.nm, tc.op, tc.value)
		fits, isJSON := judgeCond(c, tc.v)
		if fits != tc.fits || isJSON != tc.isJSON {
			t.Errorf("%s: fits %v, isJSON %v; want %v, %v", tc.name, fits, isJSON, tc.fits, tc.isJSON)
		}
	}
}

// A registry that does not answer judges nothing: the message is kept; the registry that refuses the
// bytes makes it undecodable.
func TestJudgeUndecodableAndPending(t *testing.T) {
	refused := asSeen("k", "x")
	refused.value = seen{raw: []byte("x"), why: "unknown schema id 9"}
	if fits, _ := judgeCond(cond(t, "message", "", "undecodable", ""), refused); !fits {
		t.Error("a registry that refuses the bytes: undecodable")
	}
	mute := asSeen("k", "x")
	mute.value = seen{raw: []byte("x"), why: "timeout", pending: true}
	mute.key = seen{raw: []byte("k"), why: "timeout", pending: true}
	for _, c := range []*whereCond{
		cond(t, "message", "", "undecodable", ""), cond(t, "message", "", "schema_id", "3"),
		cond(t, "value", "", "contains", "zzz"), cond(t, "field", "a", "eq", "1"), cond(t, "key", "", "eq", "zzz"),
	} {
		if fits, isJSON := judgeCond(c, mute); !fits || !isJSON {
			t.Errorf("%s %s on a silent registry: fits %v, isJSON %v; want the message kept", c.On, c.Op, fits, isJSON)
		}
	}
	// What does not need the registry is judged all the same.
	if fits, _ := judgeCond(cond(t, "key", "", "null", ""), mute); fits {
		t.Error("a key that is not null, on a silent registry, is not null")
	}
}

func TestJudgeGroups(t *testing.T) {
	v := asSeen("k", `{"a":1,"b":"x"}`, "h", "1")
	and := func(cs ...*whereCond) *whereSpec {
		w := &whereSpec{}
		for _, c := range cs {
			w.And = append(w.And, *c)
		}
		return w
	}
	yes, no := cond(t, "field", "a", "eq", "1"), cond(t, "field", "a", "eq", "2")
	if ok, _ := and(yes, yes).judge(v); !ok {
		t.Error("and: all hold")
	}
	if ok, _ := and(yes, no).judge(v); ok {
		t.Error("and: one fails")
	}
	w := and(yes)
	w.Or = []whereCond{*no, *cond(t, "header", "h", "present", "")}
	if ok, _ := w.judge(v); !ok {
		t.Error("and with an or: one of the or holds")
	}
	w.Or = []whereCond{*no, *cond(t, "header", "z", "present", "")}
	if ok, _ := w.judge(v); ok {
		t.Error("and with an or: none of the or holds")
	}
	only := &whereSpec{Or: []whereCond{*no, *yes}}
	if ok, _ := only.judge(v); !ok {
		t.Error("or alone: one holds")
	}
	// Not JSON: counted apart only when every block that failed looks in the fields.
	text := asSeen("k", "plain")
	if ok, notJSON := and(yes).judge(text); ok || !notJSON {
		t.Errorf("not JSON: %v %v", ok, notJSON)
	}
	if ok, notJSON := and(cond(t, "key", "", "eq", "z")).judge(text); ok || notJSON {
		t.Errorf("a key that does not fit is not a value that is not JSON: %v %v", ok, notJSON)
	}
	mixed := &whereSpec{Or: []whereCond{*yes, *cond(t, "key", "", "eq", "z")}}
	if ok, notJSON := mixed.judge(text); ok || notJSON {
		t.Errorf("or with a block that is not about the fields: %v %v", ok, notJSON)
	}
}

// The tree of the value is parsed once for all the blocks.
func TestJudgeParsesTheTreeOnce(t *testing.T) {
	v := asSeen("k", `{"a":1}`)
	v.valueTree()
	first := v.treeSet
	if !first {
		t.Fatal("the tree is kept")
	}
	v.value.raw = []byte("changed after the first look")
	if _, ok := v.valueTree(); !ok {
		t.Error("the tree was parsed again")
	}
}

// A value the masking hides whole tells nothing of the schema it was decoded with: the block « identifiant de
// schéma » sees none (the masking first); a value hidden in part keeps its schema, which the page shows.
func TestJudgeSchemaIDMasked(t *testing.T) {
	decoded := func(hidden, whole bool) *callerView {
		v := asSeen("k", "\x00\x00\x00\x00\x2a{}")
		v.value = seen{raw: []byte("\x00\x00\x00\x00\x2a{}"), text: `{"a":1}`, schema: &shownSchema{ID: 42, Type: "AVRO"}, hidden: hidden, whole: whole, hiddenText: "***"}
		return v
	}
	for _, tc := range []struct {
		name  string
		v     *callerView
		value string
		fits  bool
	}{
		{"decoded, not masked: its id", decoded(false, false), "42", true},
		{"hidden whole: not its id", decoded(true, true), "42", false},
		{"hidden whole: it has none", decoded(true, true), "none", true},
		{"hidden in part: its id is still said", decoded(true, false), "42", true},
	} {
		if fits, _ := judgeCond(cond(t, "message", "", "schema_id", tc.value), tc.v); fits != tc.fits {
			t.Errorf("%s: fits %v, want %v", tc.name, fits, tc.fits)
		}
	}
}
