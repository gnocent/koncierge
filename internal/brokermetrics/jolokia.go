package brokermetrics

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"koncierge/internal/promtext"
)

// DefaultJolokiaPath is where a Jolokia agent serves, as the agent of the JVM
// (-javaagent) does by default.
const DefaultJolokiaPath = "/jolokia/"

// Jolokia reads the metrics of a broker through a Jolokia agent, with one bulk
// request per broker: a POST of a list of reads, which Jolokia 1.x and 2.x both
// answer with one entry per read, in order. A read of an MBean that the broker
// does not have is answered with status 404 in its own entry (the request does not
// ask Jolokia to ignore errors): that entry is skipped, the others are used.
type Jolokia struct{ readerBase }

// NewJolokia returns the reader of Jolokia agents.
func NewJolokia(o Options) *Jolokia { return &Jolokia{readerBase{opts: o}} }

// jolokiaRead is one read of the bulk request: a source of a metric.
type jolokiaRead struct {
	def  *Def
	rank int
	// count is true for the read of the count of a MeanOf metric.
	count bool
	JolokiaSource
}

// jolokiaReads is the list of the reads, in the order of the catalog.
var jolokiaReads = func() []jolokiaRead {
	var reads []jolokiaRead
	for i := range catalog {
		for rank, s := range catalog[i].Jolokia {
			reads = append(reads, jolokiaRead{&catalog[i], rank, false, s})
		}
		for rank, s := range catalog[i].CountJolokia {
			reads = append(reads, jolokiaRead{&catalog[i], rank, true, s})
		}
	}
	return reads
}()

// JolokiaRequest is the body that the reader posts to a Jolokia agent. It is
// exported for the tools that record real answers (banc-consoles/collect).
func JolokiaRequest() []byte {
	type read struct {
		Type      string   `json:"type"`
		MBean     string   `json:"mbean"`
		Attribute []string `json:"attribute"`
	}
	reqs := make([]read, len(jolokiaReads))
	for i, r := range jolokiaReads {
		reqs[i] = read{"read", r.MBean, []string{r.Attribute}}
	}
	body, err := json.Marshal(reqs)
	if err != nil { // a list of strings: it does not fail
		panic(err)
	}
	return body
}

var jolokiaBody = JolokiaRequest()

// answer is one entry of the response.
type answer struct {
	Status int             `json:"status"`
	Value  json.RawMessage `json:"value"`
	Error  string          `json:"error"`
}

// Read posts the bulk request and extracts the normalized metrics. The error is
// that of the call (network, status, timeout, an answer that is not the expected
// list), or ErrNoMetric when no read gave a usable value.
func (j *Jolokia) Read(ctx context.Context, e Endpoint) (Sample, error) {
	if e.Path == "" {
		e.Path = DefaultJolokiaPath
	}
	start := j.now()
	b := newBuilder(SourceJolokia)
	var size int64
	var answers []answer
	err := j.fetch.Do(ctx, e, promtext.Request{
		Method:      http.MethodPost,
		Query:       "canonicalNaming=true",
		Body:        jolokiaBody,
		ContentType: "application/json",
		Accept:      "application/json",
	}, func(body io.Reader) error {
		max := j.limit()
		data, err := io.ReadAll(io.LimitReader(body, max+1))
		size = int64(len(data))
		if err != nil {
			return err
		}
		if size > max {
			return promtext.ErrTooLarge
		}
		if err := json.Unmarshal(data, &answers); err != nil {
			return fmt.Errorf("unreadable answer (is this a Jolokia agent?): %w", err)
		}
		return nil
	})
	end := j.now()
	b.s.At = end
	b.s.Diag.Duration, b.s.Diag.Bytes = end.Sub(start), size
	if err == nil && len(answers) != len(jolokiaReads) {
		err = fmt.Errorf("%d answers for %d reads", len(answers), len(jolokiaReads))
	}
	if err != nil {
		return Sample{At: end, Source: SourceJolokia, Diag: b.s.Diag}, err
	}
	for i, r := range jolokiaReads {
		a := answers[i]
		if a.Status != http.StatusOK {
			b.s.Diag.Skipped++
			// An MBean that the broker does not have is normal (a controller metric on
			// a broker that is not one); any other refusal is worth a word.
			if a.Status != http.StatusNotFound {
				b.problem(fmt.Sprintf("%s: status %d %s", r.MBean, a.Status, a.Error))
			}
			continue
		}
		b.s.Diag.Entries++
		v, ok := number(a.Value, r.Attribute, r.Path)
		if !ok {
			b.s.Diag.Skipped++
			b.problem(fmt.Sprintf("%s %s: not a number", r.MBean, r.Attribute))
			continue
		}
		if r.def.Kind == MeanOf {
			b.putMeanOf(r.def, r.rank, r.count, v)
			continue
		}
		b.put(r.def, r.rank, v)
	}
	s := b.done()
	if len(b.rank) == 0 {
		s.Gauges, s.Counters = nil, nil
		return s, fmt.Errorf("%w (%d reads answered of %d%s)", ErrNoMetric, s.Diag.Entries, len(jolokiaReads), suffix(s.Diag.FirstProblem))
	}
	return s, nil
}

// number extracts the number that a read answered: the value is an object that
// holds the attribute, and a composite attribute is entered by its path. A value
// that is not a number (a string, an error object, null) is not one.
func number(value json.RawMessage, attribute, path string) (float64, bool) {
	var obj map[string]json.RawMessage
	if json.Unmarshal(value, &obj) != nil {
		return 0, false
	}
	raw, ok := obj[attribute]
	if !ok {
		return 0, false
	}
	if path != "" {
		var inner map[string]json.RawMessage
		if json.Unmarshal(raw, &inner) != nil {
			return 0, false
		}
		if raw, ok = inner[path]; !ok {
			return 0, false
		}
	}
	// A null would decode as 0: it is not a number.
	var f *float64
	if err := json.Unmarshal(raw, &f); err != nil || f == nil {
		return 0, false
	}
	return *f, true
}
