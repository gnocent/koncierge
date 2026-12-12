// Package jsonindent lays a JSON text out for a screen, with a bound: the indent grows with the
// depth, and a text that nests deep (a JSON of a message, a decoded Avro that recurses, a schema of
// a registry: all of them come from outside) would otherwise weigh many times what it says.
package jsonindent

import (
	"bytes"
	"encoding/json"
)

// MaxDepth is the deepest nesting of a JSON that is shown indented: beyond it the indent alone would
// outweigh the text, and nobody reads such a tree.
const MaxDepth = 32

// TooDeep says whether a JSON text that is valid nests its arrays and objects deeper than max.
func TooDeep[T ~string | ~[]byte](b T, max int) bool {
	depth, inString, escaped := 0, false, false
	for i := 0; i < len(b); i++ {
		switch c := b[i]; {
		case escaped:
			escaped = false
		case inString:
			inString, escaped = c != '"', c == '\\'
		case c == '"':
			inString = true
		case c == '{' || c == '[':
			if depth++; depth > max {
				return true
			}
		case c == '}' || c == ']':
			depth--
		}
	}
	return false
}

// Indent indents a JSON text that is valid, with two spaces. Nested deeper than MaxDepth it gives the
// compact text instead (deep is then true): 20 KB nested to 10,000 levels would give about 200 MB. ok
// is false when the text is not valid JSON.
func Indent(b []byte) (text string, deep, ok bool) {
	var buf bytes.Buffer
	if TooDeep(b, MaxDepth) {
		if json.Compact(&buf, b) != nil {
			return "", false, false
		}
		return buf.String(), true, true
	}
	if json.Indent(&buf, b, "", "  ") != nil {
		return "", false, false
	}
	return buf.String(), false, true
}
