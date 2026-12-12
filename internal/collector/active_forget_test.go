package collector

import (
	"context"
	"slices"
	"sync"
	"testing"

	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// aclGroupSource is the simulator with a group whose commits the account may not read (GroupAuthorizationFailed, which
// does not go away), and groups that are gone: absent from the list and from the commits.
type aclGroupSource struct {
	source.Source
	mu      sync.Mutex
	refused string
	gone    []string
}

func (s *aclGroupSource) set(refused string, gone ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refused, s.gone = refused, gone
}

func (s *aclGroupSource) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := s.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	topo.Groups = slices.DeleteFunc(topo.Groups, func(g source.Group) bool { return slices.Contains(s.gone, g.Name) })
	return topo, nil
}

func (s *aclGroupSource) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	o, err := s.Source.Offsets(ctx, topics, groups)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range s.gone {
		delete(o.Commits, g)
	}
	if s.refused != "" {
		delete(o.Commits, s.refused)
		if o.GroupErrors == nil {
			o.GroupErrors = map[string]string{}
		}
		o.GroupErrors[s.refused] = "GROUP_AUTHORIZATION_FAILED"
	}
	return o, nil
}

// The date of a group is forgotten once the list of the groups, whole, no longer has it, whatever the groups that the
// account may not read: a group refused for good must not keep every group that came and went (the dates of the groups
// are kept in memory and in the history). The date of the group refused is kept, which no reading follows now.
func TestTheDateOfAGroupThatWentIsForgottenWhileAnotherIsRefused(t *testing.T) {
	r := newRig(t)
	src := &aclGroupSource{Source: r.sim}
	r.coll.SetSource(src)
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "temp", Topics: []string{"clickstream"}, Behaviour: sim.Growing, RateMsgsPerSec: 30}); err != nil {
		t.Fatal(err)
	}
	has := func(group string) bool {
		r.coll.bufMu.RLock()
		defer r.coll.bufMu.RUnlock()
		_, ok := r.coll.activeAt[group]
		return ok
	}
	r.run(6)
	if !has("temp") || !has("analytics") {
		t.Fatalf("the groups are not dated: %v", r.coll.activeAt)
	}
	src.set("analytics", "temp") // "temp" goes, and "analytics" is refused from now on
	r.run(6)
	if has("temp") {
		t.Errorf("the group that is gone keeps its date: %v", r.coll.activeAt)
	}
	if !has("analytics") {
		t.Errorf("the group refused lost its date: %v", r.coll.activeAt)
	}
	// After a restart, the date of the group refused comes from the history: no reading follows it, and it stays.
	r.coll.flush(r.ctx)
	r.hist.Close()
	r.open()
	r.coll.SetSource(src)
	r.run(6)
	if has("temp") || !has("analytics") {
		t.Errorf("after a restart: %v", r.coll.activeAt)
	}
}
