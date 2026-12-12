package clusters

import (
	"math"
	"testing"
	"time"

	"koncierge/internal/sim"
)

// A client that commits once a minute shows 0 on the last two samples of the page of its group
// three times out of four, and four times its pace the fourth: the page takes the speed of the list,
// over the window of the pair group-topic, at every sample.
func TestTheSpeedOfAGroupOnItsPageIsThatOfTheListEvenBetweenCommits(t *testing.T) {
	r := newRig(t)
	// clickstream is produced at 60 msg/s: a group that follows it and commits every minute reads 60.
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "slow-committer", Topics: []string{"clickstream"}, CommitEvery: time.Minute}); err != nil {
		t.Fatal(err)
	}
	r.run(40) // a window of the series, well past the first commits
	for i := range 8 {
		r.run(1)
		var page struct {
			Topics []topicPositions `json:"topics"`
		}
		if status := r.get("/api/v1/clusters/demo/groups/slow-committer", &page); status != 200 {
			t.Fatalf("sample %d: %d", i, status)
		}
		var list struct {
			Items []groupOut `json:"items"`
		}
		r.get("/api/v1/clusters/demo/groups?q=slow-committer", &list)
		if len(page.Topics) != 1 || page.Topics[0].Rate == nil || len(list.Items) != 1 {
			t.Fatalf("sample %d: %+v, %+v", i, page.Topics, list.Items)
		}
		got, listed := *page.Topics[0].Rate, list.Items[0].Rate
		if math.Abs(got-60) > 15 || math.Abs(got-listed) > 0.5 {
			t.Errorf("sample %d: page %.1f msg/s, list %.1f, produced 60", i, got, listed)
		}
	}
}
