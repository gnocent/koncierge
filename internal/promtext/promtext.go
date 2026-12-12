// Package promtext reads the text exposition format of Prometheus (version 0.0.4),
// the one that the jmx_exporter and the node_exporter serve, and fetches it over
// HTTP. It reads by hand what it needs (names, labels with their escapes, values)
// and nothing more: no types, no histogram assembly, no metadata, no OpenMetrics.
// A line that starts with "#" is ignored.
//
// The reader is tolerant: a line that does not parse is counted and skipped, the
// rest of the page is still read. It is also bounded: a page larger than the
// limit is an error, and a page whose last line has no line feed is taken for a
// truncated answer (that line is dropped and Stats.Truncated says so).
package promtext

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// DefaultMaxBytes bounds a page when the caller gives no limit: a node_exporter
// of a large machine, or a jmx_exporter with the generic rules of a big broker,
// stay far below it.
const DefaultMaxBytes = 16 << 20

// maxLineBytes bounds one line; a longer one is counted as invalid and skipped.
const maxLineBytes = 1 << 20

// ErrTooLarge is the error of a page larger than the limit. What the callback of
// Scan received before the error is incomplete and must be dropped.
var ErrTooLarge = errors.New("promtext: page larger than the limit")

// Label is one label of a series.
type Label struct{ Name, Value string }

// Sample is one series with its value.
type Sample struct {
	Name   string
	Labels []Label
	Value  float64
}

// Label returns the value of a label.
func (s Sample) Label(name string) (string, bool) {
	for _, l := range s.Labels {
		if l.Name == name {
			return l.Value, true
		}
	}
	return "", false
}

// Stats say what was read.
type Stats struct {
	Bytes   int64 // bytes read
	Lines   int   // lines that are not blank
	Samples int   // series delivered
	Skipped int   // invalid lines, skipped
	// FirstSkipped names the first invalid line ("line 12: missing value"), for the
	// message that the caller shows.
	FirstSkipped string
	// Truncated is true when the page ends in the middle of a line: that line was
	// dropped, and the answer was most likely cut.
	Truncated bool
}

// Scan reads a page of at most maxBytes (DefaultMaxBytes when it is not positive)
// and hands each series to fn, in the order of the page, without keeping any: a
// caller that wants a few series out of thousands does not pay for the others.
// The error is that of the reader, or ErrTooLarge; the Stats are those of what
// was read until then.
func Scan(r io.Reader, maxBytes int64, fn func(Sample)) (Stats, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	lr := &io.LimitedReader{R: r, N: maxBytes + 1}
	br := bufio.NewReaderSize(lr, 64<<10)
	var st Stats
	lineNo := 0

	skip := func(why string) {
		st.Skipped++
		if st.FirstSkipped == "" {
			st.FirstSkipped = fmt.Sprintf("line %d: %s", lineNo, why)
		}
	}
	handle := func(line string) {
		line = strings.TrimSpace(line)
		if line == "" {
			return
		}
		st.Lines++
		if line[0] == '#' {
			return
		}
		name, labels, value, err := parseSample(line)
		if err != nil {
			skip(err.Error())
			return
		}
		st.Samples++
		fn(Sample{Name: name, Labels: labels, Value: value})
	}

	buf := make([]byte, 0, 4096)
	for {
		var terminated, tooLong bool
		var err error
		buf, terminated, tooLong, err = readLine(br, buf)
		if terminated {
			lineNo++
			if tooLong {
				st.Lines++
				skip("line longer than the limit")
			} else {
				handle(string(buf))
			}
			continue
		}
		// The input ended, or failed, before a line feed.
		if err == io.EOF {
			err = nil
			if tooLong || len(bytes.TrimSpace(buf)) > 0 {
				// The last line has no line feed: the page was cut, and so was that line.
				st.Truncated = true
			}
		}
		st.Bytes = maxBytes + 1 - lr.N
		if err == nil && st.Bytes > maxBytes {
			err = ErrTooLarge
		}
		return st, err
	}
}

// readLine reads the next line into buf, without its line feed. A line longer
// than maxLineBytes is read to its end and reported as tooLong, with nothing
// kept. terminated is false when the input ended (err is then io.EOF) or failed
// before a line feed.
func readLine(br *bufio.Reader, buf []byte) (line []byte, terminated, tooLong bool, err error) {
	buf = buf[:0]
	for {
		chunk, e := br.ReadSlice('\n')
		if !tooLong {
			if len(buf)+len(chunk) > maxLineBytes {
				tooLong, buf = true, buf[:0]
			} else {
				buf = append(buf, chunk...)
			}
		}
		switch e {
		case nil:
			return bytes.TrimSuffix(buf, []byte("\n")), true, tooLong, nil
		case bufio.ErrBufferFull:
			continue
		default:
			return buf, false, tooLong, e
		}
	}
}

func isNameStart(c byte) bool {
	return c == '_' || c == ':' || (c|0x20 >= 'a' && c|0x20 <= 'z')
}

func isNameChar(c byte) bool { return isNameStart(c) || (c >= '0' && c <= '9') }

// parseSample reads `name{labels} value [timestamp]`. The timestamp is checked
// and dropped; a trailing comment (an OpenMetrics exemplar) is ignored.
func parseSample(line string) (string, []Label, float64, error) {
	i := 0
	for i < len(line) && isNameChar(line[i]) {
		i++
	}
	if i == 0 || !isNameStart(line[0]) {
		return "", nil, 0, errors.New("no metric name")
	}
	if i < len(line) && line[i] != '{' && line[i] != ' ' && line[i] != '\t' {
		return "", nil, 0, fmt.Errorf("unexpected %q after the name", line[i])
	}
	name := line[:i]
	var labels []Label
	rest := strings.TrimLeft(line[i:], " \t")
	if strings.HasPrefix(rest, "{") {
		var err error
		labels, rest, err = parseLabels(rest[1:])
		if err != nil {
			return "", nil, 0, err
		}
	}
	f := strings.Fields(rest)
	if len(f) == 0 {
		return "", nil, 0, errors.New("missing value")
	}
	// ParseFloat reads what a page can say (NaN, +Inf, -Inf, 1.5E10) and reports an
	// out-of-range number as ±Inf with an error, which is kept as the infinity.
	v, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		var ne *strconv.NumError
		if !errors.As(err, &ne) || ne.Err != strconv.ErrRange {
			return "", nil, 0, fmt.Errorf("invalid value %q", f[0])
		}
	}
	if len(f) > 1 && f[1][0] != '#' {
		if _, err := strconv.ParseInt(f[1], 10, 64); err != nil {
			return "", nil, 0, fmt.Errorf("invalid timestamp %q", f[1])
		}
		if len(f) > 2 && f[2][0] != '#' {
			return "", nil, 0, errors.New("unexpected text after the timestamp")
		}
	}
	return name, labels, v, nil
}

// parseLabels reads the labels after the opening brace, up to the closing one,
// and returns what follows it.
func parseLabels(s string) ([]Label, string, error) {
	var labels []Label
	for {
		s = strings.TrimLeft(s, " \t")
		if s == "" {
			return nil, "", errors.New("labels are not closed")
		}
		if s[0] == '}' {
			return labels, s[1:], nil
		}
		if s[0] == ',' { // tolerated: a trailing or a doubled comma
			s = s[1:]
			continue
		}
		i := 0
		for i < len(s) && isNameChar(s[i]) && s[i] != ':' {
			i++
		}
		if i == 0 || !isNameStart(s[0]) || s[0] == ':' {
			return nil, "", errors.New("invalid label name")
		}
		lname := s[:i]
		s = strings.TrimLeft(s[i:], " \t")
		if s == "" || s[0] != '=' {
			return nil, "", fmt.Errorf("label %s has no =", lname)
		}
		s = strings.TrimLeft(s[1:], " \t")
		if s == "" || s[0] != '"' {
			return nil, "", fmt.Errorf("label %s has no quoted value", lname)
		}
		val, after, err := unquote(s[1:])
		if err != nil {
			return nil, "", fmt.Errorf("label %s: %w", lname, err)
		}
		labels = append(labels, Label{lname, val})
		s = after
	}
}

// unquote reads a label value up to its closing quote. The escapes are \\, \"
// and \n; any other backslash is kept as written.
func unquote(s string) (string, string, error) {
	// Most values carry no escape.
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			return s[:i], s[i+1:], nil
		case '\\':
			return unquoteSlow(s)
		}
	}
	return "", "", errors.New("value is not closed")
}

func unquoteSlow(s string) (string, string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '"':
			return b.String(), s[i+1:], nil
		case '\\':
			if i+1 >= len(s) {
				return "", "", errors.New("value is not closed")
			}
			i++
			switch s[i] {
			case '\\', '"':
				b.WriteByte(s[i])
			case 'n':
				b.WriteByte('\n')
			default:
				b.WriteByte('\\')
				b.WriteByte(s[i])
			}
		default:
			b.WriteByte(c)
		}
	}
	return "", "", errors.New("value is not closed")
}
