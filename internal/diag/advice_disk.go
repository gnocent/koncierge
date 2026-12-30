package diag

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/source"
)

// What to do about a disk that fills up. Shortening a retention erases messages: nothing is proposed where one could be
// lost unread, and no duration where how far a single reader is behind is not known.

const diskDayMs = 24 * 3_600_000

// diskFullBad is the share of the fullest log directory from which the disk is bad.
const diskFullBad = 0.95

// The ranks of the codes of a disk, their lines in the table of the codes of a broker.
const (
	diskRankRestart = 6
	diskRankCut     = 7
	diskRankFree    = 8
)

// Shorter is the topic of a broker whose retention can be shortened.
type Shorter struct {
	Topic string
	// Key is the setting to change: retention.ms, or local.retention.ms in tiered storage.
	Key    string
	FromMs int64
	// ToMs is 0 when the disk is under its target: there is nothing to free yet, so no duration.
	ToMs int64
	// MinMs is the shortest retention that keeps what the slowest reader has not read; Group and AgeMs say who it is and how
	// far behind. All 0 when nobody is behind.
	MinMs int64
	Group string
	AgeMs int64
	// After is a stopped group with unread messages there: it must run again before anything is shortened.
	After string
	// Free is what the cut gives back and Excess what the broker holds over its target, in bytes.
	Free, Excess int64
	// Share is that of the topic in what the broker holds, 0 to 1.
	Share float64
}

// ShorterRetention picks, from the biggest topic of a broker down, the first whose retention can be shortened. mayCut says
// that a topic is one of a user; internal and compacted topics are never picked, nor one of which a reader has an unknown
// delay or a partition a group has not committed on, and none at all when who reads the topics is not wholly known or the
// reading is incomplete.
func ShorterRetention(in Input, broker int32, mayCut func(*source.Topic) bool) (Shorter, bool) {
	return shorterRetention(in, NewDisksReading(in), broker, mayCut)
}

// DisksReading is what the disks of all the brokers rest on, made once, on the first disk that asks: a pass over the
// readers or over the sizes is not worth one per broker.
type DisksReading struct {
	in      Input
	read    bool
	unknown bool
	pairs   map[string][]TopicPair
	largest map[int32][]TopicShare
}

// NewDisksReading prepares the reading of an Input that does not change while it is used.
func NewDisksReading(in Input) *DisksReading { return &DisksReading{in: in} }

func (r *DisksReading) load() {
	if r.read {
		return
	}
	r.read = true
	if r.unknown = ReadersUnknown(r.in); !r.unknown {
		r.pairs, r.largest = TopicPairs(r.in), largestByBroker(r.in.Topology)
	}
}

func shorterRetention(in Input, r *DisksReading, broker int32, mayCut func(*source.Topic) bool) (Shorter, bool) {
	t := in.Topology
	if t == nil || mayCut == nil || in.Past || in.Incomplete || len(in.CoordLost) > 0 || in.PositionsOld || sizesOld(in, broker) {
		return Shorter{}, false
	}
	if r.load(); r.unknown {
		return Shorter{}, false
	}
	var excess int64
	if used, total, ok := FullestLogDir(t, broker); ok {
		excess = max(used-int64(DiskTarget(in)*float64(total)), 0)
	}
	for _, s := range r.largest[broker] {
		tp := t.Topic(s.Topic)
		if tp == nil || tp.Internal || strings.Contains(tp.Config["cleanup.policy"], "compact") || !mayCut(tp) ||
			tp.RetentionMs <= diskDayMs || s.Bytes <= 0 {
			continue
		}
		c := Shorter{Topic: s.Topic, Key: "retention.ms", FromMs: tp.RetentionMs, Excess: excess, Share: s.Share / 100}
		if tp.RemoteStorage {
			c.Key = "local.retention.ms"
			if v, err := strconv.ParseInt(tp.Config[c.Key], 10, 64); err == nil && v > 0 {
				c.FromMs = v
			}
		}
		if c.FromMs <= diskDayMs || !c.readers(r.pairs[s.Topic]) || uncommitted(in, tp, r.pairs[s.Topic]) {
			continue
		}
		if excess == 0 {
			if max(c.MinMs, diskDayMs) >= c.FromMs {
				continue
			}
			return c, true
		}
		// In the proportion of the bytes to free, the topic taken as spread evenly over its time, to the whole day above.
		next := int64(diskDayMs)
		if excess < s.Bytes {
			next = wholeDays(int64(float64(c.FromMs) * float64(s.Bytes-excess) / float64(s.Bytes)))
			if next >= c.FromMs {
				next = c.FromMs - diskDayMs
			}
		}
		c.ToMs = max(next, c.MinMs, diskDayMs)
		if c.ToMs >= c.FromMs {
			continue
		}
		c.Free = int64(float64(s.Bytes) * float64(c.FromMs-c.ToMs) / float64(c.FromMs))
		return c, true
	}
	return Shorter{}, false
}

// sizesOld says that the sizes of a broker are not those of now: it is silent, or they are kept from before a silence.
func sizesOld(in Input, broker int32) bool {
	return in.Stale[broker].Since > 0 || slices.Contains(in.Topology.LogDirsKept, broker)
}

// uncommitted says that a group positioned on the topic has committed nothing on a partition that holds messages, or may:
// how late it reads there is not known. A share group never commits.
func uncommitted(in Input, tp *source.Topic, pairs []TopicPair) bool {
	o := in.Offsets
	for _, p := range pairs {
		if g := in.Topology.Group(p.Group); g != nil && g.Type == "share" {
			continue
		}
		if o == nil {
			return true
		}
		for _, part := range tp.Partitions {
			if at, ok := o.Commits[p.Group][tp.Name][part.ID]; ok && at >= 0 {
				continue
			}
			end, endRead := o.End[tp.Name][part.ID]
			start, startRead := o.Start[tp.Name][part.ID]
			if !endRead || !startRead || end > start {
				return true
			}
		}
	}
	return false
}

// readers sets what the readers of the topic allow; false when the delay of one of them is not known.
func (c *Shorter) readers(pairs []TopicPair) bool {
	var stopped int64 = -1
	for _, p := range pairs {
		if !p.Positioned || p.Unreadable != "" || p.Projected || (p.Behind != nil && p.Behind.Open) || (p.Behind == nil && p.Lag > 0) {
			return false
		}
		var age int64
		if p.Behind != nil {
			age = max(p.Behind.Hi, p.Behind.Age())
		}
		// Half as long again as the delay.
		if least := wholeDays(age + age/2); least > c.MinMs || (least == c.MinMs && age > c.AgeMs) {
			c.MinMs, c.Group, c.AgeMs = least, p.Group, age
		}
		if !p.Live && p.Lag > 0 && (age > stopped || (age == stopped && p.Group < c.After)) {
			stopped, c.After = age, p.Group
		}
	}
	return true
}

func wholeDays(ms int64) int64 { return (ms + diskDayMs - 1) / diskDayMs * diskDayMs }

// FullestLogDir is what the fullest log directory of a broker holds and can hold, the one the problem disk_full is about
// (issues.go, disks); ok is false when none was read.
func FullestLogDir(t *source.Topology, broker int32) (used, total int64, ok bool) {
	best := -1.0
	for _, d := range t.LogDirs {
		if d.Broker != broker || d.Total <= 0 || d.Usable < 0 || d.Offline || d.Err != "" {
			continue
		}
		if f := 1 - float64(d.Usable)/float64(d.Total); f > best {
			best, used, total, ok = f, d.Total-d.Usable, d.Total, true
		}
	}
	return used, total, ok
}

func diskWarnPercent(in Input) int {
	if in.DiskWarn > 0 {
		return in.DiskWarn
	}
	return int(math.Round(DiskFullWarn * 100))
}

// DiskTarget is the share of the disk that the gesture brings a broker back under: the objective of the problem less five points.
func DiskTarget(in Input) float64 { return float64(diskWarnPercent(in)-5) / 100 }

// DiskFacts is what the advice on the disk of one broker rests on, beside the Input.
type DiskFacts struct {
	Broker int32
	// Stopped names the groups that nobody reads and that have unread messages on the partitions it leads.
	Stopped []string
	// Connectors gives the connector of a group, as "connect/name".
	Connectors map[string]string
	// MayCut says that a topic is one of a user.
	MayCut func(*source.Topic) bool
	// FullAt is the day its disk is full (Unix ms), 0 when no date is said.
	FullAt     int64
	QuorumLost bool
	// Incomplete says that the reading lacks a part of the cluster.
	Incomplete bool
	// Disks is shared by the brokers of one Input; nil: made for this one.
	Disks *DisksReading
}

// diskAdvice gives what to do about the disk of a broker that is over its objective or projected full, nil otherwise: the
// stopped reader to start again, then the retention to shorten, else the disk to free.
func diskAdvice(in Input, f DiskFacts) []judged {
	if in.Topology == nil || in.Past || sizesOld(in, f.Broker) {
		return nil
	}
	in.Incomplete = in.Incomplete || f.Incomplete
	level := StateWarn
	used, total, ok := FullestLogDir(in.Topology, f.Broker)
	over := ok && float64(used)/float64(total)*100 >= float64(diskWarnPercent(in))
	if ok && float64(used)/float64(total) >= diskFullBad {
		level = StateBad
	}
	soon := slices.ContainsFunc(in.DiskFills, func(d DiskFill) bool {
		return d.Broker == f.Broker && in.SaturationDays > 0 && d.Days < float64(in.SaturationDays)
	})
	if !over && !soon {
		return nil
	}
	r := f.Disks
	if r == nil {
		r = NewDisksReading(in)
	}
	pick, cut := shorterRetention(in, r, f.Broker, f.MayCut)
	cut = cut && !f.QuorumLost

	var all []judged
	add := func(rank int, a Advice) { all = append(all, judged{a, level, rank}) }
	// The group to start before the cut; without one, the most behind of the stopped ones.
	stopped := ""
	if cut {
		stopped = pick.After
	}
	if stopped == "" {
		stopped = mostBehind(in, f.Stopped)
	}
	if stopped != "" {
		j := in.JudgementOf(in.Topology.Group(stopped))
		a := Advice{Code: "restart_group", Group: stopped, Since: cmp.Or(j.LastAdvance, in.Activity[stopped].LastAdvance),
			Unsure: j.Indiscernible || j.Active == ActivityUnknown || in.GroupsMissing}
		if connector, ok := f.Connectors[stopped]; ok {
			a.Code = "repair_connector"
			a.Connect, a.Connector, _ = strings.Cut(connector, "/")
		}
		add(diskRankRestart, a)
	}
	broker := f.Broker
	if !cut {
		add(diskRankFree, Advice{Code: "free_disk", Broker: &broker})
		return all
	}
	share := pick.Share
	a := Advice{Code: "cut_retention", Topic: pick.Topic, Share: &share, FullAt: f.FullAt, After: pick.After, MinMs: pick.MinMs, Broker: &broker}
	if pick.MinMs > 0 {
		age := pick.AgeMs
		a.Group, a.AgeMs = pick.Group, &age
	}
	add(diskRankCut, a)
	return all
}

// mostBehind gives the group of the names that reads the latest, "" without one.
func mostBehind(in Input, names []string) string {
	best, age, lag := "", int64(-1), int64(-1)
	for _, l := range in.Lags {
		if !slices.Contains(names, l.Group) {
			continue
		}
		var a int64
		if l.Behind != nil {
			a = l.Behind.Age()
		}
		if cmp.Or(cmp.Compare(a, age), cmp.Compare(l.Lag, lag), cmp.Compare(best, l.Group)) > 0 {
			best, age, lag = l.Group, a, l.Lag
		}
	}
	return best
}

// DiskAdvice is what BrokerAdviceFacts and PlaceAdviceFacts take of the disk of a broker: the advice in the order it must
// be followed, and its gravity, "" without any.
func DiskAdvice(in Input, f DiskFacts) (level string, advice []Advice) {
	for _, j := range diskAdvice(in, f) {
		level = j.level
		advice = append(advice, j.Advice)
	}
	return level, advice
}
