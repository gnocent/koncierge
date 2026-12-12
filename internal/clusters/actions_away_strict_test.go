package clusters

import "testing"

// Finding 20: the fields that a demotion would ignore are refused with away.
func TestAwayRefusesTheFieldsItWouldIgnore(t *testing.T) {
	one := int32(1)
	for name, b := range map[string]actionBody{
		"partition": {Kind: actLeaders, Away: []int32{1}, Partition: &one},
		"broker":    {Kind: actLeaders, Away: []int32{1}, Broker: &one},
		"from":      {Kind: actLeaders, Away: []int32{1}, From: []int32{2}},
		"brokers":   {Kind: actLeaders, Away: []int32{1}, Brokers: []int32{2}},
		"avoid":     {Kind: actLeaders, Away: []int32{1}, Avoid: []int32{2}},
	} {
		if checkAway(b) == nil {
			t.Errorf("away with %s: accepted", name)
		}
	}
	if err := checkAway(actionBody{Kind: actLeaders, Away: []int32{1}}); err != nil {
		t.Errorf("away alone: %v", err)
	}
}
