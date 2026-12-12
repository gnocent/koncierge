package schemalog

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/clock"
	"koncierge/internal/source"
)

// State is where the reading of the topic stands.
type State string

const (
	Off      State = "off"      // no topic is set: nothing is read
	Starting State = "starting" // the first answer of the cluster is awaited
	Reading  State = "reading"  // records are being read, and the end of the topic is ahead
	Live     State = "live"     // read up to the end; looked at again every few seconds
	Denied   State = "denied"   // the cluster refuses the account the topic (or does not say it exists: the same refusal)
	Absent   State = "absent"   // the cluster says the topic does not exist (the account may describe it)
	Failing  State = "failing"  // another error: the cluster cannot be reached
)

// Waits between two passes. Variables, for the tests.
var (
	pollEvery   = 5 * time.Second  // a topic read up to its end is looked at again
	deniedRetry = 5 * time.Minute  // a refusal is likely to stay, and each one is a line in the log of every broker
	errorRetry  = 30 * time.Second // another error
	batchSize   = 500              // records handed to the sink at a time
	// the texts kept to give a version the one before it: past this, they are dropped and the next versions have none
	maxRetained = 32 << 20
)

// Scanner is what the reader asks of a cluster: the bounds of the partition and a reading from an offset to its end.
// source.Kafka and the simulator give both (Offsets, Scan); the registry's topic has one partition.
type Scanner interface {
	// Bounds gives the first offset of the partition 0 of the topic and the one after the last.
	Bounds(ctx context.Context, topic string) (start, end int64, err error)
	Scan(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error
}

// Batch is what the reader hands to its sink: the changes read, how many records told nothing and of which kind, and
// the offset where the reading resumes.
type Batch struct {
	Changes []Change
	Skipped map[string]int
	Next    int64

	records int64 // the records of the batch, those that told nothing too
	readMs  int64 // the timestamp of the last of them
}

// Sink takes what was read. A failure stops the pass and is tried again at the next: Next is not moved.
type Sink func(ctx context.Context, b Batch) error

// Status is the state of the reading.
type Status struct {
	State State
	// Next is where the reading resumes; End the end of the topic as the last pass listed it (0: not yet known); Start
	// the first offset it holds.
	Next, End, Start int64
	// ReadMs is the date (the timestamp of the record) of the last record read: "read up to".
	ReadMs int64
	// Records counts the records read since the reader began; Skipped those of them that told no change, by kind.
	Records int64
	Skipped map[string]int
	Error   string
	ErrorAt time.Time
	// DeniedAt is when the first refusal of the current series came; FailedAt, the first failure of the current series.
	DeniedAt, FailedAt time.Time
}

// Reader reads the topic of a registry, from the offset it is given, then keeps up with it.
type Reader struct {
	sc    Scanner
	topic string
	clk   clock.Clock
	sink  Sink
	wake  chan struct{}

	mu       sync.Mutex
	st       Status
	last     map[string]Prev // by subject: the last version seen with its text
	retained int
}

// NewReader makes a reader of topic from offset next. An empty topic reads nothing (Off).
func NewReader(sc Scanner, topic string, next int64, clk clock.Clock, sink Sink) *Reader {
	r := &Reader{sc: sc, topic: topic, clk: clk, sink: sink, wake: make(chan struct{}, 1), last: map[string]Prev{}}
	r.st = Status{State: Starting, Next: next, Skipped: map[string]int{}}
	if topic == "" {
		r.st.State = Off
	}
	return r
}

// Status gives the state, copied.
func (r *Reader) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.st
	st.Skipped = make(map[string]int, len(r.st.Skipped))
	for k, v := range r.st.Skipped {
		st.Skipped[k] = v
	}
	return st
}

// Retained is the size in bytes of the texts the reader holds.
func (r *Reader) Retained() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.retained
}

// Wake has the next pass start at once, without waiting for the end of the pause.
func (r *Reader) Wake() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *Reader) set(f func(*Status)) {
	r.mu.Lock()
	f(&r.st)
	r.mu.Unlock()
}

// Run reads until ctx ends.
func (r *Reader) Run(ctx context.Context) {
	if r.topic == "" {
		return
	}
	for ctx.Err() == nil {
		wait := pollEvery
		switch err := r.pass(ctx); {
		case err == nil:
		case ctx.Err() != nil:
			return
		case isDenied(err):
			wait = deniedRetry
			r.set(func(s *Status) {
				if s.State != Denied {
					s.DeniedAt = r.clk.Now()
				}
				s.State, s.Error, s.ErrorAt = Denied, err.Error(), r.clk.Now()
			})
		case errors.Is(err, ErrAbsent):
			wait = errorRetry
			r.set(func(s *Status) { s.State, s.Error, s.ErrorAt = Absent, err.Error(), r.clk.Now() })
		default:
			wait = errorRetry
			r.set(func(s *Status) {
				if s.State != Failing {
					s.FailedAt = r.clk.Now()
				}
				s.State, s.Error, s.ErrorAt = Failing, err.Error(), r.clk.Now()
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-r.wake:
		case <-r.clk.After(wait):
		}
	}
}

// isDenied tells the refusal of Kafka to let the account read the topic.
func isDenied(err error) bool {
	return errors.Is(err, kerr.TopicAuthorizationFailed) || errors.Is(err, kerr.ClusterAuthorizationFailed)
}

// pass lists the bounds and reads what lies between where the reading is and the end.
func (r *Reader) pass(ctx context.Context) error {
	start, end, err := r.sc.Bounds(ctx, r.topic)
	if err != nil {
		return err
	}
	r.set(func(s *Status) {
		s.Start, s.End = start, end
		if s.Next < start { // what was kept at the start of the log has been taken: read again from the first offset
			s.Next = start
		}
		if s.Next >= end && s.State != Live {
			s.State = Live
		}
	})
	from := r.Status().Next
	if from >= end {
		r.set(func(s *Status) { s.State, s.Error = Live, "" })
		return nil
	}
	r.set(func(s *Status) { s.State = Reading })
	var batch Batch
	batch.Skipped = map[string]int{}
	kept := from // the offset the sink last took
	flush := func() error {
		if batch.records == 0 && batch.Next == kept {
			return nil
		}
		if err := r.sink(ctx, batch); err != nil {
			return err
		}
		r.set(func(s *Status) {
			s.Next, s.Records, s.ReadMs = batch.Next, s.Records+batch.records, batch.readMs
			for k, v := range batch.Skipped {
				s.Skipped[k] += v
			}
		})
		kept = batch.Next
		batch = Batch{Skipped: map[string]int{}, Next: batch.Next}
		return nil
	}
	batch.Next = from
	var sinkErr error
	n := 0
	err = r.sc.Scan(ctx, r.topic, 0, from, func(rec source.Record) bool {
		if rec.Control {
			return true
		}
		ch, skip := Decode(Record{Offset: rec.Offset, TimeMs: rec.Timestamp, Key: rec.Key, Value: rec.Value})
		if skip != "" {
			batch.Skipped[skip]++
		} else {
			r.attachPrev(&ch)
			batch.Changes = append(batch.Changes, ch)
		}
		batch.Next = rec.Offset + 1
		batch.records++
		batch.readMs = rec.Timestamp
		if n++; n%batchSize == 0 {
			if sinkErr = flush(); sinkErr != nil {
				return false
			}
		}
		return true
	})
	if sinkErr != nil {
		return sinkErr
	}
	if err != nil {
		if batch.Next > from {
			_ = flush() // what was read before the error is kept
		}
		return err
	}
	batch.Next = max(batch.Next, end)
	if err := flush(); err != nil {
		return err
	}
	r.set(func(s *Status) { s.State, s.Error = Live, "" })
	return nil
}

// attachPrev gives a version the one before it, and remembers this one as the last of its subject.
func (r *Reader) attachPrev(c *Change) {
	if c.Type != TypeSchema || c.Gone || c.Deleted {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.last[c.Subject]; ok && p.Version != c.Version {
		cp := p
		c.Prev = &cp
	}
	if old, ok := r.last[c.Subject]; ok {
		r.retained -= len(old.Schema)
	}
	r.last[c.Subject] = Prev{Version: c.Version, SchemaType: c.SchemaType, Schema: c.Schema, References: c.References}
	r.retained += len(c.Schema)
	if r.retained > maxRetained {
		r.last, r.retained = map[string]Prev{}, 0
	}
}
