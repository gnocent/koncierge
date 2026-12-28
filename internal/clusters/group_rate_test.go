package clusters

import (
	"math"
	"testing"
	"time"

	"koncierge/internal/diag"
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

// The same client on its partitions and in the share of its members: their figures are drawn beside what is produced, and « reads 0 » three
// samples out of four said that nobody read.
func TestThePartitionsOfAGroupThatCommitsEveryMinuteKeepItsPace(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "slow-committer", Topics: []string{"clickstream"}, CommitEvery: time.Minute}); err != nil {
		t.Fatal(err)
	}
	r.run(40)
	for i := range 8 {
		r.run(1)
		var page struct {
			Positions []positionOut `json:"positions"`
			Balance   diag.Balance  `json:"balance"`
		}
		if status := r.get("/api/v1/clusters/demo/groups/slow-committer", &page); status != 200 {
			t.Fatalf("sample %d: %d", i, status)
		}
		var positions, members float64
		for _, po := range page.Positions {
			if po.Rate == nil {
				t.Fatalf("sample %d: partition %d says no pace", i, po.Partition)
			}
			positions += *po.Rate
		}
		for _, m := range page.Balance.Members {
			if m.Read != nil {
				members += *m.Read
			}
		}
		if math.Abs(positions-60) > 15 || math.Abs(members-positions) > 0.5 {
			t.Errorf("sample %d: partitions %.1f msg/s, members %.1f, produced 60", i, positions, members)
		}
	}
}

// A group that assigns its partitions itself has no member, yet it reads: its partitions keep their
// pace between two commits too.
func TestThePartitionsOfAManualGroupKeepTheirPace(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n")
	r.run(40)
	for i := range 8 {
		r.run(1)
		var page struct {
			Positions []positionOut `json:"positions"`
		}
		if status := r.get("/api/v1/clusters/demo/groups/ledger-sink", &page); status != 200 {
			t.Fatalf("sample %d: %d", i, status)
		}
		var read, produced float64
		for _, po := range page.Positions {
			if po.Rate == nil || po.Produced == nil {
				t.Fatalf("sample %d: partition %d says no pace", i, po.Partition)
			}
			read += *po.Rate
			produced += *po.Produced
		}
		if produced <= 0 || math.Abs(read-produced) > produced/4 {
			t.Errorf("sample %d: %.1f msg/s read, %.1f produced", i, read, produced)
		}
	}
}
