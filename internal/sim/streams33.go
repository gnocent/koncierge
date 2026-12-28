package sim

import (
	"fmt"
	"hash/fnv"
	"slices"
	"time"
)

// machineOf is the rank of the machine that member i runs on: its own for a plain group, that of its instance for an
// application of Kafka Streams with several threads.
func (g *group) machineOf(i int) int {
	if g.threads <= 0 {
		return i
	}
	if k := i / g.threads; k < len(g.insts) {
		return g.insts[k]
	}
	return i / g.threads
}

// clientIDOf is the client.id of member i: "<group>-<rank>" for a plain group; for an application with threads, what
// Kafka Streams gives its consumers, "<application.id>-<process id>-StreamThread-<n>-consumer" (the process id is a
// UUID, the same for all the threads of an instance, drawn from the group and the rank of the instance: no random draw).
func (g *group) clientIDOf(i int, now time.Time) string {
	if g.threads <= 0 {
		return g.clientID(i, now)
	}
	return fmt.Sprintf("%s-%s-StreamThread-%d-consumer", g.name, g.processID(g.machineOf(i)), i%g.threads+1)
}

// processID is the UUID of the instance of rank k, stable for the same group and rank.
func (g *group) processID(k int) string {
	h := fnv.New64a()
	_, _ = fmt.Fprintf(h, "%s/%d", g.name, k)
	a := h.Sum64()
	_, _ = fmt.Fprintf(h, "#")
	b := h.Sum64()
	return fmt.Sprintf("%08x-%04x-4%03x-a%03x-%012x", uint32(a>>32), uint16(a>>16), uint16(a)&0xfff, uint16(b>>48)&0xfff, b&0xffffffffffff)
}

// LeaveInstance makes the instance of rank k of an application with threads go away, without a word (Kafka Streams
// announces nothing when it stops): its threads leave the group, the partitions are dealt again over those that remain
// (the receivers), and the partitions it held are paused, their position still, until ResumeInstance: the time a
// receiver takes to rebuild the state of its new stores. The pause keys on the topic and the number of the partition.
func (c *Cluster) LeaveInstance(name string, k int) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.byGroup[name]
	if g == nil || g.threads <= 0 {
		return fmt.Errorf("sim: group %q is not an application with threads", name)
	}
	lo, hi := k*g.threads, (k+1)*g.threads
	if k < 0 || hi > g.members || g.members == hi-lo {
		return fmt.Errorf("sim: group %q has no instance %d to lose, or only that one", name, k)
	}
	now := c.now()
	c.reanchor(g, now)
	ranks := make([]int, 0, g.threads)
	for r := lo; r < hi; r++ {
		ranks = append(ranks, r)
	}
	if g.frozenAt.IsZero() {
		g.frozenAt = now.Truncate(g.period())
	}
	if g.frozen == nil {
		g.frozen = map[tpart]bool{}
	}
	for _, id := range c.partitionsOfRanks(ranks, g.members, g.ranged, g.topics, g.idle) {
		g.frozen[id] = true
		g.paused = append(g.paused, id)
	}
	if g.insts == nil { // the instances that remain keep their machine and their process id
		for j := 0; j < g.members/g.threads; j++ {
			g.insts = append(g.insts, j)
		}
	}
	g.insts = slices.Delete(slices.Clone(g.insts), k, k+1)
	went := slices.Clone(g.memberIDs)
	g.memberIDs = slices.Delete(slices.Clone(g.memberIDs), lo, hi)
	if len(g.instances) >= hi {
		g.instances = slices.Delete(slices.Clone(g.instances), lo, hi)
	}
	g.members -= hi - lo
	c.rebalanced(g, now, g.memberIDs, went)
	return nil
}

// ResumeInstance ends the pause that LeaveInstance began: the positions of the paused partitions move again and catch
// up with the behaviour of the group.
func (c *Cluster) ResumeInstance(name string) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.byGroup[name]
	if g == nil {
		return fmt.Errorf("sim: unknown group %q", name)
	}
	c.reanchor(g, c.now())
	for _, id := range g.paused {
		delete(g.frozen, id)
	}
	g.paused = nil
	if len(g.frozen) == 0 {
		g.frozen, g.frozenAt = nil, time.Time{}
	}
	return nil
}
