package clusters

import (
	"encoding/binary"
	"encoding/json"
	"strconv"
	"strings"

	"koncierge/internal/masking"
	"koncierge/internal/registry/decode"
	"koncierge/internal/source"
)

// callerView is a message as the caller of a reading sees it: the key and the value after the decoding
// and the masking, the headers as the masking leaves them. The blocks of where are judged on it and on
// nothing else, so that a filter never tells what the masking hides. The JSON tree of the value is parsed
// once, whatever the number of blocks that look in it.
type callerView struct {
	rec        source.Record
	key, value seen
	mv         *maskView

	tree    any
	treeOK  bool
	treeSet bool
}

func newCallerView(rec source.Record, key, value seen, mv *maskView) *callerView {
	return &callerView{rec: rec, key: key, value: value, mv: mv}
}

func (v *callerView) valueTree() (any, bool) {
	if !v.treeSet {
		v.tree, v.treeOK = v.value.tree()
		v.treeSet = true
	}
	return v.tree, v.treeOK
}

// shownText is the text of a key or a value as the caller reads it.
func (s seen) shownText() string {
	switch {
	case s.forced != nil:
		return s.forced.text
	case s.hidden:
		return s.hiddenText
	case s.schema != nil:
		return s.text
	}
	return strings.ToValidUTF8(string(s.raw), "�")
}

// judge says whether the message passes the blocks: every block of and, and one of or when there are some.
// notJSON is set when it fails for want of a JSON value, where its blocks look in the fields.
func (w *whereSpec) judge(v *callerView) (ok, notJSON bool) {
	for i := range w.And {
		if fits, isJSON := judgeCond(&w.And[i], v); !fits {
			return false, !isJSON
		}
	}
	if len(w.Or) == 0 {
		return true, false
	}
	allNotJSON := true
	for i := range w.Or {
		fits, isJSON := judgeCond(&w.Or[i], v)
		if fits {
			return true, false
		}
		allNotJSON = allNotJSON && !isJSON
	}
	return false, allNotJSON
}

// judgeCond judges one block. isJSON is false when the block looks in the fields and the value is not JSON
// (the message fails, and a reading counts it apart). A side that the registry cannot decode for now is not
// judged: the message is kept, as with the other filters.
func judgeCond(c *whereCond, v *callerView) (fits, isJSON bool) {
	switch c.On {
	case onKey:
		return judgeKey(c, v), true
	case onHeader:
		return judgeHeader(c, v), true
	case onMessage:
		return judgeMessage(c, v), true
	case onValue:
		if v.value.pending {
			return true, true
		}
		if c.Op == opContains {
			return v.value.contains(c.text), true
		}
		tree, ok := v.valueTree()
		if !ok {
			return false, false
		}
		return treeHolds(tree, c.text), true
	case onField:
		if v.value.pending {
			return true, true
		}
		tree, ok := v.valueTree()
		if !ok {
			return false, false
		}
		return judgeField(c, tree), true
	}
	return false, true
}

func judgeKey(c *whereCond, v *callerView) bool {
	if c.Op == opNull {
		return v.rec.Key == nil
	}
	if v.key.pending {
		return true
	}
	switch c.Op {
	case opContains:
		return v.key.contains(c.text)
	case opEq:
		return strings.ToLower(v.key.shownText()) == c.text
	}
	return strings.ToLower(v.key.shownText()) != c.text // ne
}

func judgeHeader(c *whereCond, v *callerView) bool {
	var values []string
	for _, hd := range v.rec.Headers {
		if strings.EqualFold(hd.Key, c.Name) {
			text, _ := v.mv.headerOf(hd)
			values = append(values, strings.ToLower(text))
		}
	}
	switch c.Op {
	case opAbsent:
		return len(values) == 0
	case opPresent:
		return len(values) > 0
	}
	eq := false
	has := false
	for _, s := range values {
		eq = eq || s == c.text
		has = has || strings.Contains(s, c.text)
	}
	switch c.Op {
	case opEq:
		return eq
	case opNe:
		return !eq
	}
	return has // contains
}

// judgeField judges a block on a field of the JSON value. The names are compared ignoring the case, an
// array on the way is crossed and one element that fits is enough: ne and absent are the negation of eq and
// present, so that they hold where the field is not there.
func judgeField(c *whereCond, tree any) bool {
	switch c.Op {
	case opPresent:
		return reachField(tree, c.path, true, nil)
	case opAbsent:
		return !reachField(tree, c.path, true, nil)
	case opEq:
		return reachField(tree, c.path, false, func(n any) bool { s, ok := scalarText(n); return ok && s == c.text })
	case opNe:
		return !reachField(tree, c.path, false, func(n any) bool { s, ok := scalarText(n); return ok && s == c.text })
	case opContains:
		return reachField(tree, c.path, false, func(n any) bool { s, ok := scalarText(n); return ok && strings.Contains(s, c.text) })
	}
	// gt
	return reachField(tree, c.path, false, func(n any) bool {
		num, ok := n.(json.Number)
		if !ok {
			return false
		}
		f, err := strconv.ParseFloat(num.String(), 64)
		return err == nil && f > c.number
	})
}

// reachField follows the path from a node; where the path ends, the node is what is there (whatever: it is,
// null and containers included) or has to fit at.
func reachField(n any, path []string, whatever bool, at func(any) bool) bool {
	if len(path) == 0 && whatever {
		return true
	}
	if a, ok := n.([]any); ok {
		for _, e := range a {
			if reachField(e, path, whatever, at) {
				return true
			}
		}
		return false
	}
	if len(path) == 0 {
		return at(n)
	}
	o, ok := n.(masking.Object)
	if !ok {
		return false
	}
	for _, m := range o {
		if strings.EqualFold(m.Key, path[0]) && reachField(m.Value, path[1:], whatever, at) {
			return true
		}
	}
	return false
}

func judgeMessage(c *whereCond, v *callerView) bool {
	switch c.Op {
	case opSizeGe:
		return recordBytes(v.rec) >= c.size
	case opTombstone:
		return v.rec.Value == nil
	}
	if v.value.pending {
		return true
	}
	if c.Op == opSchemaID {
		return valueSchemaID(v) == c.id
	}
	return undecodable(v.value)
}

// valueSchemaID is the identifier of the schema of the value as the caller sees it: the one it was decoded
// with, or the one its header names; -1 for none (not in the wire format, or hidden by the masking).
func valueSchemaID(v *callerView) int {
	switch {
	case v.value.hidden && v.value.whole:
		// The masking first: a value hidden whole says nothing of the schema it was decoded with (the page shows none).
		return -1
	case v.value.internal:
		return -1 // a record of an internal topic of Kafka: its first byte is not the magic byte of the registry
	case v.value.schema != nil:
		return v.value.schema.ID
	case v.value.hidden || !decode.HasHeader(v.value.raw):
		return -1
	}
	return int(binary.BigEndian.Uint32(v.value.raw[1:5]))
}

// undecodable says that the value cannot be read, by the fault of the message: the registry knows its header
// and refuses it, or it begins like JSON and is not.
func undecodable(s seen) bool {
	switch {
	case s.hidden || s.schema != nil:
		return false
	case s.why != "":
		return true
	}
	return len(s.raw) > 0 && (s.raw[0] == '{' || s.raw[0] == '[') && !json.Valid(s.raw)
}
