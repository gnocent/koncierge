// Package selfwatch says whether Koncierge manages to watch, never whether a cluster is well: the state of each
// source of each cluster, the errors of the collection, the resources of the process. It makes no call to a cluster.
// What it holds is in memory and lost at a restart.
package selfwatch

// Source is a source of the collection of a cluster.
type Source string

const (
	SrcMetadata Source = "metadata" // the topology: brokers, topics, groups
	SrcOffsets  Source = "offsets"  // the offsets and the commits
	SrcMetaLog  Source = "metalog"  // the log of the metadata (__cluster_metadata)
	SrcAgents   Source = "agents"   // the agents of the metrics of the brokers and of the hosts
	SrcConnect  Source = "connect"  // Kafka Connect
	SrcRegistry Source = "registry" // the Schema Registry, read when a page asks
)

// Sources lists the six sources in the order of a row of the grid.
var Sources = []Source{SrcMetadata, SrcOffsets, SrcMetaLog, SrcAgents, SrcConnect, SrcRegistry}

// State is the state of the cell of a source.
type State string

const (
	StateOK      State = "ok"      // in time
	StateLate    State = "late"    // the last reading is older than the rhythm allows
	StatePartial State = "partial" // a reading came, with something missing (a mute broker, partial errors)
	StateDenied  State = "denied"  // refused: Right names the right that is missing
	StateFailing State = "failing" // the last attempt failed
	StateNever   State = "never"   // never read
	StateLost    State = "lost"    // the cluster changed or did not start
	StateOff     State = "off"     // not configured: no colour
	StateBlocked State = "blocked" // useless before the connection: the cluster was never joined, so this source has nothing to read yet (no colour)
	StateSim     State = "sim"     // simulated: no colour
)

// Level is the colour of a cell, of a cluster, of the pastille.
type Level int

const (
	LevelNone Level = iota // grey: nothing to judge
	LevelOK
	LevelWarn // orange
	LevelBad  // red
)

func (l Level) String() string {
	switch l {
	case LevelOK:
		return "ok"
	case LevelWarn:
		return "warn"
	case LevelBad:
		return "bad"
	}
	return "none"
}

// UnmarshalText reads a level from its name (the tests, the clients in Go).
func (l *Level) UnmarshalText(b []byte) error {
	for _, c := range []Level{LevelNone, LevelOK, LevelWarn, LevelBad} {
		if c.String() == string(b) {
			*l = c
			return nil
		}
	}
	*l = LevelNone
	return nil
}

// MarshalText writes a level as its name in the JSON.
func (l Level) MarshalText() ([]byte, error) { return []byte(l.String()), nil }

// Cause is why Koncierge sees less than it should. The three are told apart, in the code and on the screen: a broker that
// does not answer, a source that the account may not read, a server of Koncierge that does not answer.
type Cause string

const (
	CauseBrokerMute   Cause = "broker_mute"   // "broker 7 does not answer Koncierge; its figures are the last read"
	CauseSourceDenied Cause = "source_denied" // "Describe on Group is missing"
	CauseServerDown   Cause = "server_down"   // the browser does not reach the server: told by the interface alone
)

// Right is a right of Kafka (or of an HTTP service) that Koncierge lacks: "Describe on Group".
type Right struct {
	Operation string `json:"operation"`
	Resource  string `json:"resource"`
}

func (r Right) String() string {
	if r.Resource == "" {
		return r.Operation
	}
	return r.Operation + " on " + r.Resource
}

// SourceInput is what the collection says of one source, as plain values: the accessor of the clusters fills it.
type SourceInput struct {
	Source     Source
	Configured bool // false: the cluster does not use this source
	Simulated  bool // the source is played by the simulator
	Tried      bool // an attempt was made
	// AtMs is the date of the last attempt, OKAtMs that of the last reading that came (ms; 0 when none).
	AtMs, OKAtMs int64
	// EveryMs is the rhythm that the configuration sets (0: read when a page asks, no rhythm), PacedMs the wait in
	// force when the collection slowed down by itself (0 otherwise).
	EveryMs, PacedMs int64
	// Failures counts the attempts that failed since the start.
	Failures int64
	// Err is why the last attempt failed ("" when it came).
	Err string
	// Denied says that the source refuses the account, DeniedRight which right it lacks (as far as it is known).
	Denied      bool
	DeniedRight Right
	// Muted lists the brokers that do not answer while the rest does; Partial counts the other partial errors.
	Muted   []int32
	Partial int
	// Silent counts the agents that do not answer out of Total (the source agents).
	Silent, Total int
	// Refused lists the rights that the partial errors of the reading name (see ParseRefused).
	Refused []Right
	// Agents lists the agents of the source agents, one per broker or host, in the order the cluster gives them.
	Agents []AgentDot
}

// AgentDot is the state of one agent of collection: a square of the row that the detail of the source agents shows.
type AgentDot struct {
	// Name is the id of the broker, or the name of the host.
	Name string `json:"name"`
	// State is ok (the last reading came), silent (it did not), denied (the agent refused the credentials) or never (not tried yet).
	State string `json:"state"`
}

// The states of an agent.
const (
	AgentOK     = "ok"
	AgentSilent = "silent"
	AgentDenied = "denied"
	AgentNever  = "never"
)

// ClusterInput is what the collection says of a cluster.
type ClusterInput struct {
	ID, Name string
	Sim      bool
	// Lost says that the cluster changed (the address answers for another one) or did not start.
	Lost    bool
	Started bool
	// NowMs is the date of "now" when it is not the sampling's (ms). 0: the date of the sampling. The accessor of the clusters leaves it
	// at 0 and brings the dates of a replay back to real time instead (an age is never judged on the sped-up clock of a replay).
	NowMs   int64
	Sources []SourceInput
}

// Cell is the judged state of a source.
type Cell struct {
	Source Source `json:"source"`
	State  State  `json:"state"`
	Level  Level  `json:"level"`
	Cause  Cause  `json:"cause,omitempty"`
	// AgeMs is how old the last reading that came is (-1 when none), EveryMs the rhythm, PacedMs the slow-down.
	AgeMs    int64 `json:"age_ms"`
	EveryMs  int64 `json:"every_ms,omitempty"`
	PacedMs  int64 `json:"paced_ms,omitempty"`
	Failures int64 `json:"failures,omitempty"`
	// WarnAfterMs and BadAfterMs are the ages from which the source is late, then lost (absent without a rhythm).
	WarnAfterMs int64 `json:"warn_after_ms,omitempty"`
	BadAfterMs  int64 `json:"bad_after_ms,omitempty"`
	// Right is the first right that is missing, Rights all of them (state denied).
	Right  *Right  `json:"right,omitempty"`
	Rights []Right `json:"rights,omitempty"`
	// Muted are the brokers that do not answer (state partial).
	Muted []int32 `json:"muted,omitempty"`
	// Silent and Total: the agents that do not answer, out of how many (the source agents).
	Silent int    `json:"silent,omitempty"`
	Total  int    `json:"total,omitempty"`
	Err    string `json:"err,omitempty"`
	// Agents lists them one by one (the source agents): a row of squares, one per broker, not a number alone.
	Agents []AgentDot `json:"agents,omitempty"`
	// Causes lists every cause that holds, in the order they tell: a refusal and a mute broker can hold at once, and neither hides the other
	// (Cause is the first).
	Causes []Cause `json:"causes,omitempty"`
	// LastAtMs and LastOKAtMs are the dates of the last attempt and of the last reading that came.
	LastAtMs   int64 `json:"last_at_ms,omitempty"`
	LastOKAtMs int64 `json:"last_ok_at_ms,omitempty"`
}

// ClusterHealth is the judged state of a cluster.
type ClusterHealth struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Sim   bool   `json:"sim,omitempty"`
	Lost  bool   `json:"lost,omitempty"`
	Level Level  `json:"level"`
	Cells []Cell `json:"cells"`
}
