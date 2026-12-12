package moves

import (
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// FirstThrottle gives what a job of these moves would throttle at its start, to be tried without
// writing it (ValidateOnly): the topics of the first lot, named as the job names them, never
// those of the whole plan, whose value Kafka could not take; and the brokers that would carry the rate.
// per is the number of moves at once of a broker (0: PerBroker).
func FirstThrottle(items []store.MoveItem, per int) (map[string]source.TopicThrottle, []int32) {
	return throttled(pickLotFor(items, nil, per)), involved(items)
}
