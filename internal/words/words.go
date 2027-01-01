// Package words names, in both languages, what the screens already name: the kinds of problem, the measures, the
// events, the gestures, the states of an approval, the gravities and the thresholds that ship. The mails and the
// messages of the chat tools say the same words, instead of the codes. The tables are checked against the catalogues of
// the interface (words_test.go), which stay the source of the screens.
package words

// Name is one word: its key (what follows the prefix of the catalogue), in French and in English.
type Name struct{ Key, FR, EN string }

// Kind is the name of a kind of problem, and the word for what its objects are: "broker", "host", "group" or "topic",
// empty when they are none of these (file systems, jobs, certificates) or when the problem has no object.
type Kind struct{ Key, FR, EN, Object string }

// Of is the name in French or in English.
func (n Name) Of(fr bool) string {
	if fr {
		return n.FR
	}
	return n.EN
}

func find(names []Name, key string) (Name, bool) {
	for _, n := range names {
		if n.Key == key {
			return n, true
		}
	}
	return Name{}, false
}

func said(names []Name, key string, fr bool) (string, bool) {
	n, ok := find(names, key)
	return n.Of(fr), ok
}

// KindOf says a kind of problem; false when it is not known.
func KindOf(kind string, fr bool) (string, bool) {
	for _, k := range Kinds {
		if k.Key == kind {
			return Name{k.Key, k.FR, k.EN}.Of(fr), true
		}
	}
	return "", false
}

// ObjectOf is the word for the objects of a kind of problem; empty when unknown or when they are none of the four.
func ObjectOf(kind string) string {
	for _, k := range Kinds {
		if k.Key == kind {
			return k.Object
		}
	}
	return ""
}

// MetricOf says a measure by its scope and name: "broker.network_idle".
func MetricOf(metric string, fr bool) (string, bool) { return said(Metrics, metric, fr) }

// EventOf says a type of event of the journal.
func EventOf(typ string, fr bool) (string, bool) { return said(Events, typ, fr) }

// GestureOf says a kind of request of the approvals: "offsets.reset".
func GestureOf(kind string, fr bool) (string, bool) { return said(Gestures, kind, fr) }

// ApprovalOf says the state of a request: pending, executed, failed, refused or unknown.
func ApprovalOf(state string, fr bool) (string, bool) { return said(Approvals, state, fr) }

// ThresholdOf says one of the thresholds that ship, by its name: "slow_writes".
func ThresholdOf(name string, fr bool) (string, bool) { return said(Thresholds, name, fr) }

// LevelOf says a gravity: info, warn or severe.
func LevelOf(level string, fr bool) (string, bool) { return said(Levels, level, fr) }
