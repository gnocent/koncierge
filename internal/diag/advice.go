package diag

import (
	"cmp"
	"slices"
)

// What an object says of itself and what to do about it, judged once by the server: the pages and the MCP write the same.

// Levels of an ObjectState, beside StateOK, StateWarn and StateBad.
const StateMute = "mute"

// Calm of a topic in the state ok: what is said when there is nothing to do.
const (
	CalmUsual = "usual" // written and read as usual
	CalmNow   = "now"   // nothing to do for now
)

// ObjectState is the pill of a topic, a broker, a machine or a rack.
type ObjectState struct {
	Level string `json:"level"`
	Code  string `json:"code"`
	// Calm says what is written when there is nothing to do; only in the state ok or empty, when judged.
	Calm string `json:"calm,omitempty"`
	N    *int   `json:"n,omitempty"`
	// NoAgent, of the calm cpu_unknown, says that no agent is declared for the broker: else one is, and gives nothing.
	NoAgent bool `json:"no_agent,omitempty"`
	// Times is how many times its neighbours a broker or a place receives, rounded down; absent under 2.
	Times *int `json:"times,omitempty"`
}

// Advice is one thing to do. Only the parameters of its code are set.
type Advice struct {
	Code       string  `json:"code"`
	Partitions []int32 `json:"partitions,omitempty"`
	Brokers    []int32 `json:"brokers,omitempty"`
	// Safe, of offline, says that these partitions can reopen without loss on one of the brokers.
	Safe      bool   `json:"safe,omitempty"`
	Group     string `json:"group,omitempty"`
	Connector string `json:"connector,omitempty"`
	Connect   string `json:"connect,omitempty"`
	AgeMs     *int64 `json:"age_ms,omitempty"`
	KeptMs    *int64 `json:"kept_ms,omitempty"`
	Erased    bool   `json:"erased,omitempty"`
	Unsure    bool   `json:"unsure,omitempty"`
	Since     int64  `json:"since,omitempty"`
	Members   int    `json:"members,omitempty"`
	Need      int    `json:"need,omitempty"`
	Capped    bool   `json:"capped,omitempty"`
	Cap       int    `json:"cap,omitempty"`
	By        string `json:"by,omitempty"`
	Pace      string `json:"pace,omitempty"`
	Copies    int    `json:"copies,omitempty"`
	Silent    bool   `json:"silent,omitempty"`
	Compacted bool   `json:"compacted,omitempty"`
	Bytes     *int64 `json:"bytes,omitempty"`
	Team      string `json:"team,omitempty"`
	// Share is a share of one, 0 to 1.
	Share *float64 `json:"share,omitempty"`

	// Of a broker, a machine or a rack.
	Host      string `json:"host,omitempty"`
	Port      int32  `json:"port,omitempty"`
	Broker    *int32 `json:"broker,omitempty"`
	All       bool   `json:"all,omitempty"`
	OutOfISR  int    `json:"out_of_isr,omitempty"`
	Replicas  int    `json:"replicas,omitempty"`
	From      *int32 `json:"from,omitempty"`
	To        any    `json:"to,omitempty"` // a broker, or "rack" or "machine" (give_leaders)
	Topic     string `json:"topic,omitempty"`
	Partition *int32 `json:"partition,omitempty"`
	Topics    int    `json:"topics,omitempty"`
	Alone     bool   `json:"alone,omitempty"`
	Wait      *int32 `json:"wait,omitempty"`
	Rack      string `json:"rack,omitempty"`
	Leaders   int    `json:"leaders,omitempty"`
	N         int    `json:"n,omitempty"` // how many partitions, where a topic would name them
	FullAt    int64  `json:"full_at,omitempty"`
	After     string `json:"after,omitempty"`
	MinMs     int64  `json:"min_ms,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Remedy    string `json:"remedy,omitempty"`
	Quiet     bool   `json:"quiet,omitempty"`
}

// adviceShown is how many elements of advice an object says.
const adviceShown = 2

// judged is one true code: its gravity ("" for none) and its rank in the table of the codes.
type judged struct {
	Advice
	level string
	rank  int
}

// keep sorts the true codes, the gravest first and then in the order of the table, and gives the worst gravity, judged
// on all of them, with the two that are said. Among equals the order given stays.
func keep(all []judged) (worst string, said []Advice) {
	slices.SortStableFunc(all, func(a, b judged) int {
		return cmp.Or(cmp.Compare(healthRank(a.level), healthRank(b.level)), cmp.Compare(a.rank, b.rank))
	})
	said = []Advice{}
	for i, j := range all {
		if i == 0 {
			worst = j.level
		}
		if i < adviceShown {
			said = append(said, j.Advice)
		}
	}
	return worst, said
}

// QuorumLost says that the quorum of the controllers is lost: nothing can be moved, elected or configured.
func QuorumLost(in Input) bool {
	if in.Topology == nil {
		return false
	}
	issue, ok := controllerLostIssue(in, newLayout(in))
	return ok && issue.Severity == Severe
}
