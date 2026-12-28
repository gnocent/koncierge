package decode

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/iskorotkov/avro/v2"
)

// The logical types of Avro, written from the form that the reading of a value
// gives (so that what is read can be edited and sent back) and from the plain
// forms that a person types:
//   - date: "2026-11-13" or "2026-11-13T00:00:00Z" (the reading), or the days since 1970;
//   - time-millis and time-micros: "13h4m5.123s" (the reading), "13:04:05.123", or the
//     milliseconds or microseconds since midnight;
//   - timestamp-millis and timestamp-micros: an RFC 3339 string (the reading), or the
//     milliseconds or microseconds since 1970;
//   - local-timestamp-millis and -micros (read as numbers): a number, or
//     "2026-11-13T10:00:00" with no zone;
//   - decimal, on bytes or on a fixed: a string such as "12.50" (the reading), or a JSON
//     number; more digits after the point than the scale says are refused, never rounded;
//   - uuid: a string.
//
// Anything finer than the unit of the type (a microsecond in a time-millis) is refused
// rather than cut. The duration type has no form here: it is written as a fixed, in base64.

// logicalOf gives the logical type of a schema, nil for none.
func logicalOf(s avro.Schema) avro.LogicalSchema {
	if lt, ok := s.(avro.LogicalTypeSchema); ok {
		return lt.Logical()
	}
	return nil
}

// writeLogical writes a value of a logical type. handled is false for a type that has no
// form here, which is then written as its underlying type.
func writeLogical(w *avro.Writer, s avro.Schema, l avro.LogicalSchema, v any, at string) (handled bool, err error) {
	switch l.Type() {
	case avro.Date:
		if s.Type() != avro.Int {
			return false, nil
		}
		n, err := dateDays(v)
		if err != nil {
			return true, bad(at, "%v", err)
		}
		w.WriteInt(int32(n))
	case avro.TimeMillis, avro.TimeMicros:
		unit, kind := time.Millisecond, avro.Int
		if l.Type() == avro.TimeMicros {
			unit, kind = time.Microsecond, avro.Long
		}
		if s.Type() != kind {
			return false, nil
		}
		n, err := timeOfDay(v, unit)
		if err != nil {
			return true, bad(at, "%v", err)
		}
		if kind == avro.Int {
			w.WriteInt(int32(n))
		} else {
			w.WriteLong(n)
		}
	case avro.TimestampMillis, avro.TimestampMicros, avro.LocalTimestampMillis, avro.LocalTimestampMicros:
		if s.Type() != avro.Long {
			return false, nil
		}
		unit := time.Millisecond
		if l.Type() == avro.TimestampMicros || l.Type() == avro.LocalTimestampMicros {
			unit = time.Microsecond
		}
		local := l.Type() == avro.LocalTimestampMillis || l.Type() == avro.LocalTimestampMicros
		n, err := instant(v, unit, local)
		if err != nil {
			return true, bad(at, "%v", err)
		}
		w.WriteLong(n)
	case avro.Decimal:
		dec, ok := l.(*avro.DecimalLogicalSchema)
		if !ok || (s.Type() != avro.Bytes && s.Type() != avro.Fixed) {
			return false, nil
		}
		raw, err := decimalBytes(v, dec)
		if err != nil {
			return true, bad(at, "%v", err)
		}
		if fx, ok := s.(*avro.FixedSchema); ok {
			if len(raw) > fx.Size() {
				return true, bad(at, "%s does not fit the fixed of %d bytes", shown(v), fx.Size())
			}
			raw = signExtend(raw, fx.Size())
			_, _ = w.Write(raw)
		} else {
			w.WriteBytes(raw)
		}
	case avro.UUID:
		if s.Type() != avro.String {
			return false, nil
		}
		str, ok := v.(string)
		if !ok {
			return true, bad(at, "%s is not a uuid (a string)", shown(v))
		}
		if !uuidText.MatchString(str) {
			return true, bad(at, "%s is not a uuid (8-4-4-4-12 hexadecimal digits)", shown(v))
		}
		w.WriteString(str)
	default:
		return false, nil
	}
	return true, nil
}

var uuidText = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// integer reads a JSON number that is a whole number.
func integer(v any) (int64, bool) {
	switch v.(type) {
	case json.Number, float64, int, int32, int64:
		n, err := whole(v)
		return n, err == nil
	}
	return 0, false
}

func dateDays(v any) (int64, error) {
	if n, ok := integer(v); ok {
		if n < math.MinInt32 || n > math.MaxInt32 {
			return 0, fmt.Errorf("%s days do not fit an int", num(n))
		}
		return n, nil
	}
	s, ok := v.(string)
	if !ok {
		return 0, fmt.Errorf("%s is not a date: a string such as \"2026-11-13\" or a number of days", shown(v))
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t, err = time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return 0, fmt.Errorf("%s is not a date: write 2026-11-13", shown(v))
		}
		if t = t.UTC(); t.Hour() != 0 || t.Minute() != 0 || t.Second() != 0 || t.Nanosecond() != 0 {
			return 0, fmt.Errorf("%s has a time of day: a date has none (write 2026-11-13)", shown(v))
		}
	}
	return t.Unix() / 86400, nil
}

var clockText = regexp.MustCompile(`^(\d{1,2}):(\d{2}):(\d{2})(?:\.(\d{1,9}))?$`)

// timeOfDay reads a time of day in units since midnight.
func timeOfDay(v any, unit time.Duration) (int64, error) {
	name := "millisecond"
	if unit == time.Microsecond {
		name = "microsecond"
	}
	day := int64(24 * time.Hour / unit)
	if n, ok := integer(v); ok {
		if n < 0 || n >= day {
			return 0, fmt.Errorf("%s is not a time of day (0 to %d %ss)", num(n), day-1, name)
		}
		return n, nil
	}
	s, ok := v.(string)
	if !ok {
		return 0, fmt.Errorf("%s is not a time of day: write 13:04:05 or a number of %ss", shown(v), name)
	}
	var d time.Duration
	if m := clockText.FindStringSubmatch(s); m != nil {
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		se, _ := strconv.Atoi(m[3])
		if h > 23 || mi > 59 || se > 59 {
			return 0, fmt.Errorf("%s is not a time of day", shown(s))
		}
		d = time.Duration(h)*time.Hour + time.Duration(mi)*time.Minute + time.Duration(se)*time.Second
		if f := m[4]; f != "" {
			ns, _ := strconv.Atoi(f + strings.Repeat("0", 9-len(f)))
			d += time.Duration(ns)
		}
	} else {
		var err error
		if d, err = time.ParseDuration(s); err != nil || strings.ContainsAny(s, "+-") {
			return 0, fmt.Errorf("%s is not a time of day: write 13:04:05 or 13h4m5s", shown(s))
		}
	}
	if d < 0 || d >= 24*time.Hour {
		return 0, fmt.Errorf("%s is not a time of day (under 24 hours)", shown(s))
	}
	if d%unit != 0 {
		return 0, fmt.Errorf("%s is finer than a %s", shown(s), name)
	}
	return int64(d / unit), nil
}

// instant reads a point in time in units since 1970. A local timestamp has no zone: it
// takes a number, or a wall-clock time with no zone (or Z).
func instant(v any, unit time.Duration, local bool) (int64, error) {
	name := "millisecond"
	if unit == time.Microsecond {
		name = "microsecond"
	}
	if n, ok := integer(v); ok {
		return n, nil
	}
	s, ok := v.(string)
	if !ok {
		return 0, fmt.Errorf("%s is not a timestamp: write 2026-11-13T10:00:00Z or a number of %ss since 1970", shown(v), name)
	}
	var t time.Time
	var err error
	if local {
		if t, err = time.Parse("2006-01-02T15:04:05.999999999", s); err != nil {
			t, err = time.Parse(time.RFC3339Nano, s)
			if _, off := t.Zone(); err == nil && off != 0 {
				return 0, fmt.Errorf("%s has a zone: a local timestamp has none (write 2026-11-13T10:00:00)", shown(s))
			}
		}
	} else {
		t, err = time.Parse(time.RFC3339Nano, s)
	}
	if err != nil {
		return 0, fmt.Errorf("%s is not a timestamp: write 2026-11-13T10:00:00Z (RFC 3339)", shown(s))
	}
	per := int64(time.Second / unit)
	if t.Nanosecond()%int(unit) != 0 {
		return 0, fmt.Errorf("%s is finer than a %s", shown(s), name)
	}
	sec := t.Unix()
	if sec > math.MaxInt64/per || sec < math.MinInt64/per {
		return 0, fmt.Errorf("%s is out of range", shown(s))
	}
	return sec*per + int64(t.Nanosecond())/int64(unit), nil
}

// decimalBytes gives the unscaled value of a decimal, as big-endian two's complement, with
// the fewest bytes that hold it.
func decimalBytes(v any, dec *avro.DecimalLogicalSchema) ([]byte, error) {
	var text string
	switch x := v.(type) {
	case string:
		text = x
	case json.Number:
		text = x.String()
	case float64:
		text = strconv.FormatFloat(x, 'f', -1, 64)
	default:
		if n, ok := integer(v); ok {
			text = strconv.FormatInt(n, 10)
			break
		}
		return nil, fmt.Errorf("%s is not a decimal: a string such as \"12.50\" or a number", shown(v))
	}
	scale := dec.Scale()
	if scale < 0 || scale > maxDecimalScale {
		return nil, fmt.Errorf("a decimal of scale %d is not written", scale)
	}
	if strings.ContainsAny(text, "/ _") || len(text) > 4*maxDecimalScale {
		return nil, fmt.Errorf("%s is not a decimal", shown(text))
	}
	r, ok := new(big.Rat).SetString(text)
	if !ok {
		return nil, fmt.Errorf("%s is not a decimal", shown(text))
	}
	r.Mul(r, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)))
	if !r.IsInt() {
		return nil, fmt.Errorf("%s has more digits after the point than the scale of %d: it is not rounded", shown(text), scale)
	}
	n := r.Num()
	if digits := len(strings.TrimPrefix(n.String(), "-")); dec.Precision() > 0 && digits > dec.Precision() {
		return nil, fmt.Errorf("%s has %s digits with the scale of %d, the precision is %d", shown(text), num(int64(digits)), scale, dec.Precision())
	}
	return twosComplement(n), nil
}

// twosComplement writes an integer on the fewest bytes, big-endian, sign included.
func twosComplement(n *big.Int) []byte {
	if n.Sign() >= 0 {
		b := n.Bytes()
		if len(b) == 0 || b[0]&0x80 != 0 {
			b = append([]byte{0}, b...)
		}
		return b
	}
	size := new(big.Int).Not(n).BitLen()/8 + 1
	mod := new(big.Int).Lsh(big.NewInt(1), uint(8*size))
	return mod.Add(mod, n).FillBytes(make([]byte, size))
}

// signExtend pads a two's complement value to size bytes.
func signExtend(b []byte, size int) []byte {
	if len(b) >= size {
		return b
	}
	pad := byte(0)
	if b[0]&0x80 != 0 {
		pad = 0xff
	}
	out := make([]byte, size)
	for i := range size - len(b) {
		out[i] = pad
	}
	copy(out[size-len(b):], b)
	return out
}
