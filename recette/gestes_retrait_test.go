//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// The removal of a static member of the lot B2b of the v30 (step 17 of its plan), on a real Kafka, by the API alone. A static
// member whose application stopped is still in its group until its session ends: Koncierge removes it by its identifier and its
// instance, and Kafka gives its partitions to the member that stays, exactly as the preview said; the positions are untouched.
// A member that came back under another identifier between the preview and the launch makes the plan stale, and Kafka itself refuses
// (FENCED_INSTANCE_ID) the old identifier sent to it directly: the member that came back stays.

// assignedBy gives the partitions of each member, by instance (or by client for a member that has none), as Kafka says them.
func (b *offsBench) assignedBy(group string) map[string][]int32 {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ds, err := b.adm.DescribeGroups(ctx, group)
	if err != nil {
		return nil
	}
	out := map[string][]int32{}
	for _, m := range ds[group].Members {
		key := m.ClientID
		if m.InstanceID != nil {
			key = *m.InstanceID
		}
		var ids []int32
		if as, ok := m.Assigned.AsConsumer(); ok {
			for _, tp := range as.Topics {
				ids = append(ids, tp.Partitions...)
			}
		}
		slices.Sort(ids)
		out[key] = ids
	}
	return out
}

type removalView struct {
	Member struct {
		ID         string `json:"id"`
		InstanceID string `json:"instance_id"`
		Partitions int    `json:"partitions"`
		Parts      []struct {
			Topic      string  `json:"topic"`
			Partitions []int32 `json:"partitions"`
		} `json:"parts"`
	} `json:"member"`
	Stays []struct {
		ID string `json:"id"`
	} `json:"stays"`
	Empty bool `json:"empty"`
}

func TestGesteRetrait(t *testing.T) {
	r := gestesStart(t, "gst-ret")
	const g, topic, pod = "gst-ret-g", "gst-ret", "gst-ret-pod"
	positions := map[int32]int64{0: 3, 1: 4, 2: 5}
	r.b.commitAt(g, topic, positions)
	r.ready(g)
	// A dynamic member, and a static one whose application then stops without leaving: Kafka keeps it until its session ends.
	r.b.gestMember(g, "", topic)
	s := r.b.gestMember(g, pod, topic)
	waitFor(t, "the two members, each with partitions", 90*time.Second, func() bool {
		as := r.b.assignedBy(g)
		n := 0
		for _, ids := range as {
			if len(ids) > 0 {
				n++
			}
		}
		return len(as) == 2 && n == 2
	})
	s.Close()
	var live assignmentOut
	waitFor(t, "Koncierge to show the static member with its instance", 90*time.Second, func() bool {
		var status int
		live, status = r.assignment(g)
		if status != 200 || !live.Known || !live.Live || len(live.Members) != 2 {
			return false
		}
		for _, m := range live.Members {
			if m.InstanceID == pod {
				return true
			}
		}
		return false
	})
	var old string
	for _, m := range live.Members {
		if m.InstanceID == pod {
			old = m.ID
		}
	}
	remove := func(id string) action {
		return action{"kind": "group.remove_member", "group": g, "member": id, "instance": pod}
	}

	// The member comes back under another identifier between the preview and the launch.
	p := r.c.plan(remove(old))
	if len(p.Blockers) != 0 {
		t.Fatalf("plan: %+v", p.Blockers)
	}
	back := r.b.gestMember(g, pod, topic)
	var now string
	waitFor(t, "the instance to come back under another identifier", 60*time.Second, func() bool {
		ms, _ := r.b.sondeMembers(g)
		now = ms[pod]
		return now != "" && now != old
	})
	if status, body := r.c.execute(remove(old), p, ""); status != 409 || !strings.Contains(string(body), "plan_stale") {
		t.Errorf("a member that came back: %d %s", status, body)
	}
	instance := pod
	top, per := sondeLeave(r.b.prod, g, old, &instance)
	t.Logf("fact: %s LeaveGroup sent directly with the old identifier of an instance that came back: response %s, member %s", r.b.image, top, per)
	if !strings.Contains(per, "FENCED_INSTANCE_ID") {
		t.Errorf("Kafka does not refuse the old identifier: %s / %s", top, per)
	}
	if ms, _ := r.b.sondeMembers(g); ms[pod] != now {
		t.Errorf("the member that came back is not there any more: %v, was %s", ms, now)
	}
	back.Close()

	// The removal of the member as it is now: the preview says its partitions and who stays, Kafka does the same.
	var cur string
	waitFor(t, "Koncierge to show the member that came back", 90*time.Second, func() bool {
		as, status := r.assignment(g)
		for _, m := range as.Members {
			if status == 200 && m.InstanceID == pod && m.ID == now {
				cur = m.ID
			}
		}
		return cur != ""
	})
	rm := r.c.plan(remove(cur))
	if len(rm.Blockers) != 0 {
		t.Fatalf("plan: %+v", rm.Blockers)
	}
	var view removalView
	if err := json.Unmarshal(rm.After, &view); err != nil || view.Member.ID != cur || len(view.Stays) != 1 || view.Empty {
		t.Fatalf("view: %s %v", rm.After, err)
	}
	var freed []int32
	for _, part := range view.Member.Parts {
		freed = append(freed, part.Partitions...)
	}
	slices.Sort(freed)
	if len(freed) == 0 {
		t.Fatalf("the member holds no partition: %s", rm.After)
	}
	if ms, _ := r.b.sondeMembers(g); ms[pod] != cur {
		t.Fatalf("the preview wrote: %v", ms)
	}
	if status, body := r.c.execute(remove(cur), rm, ""); status != 200 {
		t.Fatalf("execute: %d %s", status, body)
	}
	// Kafka: the instance is gone, and the member that stays holds all the partitions, the freed ones among them.
	waitFor(t, "the rebalance after the removal", 60*time.Second, func() bool {
		as := r.b.assignedBy(g)
		if _, still := as[pod]; still || len(as) != 1 {
			return false
		}
		for _, ids := range as {
			return len(ids) == 3
		}
		return false
	})
	for _, ids := range r.b.assignedBy(g) {
		for _, id := range freed {
			if !slices.Contains(ids, id) {
				t.Errorf("the preview said the partition %d is freed, the member that stays does not hold it: %v", id, ids)
			}
		}
	}
	r.same("the positions are not touched", r.held(g, topic), positions)
	if id := r.journalID("action.group.remove_member"); id == 0 {
		t.Error("no entry action.group.remove_member in the journal")
	}
	t.Logf("fact: %s the removal of a static member whose application stopped (%v freed) is applied by LeaveGroup with its identifier and its instance: %s", r.b.image, freed, fmt.Sprint(len(r.b.assignedBy(g))))
}
