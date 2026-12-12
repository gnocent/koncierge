package clusters

import (
	"strings"
	"testing"
)

// The body of an action weighs 1 MiB at most, like the other bodies of the API. A gesture of messages is the one that
// may weigh up to 8 MiB: its 1 MiB of bytes, written in JSON, each byte of which may take an escape of six.
func TestActionBodyIsOneMiBExceptForAGestureOfMessages(t *testing.T) {
	r := produceRig(t)
	big := strings.Repeat("x", 2<<20)
	for _, path := range []string{"plan", "execute"} {
		for name, body := range map[string]actionBody{
			"topic.create": {Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1, Config: map[string]*string{"x": &big}},
			"connector":    {Kind: actConnectorConfig, Connect: "c", Connector: "k", Settings: map[string]string{"big": big}},
		} {
			status, out := r.post("/api/v1/clusters/demo/actions/"+path, body)
			if status != 400 || !strings.Contains(string(out), "too large") {
				t.Errorf("%s of %s with a body of 2 MiB: %d %.200s", path, name, status, out)
			}
		}
	}
	// A message.produce of 200,000 bytes of control characters weighs 1.2 MiB in JSON, escapes included: it is read.
	value := strings.Repeat("\x01", 200_000)
	status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actProduce, Topic: "orders", Value: value})
	if status != 200 {
		t.Errorf("a gesture of messages of 1.2 MiB in JSON: %d %.200s", status, out)
	}
	// Past 8 MiB it is not.
	status, _ = r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actProduce, Topic: "orders", Value: strings.Repeat("x", 9<<20)})
	if status != 400 {
		t.Errorf("a body of 9 MiB: %d", status)
	}
}
