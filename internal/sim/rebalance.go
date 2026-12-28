package sim

import (
	"fmt"
	"slices"
	"time"

	"koncierge/internal/source"
)

// How a simulated group rebalances: how long each rebalance lasts (rebalanceTook unless the group
// says otherwise), a member that leaves and comes back in a loop (a consumer that restarts again and
// again), and the epoch of a group of the consumer protocol (KIP-848), which rises with every change
// of its membership. The preset storm holds one of each.

// rebalanceState is what a group keeps of it (mu held to touch it).
type rebalanceState struct {
	// took is how long a rebalance lasts; 0 is rebalanceTook.
	took time.Duration
	// every is the period of the loop: a member leaves, then comes back, each a rebalance; 0 is no loop.
	// next is the date of the next step of the loop, and away says that the member has left; from is the
	// date the loop started at, before which it had no step.
	every time.Duration
	next  time.Time
	from  time.Time
	away  bool
	// consumer is a group of the consumer protocol, whose epoch rises at each rebalance.
	consumer bool
	epoch    int32
	// since is the date of the last rebalance of a group of the consumer protocol: until it has lasted
	// duration(), the members have not all reached the new epoch.
	since time.Time
	// leader is the rank of the member that leads the group; assign, sessionTO and rebalanceTO the time it takes and the
	// delays the members declare (0: the defaults of leader.go).
	leader                         int
	assign, sessionTO, rebalanceTO time.Duration
	// converging freezes the group in a scene of the consumer protocol, whatever the date: see convergence.go.
	converging bool
	// arrives is the date the fourth member of the scene joins.
	arrives time.Time
}

// newRebalanceState reads the fields of a spec that concern the rebalances of the group.
func newRebalanceState(gs GroupSpec, now time.Time) (rebalanceState, error) {
	if gs.RebalanceEvery < 0 || gs.RebalanceTook < 0 || gs.AssignTook < 0 || gs.RebalanceTimeout < 0 || gs.SessionTimeout < 0 || gs.Leader < 0 {
		return rebalanceState{}, fmt.Errorf("sim: group %q: negative rebalance duration, period, delay or leader", gs.Name)
	}
	r := rebalanceState{took: gs.RebalanceTook, every: gs.RebalanceEvery, consumer: gs.Consumer, epoch: 1,
		leader: gs.Leader, assign: gs.AssignTook, sessionTO: gs.SessionTimeout, rebalanceTO: gs.RebalanceTimeout}
	if gs.Converging {
		r.converging, r.epoch, r.arrives = true, convergenceEpoch, now.Add(convergenceArrival)
	}
	if r.every > 0 {
		r.next, r.from = now.Add(r.every), now
	}
	return r, nil
}

// duration is how long a rebalance of the group lasts.
func (r *rebalanceState) duration() time.Duration {
	if r.took > 0 {
		return r.took
	}
	return rebalanceTook
}

// gap is the time between the step of the loop where the member leaves and the one where it comes back.
func (r *rebalanceState) gap() time.Duration {
	return min(r.duration(), r.every/2)
}

// pausedAt says whether the loop has the group rebalancing at t, and since when: the start of the
// rebalances that follow each other up to t. A rebalance is dated by its end, the step of the loop. The
// answer depends on t and on the schedule of the loop only, so that a past date reads the same later.
func (r *rebalanceState) pausedAt(t time.Time) (time.Time, bool) {
	if r.every <= 0 {
		return time.Time{}, false
	}
	leave := r.next
	if r.away {
		leave = leave.Add(-r.gap())
	}
	start := t
	for again := true; again; {
		again = false
		for _, step := range []time.Time{leave, leave.Add(r.gap())} {
			// The first step of this series at or after start.
			n := start.Sub(step) / r.every
			if step.Add(n * r.every).Before(start) {
				n++
			}
			end := step.Add(n * r.every)
			if begin := end.Add(-r.duration()); end.After(r.from) && begin.Before(start) {
				start, again = begin, true
			}
		}
	}
	return start, start.Before(t)
}

// describe gives the group, as a reading of the groups shows it, its protocol: a group of the consumer
// protocol has its own type, its epoch, and for each member its epoch and its target assignment. At rest
// they are the epoch of the group and the assignment of the member. While a rebalance lasts (from its
// date to its duration), the last member that holds partitions is behind: the epoch before, and a target
// that is empty, so that it must give up all it has.
func (r *rebalanceState) describe(out *source.Group, now time.Time) {
	if !r.consumer {
		return
	}
	out.Type, out.Epoch, out.AssignmentEpoch = "consumer", r.epoch, r.epoch
	if out.Protocol != "" {
		out.Protocol = "uniform" // the server-side assignor
	}
	if r.converging && len(out.Members) >= 4 {
		r.describeConvergence(out, now)
		return
	}
	late := -1
	if !r.since.IsZero() && now.Before(r.since.Add(r.duration())) {
		for i := len(out.Members) - 1; i >= 0 && late < 0; i-- {
			if len(out.Members[i].Assigned) > 0 {
				late = i
			}
		}
	}
	for i := range out.Members {
		m := &out.Members[i]
		ep, target := r.epoch, m.Assigned
		if i == late {
			ep, target = r.epoch-1, map[string][]int32{}
		}
		m.MemberEpoch, m.Target = &ep, &target
	}
}

// playRebalances plays the steps of the loops due up to now, each at its own date (mu held).
func (c *Cluster) playRebalances(now time.Time) {
	for _, g := range c.groups {
		r := &g.rebal
		if r.every <= 0 {
			continue
		}
		if g.behaviour == Stopped || g.manual {
			// Nobody is there to come and go; the loop starts again with the group.
			r.next, r.from, r.away = now.Add(r.every), now, false
			continue
		}
		for !r.next.After(now) {
			c.loopStep(g, r.next)
		}
	}
}

// loopStep makes the last member of g leave or come back at at (mu held). It comes back with the id it
// had, as a static member does; the rebalance that follows its leaving lasts as the group says, the
// return comes after it (or half a period after the start of the loop's turn when that is shorter).
func (c *Cluster) loopStep(g *group, at time.Time) {
	r := &g.rebal
	ids := g.memberIDs
	without := slices.Clone(ids[:len(ids)-1])
	gap := r.gap()
	if r.away {
		r.away = false
		r.next = at.Add(r.every - gap)
		c.rebalanced(g, at, ids, without)
		return
	}
	r.away = true
	r.next = at.Add(gap)
	c.rebalanced(g, at, without, ids)
}

// SetRebalanceTook sets how long the rebalances of a group that come after last.
func (c *Cluster) SetRebalanceTook(name string, took time.Duration) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.byGroup[name]
	if g == nil {
		return fmt.Errorf("sim: unknown group %q", name)
	}
	if took < 0 {
		return fmt.Errorf("sim: group %q: negative rebalance duration", name)
	}
	g.rebal.took = took
	return nil
}

// SetRebalanceLoop makes a member of a group leave and come back every period, from now; 0 stops the
// loop (a member that is away comes back first).
func (c *Cluster) SetRebalanceLoop(name string, every time.Duration) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.byGroup[name]
	if g == nil {
		return fmt.Errorf("sim: unknown group %q", name)
	}
	if every < 0 {
		return fmt.Errorf("sim: group %q: negative rebalance period", name)
	}
	r := &g.rebal
	now := c.now()
	if r.away && r.every > 0 {
		c.loopStep(g, now)
	}
	r.every, r.next, r.from = every, now.Add(every), now
	return nil
}

// stormSpec is small and groups that rebalance, for the pages that show it:
//   - stock-reservations: three members, one of which leaves and comes back every 2 minutes, each
//     rebalance lasting 48 s;
//   - fraud-scorer-v2: a group of the consumer protocol (KIP-848) whose member restarts every minute: its
//     epoch rises by 2 each time;
//   - the groups of small, which are calm.
func stormSpec() Spec {
	s := smallSpec()
	s.Topics = append(s.Topics,
		TopicSpec{Name: "stock.reservations", Partitions: 6, RF: 3, RateMsgsPerSec: 15},
		TopicSpec{Name: "fraud.decisions", Partitions: 6, RF: 3, RateMsgsPerSec: 10})
	s.Groups = append(s.Groups,
		GroupSpec{Name: "stock-reservations", Topics: []string{"stock.reservations"}, Members: 3, RebalanceEvery: 2 * time.Minute, RebalanceTook: 48 * time.Second},
		GroupSpec{Name: "fraud-scorer-v2", Topics: []string{"fraud.decisions"}, Members: 2, Consumer: true, RebalanceEvery: time.Minute})
	return s
}
