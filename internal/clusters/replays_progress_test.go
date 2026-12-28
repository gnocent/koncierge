package clusters

import (
	"encoding/json"
	"slices"
	"strconv"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

func TestTheProgressOfAReplayInThreeRows(t *testing.T) {
	items := []store.ReplayItem{
		// Finished, though the retention took some: before, not current.
		{Partition: 0, Until: 10, Next: 10, Messages: 10, DoneMessages: 7},
		{Partition: 1, Until: 10, Next: 10, Messages: 10, DoneMessages: 10},
		{Partition: 2, Until: 10, Next: 4, Messages: 10, DoneMessages: 4},
		{Partition: 3, Until: 10, Messages: 10},
	}
	want := replayProgress{Before: replayRows{2, 20, 17}, Current: replayRows{1, 10, 4}, After: replayRows{1, 10, 0}}
	if got := *progressOf(items); got != want {
		t.Errorf("progress: %+v", got)
	}
	if got := *progressOf(items[:2]); got != (replayProgress{Before: replayRows{2, 20, 17}}) {
		t.Errorf("all read: %+v", got)
	}
}

func TestAReplayTellsItsTargetToWhoSeesIt(t *testing.T) {
	r := newCrossRig(t, crossOpts{})
	r.roles.addLocal("nora", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	nora := r.roles.must("nora", localPassword)
	fill(t, r.fa, "t", 3, 4)
	id := r.started(r.olga, "a", replayBody("t-in", "b"))
	r.b.coll.CollectTopology(r.ctx)
	r.b.coll.CollectOffsets(r.ctx)

	read := func(who *person) (out replayDetail, body string) {
		status, body := who.do("GET", "/api/v1/clusters/a/replays/"+strconv.FormatInt(id, 10), nil)
		if status != 200 || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatalf("job: %d %s", status, body)
		}
		return out, body
	}
	got, body := read(r.olga)
	if got.TargetPartitions != 3 || got.TargetReaders == nil || !slices.Equal(got.TargetReaders, []string{}) || got.Progress != nil {
		t.Errorf("who sees the target: %s", body)
	}
	if got, body = read(nora); got.TargetPartitions != 0 || got.TargetReaders != nil {
		t.Errorf("who does not see the target: %s", body)
	}
}
