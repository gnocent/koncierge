package clusters

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"koncierge/internal/sim"
	"koncierge/internal/source"
)

type readByAnswer struct {
	ReadBy *readByOut `json:"read_by"`
}

// readersSource notes the order of the calls of a reading (its partitions are read at the same time), and can spoil the one that
// reads the positions alone.
type readersSource struct {
	source.Source
	mu    sync.Mutex
	noted []string
	spoil func(*source.OffsetsSample) (*source.OffsetsSample, error)
}

func (s *readersSource) note(call string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noted = append(s.noted, call)
}

func (s *readersSource) calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.noted)
}

func (s *readersSource) Scan(ctx context.Context, topic string, p int32, from int64, fn func(source.Record) bool) error {
	s.note("scan")
	return s.Source.Scan(ctx, topic, p, from, fn)
}

func (s *readersSource) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	sample, err := s.Source.Offsets(ctx, topics, groups)
	if topics != nil && len(topics) == 0 && groups != nil {
		s.note("positions")
		if s.spoil != nil && err == nil {
			return s.spoil(sample)
		}
	}
	return sample, err
}

func (r *rig) readers(path string) *readByOut {
	r.t.Helper()
	var a readByAnswer
	if status := r.get(path, &a); status != 200 {
		r.t.Fatalf("GET %s: %d", path, status)
	}
	return a.ReadBy
}

func TestReadByIsTakenAfterTheReading(t *testing.T) {
	r := newRig(t)
	r.run(4)
	src := &readersSource{Source: r.c.src}
	r.c.src = src
	by := r.readers(ordersMessages + "&from=0&readers=1")
	if by == nil || !slices.Equal(by.Groups, []string{"analytics", "billing"}) || by.GroupsTotal != 2 || by.At == 0 {
		t.Fatalf("read_by: %+v", by)
	}
	if len(by.Positions) != 1 || by.Positions[0].Partition != 2 || by.Positions[0].Commits[0] == nil || by.Positions[0].Commits[1] == nil {
		t.Fatalf("positions: %+v", by.Positions)
	}
	calls := src.calls()
	if n := len(calls); n < 2 || calls[n-1] != "positions" || calls[n-2] != "scan" {
		t.Errorf("calls: %v", calls)
	}
}

func TestReadByUnknownIsNotZero(t *testing.T) {
	r := newRig(t)
	r.run(4)
	src := &readersSource{Source: r.c.src}
	r.c.src = src
	path := ordersMessages + "&from=0&readers=1"

	src.spoil = func(*source.OffsetsSample) (*source.OffsetsSample, error) { return nil, errors.New("no answer") }
	if by := r.readers(path); by != nil {
		t.Errorf("a failed call: %+v", by)
	}
	src.spoil = func(s *source.OffsetsSample) (*source.OffsetsSample, error) {
		s.GroupErrors = map[string]string{"billing": "coordinator not available"}
		return s, nil
	}
	by := r.readers(path)
	if by == nil || by.Groups[1] != "billing" || by.Positions[0].Commits[1] != nil || by.Positions[0].Commits[0] == nil {
		t.Errorf("a group that did not answer: %+v", by)
	}
	// A topic that no group reads says so: nobody, which is not unknown.
	src.spoil = nil
	if by := r.readers(hotAll + "&readers=1"); by == nil || by.GroupsTotal != 0 || len(by.Groups) != 0 {
		t.Errorf("no group: %+v", by)
	}
}

func TestReadByIsOnlyGivenWhenAsked(t *testing.T) {
	r := newRig(t)
	r.run(4)
	src := &readersSource{Source: r.c.src}
	r.c.src = src
	for _, path := range []string{
		ordersMessages + "&from=0",
		ordersMessages + "&from=0&readers=1&bare=true",
		"/api/v1/clusters/demo/topics/orders/messages?from=0",
		"/api/v1/clusters/demo/topics/orders/messages/export?partition=2&from=0&readers=1",
		ordersMessages + "&offset=100000000&readers=1", // no message
		"/api/v1/clusters/demo/topics/orders/log",
	} {
		if by := r.readers(path); by != nil {
			t.Errorf("%s: %+v", path, by)
		}
	}
	if calls := src.calls(); slices.Contains(calls, "positions") {
		t.Errorf("positions read without being asked: %v", calls)
	}
	by := r.readers("/api/v1/clusters/demo/topics/orders/messages?from=0&readers=1&limit=1000")
	if by == nil || len(by.Positions) != 6 {
		t.Errorf("every partition: %+v", by)
	}
}

func TestReadByKeepsAHundredGroups(t *testing.T) {
	spec := sim.Spec{Seed: 1, Topics: []sim.TopicSpec{{Name: "orders", Partitions: 1, RF: 3, Messages: 5000}}}
	// The later in the alphabet, the more behind: an alphabetical cut would drop the worst.
	for i := range 105 {
		spec.Groups = append(spec.Groups, sim.GroupSpec{Name: fmt.Sprintf("g%03d", i), Topics: []string{"orders"}, Behaviour: sim.Stopped, Lag: int64(10 * (i + 1))})
	}
	r := simRig(t, spec)
	r.run(4)
	by := r.readers("/api/v1/clusters/demo/topics/orders/messages?partition=0&from=0&readers=1")
	if by == nil || by.GroupsTotal != 105 || len(by.Groups) != maxReadByGroups || by.Groups[0] != "g104" || by.Groups[99] != "g005" || len(by.Positions[0].Commits) != maxReadByGroups {
		t.Fatalf("read_by: %+v", by)
	}
}

// The coordinators that could not be found leave no commit and no group in error: nobody is not known then.
func TestReadByIsUnknownWhenTheCommitsWereNotRead(t *testing.T) {
	r := newRig(t)
	r.run(4)
	s := r.c.coll.Latest().Offsets
	s.Commits, s.Errors = map[string]map[string]map[int32]int64{}, []string{"commits: coordinators: no answer"}
	if by := r.readers(ordersMessages + "&from=0&readers=1"); by != nil {
		t.Errorf("at the latest reading: %+v", by)
	}
	r.run(4)
	src := &readersSource{Source: r.c.src}
	r.c.src = src
	src.spoil = func(s *source.OffsetsSample) (*source.OffsetsSample, error) {
		s.Commits, s.Errors = map[string]map[string]map[int32]int64{}, []string{"commits: coordinators: no answer"}
		return s, nil
	}
	if by := r.readers(ordersMessages + "&from=0&readers=1"); by != nil {
		t.Errorf("after the reading: %+v", by)
	}
}

func TestReadByNamesAGroupThatDidNotAnswer(t *testing.T) {
	r := newRig(t)
	r.run(4)
	path := ordersMessages + "&from=0&readers=1"
	if by := r.readers(path); by == nil || by.Incomplete {
		t.Fatalf("complete: %+v", by)
	}
	s := r.c.coll.Latest().Offsets
	delete(s.Commits, "billing")
	s.GroupErrors = map[string]string{"billing": "coordinator not available"}
	by := r.readers(path)
	if by == nil || !slices.Equal(by.Groups, []string{"analytics", "billing"}) || by.GroupsTotal != 2 || !by.Incomplete {
		t.Errorf("it had a position before: %+v", by)
	}
	// Without a reading before that says it read the topic, the list only says that it is short.
	delete(r.c.coll.Latest().Previous.Commits, "billing")
	by = r.readers(path)
	if by == nil || !slices.Equal(by.Groups, []string{"analytics"}) || !by.Incomplete {
		t.Errorf("never seen on the topic: %+v", by)
	}
}

func TestReadByIsUnknownWhenNoGroupAskedAnswered(t *testing.T) {
	r := newRig(t)
	r.run(4)
	src := &readersSource{Source: r.c.src}
	r.c.src = src
	// A call that runs out of time answers this way: every group in error, no error of the call.
	src.spoil = func(s *source.OffsetsSample) (*source.OffsetsSample, error) {
		s.Commits, s.GroupErrors = map[string]map[string]map[int32]int64{}, map[string]string{"analytics": "deadline", "billing": "deadline"}
		return s, nil
	}
	if by := r.readers(ordersMessages + "&from=0&readers=1"); by != nil {
		t.Errorf("%+v", by)
	}
}
