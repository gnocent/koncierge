package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// A replica being added is not a missing copy: neither tool names the partition that only waits for it.
func TestDiagnoseAndTopicDetailAddingIsNotAMissingCopy(t *testing.T) {
	bodies := map[string]any{
		"/clusters/c/topics/t": map[string]any{"at": t0.UnixMilli(), "summary": map[string]any{"partitions": 1, "replication": 3, "min_isr": 2},
			"partitions": []any{map[string]any{"id": 0, "leader": 1, "replicas": []int32{4, 1, 2}, "isr": []int32{1, 2}, "adding": []int32{4}}}},
		"/clusters/c/topics/t/groups": map[string]any{"items": []any{}},
		"/clusters/c/issues":          map[string]any{"items": []any{}},
		"/clusters/c/map":             map[string]any{"racks": []any{}},
	}
	for tool, bad := range map[string]string{"diagnose_topic": "replicas_out_of_sync", "topic_detail": `"isr":[1,2]`} {
		out, err := New(&fakeAPI{bodies: bodies}).Run(context.Background(), Env{Now: t0}, tool, json.RawMessage(`{"cluster":"c","topic":"t"}`))
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		if strings.Contains(string(out), bad) {
			t.Errorf("%s: %s", tool, out)
		}
	}
}
