package streams

import (
	"slices"
	"testing"
)

// A position on the repartitions proves that the application reads them, not which sub-topology
// writes or reads each one: with two or more, the order of the chain is the order of the names, and
// the screen says so. With one repartition there is nothing to order.
func TestTheOrderOfAChainIsSaidToBeSupposed(t *testing.T) {
	topics := func(names ...string) []Topic {
		var tp []Topic
		for _, n := range names {
			tp = append(tp, Topic{Name: n, Partitions: 4})
		}
		return tp
	}
	two := Deduce(Input{
		Topics: topics("app-a-repartition", "app-b-repartition"),
		Groups: []Group{{Name: "app", ProtocolType: "consumer", Protocol: "stream", Reads: []string{"app-a-repartition", "app-b-repartition"}}},
	})[0]
	if two.Confidence != Certain || !two.Repartitions[0].Certain || !two.Repartitions[1].Certain {
		t.Fatalf("every repartition has positions: %+v", two)
	}
	if !slices.Contains(two.Blind, BlindChainOrder) {
		t.Errorf("two repartitions, the order of the chain is a supposition: %v", two.Blind)
	}
	one := Deduce(Input{
		Topics: topics("app-a-repartition"),
		Groups: []Group{{Name: "app", ProtocolType: "consumer", Protocol: "stream", Reads: []string{"app-a-repartition"}}},
	})[0]
	if slices.Contains(one.Blind, BlindChainOrder) {
		t.Errorf("one repartition has no order to suppose: %v", one.Blind)
	}
}
