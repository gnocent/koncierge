package decode

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/iskorotkov/avro/v2"
)

// fieldError is a value that the schema does not take, with where it is in the
// JSON: customer.birth, items[2].price. The path is empty for the value itself.
// msg cites the value that was refused, between the marks that shown and num put
// around it: Error says it as it is, Redacted takes it out.
type fieldError struct {
	path string
	msg  string
}

func (e *fieldError) Error() string { return marks.Replace(e.marked()) }

// marked is the text with the marks of the values still in it.
func (e *fieldError) marked() string {
	if e.path == "" {
		return e.msg
	}
	return e.path + ": " + e.msg
}

func bad(at, format string, args ...any) error {
	return &fieldError{at, fmt.Sprintf(format, args...)}
}

// The marks that bound a value in the text of a refusal. They are control characters that a
// value never holds as such: a string is quoted by shown, which writes them escaped.
const (
	valueOpen  = "\x1e"
	valueClose = "\x1f"
	// valueHidden takes the place of a value that Redacted took out.
	valueHidden = "(value hidden)"
)

var (
	marks     = strings.NewReplacer(valueOpen, "", valueClose, "")
	valueText = regexp.MustCompile(valueOpen + "[^" + valueClose + "]*" + valueClose)
)

// valueError is a refusal whose text cites what the person wrote, whatever the way it is
// worded by the library that refused it: redacted is what can be said without it.
type valueError struct {
	err      error
	redacted string
}

func (e *valueError) Error() string { return e.err.Error() }
func (e *valueError) Unwrap() error { return e.err }

// Redacted gives the text of a refusal to encode without the value that it cites: where it is
// (the path in the JSON) and what was expected of it stay, the value is replaced by "(value hidden)".
// It is what an approver reads of a message that they do not author, since the content of a
// message is not theirs to see (see Error for the whole text, which its author has).
func Redacted(err error) string {
	var f *fieldError
	if errors.As(err, &f) {
		return hidden(f.marked())
	}
	var v *valueError
	if errors.As(err, &v) {
		return v.redacted
	}
	return err.Error()
}

// markedText is the text of a refusal with its values marked, to be put inside another one.
func markedText(err error) string {
	var f *fieldError
	if errors.As(err, &f) {
		return f.marked()
	}
	return err.Error()
}

// authored marks a name that the author of a message wrote (a key of a map, a property unknown to the
// schema) as a value is, for Redacted to take it out of a path.
func authored(name string) string { return valueOpen + marks.Replace(name) + valueClose }

// hidden is a marked text without what the author wrote.
func hidden(text string) string { return valueText.ReplaceAllString(text, valueHidden) }

// sub is the path of a member of the object at at.
func sub(at, name string) string {
	if at == "" {
		return name
	}
	return at + "." + name
}

// shown writes a value of the JSON the way a sentence says it, between the marks of a value.
func shown(v any) string { return valueOpen + quoted(v) + valueClose }

// num writes a whole number that the person wrote, marked like shown.
func num(n int64) string { return valueOpen + strconv.FormatInt(n, 10) + valueClose }

func quoted(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return strconv.Quote(x)
	case []any:
		return "an array"
	case map[string]any:
		return "an object"
	}
	return fmt.Sprint(v)
}

// writeAvro writes a value, as json.Unmarshal gives it (numbers as json.Number),
// by its schema: the opposite of read, for what the reading of the values gives
// (a date as a time, a decimal as a string, uuid as a string) and for the
// plainer forms that logical types also take (see logical.go). at is the path
// of the value in the JSON, which the errors name.
func writeAvro(w *avro.Writer, s avro.Schema, v any, at string) error {
	if l := logicalOf(s); l != nil {
		if handled, err := writeLogical(w, s, l, v, at); handled {
			return err
		}
	}
	switch s.Type() {
	case avro.Ref:
		return writeAvro(w, s.(*avro.RefSchema).Schema(), v, at)
	case avro.Null:
		if v != nil {
			return bad(at, "%s is not null", shown(v))
		}
	case avro.Boolean:
		b, ok := v.(bool)
		if !ok {
			return bad(at, "%s is not a boolean", shown(v))
		}
		w.WriteBool(b)
	case avro.Int, avro.Long:
		n, err := whole(v)
		if err != nil {
			return bad(at, "%s is not a whole number", shown(v))
		}
		if s.Type() == avro.Int {
			if n < math.MinInt32 || n > math.MaxInt32 {
				return bad(at, "%s does not fit an int (32 bits)", num(n))
			}
			w.WriteInt(int32(n))
		} else {
			w.WriteLong(n)
		}
	case avro.Float, avro.Double:
		f, err := number(v)
		if err != nil {
			return bad(at, "%s is not a number", shown(v))
		}
		if s.Type() == avro.Float {
			w.WriteFloat(float32(f))
		} else {
			w.WriteDouble(f)
		}
	case avro.String:
		str, ok := v.(string)
		if !ok {
			return bad(at, "%s is not a string", shown(v))
		}
		w.WriteString(str)
	case avro.Bytes, avro.Fixed:
		str, ok := v.(string)
		if !ok {
			return bad(at, "%s is not a base64 string", shown(v))
		}
		b, err := base64.StdEncoding.DecodeString(str)
		if err != nil {
			return bad(at, "not base64 (%s)", valueOpen+err.Error()+valueClose)
		}
		if fx, ok := s.(*avro.FixedSchema); ok {
			if len(b) != fx.Size() {
				return bad(at, "a fixed of %d bytes is expected, not %s", fx.Size(), num(int64(len(b))))
			}
			_, _ = w.Write(b)
		} else {
			w.WriteBytes(b)
		}
	case avro.Enum:
		symbols := s.(*avro.EnumSchema).Symbols()
		str, _ := v.(string)
		if !slices.Contains(symbols, str) {
			list := symbols
			if len(list) > 20 {
				list = list[:20]
			}
			return bad(at, "%s is not a symbol of the enum (%s)", shown(v), strings.Join(list, ", "))
		}
		w.WriteInt(int32(slices.Index(symbols, str)))
	case avro.Array:
		items, ok := v.([]any)
		if !ok {
			return bad(at, "%s is not an array", shown(v))
		}
		if len(items) > 0 {
			w.WriteLong(int64(len(items)))
			for i, it := range items {
				if err := writeAvro(w, s.(*avro.ArraySchema).Items(), it, fmt.Sprintf("%s[%d]", at, i)); err != nil {
					return err
				}
			}
		}
		w.WriteLong(0)
	case avro.Map:
		m, ok := v.(map[string]any)
		if !ok {
			return bad(at, "%s is not an object", shown(v))
		}
		if len(m) > 0 {
			w.WriteLong(int64(len(m)))
			for _, k := range slices.Sorted(maps.Keys(m)) {
				w.WriteString(k)
				if err := writeAvro(w, s.(*avro.MapSchema).Values(), m[k], sub(at, authored(k))); err != nil {
					return err
				}
			}
		}
		w.WriteLong(0)
	case avro.Record:
		m, ok := v.(map[string]any)
		if !ok {
			return bad(at, "%s is not an object", shown(v))
		}
		fields := s.(*avro.RecordSchema).Fields()
		// A name that the schema does not have is a slip (a field with a default would
		// swallow it and write the default): it is refused.
		for _, k := range slices.Sorted(maps.Keys(m)) {
			if !slices.ContainsFunc(fields, func(f *avro.Field) bool { return f.Name() == k }) {
				return bad(sub(at, authored(k)), "not a field of the schema")
			}
		}
		for _, f := range fields {
			fv, set := m[f.Name()]
			if !set {
				if !f.HasDefault() {
					return bad(sub(at, f.Name()), "missing, and the schema gives no default")
				}
				fv = plain(f.Default(), f.Type())
			}
			if err := writeAvro(w, f.Type(), fv, sub(at, f.Name())); err != nil {
				return err
			}
		}
	case avro.Union:
		return writeUnion(w, s.(*avro.UnionSchema), v, at)
	default:
		return bad(at, "the type %s is not written", s.Type())
	}
	return nil
}

// writeUnion writes the branch that takes the value. With one branch besides
// null, the error is the one of that branch, with its path: it is the one that
// says what is wrong. With several, a string tries the branches of logical
// types first (a date, a uuid, a decimal) so that "2026-11-13" is a date when
// the union has one, and the error lists why each branch refused.
func writeUnion(w *avro.Writer, u *avro.UnionSchema, v any, at string) error {
	types := u.Types()
	if v == nil {
		for i, t := range types {
			if t.Type() == avro.Null {
				w.WriteLong(int64(i))
				return nil
			}
		}
		return bad(at, "null is not one of the branches of the union (%s)", branchNames(types))
	}
	var order []int
	for i, t := range types {
		if t.Type() != avro.Null {
			order = append(order, i)
		}
	}
	if len(order) == 1 {
		try := avro.NewWriter(nil, 0)
		if err := writeAvro(try, types[order[0]], v, at); err != nil {
			return err
		}
		w.WriteLong(int64(order[0]))
		_, _ = w.Write(try.Buffer())
		return nil
	}
	if _, isString := v.(string); isString {
		slices.SortStableFunc(order, func(a, b int) int {
			return logicalRank(types[a]) - logicalRank(types[b])
		})
	}
	var reasons []string
	for _, i := range order {
		try := avro.NewWriter(nil, 0)
		err := writeAvro(try, types[i], v, at)
		if err == nil {
			w.WriteLong(int64(i))
			_, _ = w.Write(try.Buffer())
			return nil
		}
		reasons = append(reasons, branchName(types[i])+": "+strings.TrimPrefix(markedText(err), at+": "))
	}
	return bad(at, "%s fits no branch of the union (%s)", shown(v), strings.Join(reasons, "; "))
}

// logicalRank puts the branches of logical types before the others.
func logicalRank(s avro.Schema) int {
	if r, ok := s.(*avro.RefSchema); ok {
		s = r.Schema()
	}
	if logicalOf(s) != nil {
		return 0
	}
	return 1
}

func branchNames(types []avro.Schema) string {
	names := make([]string, len(types))
	for i, t := range types {
		names[i] = branchName(t)
	}
	return strings.Join(names, ", ")
}

// branchName names a branch of a union: its logical type, its name, or its type.
func branchName(s avro.Schema) string {
	if l := logicalOf(s); l != nil {
		return string(l.Type())
	}
	if n, ok := s.(avro.NamedSchema); ok {
		return n.FullName()
	}
	return string(s.Type())
}

func number(v any) (float64, error) {
	switch x := v.(type) {
	case json.Number:
		return x.Float64()
	case float64:
		return x, nil
	case float32:
		return float64(x), nil
	case int:
		return float64(x), nil
	case int32:
		return float64(x), nil
	case int64:
		return float64(x), nil
	}
	return 0, errors.New("not a number")
}

func whole(v any) (int64, error) {
	switch x := v.(type) {
	case json.Number:
		return x.Int64()
	case int:
		return int64(x), nil
	case int32:
		return int64(x), nil
	case int64:
		return x, nil
	}
	f, err := number(v)
	if err != nil || f != math.Trunc(f) || math.Abs(f) >= 1<<63 {
		return 0, errors.New("not a whole number")
	}
	return int64(f), nil
}
