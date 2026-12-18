// Package placement computes where replicas go, and nothing else: no reading,
// no writing, the same answer for the same cluster.
//
// The rule that always holds: the replicas of a partition are split among the
// racks as Kafka fills them, one per rack with a factor of 3 on 3 racks, more
// where there are more replicas than racks or racks of unequal size; then, in
// each rack, the copies it holds are split among its hosts the same way. The
// rule on the hosts can always be kept when the one on the racks can. A plan
// that cannot keep it is refused.
//
// Within the rule, a plan evens out the brokers on criteria taken in order,
// each with its tolerance: disk, replicas and leaders by default, the produced
// and read rates of the partitions when asked.
package placement

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
)

// Broker is a broker with its failure domains. A lost broker still holds
// replicas and receives none.
type Broker struct {
	ID      int32
	Rack    string
	Machine string
	Lost    bool
	// Capped says that the broker is over a ceiling of CPU or network: it
	// receives no replica it does not hold, and keeps or loses the ones it
	// holds as any other.
	Capped bool
	// DiskTotal and DiskUsable are in bytes, -1 when unknown.
	DiskTotal, DiskUsable int64
}

// Partition is a partition as it stands.
type Partition struct {
	Topic string
	ID    int32
	// Replicas come in order: the first one is the preferred leader.
	Replicas []int32
	Leader   int32
	// ISR are the replicas in sync; nil when not given: Demote then takes them all for in sync.
	ISR []int32
	// Size is the bytes of one replica.
	Size int64
	// Produced and Read are the bytes per second written to it and read from
	// it, estimated, 0 when unknown: every copy writes what is produced, the
	// leader alone serves what is read.
	Produced, Read int64
	// Moving says that Kafka is already moving it: a plan leaves it alone.
	Moving bool
}

// Cluster is what a plan starts from.
type Cluster struct {
	Brokers    []Broker
	Partitions []Partition
}

// Move takes a partition from one list of replicas to another. Bytes are what
// must be copied, 0 when the same brokers only change order.
type Move struct {
	Topic     string  `json:"topic"`
	Partition int32   `json:"partition"`
	From      []int32 `json:"from"`
	To        []int32 `json:"to"`
	Bytes     int64   `json:"bytes"`
}

// Refusal says why a partition has no plan.
type Refusal struct {
	Topic     string
	Partition int32
	Reason    string
}

// Reasons of a refusal. ReasonUnracked is followed by the brokers without a
// rack, as in brokers_without_rack:13,14.
const (
	ReasonNoBroker = "no_broker_keeps_the_rule"
	ReasonTooFew   = "fewer_brokers_than_replicas"
	ReasonUnracked = "brokers_without_rack"
)

// Criterion is one measure a plan evens out over the brokers, with its
// tolerance: the gap it lets stand between the most and the least loaded
// broker, as a share of their mean, 0.1 for 10 %.
type Criterion struct {
	Name      string  `json:"name"`
	Tolerance float64 `json:"tolerance"`
}

// The criteria. Disk, replicas and the produced rate count the copies a broker
// holds: a rebalance evens them out within each rack, then across racks, by
// moving copies, and a copy placed goes to the broker they find the lightest.
// Leaders and the read rate count the partitions a broker leads, Kafka serving
// the reads from the leader by default: a rebalance evens them out over the
// brokers alive by the order of the replicas alone, which copies nothing.
const (
	ByDisk     = "disk"
	ByReplicas = "replicas"
	ByProduced = "produced"
	ByRead     = "read"
	ByLeaders  = "leaders"
)

// DefaultCriteria are those of a plan that names none, the order the engine
// followed before the criteria: disk, then replicas, within 10 % in each rack,
// then leaders.
var DefaultCriteria = []Criterion{{ByDisk, aimedGap}, {ByReplicas, aimedGap}, {ByLeaders, aimedGap}}

// minGain is the least a move must carry of a rate it evens out, as a share of
// the mean of the brokers: a partition that produces next to nothing is not
// worth a copy. Disk and the counts keep their own rule: a partition that
// narrows the gap, a whole replica or leader. A lead handed over copies
// nothing: any rate counts (see handOver).
const minGain = 0.01

// gauge is how a criterion reads a broker, what one partition adds to it, and
// the least slack it leaves: a whole replica or leader for a count.
type gauge struct {
	of    func(*node) int64
	share func(*part) int64
	floor float64
	// leads says that it counts the partitions led, not the copies held.
	leads bool
}

var gauges = map[string]gauge{
	ByDisk:     {of: func(b *node) int64 { return b.bytes }, share: func(p *part) int64 { return p.Size }},
	ByReplicas: {of: func(b *node) int64 { return int64(b.replicas) }, share: func(*part) int64 { return 1 }, floor: 1},
	ByProduced: {of: func(b *node) int64 { return b.produced }, share: func(p *part) int64 { return p.Produced }},
	ByRead:     {of: func(b *node) int64 { return b.read }, share: func(p *part) int64 { return p.Read }, leads: true},
	ByLeaders:  {of: func(b *node) int64 { return int64(b.leads) }, share: func(*part) int64 { return 1 }, floor: 1, leads: true},
}

// slack is the gap a criterion lets stand, among brokers of that mean.
func (g gauge) slack(c Criterion, mean float64) float64 { return max(g.floor, c.Tolerance*mean) }

// CheckCriteria says what is wrong with a list of criteria: a name unknown or
// given twice, a tolerance outside ]0, 1].
func CheckCriteria(by []Criterion) error {
	seen := map[string]bool{}
	for _, c := range by {
		if _, ok := gauges[c.Name]; !ok {
			return fmt.Errorf("unknown criterion %q: disk, replicas, produced, read or leaders", c.Name)
		}
		if seen[c.Name] {
			return fmt.Errorf("criterion %q given twice", c.Name)
		}
		seen[c.Name] = true
		if !(c.Tolerance > 0 && c.Tolerance <= 1) {
			return fmt.Errorf("the tolerance of %q is a share of the mean, above 0 and at most 1", c.Name)
		}
	}
	return nil
}

// split gives the criteria of copies and those of leaders, each in their order;
// the default ones when there are none.
func split(by []Criterion) (copies, leads []Criterion) {
	if len(by) == 0 {
		by = DefaultCriteria
	}
	for _, c := range by {
		if gauges[c.Name].leads {
			leads = append(leads, c)
		} else {
			copies = append(copies, c)
		}
	}
	return copies, leads
}

// Looser gives the criteria with the tolerance of the first criterion of copies
// doubled, up to the whole mean, and that criterion as widened; the default
// criteria when there are none. It changes no plan: it says what to ask to see
// what a wider gap would spare. ok is false when nothing widens, for lack of a
// criterion of copies (a lead handed over copies nothing) or because the first
// one already tolerates the whole mean.
func Looser(by []Criterion) (looser []Criterion, widened Criterion, ok bool) {
	if len(by) == 0 {
		by = DefaultCriteria
	}
	for i, c := range by {
		if gauges[c.Name].leads {
			continue
		}
		if c.Tolerance >= 1 {
			return nil, Criterion{}, false
		}
		looser = slices.Clone(by)
		looser[i].Tolerance = min(2*c.Tolerance, 1)
		return looser, looser[i], true
	}
	return nil, Criterion{}, false
}

// node is a broker with what the plan has put on it so far.
type node struct {
	Broker
	bytes    int64
	replicas int
	leads    int   // partitions whose first replica it is
	produced int64 // bytes per second its copies write
	read     int64 // bytes per second read from the partitions it leads
}

// part is a partition with its replicas as the plan goes.
type part struct {
	Partition
	now []int32
	// stuck says that the rule found no place for it: leveling it would only
	// move a list that breaks the rule anyway.
	stuck bool
}

// world is a cluster being planned.
type world struct {
	nodes map[int32]*node
	alive []*node // sorted by ID
	racks int     // racks that can receive
	// room counts the brokers that can receive, by rack, and rooms holds each
	// rack by host; caps keeps what rackLimit gave for each number of replicas.
	room  map[string]int
	rooms map[string]*rackRoom
	caps  map[int]int
	// unracked lists the brokers that can receive without a rack when others
	// have one: the rule cannot be weighed (see refuseUnracked).
	unracked []int32
	parts    []*part
	// weighs are the measures a copy placed follows, the lightest first.
	weighs []func(*node) int64
}

// rackRoom is a rack that can receive: its brokers by host, and the most of
// the copies it holds that one of its hosts may hold, by their number.
type rackRoom struct {
	hosts []int
	caps  []int
}

func newWorld(c Cluster) *world {
	w := &world{nodes: make(map[int32]*node, len(c.Brokers)), parts: make([]*part, 0, len(c.Partitions))}
	for _, b := range c.Brokers {
		n := &node{Broker: b}
		w.nodes[b.ID] = n
		if !b.Lost {
			w.alive = append(w.alive, n)
		}
	}
	slices.SortFunc(w.alive, func(a, b *node) int { return cmp.Compare(a.ID, b.ID) })
	w.measure(func(int32) bool { return false })
	w.weigh(nil)
	for i := range c.Partitions {
		p := &part{Partition: c.Partitions[i], now: slices.Clone(c.Partitions[i].Replicas)}
		w.parts = append(w.parts, p)
		for j, id := range p.now {
			n := w.node(id)
			n.bytes += p.Size
			n.replicas++
			n.produced += p.Produced
			if j == 0 {
				n.leads++
				n.read += p.Read
			}
		}
	}
	// The largest first: they leave the least room for the others.
	slices.SortStableFunc(w.parts, func(a, b *part) int {
		return cmp.Or(cmp.Compare(b.Size, a.Size), cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.ID, b.ID))
	})
	return w
}

// node gives a broker; a replica may name one that left the listing.
func (w *world) node(id int32) *node {
	n := w.nodes[id]
	if n == nil {
		n = &node{Broker: Broker{ID: id, Lost: true, DiskTotal: -1, DiskUsable: -1}}
		w.nodes[id] = n
	}
	return n
}

// measure counts the domains that can receive, without the brokers that leave:
// a drain weighs the rule on what stays.
func (w *world) measure(leaves func(int32) bool) {
	w.room, w.rooms, w.caps, w.unracked = map[string]int{}, map[string]*rackRoom{}, map[int]int{}, nil
	hosts := map[string]map[string]int{}
	racked := false
	for _, b := range w.alive {
		if !leaves(b.ID) {
			racked = racked || b.Rack != ""
			if b.Rack == "" {
				w.unracked = append(w.unracked, b.ID)
			}
			w.room[b.Rack]++
			if hosts[b.Rack] == nil {
				hosts[b.Rack] = map[string]int{}
			}
			hosts[b.Rack][b.Machine]++
		}
	}
	// A host name found in two racks is two hosts.
	for rack, by := range hosts {
		r := &rackRoom{}
		for _, name := range slices.Sorted(maps.Keys(by)) {
			r.hosts = append(r.hosts, by[name])
		}
		w.rooms[rack] = r
	}
	w.racks = max(len(w.room), 1)
	if !racked {
		w.unracked = nil
	}
}

// refuseUnracked refuses the partitions that pick names when the brokers that
// can receive mix brokers with a rack and brokers without: the rule would count
// those without as a rack of their own, and put a copy of every partition there
// when the factor is above the racks named. Kafka refuses such a mix too.
func (w *world) refuseUnracked(pick func(*part) bool) []Refusal {
	ids := make([]string, len(w.unracked))
	for i, id := range w.unracked {
		ids[i] = fmt.Sprint(id)
	}
	why := ReasonUnracked + ":" + strings.Join(ids, ",")
	refused := []Refusal{}
	for _, p := range w.parts {
		if !p.Moving && pick(p) {
			refused = append(refused, Refusal{p.Topic, p.ID, why})
		}
	}
	return refused
}

// rackLimit gives the most replicas of a partition of n replicas that a rack
// may hold.
func (w *world) rackLimit(n int) int {
	c, ok := w.caps[n]
	if !ok {
		c = share(slices.Collect(maps.Values(w.room)), n)
		w.caps[n] = c
	}
	return c
}

// hostLimit gives the most of the k copies a rack holds that one of its hosts
// may hold; a rack that cannot receive limits nothing.
func (w *world) hostLimit(rack string, k int) int {
	r := w.rooms[rack]
	if r == nil {
		return max(k, 1)
	}
	for len(r.caps) <= k {
		r.caps = append(r.caps, share(r.hosts, len(r.caps)))
	}
	return r.caps[k]
}

// hostsIn gives the hosts of a rack that can receive.
func (w *world) hostsIn(rack string) int {
	if r := w.rooms[rack]; r != nil {
		return len(r.hosts)
	}
	return 0
}

// share gives the fewest of n replicas that the most loaded domain must hold
// when each takes them in turn until it has no broker left, as Kafka places
// them: n/domains rounded up when the domains are of a size, more in the large
// ones when a small one runs out. It is n when the brokers are too few.
func share(sizes []int, n int) int {
	for most := 1; most < n; most++ {
		held := 0
		for _, size := range sizes {
			held += min(most, size)
		}
		if held >= n {
			return most
		}
	}
	return max(n, 1)
}

// fits says whether a partition of n replicas holding kept can take b: its rack
// under the most a rack may hold, its host under the most a host of that rack
// may hold when the rack holds all it may. legal weighs the whole list.
func (w *world) fits(kept []int32, b *node, n int) bool {
	most := w.rackLimit(n)
	inRack, onHost := 1, 1
	for _, id := range kept {
		if o := w.node(id); o.Rack == b.Rack {
			inRack++
			if o.Machine == b.Machine {
				onHost++
			}
		}
	}
	return inRack <= most && onHost <= w.hostLimit(b.Rack, min(most, w.room[b.Rack]))
}

// legal says whether a list of replicas keeps the rule: none too many in a
// rack, and as many racks as it can reach; then in each rack, by the copies it
// holds, none too many on a host, and as many hosts as they can reach.
func (w *world) legal(ids []int32) bool {
	var buf [8]*node
	nodes := buf[:0]
	for _, id := range ids {
		nodes = append(nodes, w.node(id))
	}
	most := w.rackLimit(len(nodes))
	racks := 0
	for i, b := range nodes {
		if seen(nodes[:i], b, false) {
			continue // its rack is weighed already
		}
		racks++
		held, hosts, crowd := 0, 0, 0
		for j, o := range nodes {
			if o.Rack != b.Rack {
				continue
			}
			held++
			if !seen(nodes[:j], o, true) {
				hosts++
			}
			on := 0
			for _, x := range nodes {
				if x.Rack == o.Rack && x.Machine == o.Machine {
					on++
				}
			}
			crowd = max(crowd, on)
		}
		if held > most || crowd > w.hostLimit(b.Rack, held) || hosts < min(held, w.hostsIn(b.Rack)) {
			return false
		}
	}
	return racks >= min(len(nodes), w.racks)
}

// seen says whether one of nodes is in the rack of b, or on its host.
func seen(nodes []*node, b *node, host bool) bool {
	for _, o := range nodes {
		if o.Rack == b.Rack && (!host || o.Machine == b.Machine) {
			return true
		}
	}
	return false
}

// crowded lists the replicas that may be taken out of a list that is too
// gathered: those that share a rack, the last first, the preferred leader last
// of all.
func (w *world) crowded(ids []int32) []int {
	var out []int
	for i := len(ids) - 1; i > 0; i-- {
		for j, other := range ids {
			if j != i && w.node(ids[i]).Rack == w.node(other).Rack {
				out = append(out, i)
				break
			}
		}
	}
	return append(out, 0)
}

// weigh sets what a copy placed follows: the criteria of copies in their order,
// then disk and replicas when they are not among them, to break the ties.
func (w *world) weigh(copies []Criterion) {
	var names []string
	for _, c := range copies {
		names = append(names, c.Name)
	}
	for _, name := range []string{ByDisk, ByReplicas} {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	w.weighs = w.weighs[:0]
	for _, name := range names {
		w.weighs = append(w.weighs, gauges[name].of)
	}
}

// lighter orders brokers by what they carry, as a copy placed weighs them,
// then by number.
func (w *world) lighter(a, b *node) bool {
	for _, of := range w.weighs {
		if c := cmp.Compare(of(a), of(b)); c != 0 {
			return c < 0
		}
	}
	return a.ID < b.ID
}

// best picks a broker for a partition of n replicas holding kept: one that is
// allowed and keeps the rule, in the rack, then on the host, that hold the
// fewest of them, in the rack given when there is a choice, one that prefer
// takes when it is given and takes any, the least loaded.
func (w *world) best(kept []int32, n int, near string, allowed, prefer func(*node) bool) *node {
	crowd := func(b *node) int {
		inRack, onHost := 0, 0
		for _, id := range kept {
			if o := w.node(id); o.Rack == b.Rack {
				inRack++
				if o.Machine == b.Machine {
					onHost++
				}
			}
		}
		return inRack*(n+1) + onHost
	}
	var found *node
	for _, b := range w.alive {
		if !allowed(b) || b.Capped || slices.Contains(kept, b.ID) || !w.fits(kept, b, n) {
			continue
		}
		if found == nil {
			found = b
			continue
		}
		c, f := crowd(b), crowd(found)
		same, was := b.Rack == near, found.Rack == near
		if c != f || same != was {
			if c < f || c == f && same {
				found = b
			}
			continue
		}
		if prefer != nil {
			if takes, took := prefer(b), prefer(found); takes != took {
				if takes {
					found = b
				}
				continue
			}
		}
		if w.lighter(b, found) {
			found = b
		}
	}
	return found
}

// set puts b at position i of a partition, in place of what was there.
func (w *world) set(p *part, i int, b *node) {
	old := w.node(p.now[i])
	old.bytes -= p.Size
	old.replicas--
	old.produced -= p.Produced
	b.bytes += p.Size
	b.replicas++
	b.produced += p.Produced
	if i == 0 {
		old.leads--
		old.read -= p.Read
		b.leads++
		b.read += p.Read
	}
	p.now[i] = b.ID
}

// respread keeps on allowed brokers the replicas that are there and that the
// rule accepts, and finds a place for the others, near those they replace, one
// that keeps takes when it is given and takes any.
func (w *world) respread(p *part, allowed func(*node) bool, keeps func(p *part, from, to *node) bool) string {
	n := len(p.now)
	kept := make([]int32, 0, n)
	var redo []int
	for i, id := range p.now {
		if b := w.node(id); !b.Lost && allowed(b) && w.fits(kept, b, n) {
			kept = append(kept, id)
		} else {
			redo = append(redo, i)
		}
	}
	if len(redo) == 0 && w.legal(p.now) {
		return ""
	}
	after := slices.Clone(p.now)
	for _, i := range redo {
		from := w.node(p.now[i])
		var prefer func(*node) bool
		if keeps != nil {
			prefer = func(b *node) bool { return keeps(p, from, b) }
		}
		b := w.best(kept, n, from.Rack, allowed, prefer)
		if b == nil {
			after = nil
			break
		}
		after[i] = b.ID
		kept = append(kept, b.ID)
	}
	if after != nil && !w.legal(after) {
		after = w.mend(after, allowed)
	}
	if after == nil {
		after = w.rebuild(p.now, n, allowed)
	}
	if after == nil {
		return ReasonNoBroker
	}
	for i, id := range after {
		if id != p.now[i] {
			w.set(p, i, w.node(id))
		}
	}
	return ""
}

// place gives a partition a list of replicas, and the brokers what it moves.
func (w *world) place(p *part, list []int32) {
	for i, id := range p.now {
		b := w.node(id)
		b.bytes -= p.Size
		b.replicas--
		b.produced -= p.Produced
		if i == 0 {
			b.leads--
			b.read -= p.Read
		}
	}
	for i, id := range list {
		b := w.node(id)
		b.bytes += p.Size
		b.replicas++
		b.produced += p.Produced
		if i == 0 {
			b.leads++
			b.read += p.Read
		}
	}
	p.now = slices.Clone(list)
}

// rebuild gives a list of n replicas that keeps the rule among the allowed
// brokers, keeping as many of ids as it can, each in its place; nil when no
// list does. It is the last resort, when changing a replica or two finds no
// list: it weighs every split of the copies among the racks, then fills each
// rack host by host, as the rule asks.
func (w *world) rebuild(ids []int32, n int, allowed func(*node) bool) []int32 {
	type host struct {
		brokers []*node // the allowed ones, those of ids first, then the lightest
		held    int     // of ids
	}
	byRack := map[string][]*host{}
	{
		at := map[[2]string]*host{}
		for _, b := range w.alive {
			// A broker over a ceiling stays in a list it is in, and joins none.
			if !allowed(b) || b.Capped && !slices.Contains(ids, b.ID) {
				continue
			}
			key := [2]string{b.Rack, b.Machine}
			h := at[key]
			if h == nil {
				h = &host{}
				at[key] = h
				byRack[b.Rack] = append(byRack[b.Rack], h)
			}
			h.brokers = append(h.brokers, b)
			if slices.Contains(ids, b.ID) {
				h.held++
			}
		}
		for _, hosts := range byRack {
			for _, h := range hosts {
				slices.SortStableFunc(h.brokers, func(a, b *node) int {
					if in, other := slices.Contains(ids, a.ID), slices.Contains(ids, b.ID); in != other {
						if in {
							return -1
						}
						return 1
					}
					if w.lighter(a, b) {
						return -1
					}
					return 1
				})
			}
		}
	}
	racks := slices.Sorted(maps.Keys(byRack))
	most, reach := w.rackLimit(n), min(n, w.racks)
	// fill gives the brokers of a rack for k copies, and how many of ids they
	// keep; ok is false when the rule cannot hold there. The hosts it must
	// reach come first, those that hold replicas first; then each copy left
	// goes where it keeps a replica, else on the host that holds the fewest.
	type filled struct {
		chosen []int32
		kept   int
		ok     bool
	}
	memo := map[[2]int]filled{}
	fill := func(r, k int) filled {
		if f, done := memo[[2]int{r, k}]; done {
			return f
		}
		f := filled{ok: true}
		hosts := byRack[racks[r]]
		limit, need := w.hostLimit(racks[r], k), min(k, w.hostsIn(racks[r]))
		room := 0
		for _, h := range hosts {
			room += min(limit, len(h.brokers))
		}
		if room < k || len(hosts) < need {
			f.ok = false
		} else if k > 0 {
			order := slices.Clone(hosts)
			slices.SortStableFunc(order, func(a, b *host) int { return cmp.Compare(b.held, a.held) })
			count := make([]int, len(order))
			for i := range need {
				count[i] = 1
			}
			better := func(i, j int) bool {
				if keeps, other := count[i] < order[i].held, count[j] < order[j].held; keeps != other {
					return keeps
				}
				return count[i] < count[j]
			}
			for left := k - need; left > 0; left-- {
				pick := -1
				for i, h := range order {
					if count[i] < min(limit, len(h.brokers)) && (pick < 0 || better(i, pick)) {
						pick = i
					}
				}
				count[pick]++
			}
			for i, h := range order {
				for _, b := range h.brokers[:count[i]] {
					f.chosen = append(f.chosen, b.ID)
				}
				f.kept += min(count[i], h.held)
			}
		}
		memo[[2]int{r, k}] = f
		return f
	}
	var best []int32
	bestScore := -1
	var walk func(i, left, reached, kept int, chosen []int32)
	walk = func(i, left, reached, kept int, chosen []int32) {
		if left == 0 {
			// The preferred leader kept weighs a little more than another replica.
			score := 2 * kept
			if len(ids) > 0 && slices.Contains(chosen, ids[0]) {
				score++
			}
			if reached >= reach && score > bestScore {
				best, bestScore = chosen, score
			}
			return
		}
		if i == len(racks) || reached+len(racks)-i < reach {
			return
		}
		for k := min(most, left); k >= 0; k-- {
			if f := fill(i, k); f.ok {
				walk(i+1, left-k, reached+min(k, 1), kept+f.kept, append(chosen[:len(chosen):len(chosen)], f.chosen...))
			}
		}
	}
	walk(0, n, 0, 0, nil)
	if best == nil {
		return nil
	}
	// What stays keeps its place, what arrives takes the places left.
	out := make([]int32, n)
	var fresh []int32
	for _, id := range best {
		if i := slices.Index(ids, id); i < 0 || i >= n {
			fresh = append(fresh, id)
		}
	}
	for i := range out {
		if i < len(ids) && slices.Contains(best, ids[i]) {
			out[i] = ids[i]
		} else {
			out[i], fresh = fresh[0], fresh[1:]
		}
	}
	return out
}

// mend gives a list too gathered a new place for one of its replicas, the
// first, from the last, whose new place makes it legal; nil when none does.
func (w *world) mend(ids []int32, allowed func(*node) bool) []int32 {
	for _, i := range w.crowded(ids) {
		b := w.best(slices.Delete(slices.Clone(ids), i, i+1), len(ids), w.node(ids[i]).Rack, allowed, nil)
		if b == nil || b.ID == ids[i] {
			continue
		}
		after := slices.Clone(ids)
		after[i] = b.ID
		if w.legal(after) {
			return after
		}
	}
	return nil
}

// moves lists what changed, in the order of the partitions.
func (w *world) moves() []Move {
	out := []Move{}
	for _, p := range w.parts {
		if slices.Equal(p.now, p.Replicas) {
			continue
		}
		added := 0
		for _, id := range p.now {
			if !slices.Contains(p.Replicas, id) {
				added++
			}
		}
		out = append(out, Move{Topic: p.Topic, Partition: p.ID, From: p.Replicas, To: slices.Clone(p.now), Bytes: int64(added) * p.Size})
	}
	slices.SortFunc(out, func(a, b Move) int {
		return cmp.Or(cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
	})
	return out
}

// Relocate sends the replicas that the selected partitions hold on the brokers
// they leave to the brokers given, in their rack when the rule lets them,
// the least loaded first by the criteria of copies given, in their order, disk
// then replicas by default. Their other replicas stay where they are. When the
// selection takes every partition of the brokers they leave, a relocation of
// whole brokers, the rule is weighed without them, as in Drain: successive
// drains would allow it.
func Relocate(c Cluster, selected func(Partition) bool, from, to []int32, by ...Criterion) ([]Move, []Refusal) {
	w := newWorld(c)
	w.weigh(copiesOf(by))
	leaves := func(id int32) bool { return slices.Contains(from, id) }
	if !slices.ContainsFunc(w.parts, func(p *part) bool { return !selected(p.Partition) && slices.ContainsFunc(p.now, leaves) }) {
		w.measure(leaves)
	}
	return w.relocate(selected, from, to)
}

// copiesOf gives the criteria of copies of a list, the default ones when it is
// empty. A copy placed changes no leader: the criteria of leaders do not count.
func copiesOf(by []Criterion) []Criterion {
	copies, _ := split(by)
	return copies
}

func (w *world) relocate(selected func(Partition) bool, from, to []int32) ([]Move, []Refusal) {
	leaves := func(id int32) bool { return slices.Contains(from, id) }
	if len(w.unracked) > 0 {
		return []Move{}, w.refuseUnracked(func(p *part) bool { return selected(p.Partition) && slices.ContainsFunc(p.now, leaves) })
	}
	refused := []Refusal{}
	for _, p := range w.parts {
		if p.Moving || !selected(p.Partition) || !slices.ContainsFunc(p.now, leaves) {
			continue
		}
		ok := func(b *node) bool {
			return !leaves(b.ID) && (slices.Contains(to, b.ID) || slices.Contains(p.Replicas, b.ID))
		}
		if why := w.respread(p, ok, nil); why != "" {
			refused = append(refused, Refusal{p.Topic, p.ID, why})
		}
	}
	return w.moves(), refused
}

// Drain empties a broker, alive or lost. The rule is weighed without it, since
// it goes: the only broker of a rack leaves its copies to the others. Each copy
// goes to the broker the criteria of copies find the lightest, as in Relocate.
func Drain(c Cluster, id int32, by ...Criterion) ([]Move, []Refusal) {
	var others []int32
	for _, b := range c.Brokers {
		if b.ID != id && !b.Lost {
			others = append(others, b.ID)
		}
	}
	w := newWorld(c)
	w.weigh(copiesOf(by))
	w.measure(func(b int32) bool { return b == id })
	return w.relocate(func(Partition) bool { return true }, []int32{id}, others)
}

// Skipped counts the partitions that an undo leaves where they are.
type Skipped struct {
	Changed int // moved since, by anyone, or gone
	Rule    int // their old place breaks the rule
	Lost    int // their old place holds a lost broker
}

// Undo takes moves back: a partition still where its move left it returns to
// where it was, in the same order. One that changed since, or whose old place
// breaks the rule or holds a lost broker, stays where it is.
func Undo(c Cluster, done []Move) ([]Move, Skipped) { return undo(c, done, false) }

// UndoChosen takes back the moves that someone picked one by one: a partition that changed
// since goes back too, to where it was before the move. One that is moving, already back,
// whose old place breaks the rule or holds a lost broker, stays where it is.
func UndoChosen(c Cluster, done []Move) ([]Move, Skipped) { return undo(c, done, true) }

func undo(c Cluster, done []Move, chosen bool) ([]Move, Skipped) {
	w := newWorld(c)
	type ref struct {
		topic string
		id    int32
	}
	at := make(map[ref]*part, len(w.parts))
	for _, p := range w.parts {
		at[ref{p.Topic, p.ID}] = p
	}
	lost := func(id int32) bool { return w.node(id).Lost }
	out := []Move{}
	var s Skipped
	for _, m := range done {
		p := at[ref{m.Topic, m.Partition}]
		switch {
		case p == nil || p.Moving || (!chosen && !slices.Equal(p.now, m.To)) || (chosen && slices.Equal(p.now, m.From)):
			s.Changed++
		case slices.ContainsFunc(m.From, lost):
			s.Lost++
		case !sameSet(p.now, m.From) && !w.legal(m.From):
			// A reorder changes no rack: only a real move is weighed by the rule.
			s.Rule++
		default:
			added := 0
			for _, id := range m.From {
				if !slices.Contains(p.now, id) {
					added++
				}
			}
			out = append(out, Move{Topic: m.Topic, Partition: m.Partition, From: slices.Clone(p.now), To: slices.Clone(m.From), Bytes: int64(added) * p.Size})
		}
	}
	slices.SortFunc(out, func(a, b Move) int {
		return cmp.Or(cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
	})
	return out, s
}

// Resize brings the selected partitions to a factor of replication: new
// replicas where the rule has room, the least loaded first by the criteria of
// copies, as in Relocate; those removed come from the domains that hold the
// most, the preferred leader last. A partition refused stays as it is.
func Resize(c Cluster, selected func(Partition) bool, factor int, by ...Criterion) ([]Move, []Refusal) {
	w := newWorld(c)
	w.weigh(copiesOf(by))
	if len(w.unracked) > 0 {
		return []Move{}, w.refuseUnracked(func(p *part) bool { return selected(p.Partition) })
	}
	refused := []Refusal{}
	all := func(*node) bool { return true }
	for _, p := range w.parts {
		if p.Moving || !selected(p.Partition) {
			continue
		}
		if factor > len(w.alive) {
			refused = append(refused, Refusal{p.Topic, p.ID, ReasonTooFew})
			continue
		}
		for len(p.now) > factor {
			w.drop(p, w.spare(p))
		}
		for len(p.now) < factor {
			b := w.best(p.now, factor, "", all, nil)
			if b == nil {
				break
			}
			b.bytes += p.Size
			b.replicas++
			b.produced += p.Produced
			p.now = append(p.now, b.ID)
		}
		if len(p.now) < factor {
			if after := w.rebuild(p.now, factor, all); after != nil {
				w.place(p, after)
			}
		}
		why := ReasonNoBroker
		if len(p.now) == factor {
			why = w.respread(p, all, nil)
		}
		if why != "" {
			refused = append(refused, Refusal{p.Topic, p.ID, why})
			w.place(p, p.Replicas)
		}
	}
	return w.moves(), refused
}

// spare picks the replica a partition can best lose.
func (w *world) spare(p *part) int {
	score := func(i int) []int64 {
		b := w.node(p.now[i])
		inRack, onMachine := int64(0), int64(0)
		for _, id := range p.now {
			if o := w.node(id); o.Rack == b.Rack {
				inRack++
				if o.Machine == b.Machine {
					onMachine++
				}
			}
		}
		lost := int64(0)
		if b.Lost {
			lost = 1
		}
		return []int64{lost, inRack, onMachine, b.bytes}
	}
	pick := 1
	for i := 2; i < len(p.now); i++ {
		if slices.Compare(score(i), score(pick)) >= 0 {
			pick = i
		}
	}
	return pick
}

// drop takes away replica i of a partition, which is not its first.
func (w *world) drop(p *part, i int) {
	b := w.node(p.now[i])
	b.bytes -= p.Size
	b.replicas--
	b.produced -= p.Produced
	p.now = slices.Delete(p.now, i, i+1)
}

// What a rebalance aims at: the difference between the brokers of a rack,
// as a share of their mean, and the most partitions whose data it moves.
const (
	aimedGap = 0.10
	mostData = 5000
)

// Rebalance corrects what breaks the rule, then evens out the criteria of
// copies in their order within each rack, then between racks what the rule lets
// cross, then the criteria of leaders, which move no data; each one within its
// tolerance; a criterion of copies at the cost of no other beyond its own (see
// spares), one of leaders at the cost of no other of leaders (see evenLeaders).
// Without criteria: bytes, then replicas, within 10 %, the copies moved as
// before the criteria, then the preferred leaders within 10 %; the default
// criteria said give the same plan. Racks that each
// hold the same share of every partition, a factor of 3 on 3 of a size, have
// nothing to cross; more racks than replicas, or a factor that does not divide
// among them, leave them apart whatever happens within each.
func Rebalance(c Cluster, by ...Criterion) ([]Move, []Refusal) { return rebalance(c, mostData, by...) }

// RuleBroken counts the partitions that selected keeps, and that Kafka does not move, which break the rule of the racks or hold a
// copy on a lost broker: what a rebalance of the whole cluster would put right first, and a rebalance of a part of it leaves be.
func RuleBroken(c Cluster, selected func(Partition) bool) int {
	w := newWorld(c)
	if len(w.unracked) > 0 {
		return 0
	}
	n := 0
	for _, p := range w.parts {
		if p.Moving || !selected(Partition{Topic: p.Topic, ID: p.ID}) {
			continue
		}
		if !w.legal(p.now) || slices.ContainsFunc(p.now, func(id int32) bool { return w.node(id).Lost }) {
			n++
		}
	}
	return n
}

// Broken is a partition that breaks the rule of the racks: Why is "lost" (a copy on a lost broker), "rack" (too many
// copies in a rack, or too few racks) or "host" (too many copies on one host, or too few hosts in a rack).
type Broken struct {
	Topic string
	ID    int32
	Why   string
}

// RuleBrokenParts is RuleBroken partition by partition, in the order of the cluster: what it counts, with the reason of each.
func RuleBrokenParts(c Cluster, selected func(Partition) bool) []Broken {
	w := newWorld(c)
	if len(w.unracked) > 0 {
		return nil
	}
	var out []Broken
	for _, p := range w.parts {
		if p.Moving || !selected(Partition{Topic: p.Topic, ID: p.ID}) {
			continue
		}
		switch {
		case slices.ContainsFunc(p.now, func(id int32) bool { return w.node(id).Lost }):
			out = append(out, Broken{p.Topic, p.ID, "lost"})
		case !w.legal(p.now):
			why := "host"
			if !w.rackLegal(p.now) {
				why = "rack"
			}
			out = append(out, Broken{p.Topic, p.ID, why})
		}
	}
	return out
}

// rackLegal is the part of legal that looks at the racks only: none too many copies in a rack, and as many racks as can be reached.
func (w *world) rackLegal(ids []int32) bool {
	most := w.rackLimit(len(ids))
	held := map[string]int{}
	for _, id := range ids {
		held[w.node(id).Rack]++
	}
	for _, n := range held {
		if n > most {
			return false
		}
	}
	return len(held) >= min(len(ids), w.racks)
}

// MostData is the most partitions whose data a rebalance moves in one plan.
const MostData = mostData

// RebalanceScoped is Rebalance with the ceiling of partitions given, and says whether the plan stopped at it with a move still to
// make: more is left to do, and a second plan, made once this one has run, would find it. A plan that ends exactly at the ceiling,
// with nothing more asked, is not partial.
func RebalanceScoped(c Cluster, limit int, by ...Criterion) (moves []Move, refused []Refusal, partial bool) {
	moves, refused, why := rebalanceTo(c, limit, by...)
	return moves, refused, why != ""
}

// Why a plan is partial: it stopped at the ceiling of partitions, or the computation of the plan hit its budget.
const (
	PartialCeiling = "ceiling"
	PartialBudget  = "budget"
)

// RebalanceWhy is RebalanceScoped that says why the plan is partial: PartialCeiling, PartialBudget, or "" when it is whole.
func RebalanceWhy(c Cluster, limit int, by ...Criterion) (moves []Move, refused []Refusal, partial string) {
	return rebalanceTo(c, limit, by...)
}

func rebalance(c Cluster, limit int, by ...Criterion) ([]Move, []Refusal) {
	moves, refused, _ := rebalanceTo(c, limit, by...)
	return moves, refused
}

func rebalanceTo(c Cluster, limit int, by ...Criterion) ([]Move, []Refusal, string) {
	copies, leads := split(by)
	w := newWorld(c)
	w.weigh(copies)
	if len(w.unracked) > 0 {
		return []Move{}, w.refuseUnracked(func(*part) bool { return true }), ""
	}
	refused := []Refusal{}
	all := func(*node) bool { return true }
	// With a rate among the criteria, a copy put right goes, among the brokers
	// the rule weighs alike, to one where it keeps the criteria of copies as a
	// move does (see spares), the lightest of them; the lightest of all when none
	// does. Without one, as before the criteria.
	var keeps func(p *part, from, to *node) bool
	if slices.ContainsFunc(copies, func(c Criterion) bool { return c.Name == ByProduced }) {
		racks := map[string][]*node{}
		for _, b := range w.alive {
			racks[b.Rack] = append(racks[b.Rack], b)
		}
		keeps = func(p *part, from, to *node) bool {
			within := [][]*node{racks[to.Rack]}
			if !from.Lost && from.Rack != to.Rack {
				within = append(within, racks[from.Rack])
			}
			return spared(copies, -1, within, p, nil, from, to)
		}
	}
	for _, p := range w.parts {
		if p.Moving || w.legal(p.now) && !slices.ContainsFunc(p.now, func(id int32) bool { return w.node(id).Lost }) {
			continue
		}
		if why := w.respread(p, all, keeps); why != "" {
			refused = append(refused, Refusal{p.Topic, p.ID, why})
			p.stuck = true
		}
	}
	l := w.newLeveler(limit, copies)
	for _, rack := range w.byRack() {
		l.even(rack)
	}
	l.across = true
	l.even(w.alive)
	w.evenLeaders(leads)
	why := ""
	switch {
	case l.broke:
		why = PartialBudget
	case l.more:
		why = PartialCeiling
	}
	return w.moves(), refused, why
}

// even levels the criteria of copies in their order, over a few rounds.
func (l *leveler) even(brokers []*node) {
	for range 3 {
		moved := 0
		for i, c := range l.by {
			switch c.Name {
			case ByDisk:
				moved += l.bytes(brokers, i)
			case ByReplicas:
				moved += l.replicas(brokers, i)
			case ByProduced:
				moved += l.produced(brokers, i)
			}
		}
		if moved == 0 {
			return
		}
	}
}

// byRack lists the brokers that can receive, by rack.
func (w *world) byRack() [][]*node {
	by := map[string][]*node{}
	for _, b := range w.alive {
		by[b.Rack] = append(by[b.Rack], b)
	}
	var out [][]*node
	for _, name := range slices.Sorted(maps.Keys(by)) {
		out = append(out, by[name])
	}
	return out
}

// leveler moves replicas between the brokers of a rack, or across them, for
// the criteria of copies by, in their order. Each broker holds its partitions
// by size, the largest first, and by produced rate when it is a criterion.
type leveler struct {
	w      *world
	left   int
	more   bool // the ceiling was reached with a move still asked for: the plan is a part of the work
	broke  bool // the budget of computation ran out: the plan is a part of the work, for another reason than the ceiling
	budget int  // the partitions that the picks may still look at
	across bool
	by     []Criterion
	held   map[int32][]*part
	rated  map[int32][]*part
	moved  map[*part]bool
	racks  map[string][]*node // the brokers that can receive, by rack
}

func (w *world) newLeveler(limit int, by []Criterion) *leveler {
	l := &leveler{w: w, left: limit, budget: levelBudget, by: by, held: make(map[int32][]*part, len(w.alive)), moved: map[*part]bool{}, racks: map[string][]*node{}}
	for _, b := range w.alive {
		l.racks[b.Rack] = append(l.racks[b.Rack], b)
	}
	for _, p := range w.parts { // already by size
		if p.Moving || p.stuck {
			continue
		}
		for _, id := range p.now {
			l.held[id] = append(l.held[id], p)
		}
	}
	if slices.ContainsFunc(by, func(c Criterion) bool { return c.Name == ByProduced }) {
		l.rated = make(map[int32][]*part, len(l.held))
		for id, held := range l.held {
			l.rated[id] = slices.Clone(held)
			slices.SortStableFunc(l.rated[id], func(a, b *part) int { return cmp.Compare(b.Produced, a.Produced) })
		}
	}
	return l
}

// shift moves a partition from one broker to another.
func (l *leveler) shift(p *part, from, to *node) {
	l.w.set(p, slices.Index(p.now, from.ID), to)
	held := l.held[from.ID]
	l.held[from.ID] = slices.Delete(held, slices.Index(held, p), slices.Index(held, p)+1)
	into := l.held[to.ID]
	i := sort.Search(len(into), func(k int) bool { return into[k].Size <= p.Size })
	l.held[to.ID] = slices.Insert(into, i, p)
	if l.rated != nil {
		rated := l.rated[from.ID]
		l.rated[from.ID] = slices.Delete(rated, slices.Index(rated, p), slices.Index(rated, p)+1)
		into := l.rated[to.ID]
		i := sort.Search(len(into), func(k int) bool { return into[k].Produced <= p.Produced })
		l.rated[to.ID] = slices.Insert(into, i, p)
	}
	if !l.moved[p] {
		l.moved[p] = true
		l.left--
	}
}

// movable says whether a replica can go from one broker to the other.
func (l *leveler) movable(p *part, from, to *node) bool {
	if to.Capped || !l.across && from.Rack != to.Rack || slices.Contains(p.now, to.ID) {
		return false
	}
	// The same host in the same rack changes no domain; a host name found in
	// two racks is not one host.
	if from.Machine == to.Machine && from.Rack == to.Rack {
		return true
	}
	// The list it leaves keeps the rule: a copy that leaves a rack changes what
	// its hosts may hold.
	after := slices.Clone(p.now)
	after[slices.Index(after, from.ID)] = to.ID
	return l.w.legal(after)
}

// level walks the brokers from the widest gap on, moving what pick gives,
// until the gap is met: a partition from one broker to the other, and the
// second one given back the other way, a swap. It returns the number of moves.
func (l *leveler) level(brokers []*node, measure func(*node) int64, slack func(mean float64) float64, pick func(from, to *node, gap int64) (*part, *part)) int {
	moves := 0
	// find gives the move that the widest gap asks for: the brokers it goes between, what goes and what comes back.
	find := func() (from, to *node, p, back *part) {
		order := slices.Clone(brokers)
		slices.SortFunc(order, func(a, b *node) int { return cmp.Or(cmp.Compare(measure(b), measure(a)), cmp.Compare(a.ID, b.ID)) })
		var total float64
		for _, b := range order {
			total += float64(measure(b))
		}
		allowed := int64(slack(total / float64(len(order))))
		for i, from := range order {
			for j := len(order) - 1; j > i; j-- {
				to := order[j]
				gap := measure(from) - measure(to)
				if gap <= allowed {
					break
				}
				// Only a gap that asks for a move spends the budget: a level plan is not partial.
				if l.budget <= 0 {
					l.broke = true
					return nil, nil, nil, nil
				}
				if p, back := pick(from, to, gap); p != nil {
					return from, to, p, back
				}
			}
		}
		return nil, nil, nil, nil
	}
	for {
		if l.left <= 0 {
			// At the ceiling: more is left to do only if a move is still asked for, that this plan does not take.
			// The check may run the budget out; the reason stays the ceiling, which is reached for certain.
			if !l.more {
				was := l.broke
				_, _, p, _ := find()
				l.more = p != nil || l.broke && !was
				l.broke = was
			}
			break
		}
		from, to, p, back := find()
		if p == nil {
			break
		}
		l.shift(p, from, to)
		moves++
		if back != nil {
			l.shift(back, to, from)
			moves++
		}
	}
	return moves
}

// scanned bounds the replicas looked at for one move: a broker of a large
// cluster holds tens of thousands.
const scanned = 2000

// bytes evens out the disks, the i-th criterion: the largest partition that
// closes at most half of the gap, so as not to overshoot, or else the smallest
// that still helps.
func (l *leveler) bytes(brokers []*node, i int) int {
	c := l.by[i]
	return l.level(brokers, func(b *node) int64 { return b.bytes }, func(mean float64) float64 { return gauges[ByDisk].slack(c, mean) }, func(from, to *node, gap int64) (*part, *part) {
		held := l.held[from.ID]
		start := sort.Search(len(held), func(k int) bool { return held[k].Size <= gap/2 })
		for k := start; k < min(start+scanned, len(held)); k++ {
			l.budget--
			if p := held[k]; p.Size > 0 && l.movable(p, from, to) && l.spares(brokers, i, p, nil, from, to) {
				return p, nil
			}
		}
		for k := start - 1; k >= max(start-scanned, 0); k-- {
			l.budget--
			if p := held[k]; p.Size < gap && l.movable(p, from, to) && l.spares(brokers, i, p, nil, from, to) {
				return p, nil
			}
		}
		return nil, nil
	})
}

// replicas evens out the counts, the i-th criterion, with the smallest
// partitions, which disturb the disks the least.
func (l *leveler) replicas(brokers []*node, i int) int {
	c := l.by[i]
	return l.level(brokers, func(b *node) int64 { return int64(b.replicas) }, func(mean float64) float64 { return gauges[ByReplicas].slack(c, mean) }, func(from, to *node, _ int64) (*part, *part) {
		held := l.held[from.ID]
		for k := len(held) - 1; k >= max(len(held)-scanned, 0); k-- {
			l.budget--
			if p := held[k]; l.movable(p, from, to) && l.spares(brokers, i, p, nil, from, to) {
				return p, nil
			}
		}
		return nil, nil
	})
}

// produced evens out the produced rates, the i-th criterion, as bytes evens out
// the disks, each move carrying at least the minimal gain. When no partition
// fits between the two brokers, a few partitions of a size each, it swaps two
// whose difference does.
func (l *leveler) produced(brokers []*node, i int) int {
	c := l.by[i]
	var total int64
	for _, b := range brokers {
		total += b.produced
	}
	gain := max(1, int64(minGain*float64(total)/float64(len(brokers))))
	return l.level(brokers, func(b *node) int64 { return b.produced }, func(mean float64) float64 { return gauges[ByProduced].slack(c, mean) }, func(from, to *node, gap int64) (*part, *part) {
		rated := l.rated[from.ID]
		start := sort.Search(len(rated), func(k int) bool { return rated[k].Produced <= gap/2 })
		for k := start; k < min(start+scanned, len(rated)); k++ {
			l.budget--
			p := rated[k]
			if p.Produced < gain {
				break
			}
			if l.movable(p, from, to) && l.spares(brokers, i, p, nil, from, to) {
				return p, nil
			}
		}
		for k := start - 1; k >= max(start-scanned, 0); k-- {
			l.budget--
			if p := rated[k]; p.Produced < gap && p.Produced >= gain && l.movable(p, from, to) && l.spares(brokers, i, p, nil, from, to) {
				return p, nil
			}
		}
		// A swap: for each partition of the first, the ones of the second
		// nearest to sending half of the gap.
		back := l.rated[to.ID]
		for k := range min(len(rated), scanned) {
			l.budget--
			p := rated[k]
			if p.Produced < gain {
				break
			}
			at := sort.Search(len(back), func(m int) bool { return back[m].Produced <= p.Produced-gap/2 })
			for _, m := range []int{at, at - 1} {
				if m < 0 || m >= len(back) {
					continue
				}
				q := back[m]
				if sent := p.Produced - q.Produced; sent >= gain && sent < gap && l.movable(p, from, to) && l.movable(q, to, from) && l.spares(brokers, i, p, q, from, to) {
					return p, q
				}
			}
		}
		return nil, nil
	})
}

// spares says whether moving p from one broker to the other, and q back when
// it is a swap, keeps every other criterion of copies within its tolerance
// among the brokers levelled, or no further from it than it was: the order
// says which criterion is evened out first, none is evened out at the cost of
// another. Disk and replicas alone, the criteria before the rates, level as
// they did then, neither held to the other: the count moves the smallest
// partitions to spare the disks, and the disk evens out again what it moved.
func (l *leveler) spares(brokers []*node, i int, p, q *part, from, to *node) bool {
	if l.rated == nil { // no rate among the criteria
		return true
	}
	// Across racks, the tolerance still holds within each rack: the two racks
	// the move touches are weighed, each on its own mean.
	within := [][]*node{brokers}
	if l.across {
		within = [][]*node{l.racks[from.Rack]}
		if to.Rack != from.Rack {
			within = append(within, l.racks[to.Rack])
		}
	}
	return spared(l.by, i, within, p, q, from, to)
}

// spared says whether moving p from one broker to the other, and q back when
// it is a swap, keeps every criterion of by but the i-th within its tolerance
// among each set of brokers within, or no further from it than it was.
func spared(by []Criterion, i int, within [][]*node, p, q *part, from, to *node) bool {
	for j, c := range by {
		if j == i {
			continue
		}
		g := gauges[c.Name]
		d := g.share(p)
		if q != nil {
			d -= g.share(q)
		}
		for _, among := range within {
			if d != 0 && !bounded(among, g, c, from, to, d) {
				return false
			}
		}
	}
	return true
}

// bounded says whether d of a criterion going from one broker to the other,
// either of them among brokers or both, leaves the gap among brokers within the
// tolerance, or no wider than it was for their mean.
func bounded(brokers []*node, g gauge, c Criterion, from, to *node, d int64) bool {
	var total, total2 int64
	lo, hi := int64(math.MaxInt64), int64(math.MinInt64)
	lo2, hi2 := lo, hi
	for _, b := range brokers {
		v := g.of(b)
		total += v
		lo, hi = min(lo, v), max(hi, v)
		switch b {
		case from:
			v -= d
		case to:
			v += d
		}
		total2 += v
		lo2, hi2 = min(lo2, v), max(hi2, v)
	}
	n := float64(len(brokers))
	gap, gap2 := float64(hi-lo), float64(hi2-lo2)
	return gap2 <= math.Floor(g.slack(c, float64(total2)/n)) || gap2*float64(total) <= gap*float64(total2)
}

// gapAfter gives the gap among brokers between the most and the least of a
// criterion once d of it goes from one broker to the other, none when nil.
func gapAfter(brokers []*node, g gauge, from, to *node, d int64) int64 {
	lo, hi := int64(math.MaxInt64), int64(math.MinInt64)
	for _, b := range brokers {
		v := g.of(b)
		switch b {
		case from:
			v -= d
		case to:
			v += d
		}
		lo, hi = min(lo, v), max(hi, v)
	}
	return hi - lo
}

// ceiling is the widest gap a criterion of leaders may reach over the brokers
// alive while another is evened out.
type ceiling struct {
	g   gauge
	gap int64
}

// ceilings gives criteria of leaders their tolerance as a ceiling, or the gap
// they have now when it is wider. A hand-over moves a lead between brokers
// alive: what they lead in all, and so the tolerance, does not change.
func (w *world) ceilings(by []Criterion) []ceiling {
	var out []ceiling
	for _, c := range by {
		g := gauges[c.Name]
		var total int64
		for _, b := range w.alive {
			total += g.of(b)
		}
		out = append(out, ceiling{g, max(gapAfter(w.alive, g, nil, nil, 0), int64(g.slack(c, float64(total)/float64(len(w.alive)))))})
	}
	return out
}

// chainBudget bounds the partitions looked at by the chains of levelLeaders, and
// by the hand-overs: a cluster of 100,000 partitions with nothing left to gain
// is not walked for every broker.
const chainBudget = 4_000_000

// levelBudget is the same bound for the leveler, over a whole plan: the partitions its picks look at. A variable so that a test lowers it.
var levelBudget = chainBudget

// levelLeaders brings forward, in the partitions of the brokers that lead too
// many, a replica on a broker that leads too few. A first replica on a lost
// broker leads nothing: the replica alive that leads the fewest takes its place.
// Then, over a few rounds, a broker past the mean and its slack hands a partition
// to a replica that leads two fewer; then along chains: it hands a partition to a
// replica whose broker hands one of its own on, until a broker that leads two
// fewer than the first. Without a gap aimed at, the slack is nil and it stops when
// no chain is left, the leaders then as even as the replicas allow. With one, the
// chains go on from any broker, those below the mean raised too, until the most
// and the fewest are within the gap aimed at, which they reach whenever any order
// of the replicas does. No hand-over takes another criterion of leaders past its
// ceiling. Only the order of the replicas changes: no data moves.
func (w *world) levelLeaders(aim float64, caps []ceiling) {
	if len(w.alive) == 0 {
		return
	}
	total := 0
	for _, b := range w.alive {
		total += b.leads
	}
	mean := float64(total) / float64(len(w.alive))
	slack := 0.0
	if aim > 0 {
		slack = float64(max(1, int(aim*mean/2)))
	}
	fewest := func(p *part) int {
		pick := 0
		for i := 1; i < len(p.now); i++ {
			if b := w.node(p.now[i]); !b.Lost && (pick == 0 || b.leads < w.node(p.now[pick]).leads) {
				pick = i
			}
		}
		return pick
	}
	for round := range 3 {
		changed := false
		for _, p := range w.parts {
			if p.Moving || len(p.now) < 2 {
				continue
			}
			first := w.node(p.now[0])
			if first.Lost && round == 0 {
				if pick := fewest(p); pick > 0 {
					w.lead(p, pick)
					changed = true
				}
				continue
			}
			if first.Lost || float64(first.leads) <= mean+slack {
				continue
			}
			if pick := fewest(p); pick > 0 && first.leads-w.node(p.now[pick]).leads >= 2 && w.leadsKeep(caps, p, first, w.node(p.now[pick])) {
				w.lead(p, pick)
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	w.chainLeaders(func(b *node) bool { return float64(b.leads) > mean+slack || slack == 0 }, 1, caps)
	if aim > 0 {
		total = 0
		for _, b := range w.alive {
			total += b.leads
		}
		w.chainLeaders(func(*node) bool { return true }, max(1, int(aim*float64(total)/float64(len(w.alive)))), caps)
	}
}

// lead brings replica i of a partition first.
func (w *world) lead(p *part, i int) {
	from, to := w.node(p.now[0]), w.node(p.now[i])
	from.leads--
	from.read -= p.Read
	to.leads++
	to.read += p.Read
	p.now[0], p.now[i] = p.now[i], p.now[0]
}

// evenLeaders evens out the criteria of leaders in their order, by the order of
// the replicas alone: the count of leaders by levelLeaders and its chains, the
// read rate by handing partitions over one at a time. While one is evened out,
// the one above keeps within its tolerance, or the gap it has then; the one
// below within its own, or the gap it had before the leaders, to be evened out
// next: a hand-over for the read rate moves a leader too, and the chains for
// the leaders move what is read.
func (w *world) evenLeaders(by []Criterion) {
	if len(w.alive) == 0 {
		return
	}
	before := w.ceilings(by)
	for i, c := range by {
		caps := append(w.ceilings(by[:i]), before[i+1:]...)
		if c.Name == ByLeaders {
			w.levelLeaders(c.Tolerance, caps)
			continue
		}
		w.handOver(c, caps)
	}
}

// handOver evens out a criterion of leaders over the brokers alive while their
// gap is past its tolerance: the broker that carries the most hands the lead of
// one of its partitions to the replica alive that carries the least, never
// above where the first one stood. The partition is picked as bytes picks one,
// the largest share that closes at most half of the gap, or else the smallest
// that still narrows it. A hand-over copies nothing: any share counts, the
// minimal gain of a copy does not. It takes no other criterion of leaders past
// its ceiling. Each one narrows the sum of the squares of the loads: it ends.
func (w *world) handOver(c Criterion, caps []ceiling) {
	if len(w.alive) < 2 {
		return
	}
	g := gauges[c.Name]
	// The partitions each broker leads, the largest share first.
	led := map[int32][]*part{}
	for _, p := range w.parts {
		if !p.Moving && len(p.now) > 1 && !w.node(p.now[0]).Lost {
			led[p.now[0]] = append(led[p.now[0]], p)
		}
	}
	for _, held := range led {
		slices.SortStableFunc(held, func(a, b *part) int { return cmp.Compare(g.share(b), g.share(a)) })
	}
	var total int64
	for _, b := range w.alive {
		total += g.of(b)
	}
	allowed := int64(g.slack(c, float64(total)/float64(len(w.alive))))
	order := slices.Clone(w.alive)
	for budget := chainBudget; budget > 0; {
		slices.SortStableFunc(order, func(a, b *node) int { return cmp.Or(cmp.Compare(g.of(b), g.of(a)), cmp.Compare(a.ID, b.ID)) })
		low := g.of(order[len(order)-1])
		var pick *part
		var to *node
		at := 0
		// try takes p, led by from, when one of its replicas can lead it: the
		// one alive that carries the least among those it narrows the gap with.
		try := func(p *part, from *node) {
			budget--
			d := g.share(p)
			if d <= 0 {
				return
			}
			for k := 1; k < len(p.now); k++ {
				b := w.node(p.now[k])
				if !b.Lost && g.of(b)+d < g.of(from) && (to == nil || g.of(b) < g.of(to)) && w.leadsKeep(caps, p, from, b) {
					pick, to, at = p, b, k
				}
			}
		}
		for _, from := range order {
			gap := g.of(from) - low
			if gap <= allowed || budget <= 0 {
				break
			}
			held := led[from.ID]
			start := sort.Search(len(held), func(k int) bool { return g.share(held[k]) <= gap/2 })
			for k := start; k < min(start+scanned, len(held)) && pick == nil; k++ {
				try(held[k], from)
			}
			for k := start - 1; k >= max(start-scanned, 0) && pick == nil; k-- {
				try(held[k], from)
			}
			if pick != nil {
				break
			}
		}
		if pick == nil {
			return
		}
		was := w.node(pick.now[0])
		w.lead(pick, at)
		held := led[was.ID]
		led[was.ID] = slices.Delete(held, slices.Index(held, pick), slices.Index(held, pick)+1)
		into := led[to.ID]
		i := sort.Search(len(into), func(k int) bool { return g.share(into[k]) <= g.share(pick) })
		led[to.ID] = slices.Insert(into, i, pick)
	}
}

// leadsKeep says whether p handing its lead from one broker to the other keeps
// the criteria of leaders under their ceilings.
func (w *world) leadsKeep(caps []ceiling, p *part, from, to *node) bool {
	for _, k := range caps {
		if d := k.g.share(p); d != 0 && gapAfter(w.alive, k.g, from, to, d) > k.gap {
			return false
		}
	}
	return true
}

// chainKeeps says whether the leads handed along a chain keep the criteria of
// leaders under their ceilings: it hands them, weighs, and hands them back.
func (w *world) chainKeeps(path []hand, caps []ceiling) bool {
	if len(caps) == 0 {
		return true
	}
	for _, s := range path {
		w.lead(s.p, s.at)
	}
	ok := true
	for _, k := range caps {
		ok = ok && gapAfter(w.alive, k.g, nil, nil, 0) <= k.gap
	}
	// Each link is a partition of its own: handed again, it is as it was.
	for _, s := range path {
		w.lead(s.p, s.at)
	}
	return ok
}

// chainLeaders hands leads along chains, from the brokers that lead the most
// and that over allows, each to a broker that leads two fewer, keeping the
// criteria of leaders under their ceilings, until none is left, the most and
// the fewest are within allowed, or the budget runs out.
func (w *world) chainLeaders(over func(*node) bool, allowed int, caps []ceiling) {
	led := map[int32][]*part{}
	for _, p := range w.parts {
		if !p.Moving && len(p.now) > 1 && !w.node(p.now[0]).Lost {
			led[p.now[0]] = append(led[p.now[0]], p)
		}
	}
	budget := chainBudget
	order := slices.Clone(w.alive)
	for budget > 0 {
		slices.SortStableFunc(order, func(a, b *node) int { return cmp.Or(cmp.Compare(b.leads, a.leads), cmp.Compare(a.ID, b.ID)) })
		lowest := order[len(order)-1].leads
		if order[0].leads-lowest <= allowed {
			return
		}
		moved := false
		for _, from := range order {
			if from.leads < lowest+2 || budget <= 0 {
				break
			}
			if !over(from) {
				continue
			}
			path, cost := w.chain(from, led)
			budget -= cost
			if path == nil || !w.chainKeeps(path, caps) {
				continue
			}
			for _, s := range path {
				p, was := s.p, w.node(s.p.now[0])
				w.lead(p, s.at)
				held := led[was.ID]
				led[was.ID] = slices.Delete(held, slices.Index(held, p), slices.Index(held, p)+1)
				led[p.now[0]] = append(led[p.now[0]], p)
			}
			moved = true
			break
		}
		if !moved {
			return
		}
	}
}

// Leaders orders again the replicas of the selected partitions, the same
// brokers in each, so that their first replicas, the preferred leaders, spread
// over the brokers alive as evenly as the replicas allow, counted among the
// selected partitions. A partition keeps its order unless changing it brings the
// counts closer; one moving keeps it, and counts. Nothing is copied: every move
// changes an order only.
func Leaders(c Cluster, selected func(Partition) bool) []Move {
	parts := make([]Partition, 0, len(c.Partitions))
	for _, p := range c.Partitions {
		if selected(p) {
			// The order of the partitions is that of their names, whatever
			// their sizes do under traffic: the same cluster, the same plan.
			p.Size = 0
			parts = append(parts, p)
		}
	}
	w := newWorld(Cluster{Brokers: c.Brokers, Partitions: parts})
	w.levelLeaders(0, nil)
	return w.moves()
}

// Spread gives the gap between the most and the fewest of counts, as a share
// of their mean: 0.1 for 10 %, 0 when there is nothing to count.
func Spread(counts []int) float64 {
	if len(counts) == 0 {
		return 0
	}
	lo, hi, total := counts[0], counts[0], 0
	for _, n := range counts {
		lo, hi, total = min(lo, n), max(hi, n), total+n
	}
	if total == 0 {
		return 0
	}
	return float64(hi-lo) * float64(len(counts)) / float64(total)
}

// CriterionSpread is the spread of one criterion before and after a plan,
// as Spread gives it.
type CriterionSpread struct {
	Name      string  `json:"name"`
	Tolerance float64 `json:"tolerance"`
	Before    float64 `json:"before"`
	After     float64 `json:"after"`
}

// Spreads gives each criterion its spread before and after the moves over the
// brokers alive, (max − min) ÷ mean: in the rack where it is the widest for a
// criterion of copies, which a rebalance evens out rack by rack; over the whole
// cluster for a criterion of leaders, the leaders counted as Balance counts
// them. The brokers leaving, those a drain or a relocation empties, do not
// count: the plan evens out those that stay.
func Spreads(c Cluster, moves []Move, by []Criterion, leaving ...int32) []CriterionSpread {
	names := []string{ByDisk, ByReplicas, ByProduced, ByRead, ByLeaders}
	at := map[int32]*[5][2]float64{}
	var racks []string
	byRack := map[string][]int32{}
	for _, b := range c.Brokers {
		if !b.Lost && !slices.Contains(leaving, b.ID) {
			at[b.ID] = &[5][2]float64{}
			if byRack[b.Rack] == nil {
				racks = append(racks, b.Rack)
			}
			byRack[b.Rack] = append(byRack[b.Rack], b.ID)
		}
	}
	add := func(id int32, k, when int, v float64) {
		if s := at[id]; s != nil {
			s[k][when] += v
		}
	}
	moved := make(map[string]map[int32][]int32, len(moves))
	for _, m := range moves {
		if moved[m.Topic] == nil {
			moved[m.Topic] = map[int32][]int32{}
		}
		moved[m.Topic][m.Partition] = m.To
	}
	for _, p := range c.Partitions {
		after, changed := moved[p.Topic][p.ID]
		if !changed {
			after = p.Replicas
		}
		for when, list := range [2][]int32{p.Replicas, after} {
			for _, id := range list {
				add(id, 0, when, float64(p.Size))
				add(id, 1, when, 1)
				add(id, 2, when, float64(p.Produced))
			}
		}
		leader := [2]int32{p.Leader, p.Leader}
		if changed && len(after) > 0 {
			leader[1] = after[0]
		}
		for when, id := range leader {
			if id >= 0 {
				add(id, 3, when, float64(p.Read))
				add(id, 4, when, 1)
			}
		}
	}
	gapOf := func(ids []int32, k, when int) float64 {
		lo, hi, sum := math.Inf(1), math.Inf(-1), 0.0
		for _, id := range ids {
			v := at[id][k][when]
			lo, hi, sum = min(lo, v), max(hi, v), sum+v
		}
		if len(ids) == 0 || sum <= 0 {
			return 0
		}
		return (hi - lo) * float64(len(ids)) / sum
	}
	var alive []int32
	for _, rack := range racks {
		alive = append(alive, byRack[rack]...)
	}
	out := make([]CriterionSpread, 0, len(by))
	for _, cr := range by {
		k := slices.Index(names, cr.Name)
		if k < 0 {
			continue
		}
		s := CriterionSpread{Name: cr.Name, Tolerance: cr.Tolerance}
		for when, v := range []*float64{&s.Before, &s.After} {
			if gauges[cr.Name].leads {
				*v = gapOf(alive, k, when)
				continue
			}
			for _, rack := range racks {
				*v = max(*v, gapOf(byRack[rack], k, when))
			}
		}
		out = append(out, s)
	}
	return out
}

// hand is one link of a chain: replica at of p takes the lead.
type hand struct {
	p  *part
	at int
}

// chain looks, breadth first, for the shortest chain from a broker to one that
// leads two fewer, and says how many partitions it looked at.
func (w *world) chain(from *node, led map[int32][]*part) ([]hand, int) {
	came := map[int32]hand{}
	seen := map[int32]bool{from.ID: true}
	queue := []*node{from}
	cost := 0
	for len(queue) > 0 {
		x := queue[0]
		queue = queue[1:]
		for _, p := range led[x.ID] {
			cost++
			for i := 1; i < len(p.now); i++ {
				y := w.node(p.now[i])
				if y.Lost || seen[y.ID] {
					continue
				}
				seen[y.ID] = true
				came[y.ID] = hand{p, i}
				if y.leads > from.leads-2 {
					queue = append(queue, y)
					continue
				}
				var path []hand
				for at := y.ID; at != from.ID; {
					h := came[at]
					path = append(path, h)
					at = h.p.now[0]
				}
				return path, cost
			}
		}
	}
	return nil, cost
}

// BrokerBalance is one broker before and after a plan.
type BrokerBalance struct {
	ID          int32 `json:"id"`
	Replicas    int   `json:"replicas"`
	ReplicasTo  int   `json:"replicas_after"`
	Leaders     int   `json:"leaders"`
	LeadersTo   int   `json:"leaders_after"`
	Bytes       int64 `json:"bytes"`
	BytesTo     int64 `json:"bytes_after"`
	In          int   `json:"in"`
	Out         int   `json:"out"`
	BytesIn     int64 `json:"bytes_in"`
	DiskPercent int   `json:"disk_percent_after"` // -1 when unknown
}

// Across gives the bytes that moves copy from a leader in another rack:
// a new replica fetches from the leader of its partition, so a follower that
// moves within its rack still crosses.
func Across(c Cluster, moves []Move) int64 {
	rackOf := make(map[int32]string, len(c.Brokers))
	for _, b := range c.Brokers {
		rackOf[b.ID] = b.Rack
	}
	type ref struct {
		topic string
		id    int32
	}
	moved := make(map[ref]Partition, len(moves))
	for _, m := range moves {
		moved[ref{m.Topic, m.Partition}] = Partition{Leader: -1}
	}
	for _, p := range c.Partitions {
		if _, ok := moved[ref{p.Topic, p.ID}]; ok {
			moved[ref{p.Topic, p.ID}] = p
		}
	}
	var out int64
	for _, m := range moves {
		p := moved[ref{m.Topic, m.Partition}]
		if p.Leader < 0 {
			continue
		}
		for _, id := range m.To {
			if !slices.Contains(m.From, id) && rackOf[id] != rackOf[p.Leader] {
				out += p.Size
			}
		}
	}
	return out
}

// DiskLimit is the share of a disk that a plan may reach, in percent.
const DiskLimit = 90

// Balance gives each broker before and after the moves, the leaders counted as
// the replicas in first place, as a preferred election makes them. A disk is
// counted with what arrives and without what leaves, which it only frees at the
// end of a move.
func Balance(c Cluster, moves []Move) []BrokerBalance {
	by := map[int32]*BrokerBalance{}
	get := func(id int32) *BrokerBalance {
		b := by[id]
		if b == nil {
			b = &BrokerBalance{ID: id, DiskPercent: -1}
			by[id] = b
		}
		return b
	}
	for _, b := range c.Brokers {
		get(b.ID)
	}
	moved := make(map[string]map[int32]*Move, len(moves))
	for i := range moves {
		m := &moves[i]
		if moved[m.Topic] == nil {
			moved[m.Topic] = map[int32]*Move{}
		}
		moved[m.Topic][m.Partition] = m
	}
	for i := range c.Partitions {
		p := &c.Partitions[i]
		after := p.Replicas
		m := moved[p.Topic][p.ID]
		if m != nil {
			after = m.To
		}
		for _, id := range p.Replicas {
			b := get(id)
			b.Replicas++
			b.Bytes += p.Size
			if !slices.Contains(after, id) {
				b.Out++
			}
		}
		for _, id := range after {
			b := get(id)
			b.ReplicasTo++
			b.BytesTo += p.Size
			if !slices.Contains(p.Replicas, id) {
				b.In++
				b.BytesIn += p.Size
			}
		}
		if p.Leader >= 0 {
			get(p.Leader).Leaders++
		}
		if len(after) > 0 {
			if m == nil && p.Leader >= 0 {
				get(p.Leader).LeadersTo++
			} else {
				get(after[0]).LeadersTo++
			}
		}
	}
	for _, br := range c.Brokers {
		if b := by[br.ID]; br.DiskTotal > 0 && br.DiskUsable >= 0 {
			b.DiskPercent = int((br.DiskTotal - br.DiskUsable + b.BytesIn) * 100 / br.DiskTotal)
		}
	}
	out := make([]BrokerBalance, 0, len(by))
	for _, b := range by {
		out = append(out, *b)
	}
	slices.SortFunc(out, func(a, b BrokerBalance) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// Overfull lists the brokers that a plan would fill beyond DiskLimit, among
// those it adds to.
func Overfull(balance []BrokerBalance) []int32 {
	var out []int32
	for _, b := range balance {
		if b.In > 0 && b.DiskPercent > DiskLimit {
			out = append(out, b.ID)
		}
	}
	return out
}

// sameSet says whether two lists hold the same brokers, in whatever order.
func sameSet(a, b []int32) bool {
	return len(a) == len(b) && slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}
