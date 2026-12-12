package masking

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"unicode/utf8"

	"koncierge/internal/jsonindent"
)

// Object is a JSON object that keeps the order of its members, as the decoders
// write it: the masked message comes out with its keys where they were.
// Duplicate keys are kept as they came.
type Object []Member

// Member is a key and its value of an Object.
type Member struct {
	Key   string
	Value any
}

// ParseJSON decodes JSON text, the one a decoder gives or a plain JSON value
// is, into the tree the masking works on: Object (the order kept), []any,
// string, bool, nil, and json.Number for every number, so that an integer beyond
// 2^53 comes out as it went in. ok is false when b is not exactly one JSON value.
// The caller parses the whole text, before any cut for display.
func ParseJSON(b []byte) (v any, ok bool) {
	if !json.Valid(b) {
		return nil, false
	}
	p := parser{b: b}
	return p.value(), true
}

// parser reads text that json.Valid has accepted.
type parser struct {
	b []byte
	i int
}

func (p *parser) ws() {
	for p.i < len(p.b) {
		switch p.b[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func (p *parser) value() any {
	p.ws()
	switch p.b[p.i] {
	case '{':
		p.i++
		o := Object{}
		for {
			p.ws()
			if p.b[p.i] == '}' {
				p.i++
				return o
			}
			if p.b[p.i] == ',' {
				p.i++
				p.ws()
			}
			k := p.str()
			p.ws()
			p.i++ // the colon
			o = append(o, Member{k, p.value()})
		}
	case '[':
		p.i++
		a := []any{}
		for {
			p.ws()
			if p.b[p.i] == ']' {
				p.i++
				return a
			}
			if p.b[p.i] == ',' {
				p.i++
			}
			a = append(a, p.value())
		}
	case '"':
		return p.str()
	case 't':
		p.i += 4
		return true
	case 'f':
		p.i += 5
		return false
	case 'n':
		p.i += 4
		return nil
	}
	start := p.i
	for p.i < len(p.b) {
		c := p.b[p.i]
		if c >= '0' && c <= '9' || c == '-' || c == '+' || c == '.' || c == 'e' || c == 'E' {
			p.i++
			continue
		}
		break
	}
	return json.Number(p.b[start:p.i])
}

// str reads a string, the quotes included.
func (p *parser) str() string {
	start := p.i
	p.i++
	escaped := false
	for p.b[p.i] != '"' {
		if p.b[p.i] == '\\' {
			escaped = true
			p.i++
		}
		p.i++
	}
	p.i++
	raw := p.b[start:p.i]
	if !escaped && utf8.Valid(raw) {
		return string(raw[1 : len(raw)-1])
	}
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

// Marshal writes a tree in JSON, compact, the keys of an Object in their order,
// and without escaping what HTML would: as the decoders write. A map[string]any
// has its keys sorted.
func Marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	if err := appendJSON(&b, v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// MarshalIndent writes it as the decoders do, indented with two spaces.
func MarshalIndent(v any) ([]byte, error) {
	raw, err := Marshal(v)
	if err != nil {
		return nil, err
	}
	// Nested deeper than jsonindent.MaxDepth, the compact text.
	text, _, ok := jsonindent.Indent(raw)
	if !ok {
		return nil, errors.New("masking: the tree is not JSON")
	}
	return []byte(text), nil
}

func appendJSON(b *bytes.Buffer, v any) error {
	switch t := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(t))
	case string:
		writeString(b, t)
	case json.Number:
		b.WriteString(t.String())
	case Object:
		b.WriteByte('{')
		for i, m := range t {
			if i > 0 {
				b.WriteByte(',')
			}
			writeString(b, m.Key)
			b.WriteByte(':')
			if err := appendJSON(b, m.Value); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		for i, e := range t {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := appendJSON(b, e); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case map[string]any:
		return appendJSON(b, sortedObject(t))
	default:
		// The other numbers.
		if s, ok := numberText(v); ok {
			b.WriteString(s)
			return nil
		}
		return fmt.Errorf("masking: cannot write a %T", v)
	}
	return nil
}

// sortedObject gives a map as an Object with its keys in order.
func sortedObject(m map[string]any) Object {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	o := make(Object, len(keys))
	for i, k := range keys {
		o[i] = Member{k, m[k]}
	}
	return o
}

const hexDigits = "0123456789abcdef"

// writeString writes a JSON string, with no escape for <, > and &.
func writeString(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
			i++
		case c == '\n':
			b.WriteString(`\n`)
			i++
		case c == '\r':
			b.WriteString(`\r`)
			i++
		case c == '\t':
			b.WriteString(`\t`)
			i++
		case c < 0x20:
			b.WriteString(`\u00`)
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&0xf])
			i++
		case c < utf8.RuneSelf:
			b.WriteByte(c)
			i++
		default:
			r, size := utf8.DecodeRuneInString(s[i:])
			switch {
			case r == utf8.RuneError && size == 1:
				b.WriteString(`�`)
			case r == ' ' || r == ' ':
				b.WriteString(`\u202`)
				b.WriteByte(hexDigits[r&0xf])
			default:
				b.WriteString(s[i : i+size])
			}
			i += size
		}
	}
	b.WriteByte('"')
}
