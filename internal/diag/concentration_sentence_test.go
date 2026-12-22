package diag

import (
	"strings"
	"testing"
)

func cv(k string, p int, load, share float64) ConcentrationValue {
	return ConcentrationValue{Key: k, Partitions: p, Load: load, Share: share}
}

func TestConcentrationSentence(t *testing.T) {
	topic := ConcentrationAxis{Axis: AxisTopic, Common: true, Values: []ConcentrationValue{cv("orders", 4, 1, 1)}}
	subnet := ConcentrationAxis{Axis: AxisSubnet, Common: true, Values: []ConcentrationValue{cv("10.0.1.0/24", 4, 1, 1)}}
	noMember := ConcentrationAxis{Axis: AxisMember, Common: true, Values: []ConcentrationValue{cv("", 4, 1, 1)}}
	for _, c := range []struct {
		name string
		c    Concentration
		fr   string
		en   string
	}{
		{"spread with commons", Concentration{Mode: ConcModeLag, Conclusion: ConcSpread, Axes: []ConcentrationAxis{subnet, topic}},
			"Le retard est réparti comme la charge sur tous les axes : aucune valeur ne se détache. En commun : le sous-réseau 10.0.1.0/24 et le topic orders.",
			"The lag is spread like the load on every axis: no value stands out. In common: subnet 10.0.1.0/24 and topic orders."},
		{"spread, no common", Concentration{Mode: ConcModeLag, Conclusion: ConcSpread, Axes: []ConcentrationAxis{{Axis: AxisHost, Values: []ConcentrationValue{cv("a", 1, .5, .5), cv("b", 1, .5, .5)}}}},
			"Le retard est réparti comme la charge sur tous les axes : aucune valeur ne se détache.",
			"The lag is spread like the load on every axis: no value stands out."},
		{"read, empty member not listed", Concentration{Mode: ConcModeRead, Conclusion: ConcSpread, Axes: []ConcentrationAxis{noMember, topic}},
			"Aucun retard : la radiographie compare la part des partitions à la part du débit lu, et aucune valeur ne se détache. En commun : le topic orders.",
			"No lag: the radiography compares the share of the partitions to the share of the throughput read, and no value stands out. In common: topic orders."},
		{"one value", Concentration{Mode: ConcModeLag, Base: ConcBaseProduced, Conclusion: ConcOneValue, ConclusionAxis: AxisBroker, ConclusionValue: "-1",
			Axes: []ConcentrationAxis{topic, {Axis: AxisBroker, Values: []ConcentrationValue{cv("-1", 1, .25, .9), cv("2", 3, .75, .1)}}}},
			"90 % du retard sur le broker —, pour 25 % de la charge. En commun : le topic orders.",
			"90% of the lag on broker —, for 25% of the load. In common: topic orders."},
		{"unbalance, no member", Concentration{Mode: ConcModeRead, Base: ConcBasePartitions, Conclusion: ConcUnbalance, ConclusionAxis: AxisMember, ConclusionValue: "",
			Axes: []ConcentrationAxis{{Axis: AxisMember, Values: []ConcentrationValue{cv("", 1, .25, .6), cv("a", 3, .75, .4)}}}},
			"Aucun retard : (aucun membre) lit 60 % du débit pour 25 % des partitions.",
			"No lag: (no member) reads 60% of the throughput for 25% of the partitions."},
		{"all on one", Concentration{Conclusion: ConcAllOnOne, ConclusionAxis: AxisHost, ConclusionValue: "10.0.0.9",
			Axes: []ConcentrationAxis{{Axis: AxisHost, Common: true, Values: []ConcentrationValue{cv("10.0.0.9", 4, 1, 1)}}, topic}},
			"Les 3 membres sont sur la même machine 10.0.0.9. En commun : le topic orders.",
			"The 3 members are on the same machine 10.0.0.9. In common: topic orders."},
	} {
		got := c.c.Say(3)
		if got.FR != c.fr || got.EN != c.en {
			t.Errorf("%s:\n fr %q\n en %q", c.name, got.FR, got.EN)
		}
	}
}

// Concentrate serves the sentence it would say: the same text for every reader of the route.
func TestConcentrateSetsTheSentence(t *testing.T) {
	c := Concentrate([]ConcentrationPart{{Topic: "t", Member: "a", Host: "10.0.0.1", Broker: 1, Lag: 10, Produced: 1, Read: 1}, {Topic: "t", Partition: 1, Member: "a", Host: "10.0.0.1", Broker: 1, Lag: 10, Produced: 1, Read: 1}}, true)
	if c.Sentence == nil || c.Sentence.FR == "" || c.Sentence.EN == "" || *c.Sentence != c.Say(1) {
		t.Fatalf("sentence: %+v", c.Sentence)
	}
	if strings.Contains(c.Sentence.FR, "Broker -1") {
		t.Error(c.Sentence.FR)
	}
}
