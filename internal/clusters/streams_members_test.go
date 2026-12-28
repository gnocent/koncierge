package clusters

import (
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
	"koncierge/internal/streams"
)

const (
	tMin = int64(60_000)
	tDay = 24 * 60 * tMin
)

func threads(host string, n int) []source.Member {
	var ms []source.Member
	for i := 0; i < n; i++ {
		ms = append(ms, source.Member{ID: host + string(rune('a'+i)), ClientID: "app-" + host + "-StreamThread-1-consumer", ClientHost: "/" + host})
	}
	return ms
}

// three instances (one thread each) for four days, then two
func fourDaysThenTwo() []store.GroupSpan {
	three := append(append(threads("h1", 1), threads("h2", 1)...), threads("h3", 1)...)
	two := append(threads("h1", 1), threads("h2", 1)...)
	return []store.GroupSpan{
		{From: 0, To: 4 * tDay, State: "Stable", ProtocolType: "consumer", Members: three},
		{From: 4 * tDay, To: 6 * tDay, State: "Stable", ProtocolType: "consumer", Members: two},
	}
}

func TestStreamsMembersCountOfBeforeAndItsDate(t *testing.T) {
	now := 6 * tDay
	out := streamsMembersFrom(fourDaysThenTwo(), false, nil, streamsMembersOf(append(threads("h1", 1), threads("h2", 1)...)), true, now)
	b := out.Before
	if b.State != streams.PresenceDropped || b.Count != 3 || b.Now != 2 || b.DropFrom != 4*tDay || !b.Red || len(out.Instances) != 2 {
		t.Fatalf("before: %+v, %d instances", b, len(out.Instances))
	}
	// the history keeps the same sentence long after, with the same date, and neutral past 7 days
	spans := fourDaysThenTwo()
	spans[1].To = 12 * tDay
	later := streamsMembersFrom(spans, false, nil, nil, true, 12*tDay).Before
	if later.Count != 3 || later.DropFrom != 4*tDay || later.Red {
		t.Fatalf("after 8 days: %+v", later)
	}
}

func TestStreamsMembersAHoleWithoutAReadingIsUnknownNotAbsent(t *testing.T) {
	spans := fourDaysThenTwo()
	spans[1].From, spans[1].To = 5*tDay, 6*tDay // a day between the two: Koncierge was down
	out := streamsMembersFrom(spans, false, []int64{0, 5 * tDay}, nil, true, 6*tDay)
	if out.Before.DropFrom != 0 || out.Before.Count != 3 {
		t.Fatalf("the date is not told across a hole that no reading covers: %+v", out.Before)
	}
	// the hole was read whole: the group was gone, and that is a count of 0
	read := streamsMembersFrom(spans, false, []int64{0, 4*tDay + tMin, 5 * tDay}, nil, true, 6*tDay)
	if read.Before.State == streams.PresenceUnknown {
		t.Fatalf("a hole read whole is known: %+v", read.Before)
	}
}

func TestStreamsMembersARefusedGroupIsUnknownNeverZero(t *testing.T) {
	out := streamsMembersFrom(fourDaysThenTwo(), false, nil, nil, false, 6*tDay)
	if out.Known || out.Instances != nil || out.Before.State != streams.PresenceUnknown {
		t.Fatalf("refused now: %+v", out)
	}
	spans := fourDaysThenTwo()
	spans[1].ProtocolType = "" // the description of the interval was refused
	out = streamsMembersFrom(spans, false, nil, streamsMembersOf(threads("h1", 1)), true, 6*tDay)
	if out.Before.State != streams.PresenceUnknown {
		t.Fatalf("an interval without protocol type is unknown: %+v", out.Before)
	}
	if out = streamsMembersFrom(spans, true, nil, nil, true, 6*tDay); out.Before.State != streams.PresenceUnknown {
		t.Fatal("a truncated history says nothing")
	}
}

func TestStreamsMembersDepartureSaysWhatWasReceivedAndCarried(t *testing.T) {
	asg := func(read, rep []int32) map[string][]int32 {
		return map[string][]int32{"in": read, "app-store-repartition": rep}
	}
	mk := func(host string, a map[string][]int32) source.Member {
		m := threads(host, 1)[0]
		m.Assigned = a
		return m
	}
	before := []source.Member{mk("h1", asg([]int32{0, 1}, []int32{0})), mk("h2", asg([]int32{2, 3}, nil)), mk("h3", asg([]int32{4, 5}, []int32{1, 2}))}
	nowMs := []source.Member{mk("h1", asg([]int32{0, 1, 4}, []int32{0, 1})), mk("h2", asg([]int32{2, 3, 5}, []int32{2}))}
	spans := []store.GroupSpan{
		{From: 0, To: 4 * tDay, State: "Stable", ProtocolType: "consumer", Members: before},
		{From: 4 * tDay, To: 6 * tDay, State: "Stable", ProtocolType: "consumer", Members: nowMs},
	}
	out := streamsMembersFrom(spans, false, nil, streamsMembersOf(nowMs), true, 6*tDay)
	d := out.Departure
	if d == nil || len(d.Carried) != 1 || d.Carried[0] != (streams.Left{ID: "app-h3", Host: "/h3", Share: streams.Share{Read: 2, Rep: 2}}) {
		t.Fatalf("carried: %+v", d)
	}
	h1, h2 := out.Instances[0], out.Instances[1]
	if d.Received[streams.Key(h1)] != (streams.Share{Read: 1, Rep: 1}) || d.Received[streams.Key(h2)] != (streams.Share{Read: 1, Rep: 1}) {
		t.Fatalf("received: %+v", d.Received)
	}
	// no departure said while the count is stable
	if st := streamsMembersFrom(spans[1:], false, nil, streamsMembersOf(nowMs), true, 6*tDay); st.Departure != nil {
		t.Fatalf("stable: %+v", st.Departure)
	}
}

func TestStreamsMembersAnUndatedDropSaysTheLengthOfTheHole(t *testing.T) {
	three := append(append(threads("h1", 1), threads("h2", 1)...), threads("h3", 1)...)
	two := append(threads("h1", 1), threads("h2", 1)...)
	spans := []store.GroupSpan{
		{From: 0, To: 4 * tDay, State: "Stable", ProtocolType: "consumer", Members: three},
		{From: 4*tDay + 60*tMin, To: 6 * tDay, State: "Stable", ProtocolType: "consumer", Members: two},
	}
	b := streamsMembersFrom(spans, false, nil, streamsMembersOf(two), true, 6*tDay).Before
	if b.State != streams.PresenceDropped || b.DropFrom != 0 || b.HoleMs != 60*tMin {
		t.Fatalf("before: %+v", b)
	}
	if d := streamsMembersFrom(fourDaysThenTwo(), false, nil, streamsMembersOf(two), true, 6*tDay).Before; d.HoleMs != 0 {
		t.Fatalf("a dated drop has no hole: %+v", d)
	}
}

// A stop of Koncierge leaves no hole in group_iv (the interval closes at the next change): the captures that read
// everything bound it, and what follows the last one is unknown, so no date is told across it.
func TestStreamsMembersAStopOfKonciergeIsUnknownNotADatedDrop(t *testing.T) {
	spans := fourDaysThenTwo() // contiguous at 4 days
	// Koncierge ran until day 3, stopped, came back at day 4 and saw two
	ok := []int64{0, 3 * tDay, 4 * tDay, 5 * tDay, 6 * tDay}
	out := streamsMembersFrom(spans, false, ok, nil, true, 6*tDay)
	if out.Before.Count != 3 || out.Before.DropFrom != 0 || out.Before.DropTo != 0 || out.Before.HoleMs != tDay {
		t.Fatalf("no date across the stop: %+v", out.Before)
	}
	// read every minute: the drop keeps its date
	var every []int64
	for t := int64(0); t <= 6*tDay; t += tMin {
		every = append(every, t)
	}
	if b := streamsMembersFrom(spans, false, every, nil, true, 6*tDay).Before; b.DropFrom != 4*tDay || b.DropTo != 4*tDay {
		t.Fatalf("read whole: %+v", b)
	}
}

// A stretch where Koncierge read nothing (collection_gap) is a hole: the count held across it is not seen held, and a
// drop inside it has no date, though the group is the same on both sides of the stop.
func TestStreamsMembersACollectionGapIsAHole(t *testing.T) {
	spans := fourDaysThenTwo() // 3 until day 4, then 2
	every := []int64{}
	for ts := int64(0); ts <= 6*tDay; ts += tMin {
		every = append(every, ts)
	}
	gaps := [][2]int64{{3 * tDay, 5 * tDay}}
	b := streamsMembersWithGaps(spans, false, every, gaps, nil, true, 6*tDay).Before
	if b.State != streams.PresenceDropped || b.Count != 3 || b.DropFrom != 0 || b.DropTo != 0 || b.HoleMs != 2*tDay {
		t.Fatalf("a drop inside the stop has no date: %+v", b)
	}
	if b := streamsMembersWithGaps(spans, false, every, nil, nil, true, 6*tDay).Before; b.DropFrom != 4*tDay {
		t.Fatalf("without the stop the drop is dated: %+v", b)
	}
}

// The stops of the collection are read once for all the applications of a pass.
func TestStreamsGapsOnceReadsOnceForAllTheApplications(t *testing.T) {
	reads := 0
	once := streamsGapsOnce(func() ([][2]int64, bool) { reads++; return [][2]int64{{1, 2}}, true })
	for i := 0; i < 5; i++ {
		if g, ok := once(); !ok || len(g) != 1 {
			t.Fatalf("answer %v %v", g, ok)
		}
	}
	if reads != 1 {
		t.Fatalf("%d reads", reads)
	}
}

// Too many changes of the group for the history: the count of before is unknown and says why, and the view gives it
// only then.
func TestStreamsMembersBeforeWhyIsServedOnlyWhenUnknown(t *testing.T) {
	cut := streamsMembersFrom(nil, true, nil, nil, true, 6*tDay)
	if cut.Before.Why != streams.WhyTooMany {
		t.Fatalf("%+v", cut.Before)
	}
	b, _ := json.Marshal(streamMembersViewOf(cut).Before)
	if !strings.Contains(string(b), `"why":"too_many"`) {
		t.Fatalf("%s", b)
	}
	b, _ = json.Marshal(streamMembersViewOf(streamsMembersFrom(fourDaysThenTwo(), false, nil, nil, true, 6*tDay)).Before)
	if strings.Contains(string(b), `"why"`) {
		t.Fatalf("a known count has no why: %s", b)
	}
}

// A redeployment after the drop changes every identifier: those gone are told against the instances of the drop, not those of now.
func TestStreamsMembersARedeploymentAfterTheDropNamesOnlyThoseThatLeft(t *testing.T) {
	join := func(hosts ...string) (out []source.Member) {
		for _, h := range hosts {
			out = append(out, threads(h, 1)...)
		}
		return out
	}
	redeployed := join("h1", "h2", "h3")
	for i := range redeployed {
		redeployed[i].ClientID = "new-" + redeployed[i].ClientID
	}
	spans := []store.GroupSpan{
		{From: 0, To: 4 * tDay, State: "Stable", ProtocolType: "consumer", Members: join("h1", "h2", "h3", "h4")},
		{From: 4 * tDay, To: 5 * tDay, State: "Stable", ProtocolType: "consumer", Members: join("h1", "h2", "h3")},
		{From: 5 * tDay, To: 6 * tDay, State: "Stable", ProtocolType: "consumer", Members: redeployed},
	}
	d := streamsMembersFrom(spans, false, nil, streamsMembersOf(redeployed), true, 6*tDay).Departure
	if d == nil || len(d.Carried) != 1 || d.Carried[0].ID != "app-h4" {
		t.Fatalf("carried: %+v", d)
	}
}
