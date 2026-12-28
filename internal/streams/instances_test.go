package streams

import "testing"

func mem(id, client, host string, parts ...int32) Member {
	return Member{ID: id, ClientID: client, Host: host, Assigned: map[string][]int32{"t": parts}}
}

func TestInstancesGroupThreadsByPrefixAndHost(t *testing.T) {
	got := Instances([]Member{
		mem("m1", "app-aaaa-StreamThread-1-consumer", "/10.0.0.1", 0, 1),
		mem("m2", "app-aaaa-StreamThread-2-consumer", "/10.0.0.1", 2),
		mem("m3", "app-bbbb-StreamThread-1-consumer", "/10.0.0.2", 3),
	})
	if len(got) != 2 {
		t.Fatalf("want 2 instances, got %d", len(got))
	}
	if got[0].ID != "app-aaaa" || len(got[0].Threads) != 2 || got[0].Partitions() != 3 || got[0].AtLeast || got[0].NoSuffix {
		t.Fatalf("first instance: %+v", got[0])
	}
	if got[0].Threads[0].Name != "StreamThread-1" || got[1].ID != "app-bbbb" {
		t.Fatalf("order: %+v", got)
	}
}

func TestInstancesSameClientIDAndHostIsOneThread(t *testing.T) {
	got := Instances([]Member{
		mem("old", "a-StreamThread-1-consumer", "/h"),
		mem("new", "a-StreamThread-1-consumer", "/h", 0, 1),
	})
	if len(got) != 1 || len(got[0].Threads) != 1 || !got[0].AtLeast {
		t.Fatalf("got %+v", got)
	}
	if got[0].Threads[0].MemberID != "new" {
		t.Fatalf("the member that carries partitions is kept: %+v", got[0].Threads[0])
	}
}

func TestInstancesSameIDOnTwoHostsAreTwoInstances(t *testing.T) {
	got := Instances([]Member{
		mem("m1", "a-StreamThread-1-consumer", "/h1", 0),
		mem("m2", "a-StreamThread-1-consumer", "/h2", 1),
	})
	if len(got) != 2 || got[0].AtLeast {
		t.Fatalf("got %+v", got)
	}
}

func TestInstancesWithoutSuffixOneMemberOneInstance(t *testing.T) {
	got := Instances([]Member{
		mem("m1", "custom", "/h", 0),
		mem("m2", "custom", "/h", 1),
		mem("m3", "", "/h2", 2),
	})
	if len(got) != 3 {
		t.Fatalf("want 3, got %+v", got)
	}
	for _, in := range got {
		if !in.NoSuffix || len(in.Threads) != 1 || in.AtLeast {
			t.Fatalf("instance %+v", in)
		}
	}
}

func TestInstancesAssignedMergesThreads(t *testing.T) {
	got := Instances([]Member{
		mem("m1", "a-StreamThread-1-consumer", "/h", 4, 0),
		mem("m2", "a-StreamThread-2-consumer", "/h", 2),
	})
	p := got[0].Assigned()["t"]
	if len(p) != 3 || p[0] != 0 || p[2] != 4 {
		t.Fatalf("assigned %v", p)
	}
}

// The instance gone keeps its name and its machine.
func TestDepartureNamesWhoLeft(t *testing.T) {
	stay := Instance{ID: "a", Host: "h1"}
	gone := Instance{ID: "b", Host: "h2", Threads: []Thread{{Assigned: map[string][]int32{"in": {0, 1}, "app-x-repartition": {0}}}}}
	d := DepartureOf([]Instance{stay, gone}, []Instance{stay})
	if len(d.Carried) != 1 || d.Carried[0] != (Left{ID: "b", Host: "h2", Share: Share{Read: 2, Rep: 1}}) {
		t.Fatalf("%+v", d.Carried)
	}
}
