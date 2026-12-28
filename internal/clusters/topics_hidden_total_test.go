package clusters

import "testing"

// The list that hides the technical topics still gives the whole of the cluster: what it shows plus what it hides is what the list of every topic adds up.
func TestTopicsSummaryGivesWhatTheHiddenTopicsAdd(t *testing.T) {
	type list struct {
		Summary struct {
			Bytes       *int64   `json:"bytes"`
			Rate        *float64 `json:"rate"`
			HiddenBytes *int64   `json:"hidden_bytes"`
			HiddenRate  *float64 `json:"hidden_rate"`
		} `json:"summary"`
		Hidden map[string]int `json:"hidden"`
	}
	r := newRig(t)
	r.run(9)
	var user, all list
	if r.get("/api/v1/clusters/demo/topics?limit=1", &user) != 200 || r.get("/api/v1/clusters/demo/topics?limit=1&nature=all", &all) != 200 {
		t.Fatal("topics")
	}
	if len(user.Hidden) == 0 {
		t.Skip("the demo hides no topic")
	}
	if user.Summary.Bytes == nil || user.Summary.HiddenBytes == nil || all.Summary.Bytes == nil {
		t.Fatalf("sizes: %+v %+v", user.Summary, all.Summary)
	}
	if got := *user.Summary.Bytes + *user.Summary.HiddenBytes; got != *all.Summary.Bytes {
		t.Errorf("bytes: %d + hidden = %d, the whole is %d", *user.Summary.Bytes, got, *all.Summary.Bytes)
	}
	if all.Summary.HiddenBytes != nil || all.Summary.HiddenRate != nil {
		t.Error("nothing is hidden when every topic is listed")
	}
}
