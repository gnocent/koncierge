package streams

import "testing"

func stateApp() Application {
	return Application{
		Name:          "a",
		Sources:       []Source{{Topic: "in", Partitions: 2}},
		Subtopologies: []Subtopology{{Index: 0}, {Index: 1, Reads: "a-by-repartition"}},
		Stores: []Store{
			{Name: "by", Changelog: "a-by-changelog", Subtopology: 1},
			{Name: "cnt", Changelog: "a-cnt-changelog", Subtopology: 0, Approx: true},
		},
	}
}

func TestStateFloorAndCeilingPerInstance(t *testing.T) {
	sizes := map[string][]int64{"a-by-changelog": {100, 200}, "a-cnt-changelog": {10, 20}}
	inst := []Instance{
		{ID: "i1", Threads: []Thread{{Assigned: map[string][]int32{"in": {0}, "a-by-repartition": {0}}}}},
		{ID: "i2", Threads: []Thread{{Assigned: map[string][]int32{"in": {1}, "a-by-repartition": {1}}}}},
	}
	st := StateOf(stateApp(), sizes, inst)
	if st.Total != 330 || !st.Complete || st.AllApprox {
		t.Fatalf("%+v", st)
	}
	if len(st.ByInstance) != 2 || st.ByInstance[0].Floor != 100 || st.ByInstance[0].Ceil != 110 || st.ByInstance[1].Floor != 200 || st.ByInstance[1].Ceil != 220 {
		t.Fatalf("%+v", st.ByInstance)
	}
}

func TestStateAllApproxTellsNoShare(t *testing.T) {
	app := stateApp()
	app.Stores = app.Stores[1:]
	st := StateOf(app, map[string][]int64{"a-cnt-changelog": {10, 20}}, []Instance{{ID: "i1"}})
	if !st.AllApprox || len(st.ByInstance) != 0 || st.Total != 30 {
		t.Fatalf("%+v", st)
	}
}

func TestStateUnknownSizeIsIncompleteNotZero(t *testing.T) {
	st := StateOf(stateApp(), map[string][]int64{"a-by-changelog": {100, -1}, "a-cnt-changelog": {10, 20}}, nil)
	if st.Complete || st.Stores[0].Complete || st.Stores[0].Bytes != 100 {
		t.Fatalf("%+v", st)
	}
}
