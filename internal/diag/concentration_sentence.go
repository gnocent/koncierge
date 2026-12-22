package diag

import (
	"fmt"
	"math"
	"strings"
)

// Sentence is the lead sentence of the radiography, written once here, in both languages: the route serves it and the assistant
// repeats it, the interface shows the one of its language.
type Sentence struct {
	FR string `json:"fr"`
	EN string `json:"en"`
}

// axisWords are the axes said in English and in French, with their article for the French sentences.
var axisWords = map[string][2]string{
	AxisMember:     {"member", "le membre"},
	AxisHost:       {"machine", "la machine"},
	AxisClientRack: {"client rack", "le rack client"},
	AxisSubnet:     {"subnet", "le sous-réseau"},
	AxisBroker:     {"broker", "le broker"},
	AxisBrokerRack: {"broker rack", "le rack broker"},
	AxisTopic:      {"topic", "le topic"},
}

func pct(f float64) int { return int(math.Round(f * 100)) }

// emptyKey says that a value has no name: a partition with no member (or no machine, no rack: "") or with no leader ("-1").
func emptyKey(axis, key string) bool { return key == "" || (axis == AxisBroker && key == "-1") }

func joinWords(w []string, and string) string {
	if len(w) < 2 {
		return strings.Join(w, "")
	}
	return strings.Join(w[:len(w)-1], ", ") + " " + and + " " + w[len(w)-1]
}

// Say words the conclusion of the radiography, with the axes that have a single value ("En commun : ..."). members is the number of
// members of the group. Empty when there is nothing to say. Every figure is the one of the shares; nothing is worked out again.
func (c *Concentration) Say(members int) Sentence {
	if c == nil || c.Conclusion == "" || len(c.Axes) == 0 {
		return Sentence{}
	}
	say := func(axis string, fr bool) string {
		w, ok := axisWords[axis]
		switch {
		case !ok:
			return axis
		case fr:
			return w[1]
		}
		return w[0]
	}
	value := func(axis, key string) (ConcentrationValue, bool) {
		for _, a := range c.Axes {
			if a.Axis == axis {
				for _, v := range a.Values {
					if v.Key == key {
						return v, true
					}
				}
			}
		}
		return ConcentrationValue{}, false
	}
	// A partition with no member has the key "", one with no leader the key "-1": said as the screens say them.
	subject := func(fr bool) string {
		axis, key := c.ConclusionAxis, c.ConclusionValue
		switch {
		case !emptyKey(axis, key):
			return say(axis, fr) + " " + key
		case axis == AxisMember && fr:
			return "(aucun membre)"
		case axis == AxisMember:
			return "(no member)"
		}
		return say(axis, fr) + " —"
	}
	common := func(fr bool) string {
		var w []string
		for _, a := range c.Axes {
			if !a.Common || len(a.Values) == 0 || emptyKey(a.Axis, a.Values[0].Key) || (c.Conclusion == ConcAllOnOne && a.Axis == AxisHost) {
				continue
			}
			w = append(w, say(a.Axis, fr)+" "+a.Values[0].Key)
		}
		switch {
		case len(w) == 0:
			return ""
		case fr:
			return " En commun : " + joinWords(w, "et") + "."
		}
		return " In common: " + joinWords(w, "and") + "."
	}
	loadOf := [2]string{"of the partitions", "des partitions"}
	if c.Base == ConcBaseProduced {
		loadOf = [2]string{"of the load", "de la charge"}
	}
	var s Sentence
	switch c.Conclusion {
	case ConcOneValue:
		if v, ok := value(c.ConclusionAxis, c.ConclusionValue); ok {
			s.FR = fmt.Sprintf("%d %% du retard sur %s, pour %d %% %s.", pct(v.Share), subject(true), pct(v.Load), loadOf[1])
			s.EN = fmt.Sprintf("%d%% of the lag on %s, for %d%% %s.", pct(v.Share), subject(false), pct(v.Load), loadOf[0])
		}
	case ConcUnbalance:
		if v, ok := value(c.ConclusionAxis, c.ConclusionValue); ok {
			s.FR = fmt.Sprintf("Aucun retard : %s lit %d %% du débit pour %d %% des partitions.", subject(true), pct(v.Share), pct(v.Load))
			s.EN = fmt.Sprintf("No lag: %s reads %d%% of the throughput for %d%% of the partitions.", subject(false), pct(v.Share), pct(v.Load))
		}
	case ConcAllOnOne:
		s.FR = fmt.Sprintf("Les %d membres sont sur la même machine %s.", members, c.ConclusionValue)
		s.EN = fmt.Sprintf("The %d members are on the same machine %s.", members, c.ConclusionValue)
	default:
		if c.Mode == ConcModeRead {
			s.FR = "Aucun retard : la radiographie compare la part des partitions à la part du débit lu, et aucune valeur ne se détache."
			s.EN = "No lag: the radiography compares the share of the partitions to the share of the throughput read, and no value stands out."
		} else {
			s.FR = "Le retard est réparti comme la charge sur tous les axes : aucune valeur ne se détache."
			s.EN = "The lag is spread like the load on every axis: no value stands out."
		}
	}
	if s.FR == "" {
		return Sentence{}
	}
	s.FR += common(true)
	s.EN += common(false)
	return s
}
