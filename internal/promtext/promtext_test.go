package promtext

import (
	"errors"
	"io"
	"math"
	"reflect"
	"strings"
	"testing"
)

// page is a whole page, kept by parse for the assertions.
type page struct {
	Samples []Sample
	Stats   Stats
}

// parse reads a whole page with Scan.
func parse(r io.Reader, maxBytes int64) (page, error) {
	var p page
	var err error
	p.Stats, err = Scan(r, maxBytes, func(s Sample) { p.Samples = append(p.Samples, s) })
	return p, err
}

func TestParseSamples(t *testing.T) {
	cases := []struct {
		name string
		line string
		want Sample
	}{
		{"bare series", "up 1", Sample{Name: "up", Value: 1}},
		{"labels", `http_requests_total{method="post",code="200"} 1027`,
			Sample{Name: "http_requests_total", Labels: []Label{{"method", "post"}, {"code", "200"}}, Value: 1027}},
		{"timestamp is dropped", `up 1 1395066363000`, Sample{Name: "up", Value: 1}},
		{"negative timestamp", `up 1 -3982045`, Sample{Name: "up", Value: 1}},
		{"exponent from Java", `jvm_memory 5.36870912E8`, Sample{Name: "jvm_memory", Value: 536870912}},
		{"negative", `delta -3.5`, Sample{Name: "delta", Value: -3.5}},
		{"plus Inf", `x +Inf`, Sample{Name: "x", Value: math.Inf(1)}},
		{"minus Inf", `x -Inf`, Sample{Name: "x", Value: math.Inf(-1)}},
		{"out of range is infinite", `x 1e999`, Sample{Name: "x", Value: math.Inf(1)}},
		{"colon in the name", `job:rate5m 2`, Sample{Name: "job:rate5m", Value: 2}},
		{"spaces around the labels", `m{ a = "1" , b="2" } 3`,
			Sample{Name: "m", Labels: []Label{{"a", "1"}, {"b", "2"}}, Value: 3}},
		{"trailing comma", `m{a="1",} 3`, Sample{Name: "m", Labels: []Label{{"a", "1"}}, Value: 3}},
		{"empty braces", `m{} 3`, Sample{Name: "m", Value: 3}},
		{"empty value", `m{a=""} 3`, Sample{Name: "m", Labels: []Label{{"a", ""}}, Value: 3}},
		{"escaped quote", `m{a="say \"hi\""} 1`, Sample{Name: "m", Labels: []Label{{"a", `say "hi"`}}, Value: 1}},
		{"escaped backslash", `m{path="C:\\temp\\x"} 1`, Sample{Name: "m", Labels: []Label{{"path", `C:\temp\x`}}, Value: 1}},
		{"escaped line feed", `m{a="one\ntwo"} 1`, Sample{Name: "m", Labels: []Label{{"a", "one\ntwo"}}, Value: 1}},
		{"unknown escape is kept", `m{a="x\ty"} 1`, Sample{Name: "m", Labels: []Label{{"a", `x\ty`}}, Value: 1}},
		{"braces, commas and equals in a value", `m{a="{b=\"1\",c}"} 1`, Sample{Name: "m", Labels: []Label{{"a", `{b="1",c}`}}, Value: 1}},
		{"non-ASCII value", `m{mount="/données"} 1`, Sample{Name: "m", Labels: []Label{{"mount", "/données"}}, Value: 1}},
		{"exemplar is ignored", `b{le="1"} 5 # {trace_id="x"} 0.5`, Sample{Name: "b", Labels: []Label{{"le", "1"}}, Value: 5}},
		{"tab separated", "up\t1", Sample{Name: "up", Value: 1}},
		{"carriage return", "up 1\r", Sample{Name: "up", Value: 1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := parse(strings.NewReader(c.line+"\n"), 0)
			if err != nil {
				t.Fatal(err)
			}
			if p.Stats.Skipped != 0 || len(p.Samples) != 1 {
				t.Fatalf("got %d samples, %d skipped (%s)", len(p.Samples), p.Stats.Skipped, p.Stats.FirstSkipped)
			}
			got := p.Samples[0]
			if got.Name != c.want.Name || got.Value != c.want.Value || !reflect.DeepEqual(got.Labels, c.want.Labels) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestNaNIsKept(t *testing.T) {
	p, err := parse(strings.NewReader("a NaN\nb nan\n"), 0)
	if err != nil || len(p.Samples) != 2 {
		t.Fatalf("%v %+v", err, p)
	}
	for _, s := range p.Samples {
		if !math.IsNaN(s.Value) {
			t.Fatalf("%s is %v, want NaN", s.Name, s.Value)
		}
	}
}

func TestInvalidLinesAreCountedAndSkipped(t *testing.T) {
	page := strings.Join([]string{
		`good_one 1`,
		`1bad_name 2`,
		`no_value`,
		`bad_value abc`,
		`good_two{a="1"} 2`,
		`unclosed{a="1" 3`,
		`unclosed_value{a="1} 3`,
		`no_equals{a} 3`,
		`unquoted{a=1} 3`,
		`bad_time 1 12x`,
		`extra 1 123 456`,
		`{a="1"} 3`,
		`glued!name 1`,
		`good_three 3`,
	}, "\n") + "\n"
	p, err := parse(strings.NewReader(page), 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range p.Samples {
		names = append(names, s.Name)
	}
	if want := []string{"good_one", "good_two", "good_three"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("read %v, want %v", names, want)
	}
	if p.Stats.Skipped != 11 || p.Stats.Lines != 14 || p.Stats.Samples != 3 {
		t.Fatalf("stats %+v", p.Stats)
	}
	if !strings.HasPrefix(p.Stats.FirstSkipped, "line 2:") {
		t.Fatalf("first skipped: %q", p.Stats.FirstSkipped)
	}
}

func TestCommentsBlankLinesAndLineEndings(t *testing.T) {
	page := "# HELP up whether the target is up\r\n" +
		"# TYPE up gauge\r\n" +
		"\r\n" +
		"   \n" +
		"#just a comment\n" +
		"up 1\r\n" +
		"# EOF\n"
	p, err := parse(strings.NewReader(page), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Samples) != 1 || p.Stats.Skipped != 0 || p.Stats.Truncated {
		t.Fatalf("%+v", p)
	}
	if p.Stats.Lines != 5 {
		t.Fatalf("lines %d, want 5 (blank lines are not counted)", p.Stats.Lines)
	}
}

func TestALastLineWithoutLineFeedIsATruncatedAnswer(t *testing.T) {
	p, err := parse(strings.NewReader("a 1\nb 2\nc 3"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Samples) != 2 || !p.Stats.Truncated {
		t.Fatalf("got %d samples, truncated=%v; the cut line must be dropped and flagged", len(p.Samples), p.Stats.Truncated)
	}
	p, err = parse(strings.NewReader("a 1\nb 2\n"), 0)
	if err != nil || len(p.Samples) != 2 || p.Stats.Truncated {
		t.Fatalf("a complete page: %v %+v", err, p.Stats)
	}
	p, _ = parse(strings.NewReader("a 1\n\n  "), 0)
	if p.Stats.Truncated {
		t.Fatal("trailing blanks are not a truncated line")
	}
}

func TestAPageLargerThanTheLimitIsAnError(t *testing.T) {
	page := strings.Repeat("metric_name 1\n", 100) // 1400 bytes
	if _, err := parse(strings.NewReader(page), 1400); err != nil {
		t.Fatalf("a page of exactly the limit: %v", err)
	}
	p, err := parse(strings.NewReader(page), 1399)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	if p.Stats.Bytes <= 1399 {
		t.Fatalf("bytes %d", p.Stats.Bytes)
	}
	// An endless source stops at the limit.
	_, err = parse(endless{}, 1<<16)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("endless source: %v", err)
	}
}

type endless struct{}

func (endless) Read(b []byte) (int, error) {
	n := copy(b, "metric_name 1\n")
	return n, nil
}

func TestALineLongerThanTheLimitIsSkipped(t *testing.T) {
	long := "big{a=\"" + strings.Repeat("x", maxLineBytes+10) + "\"} 1\n"
	p, err := parse(strings.NewReader("a 1\n"+long+"b 2\n"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Samples) != 2 || p.Stats.Skipped != 1 || !strings.Contains(p.Stats.FirstSkipped, "longer") {
		t.Fatalf("%d samples, %+v", len(p.Samples), p.Stats)
	}
	// A line below the bound but above the read buffer is read whole.
	mid := "mid{a=\"" + strings.Repeat("y", 200<<10) + "\"} 7\n"
	p, err = parse(strings.NewReader(mid+"after 1\n"), 0)
	if err != nil || len(p.Samples) != 2 || p.Samples[0].Value != 7 {
		t.Fatalf("%v %d", err, len(p.Samples))
	}
}

func TestAReadErrorIsReturnedWithWhatWasRead(t *testing.T) {
	boom := errors.New("connection reset")
	r := io.MultiReader(strings.NewReader("a 1\nb 2\nc "), errReader{boom})
	p, err := parse(r, 0)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if len(p.Samples) != 2 {
		t.Fatalf("samples %d", len(p.Samples))
	}
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

func TestScanHandsOverTheSamplesInOrder(t *testing.T) {
	var got []string
	st, err := Scan(strings.NewReader("a 1\nb{x=\"1\"} 2\n"), 0, func(s Sample) { got = append(got, s.Name) })
	if err != nil || !reflect.DeepEqual(got, []string{"a", "b"}) || st.Samples != 2 {
		t.Fatalf("%v %v %+v", err, got, st)
	}
	if v, ok := (Sample{Labels: []Label{{"x", "1"}}}).Label("x"); !ok || v != "1" {
		t.Fatal("Label")
	}
	if _, ok := (Sample{}).Label("x"); ok {
		t.Fatal("Label of nothing")
	}
}

func TestAnEmptyPage(t *testing.T) {
	p, err := parse(strings.NewReader(""), 0)
	if err != nil || len(p.Samples) != 0 || p.Stats.Truncated || p.Stats.Lines != 0 {
		t.Fatalf("%v %+v", err, p)
	}
}

func BenchmarkParse(b *testing.B) {
	var sb strings.Builder
	for i := 0; i < 5000; i++ {
		sb.WriteString(`node_cpu_seconds_total{cpu="12",mode="softirq"} 12345.67` + "\n")
	}
	page := sb.String()
	b.SetBytes(int64(len(page)))
	for i := 0; i < b.N; i++ {
		if _, err := Scan(strings.NewReader(page), 0, func(Sample) {}); err != nil {
			b.Fatal(err)
		}
	}
}
