package clusters

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"koncierge/internal/api"
)

// The bounds of the parameter where: a filter is typed blocks, not a language, and a request does not
// carry a program.
const (
	maxWhereAnd   = 8
	maxWhereOr    = 4
	maxWhereValue = 256
	maxWherePath  = 128
	maxWhereBytes = 4 << 10
)

// What a block of where looks at (on).
const (
	onKey     = "key"
	onValue   = "value"
	onField   = "field"
	onHeader  = "header"
	onMessage = "message"
)

// What a block asks (op). Each one goes with some of the things it looks at (see whereOps).
const (
	opEq            = "eq"
	opNe            = "ne"
	opContains      = "contains"
	opNull          = "null"
	opFieldsContain = "fields_contain"
	opGt            = "gt"
	opAbsent        = "absent"
	opPresent       = "present"
	opSizeGe        = "size_ge"
	opSchemaID      = "schema_id"
	opUndecodable   = "undecodable"
	opTombstone     = "tombstone"
	schemaNone      = "none"
)

const (
	whereNeedsValue  = true
	whereNoValueNeed = false
)

// whereOps says, for what a block looks at, the operators it takes and whether each one wants a value.
var whereOps = map[string]map[string]bool{
	onKey:     {opEq: whereNeedsValue, opNe: whereNeedsValue, opContains: whereNeedsValue, opNull: whereNoValueNeed},
	onValue:   {opContains: whereNeedsValue, opFieldsContain: whereNeedsValue},
	onField:   {opEq: whereNeedsValue, opNe: whereNeedsValue, opGt: whereNeedsValue, opContains: whereNeedsValue, opAbsent: whereNoValueNeed, opPresent: whereNoValueNeed},
	onHeader:  {opEq: whereNeedsValue, opNe: whereNeedsValue, opContains: whereNeedsValue, opAbsent: whereNoValueNeed, opPresent: whereNoValueNeed},
	onMessage: {opSizeGe: whereNeedsValue, opSchemaID: whereNeedsValue, opUndecodable: whereNoValueNeed, opTombstone: whereNoValueNeed},
}

// whereCond is one block of where: what it looks at (on), the name of the field (a path with dots) or of the
// header it aims at, the operator and its value.
type whereCond struct {
	On    string `json:"on"`
	Name  string `json:"name,omitempty"`
	Op    string `json:"op"`
	Value string `json:"value,omitempty"`

	// The value as the judgement uses it, set by parseWhere: the text in lower case, the number of gt and size_ge,
	// the identifier of schema_id (-1 for none), the path cut at the dots.
	text   string
	number float64
	size   int
	id     int
	path   []string
}

// whereSpec is the parameter where: every block of and must hold, and, when there are blocks in or, one
// of them. No expression, no nesting.
type whereSpec struct {
	And []whereCond `json:"and,omitempty"`
	Or  []whereCond `json:"or,omitempty"`
}

// parseWhere reads the parameter where and checks it strictly: nothing is guessed, a request that does not
// fit is a 400 that says which block and why. An empty parameter is no filter (nil).
func parseWhere(raw string) (*whereSpec, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	if len(raw) > maxWhereBytes {
		return nil, api.BadRequest(fmt.Sprintf("where is at most %d bytes", maxWhereBytes))
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	var w whereSpec
	if err := dec.Decode(&w); err != nil {
		return nil, api.BadRequest("where is not the object {\"and\":[…],\"or\":[…]} of blocks {on, name, op, value}: " + err.Error())
	}
	if dec.More() {
		return nil, api.BadRequest("where is one object")
	}
	if len(w.And) > maxWhereAnd {
		return nil, api.BadRequest(fmt.Sprintf("where holds at most %d blocks in and", maxWhereAnd))
	}
	if len(w.Or) > maxWhereOr {
		return nil, api.BadRequest(fmt.Sprintf("where holds at most %d blocks in or", maxWhereOr))
	}
	for i := range w.And {
		if err := w.And[i].prepare(); err != nil {
			return nil, api.BadRequest(fmt.Sprintf("where, and[%d]: %v", i, err))
		}
	}
	for i := range w.Or {
		if err := w.Or[i].prepare(); err != nil {
			return nil, api.BadRequest(fmt.Sprintf("where, or[%d]: %v", i, err))
		}
	}
	if len(w.And)+len(w.Or) == 0 {
		return nil, nil
	}
	return &w, nil
}

// prepare checks a block and sets what the judgement needs of it.
func (c *whereCond) prepare() error {
	ops, ok := whereOps[c.On]
	if !ok {
		return fmt.Errorf("on is key, value, field, header or message")
	}
	needsValue, ok := ops[c.Op]
	if !ok {
		return fmt.Errorf("%s has no operator %q", c.On, c.Op)
	}
	named := c.On == onField || c.On == onHeader
	switch {
	case named && c.Name == "":
		return fmt.Errorf("a %s block needs its name", c.On)
	case !named && c.Name != "":
		return fmt.Errorf("a %s block has no name", c.On)
	case len(c.Name) > maxWherePath:
		return fmt.Errorf("the name is at most %d characters", maxWherePath)
	case needsValue && c.Value == "":
		return fmt.Errorf("%s of %s needs a value", c.Op, c.On)
	case !needsValue && c.Value != "":
		return fmt.Errorf("%s of %s takes no value", c.Op, c.On)
	case len(c.Value) > maxWhereValue:
		return fmt.Errorf("the value is at most %d characters", maxWhereValue)
	}
	c.text = strings.ToLower(c.Value)
	if c.On == onField {
		c.path = strings.Split(strings.ToLower(c.Name), ".")
		for _, p := range c.path {
			if p == "" {
				return fmt.Errorf("the path of a field has no empty name")
			}
		}
	}
	switch c.Op {
	case opGt:
		n, err := strconv.ParseFloat(c.Value, 64)
		if err != nil {
			return fmt.Errorf("gt needs a number")
		}
		c.number = n
	case opSizeGe:
		n, err := strconv.Atoi(c.Value)
		if err != nil || n < 0 {
			return fmt.Errorf("size_ge needs a number of bytes")
		}
		c.size = n
	case opSchemaID:
		c.id = -1
		if c.Value != schemaNone {
			n, err := strconv.Atoi(c.Value)
			if err != nil || n < 0 {
				return fmt.Errorf("schema_id needs an identifier or %q", schemaNone)
			}
			c.id = n
		}
	}
	return nil
}

// reachesJSON says whether the blocks look in the fields of the value, which a reading counts apart
// when the value is not JSON (see filters.countsNotJSON).
func (w *whereSpec) reachesJSON() bool {
	if w == nil {
		return false
	}
	for _, group := range [][]whereCond{w.And, w.Or} {
		for _, c := range group {
			if c.On == onField || c.Op == opFieldsContain {
				return true
			}
		}
	}
	return false
}
