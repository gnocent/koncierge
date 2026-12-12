package decode

import (
	"regexp"
	"slices"
	"strings"
)

// The serializer of Confluent (KafkaProtobufSerializer, Schema Registry 7.9.1) registers a map field of a
// Java class as protoc turns it inside the descriptor: a repeated field of a nested message with the option
// map_entry. Confluent's own parser reads that, the compiler of Koncierge does not ("map_entry option should
// not be set explicitly; use map type instead"), and the whole file was refused. foldMapEntries gives such a
// text the form that every compiler accepts, which describes the same bytes: map<K, V> in place of the
// repeated entry and of its message. A proto2 schema writes optional before the key and the value.
var mapEntryMessage = regexp.MustCompile(`(?s)\bmessage\s+(\w+)\s*\{\s*option\s+map_entry\s*=\s*true\s*;\s*(?:optional\s+)?([\w.]+)\s+key\s*=\s*1\s*(?:\[[^\]]*\])?\s*;\s*(?:optional\s+)?([\w.]+)\s+value\s*=\s*2\s*(?:\[[^\]]*\])?\s*;\s*\}`)

var (
	messageStart = regexp.MustCompile(`\bmessage\s+(\w+)\s*\{`)
	packageName  = regexp.MustCompile(`\bpackage\s+([\w.]+)\s*;`)
)

// foldMapEntries gives the text with its map entries folded into map fields. A text with no explicit entry, or
// whose entry no field repeats, is given back as it is: the compiler then says what is wrong.
//
// The field that repeats an entry is the one of the message that holds the entry, at the same level of
// nesting, and whose type, when it is qualified, names that message: the nested messages follow the fields in
// the form of Confluent, so that the nearest field in the text is as likely the one of the next message, and two
// messages may each have an entry of the same name. The structure is read on a copy of the text without its
// comments and strings, where the positions are the same.
func foldMapEntries(text string) string {
	if !strings.Contains(text, "map_entry") {
		return text
	}
	for {
		code := blanked(text)
		m := mapEntryMessage.FindStringSubmatchIndex(code)
		if m == nil {
			return text
		}
		name, key, value := text[m[2]:m[3]], text[m[4]:m[5]], text[m[6]:m[7]]
		path, from, to, ok := enclosing(code, m[0])
		if !ok {
			return text
		}
		scope := path
		if p := packageName.FindStringSubmatch(code); p != nil {
			scope = slices.Concat(strings.Split(p[1], "."), path)
		}
		field := regexp.MustCompile(`\brepeated\s+(\.?(?:\w+\.)*)` + regexp.QuoteMeta(name) + `\s+(\w+)\s*=\s*(\d+)\s*((?:\[[^\]]*\])?)\s*;`)
		var f []int
		for _, c := range field.FindAllStringSubmatchIndex(ownLevel(code[from:to]), -1) {
			if names(code[from+c[2]:from+c[3]], scope) {
				f = c
				break
			}
		}
		if f == nil {
			return text
		}
		for i := range f {
			f[i] += from
		}
		fold := "map<" + key + ", " + value + "> " + text[f[4]:f[5]] + " = " + text[f[6]:f[7]]
		if opts := text[f[8]:f[9]]; opts != "" {
			fold += " " + opts
		}
		fold += ";"
		// The later of the two places is changed first, so that the other keeps its position.
		if m[0] > f[1] {
			text = text[:m[0]] + text[m[1]:]
			text = text[:f[0]] + fold + text[f[1]:]
		} else {
			text = text[:f[0]] + fold + text[f[1]:]
			text = text[:m[0]] + text[m[1]:]
		}
	}
}

// blanked gives the text with its comments and the inside of its strings replaced by spaces, so that a brace
// or a keyword in them is none; the line breaks and the positions are kept.
func blanked(text string) string {
	b := []byte(text)
	blank := func(from, to int) {
		for i := from; i < to; i++ {
			if b[i] != '\n' {
				b[i] = ' '
			}
		}
	}
	for i := 0; i < len(b); i++ {
		switch c := b[i]; {
		case c == '/' && i+1 < len(b) && b[i+1] == '/':
			end := strings.IndexByte(text[i:], '\n')
			if end < 0 {
				end = len(text) - i
			}
			blank(i, i+end)
			i += end
		case c == '/' && i+1 < len(b) && b[i+1] == '*':
			end := len(b)
			if k := strings.Index(text[i+2:], "*/"); k >= 0 {
				end = i + 2 + k + 2
			}
			blank(i, end)
			i = end - 1
		case c == '"' || c == '\'':
			j := i + 1
			for j < len(b) && b[j] != c && b[j] != '\n' {
				if b[j] == '\\' {
					j++
				}
				j++
			}
			j = min(j, len(b))
			blank(i+1, j)
			i = j
		}
	}
	return string(b)
}

// enclosing finds the message that holds the position at of a text read by blanked: the names of the
// messages it is nested in, from the outermost to itself, and the part between its braces.
func enclosing(code string, at int) (path []string, from, to int, ok bool) {
	named := map[int]string{} // the braces that open a message, with its name
	for _, m := range messageStart.FindAllStringSubmatchIndex(code, -1) {
		named[m[1]-1] = code[m[2]:m[3]]
	}
	type block struct {
		message string // empty when the block is not a message
		at      int
	}
	var open []block
	for i := 0; i < at; i++ {
		switch code[i] {
		case '{':
			open = append(open, block{message: named[i], at: i})
		case '}':
			if len(open) > 0 {
				open = open[:len(open)-1]
			}
		}
	}
	if len(open) == 0 || open[len(open)-1].message == "" {
		return nil, 0, 0, false
	}
	for _, b := range open {
		if b.message != "" {
			path = append(path, b.message)
		}
	}
	from = open[len(open)-1].at + 1
	for depth, i := 0, at; i < len(code); i++ {
		switch code[i] {
		case '{':
			depth++
		case '}':
			if depth == 0 {
				return path, from, i, true
			}
			depth--
		}
	}
	return nil, 0, 0, false
}

// ownLevel gives the body of a message with what is nested in it, braces included, replaced by spaces: the
// fields that remain are the fields of the message itself.
func ownLevel(body string) string {
	b := []byte(body)
	depth := 0
	for i, c := range b {
		switch {
		case c == '{':
			depth++
			b[i] = ' '
		case c == '}':
			depth--
			b[i] = ' '
		case depth > 0 && c != '\n':
			b[i] = ' '
		}
	}
	return string(b)
}

// names says whether the qualifier written before the name of an entry (".eco.Counts.", "Counts.", or none)
// can be that of the message at scope, its package then its path: a qualifier that starts with a dot is
// whole, any other may leave out the outer names, as the scopes around the field are searched for its first.
func names(qualifier string, scope []string) bool {
	if qualifier == "" {
		return true
	}
	var parts []string
	if q := strings.Trim(qualifier, "."); q != "" {
		parts = strings.Split(q, ".")
	}
	if strings.HasPrefix(qualifier, ".") {
		return slices.Equal(parts, scope)
	}
	return len(parts) <= len(scope) && slices.Equal(parts, scope[len(scope)-len(parts):])
}

// FoldMapEntries is foldMapEntries for the packages that compile a Protobuf text of the registry as the decoder does.
func FoldMapEntries(text string) string { return foldMapEntries(text) }
