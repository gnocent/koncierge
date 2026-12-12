package sim

import (
	"strconv"
	"strings"
)

// scaleSpec gives the preset "scale-<N>": N topics of 4 partitions in factor 3 on three brokers
// (one a rack), one group per 50 partitions, almost no traffic. It is the shape that
// recette/scale_test.go gives a real Kafka of three brokers, so that the memory of a server on
// the simulator and on a real cluster is read at the same number of partitions (v15, E1).
func scaleSpec(name string) (Spec, bool) {
	n, err := strconv.Atoi(strings.TrimPrefix(name, "scale-"))
	if err != nil || n <= 0 || !strings.HasPrefix(name, "scale-") {
		return Spec{}, false
	}
	return Spec{
		Seed:              4,
		BrokersPerMachine: 1,
		Generate: &Generator{
			TopicCount: n, GroupCount: n * 4 / 50, RateMsgsPerSec: 100,
			Partitions: []Share{{4, 1}},
		},
	}, true
}
