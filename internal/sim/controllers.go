package sim

import (
	"fmt"
	"slices"

	"koncierge/internal/source"
)

// controllersSpec is small with dedicated KRaft controllers: three processes (ids 3000 to 3002)
// vote in the quorum and are no broker, as on a cluster that separates the two roles. The
// twelve brokers are plain observers; none of them is a voter.
func controllersSpec() Spec {
	s := smallSpec()
	s.Controllers = []int32{3000, 3001, 3002}
	return s
}

// controllersDownSpec is controllers with one of the three controllers that does not answer: the
// voters that answer are still the majority. Its two-controller version leaves one.
func controllersDownSpec(down ...int32) Spec {
	s := controllersSpec()
	s.Script = append(s.Script, Step{After: 0, Do: func(c *Cluster) {
		for _, id := range down {
			_ = c.ControllerDown(id)
		}
	}})
	return s
}

// voterUp says whether a voter answers: a broker that is up, or a dedicated controller (no broker of
// that id) that was not stopped. Called with mu held.
func (c *Cluster) voterUp(id int32) bool {
	if b := c.byID[id]; b != nil {
		return b.up
	}
	return !slices.Contains(c.ctlDown, id)
}

// ControllerDown stops a dedicated controller: it fetches no more, and the quorum elects another
// leader when it was the leader. ControllerUp brings it back.
func (c *Cluster) ControllerDown(id int32) error { return c.setController(id, false) }

// ControllerUp is the return of a dedicated controller that ControllerDown stopped.
func (c *Cluster) ControllerUp(id int32) error { return c.setController(id, true) }

func (c *Cluster) setController(id int32, up bool) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	if !slices.Contains(c.voters, id) || c.byID[id] != nil {
		return fmt.Errorf("sim: %d is not a dedicated controller", id)
	}
	c.ctlDown = slices.DeleteFunc(c.ctlDown, func(v int32) bool { return v == id })
	if !up {
		c.ctlDown = append(c.ctlDown, id)
		slices.Sort(c.ctlDown)
	}
	c.updateQuorum()
	return nil
}

// readQuorumLost is what a real cluster does when the dedicated controllers that answer are no longer the
// majority of the voters: its brokers answer the metadata, and the reading of the quorum expires, so the
// topology has no quorum, says the failure in Errors and tells source.QuorumLost, as the source does after
// its cycles. The quorum it had read before is the one with those controllers silent. Called with mu held.
func (c *Cluster) readQuorumLost(t *source.Topology) {
	up := 0
	for _, v := range c.voters {
		if c.voterUp(v) {
			up++
		}
	}
	if len(c.ctlDown) == 0 || up*2 > len(c.voters) {
		c.quorumLostAt = 0
		return
	}
	// The loss dates from the first reading that failed, as the source dates it, so that its duration grows.
	if c.quorumLostAt == 0 {
		c.quorumLostAt = t.At
	}
	t.QuorumLost = &source.QuorumLost{Last: t.Quorum, Since: c.quorumLostAt, Cycles: 3, Err: "context deadline exceeded"}
	t.Quorum = nil
	t.Errors = append(t.Errors, "quorum: context deadline exceeded")
}
