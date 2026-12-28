package clusters

import (
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

func TestGestureChange(t *testing.T) {
	entry := func(action, details string) store.AuditEntry {
		return store.AuditEntry{Action: action, Details: json.RawMessage(details)}
	}
	for _, c := range []struct{ name, action, details, want string }{
		{"topic config", "action.topic.config",
			`{"before":[{"key":"retention.ms","before":"100","after":"200"},{"key":"cleanup.policy","before":"compact","after":null,"becomes":{"value":"delete"}}]}`,
			`{"of":"config","columns":[{"name":"retention.ms","before":"100","after":"200","hit":true},{"name":"cleanup.policy","before":"compact","after":"delete","hit":true}]}`},
		{"secrets", "action.connector.config",
			`{"after":{"changes":[{"key":"db.password","kind":"changed","before":"hunter2","after":"hunter3"},` +
				`{"key":"url","kind":"added","after":"jdbc:x://bob:s3cretpw@h/db"},{"key":"typed","kind":"changed","before":"aaaa","after":"bbbb","secret":true}]}}`, ""},
		{"partitions", "action.topic.partitions", `{"before":{"partitions":3},"after":{"partitions":6}}`,
			`{"of":"partitions","columns":[{"name":"partitions","before":"3","after":"6","hit":true}]}`},
		{"offsets", "action.offsets.reset", `{"changes":[{"group":"g","topic":"t","partition":0,"old":-1,"new":5}]}`,
			`{"of":"offsets","columns":[{"name":"g t/0","before":null,"after":"5","hit":true}]}`},
		{"quota removed", "action.quota.delete", `{"before":{"values":{"producer_byte_rate":1000}}}`,
			`{"of":"config","columns":[{"name":"producer_byte_rate","before":"1000","after":null,"hit":true}]}`},
		{"unknown form", "action.acl.create", `{"after":{"bindings":[]}}`, `null`},
		{"odd details", "action.topic.config", `{"before":{"a":1}}`, `null`},
	} {
		got, _ := json.Marshal(entryChange(entry(c.action, c.details)))
		if c.name == "secrets" {
			for _, secret := range []string{"hunter", "s3cretpw", "aaaa", "bbbb"} {
				if strings.Contains(string(got), secret) {
					t.Errorf("%s comes out: %s", secret, got)
				}
			}
			if !strings.Contains(string(got), "********") {
				t.Errorf("nothing masked: %s", got)
			}
			continue
		}
		if string(got) != c.want {
			t.Errorf("%s: %s", c.name, got)
		}
	}
	state := func(leader, second int32) *source.Topology {
		return &source.Topology{Topics: []source.Topic{{Name: "t", Partitions: []source.Partition{
			{ID: 0, Leader: leader, Replicas: []int32{1, second}}, {ID: 1, Leader: leader, Replicas: []int32{1, second}}}}}}
	}
	sent := map[source.PartitionRef]bool{{Topic: "t", Partition: 0}: true}
	got, _ := json.Marshal(movedChange(changeLeaders, state(2, 2), state(1, 2), sent))
	if want := `{"of":"leaders","columns":[{"name":"t/0","before":"2","after":"1","hit":true}]}`; string(got) != want {
		t.Errorf("leaders: %s", got)
	}
	got, _ = json.Marshal(movedChange(changeReplicas, state(1, 2), state(1, 3), sent))
	if want := `{"of":"replicas","columns":[{"name":"t/0","before":"1,2","after":"1,3","hit":true}]}`; string(got) != want {
		t.Errorf("replicas: %s", got)
	}
}
