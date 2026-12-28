package selfwatch

import (
	"fmt"
	"regexp"
	"strings"
)

// The thresholds: an orange cell from three times its rhythm, a red one from twenty times (the collection itself slows
// down to twenty times its rhythm, and counts a gap past three waits), with a floor each so that a quick rhythm does not
// turn the screen on a hiccup.
const (
	warnFactor = 3
	badFactor  = 20
	warnFloor  = int64(30_000)  // ms
	badFloor   = int64(300_000) // ms
)

// WarnAfter is the age (ms) from which a reading is late: three times the wait in force, 30 s at least. When the
// collection slowed down by itself (pacedMs above the rhythm), the wait in force is the slower one.
func WarnAfter(everyMs, pacedMs int64) int64 {
	wait := max(everyMs, pacedMs)
	return max(warnFactor*wait, warnFloor)
}

// BadAfter is the age (ms) from which a reading is lost: twenty times the nominal rhythm, 5 minutes at least. The slow-down
// does not move it.
func BadAfter(everyMs int64) int64 { return max(badFactor*everyMs, badFloor) }

// Evaluate judges every source of a cluster at the date now (ms).
func Evaluate(now int64, in ClusterInput) ClusterHealth {
	if in.NowMs != 0 {
		now = in.NowMs
	}
	h := ClusterHealth{ID: in.ID, Name: in.Name, Sim: in.Sim, Lost: in.Lost, Level: LevelNone}
	unjoined := neverJoined(in)
	for _, s := range in.Sources {
		c := evaluateSource(now, in, s)
		// A cluster that was never joined: what does not depend on the cluster itself (the agents, Connect, the registry) has nothing to
		// read before the connection, and says so, without a colour.
		if unjoined && !mainSource(s.Source) && s.Source != SrcMetaLog && s.OKAtMs == 0 && c.State == StateNever {
			c.State, c.Level = StateBlocked, LevelNone
		}
		h.Cells = append(h.Cells, c)
		h.Level = max(h.Level, c.Level)
	}
	return h
}

// neverJoined says that the cluster was tried and that neither its metadata nor its offsets ever came.
func neverJoined(in ClusterInput) bool {
	if in.Lost || in.Sim {
		return false
	}
	var md, off *SourceInput
	for i := range in.Sources {
		switch in.Sources[i].Source {
		case SrcMetadata:
			md = &in.Sources[i]
		case SrcOffsets:
			off = &in.Sources[i]
		}
	}
	return md != nil && off != nil && md.Configured && md.Tried && md.OKAtMs == 0 && off.OKAtMs == 0 && !md.Simulated
}

// mainSource says that the source is one whose loss makes Koncierge blind on the cluster.
func mainSource(s Source) bool { return s == SrcMetadata || s == SrcOffsets }

func evaluateSource(now int64, cl ClusterInput, s SourceInput) Cell {
	c := Cell{Source: s.Source, State: StateOK, Level: LevelOK, AgeMs: -1, EveryMs: s.EveryMs, PacedMs: s.PacedMs,
		Failures: s.Failures, LastAtMs: s.AtMs, LastOKAtMs: s.OKAtMs}
	if s.EveryMs > 0 {
		c.WarnAfterMs, c.BadAfterMs = WarnAfter(s.EveryMs, s.PacedMs), BadAfter(s.EveryMs)
	}
	if s.OKAtMs > 0 {
		c.AgeMs = max(now-s.OKAtMs, 0)
	}
	// What the colour of a source that fails is, by how long it has: orange at once, red past the loss threshold, and
	// red at once for a main source that was never read.
	lose := func(state State) {
		c.State, c.Level = state, LevelWarn
		if (c.AgeMs >= 0 && s.EveryMs > 0 && c.AgeMs > BadAfter(s.EveryMs)) || (c.AgeMs < 0 && mainSource(s.Source)) {
			c.Level = LevelBad
		}
	}
	// causes sets what tells a refused source: the refusal, and the brokers that are mute at the same time.
	causes := func() {
		c.Causes = []Cause{CauseSourceDenied}
		if len(s.Muted) > 0 {
			c.Causes, c.Muted = append(c.Causes, CauseBrokerMute), s.Muted
		}
	}
	if s.Configured && !cl.Lost && !s.Simulated {
		c.Agents = s.Agents
	}
	switch {
	case !s.Configured:
		c.State, c.Level = StateOff, LevelNone
		return c
	case cl.Lost:
		c.State, c.Level = StateLost, LevelBad
		c.Err = Scrub(s.Err)
		return c
	case s.Simulated:
		c.State, c.Level = StateSim, LevelNone
		return c
	}
	if s.Err != "" && s.Tried {
		c.Err = Scrub(s.Err)
	}
	switch {
	case s.Denied:
		c.State, c.Level, c.Cause = StateDenied, LevelWarn, CauseSourceDenied
		causes()
		if s.DeniedRight.Operation != "" {
			r := s.DeniedRight
			c.Right, c.Rights = &r, []Right{r}
		}
	case !s.Tried && s.OKAtMs == 0:
		c.State, c.Level = StateNever, LevelNone
	case s.OKAtMs == 0:
		lose(StateNever)
	case s.Err != "" && s.AtMs >= s.OKAtMs:
		lose(StateFailing)
	case s.EveryMs > 0 && c.AgeMs > WarnAfter(s.EveryMs, s.PacedMs):
		lose(StateLate)
	case len(s.Refused) > 0:
		// A refusal does not hide a broker that is mute: both are told, the mute broker is named as well.
		c.State, c.Level, c.Cause = StateDenied, LevelWarn, CauseSourceDenied
		causes()
		c.Rights = s.Refused
		r := s.Refused[0]
		c.Right = &r
	case len(s.Muted) > 0:
		c.State, c.Level, c.Cause, c.Muted = StatePartial, LevelWarn, CauseBrokerMute, s.Muted
		c.Causes = []Cause{CauseBrokerMute}
	case s.Partial > 0 || s.Silent > 0:
		c.State, c.Level, c.Silent, c.Total = StatePartial, LevelWarn, s.Silent, s.Total
	}
	return c
}

// Verdict is the answer of the pastille: whether Koncierge manages to watch, with the cell that says why.
type Verdict struct {
	Level Level `json:"level"`
	// Phrase is the sentence in English, for the tools that read it; the interface words it from Code.
	Code   string `json:"code"`
	Phrase string `json:"phrase"`
	// Cluster and Source name the worst cell (empty when the verdict does not come from a cell).
	Cluster string `json:"cluster,omitempty"`
	Source  Source `json:"source,omitempty"`
}

// Judge gives the verdict over the clusters the caller sees and the level of the resources: red for the main sources
// of a cluster, for the store that refuses to write or for the disk; orange for the volume filling up, then for
// anything else that is not in time (an annex source in red colours its cell and leaves the pastille orange); otherwise ok.
func Judge(clusters []ClusterHealth, resources Level) Verdict {
	v := Verdict{Level: LevelOK, Code: "ok", Phrase: "Koncierge reads every cluster in time."}
	if resources == LevelBad {
		return Verdict{Level: LevelBad, Code: "resources", Phrase: "Koncierge lacks room or cannot write its history."}
	}
	var warn *Verdict
	for _, cl := range clusters {
		for _, c := range cl.Cells {
			switch {
			case c.Level == LevelBad && mainSource(c.Source):
				return Verdict{Level: LevelBad, Code: "main_" + string(c.State), Cluster: cl.ID, Source: c.Source,
					Phrase: fmt.Sprintf("Koncierge no longer reads %s of cluster %s (%s).", c.Source, cl.Name, c.State)}
			case c.Level >= LevelWarn && warn == nil:
				warn = &Verdict{Level: LevelWarn, Code: "source_" + string(c.State), Cluster: cl.ID, Source: c.Source,
					Phrase: fmt.Sprintf("Koncierge reads %s of cluster %s with a limit (%s).", c.Source, cl.Name, c.State)}
			}
		}
	}
	switch {
	case resources == LevelWarn:
		return Verdict{Level: LevelWarn, Code: "resources", Phrase: "Koncierge is short of room."}
	case warn != nil:
		return *warn
	}
	return v
}

// The partial errors of the topology and of the offsets are text, written by internal/source (sumErrors and its
// neighbours): "<what>: <n> refused: <PROTOCOL_ERROR: text>", "metadata: <n> topics no longer described: not authorized".
// ParseRefused reads the ones that say a refusal; a test in internal/source holds the two ends to the same format.
var protocolDenied = regexp.MustCompile(`\b(GROUP|TOPIC|CLUSTER|TRANSACTIONAL_ID|DELEGATION_TOKEN)_AUTHORIZATION_FAILED\b`)

// ParseRefused gives the right that a line of partial errors says is missing, false for any other line.
func ParseRefused(line string) (Right, bool) {
	what, rest, ok := strings.Cut(line, ": ")
	if !ok {
		return Right{}, false
	}
	op := "Describe"
	if strings.HasSuffix(what, "configs") {
		op = "DescribeConfigs"
	}
	if m := protocolDenied.FindStringSubmatch(rest); m != nil {
		res := map[string]string{"GROUP": "Group", "TOPIC": "Topic", "CLUSTER": "Cluster", "TRANSACTIONAL_ID": "TransactionalId", "DELEGATION_TOKEN": "DelegationToken"}[m[1]]
		return Right{Operation: op, Resource: res}, true
	}
	if what == "metadata" && strings.HasSuffix(rest, "not authorized") {
		return Right{Operation: "Describe", Resource: "Topic"}, true
	}
	return Right{}, false
}

// RefusedIn gives the rights that a list of partial errors says are missing, each once, in the order of the lines.
func RefusedIn(lines []string) []Right {
	var out []Right
	seen := map[Right]bool{}
	for _, l := range lines {
		if r, ok := ParseRefused(l); ok && !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out
}
