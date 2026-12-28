package alerts

import "testing"

// The same cases as the screen reads (web/src/lib/alertsOn.ts).
func TestAbout(t *testing.T) {
	disk := Alerted{Kind: "disk_full", ObjectKind: "broker", ObjectName: "3", Items: []string{"3"}}
	for _, c := range []struct {
		a    Alerted
		on   string
		want bool
	}{
		{disk, "topic:3", false},
		{disk, "broker:3", true},
		{disk, "broker:4", false},
		{Alerted{Kind: "disk_full", Items: []string{"3"}}, "broker:3", true},
		{Alerted{Kind: "machine_lost", Subject: "host-a (2 brokers)"}, "host:host-a", true},
		{Alerted{Kind: "under_min_isr", ObjectKind: "cluster", Items: []string{"3"}}, "topic:3", false},
		{Alerted{Kind: "growing_lag", Items: []string{"a,b"}}, "group:a%2Cb", true},
		{Alerted{Kind: "growing_lag", ObjectKind: "group", ObjectName: "orders", Items: []string{"orders"}}, "group:orders", true},
		{Alerted{Kind: "growing_lag", ObjectKind: "group", ObjectName: "orders", Items: []string{"orders"}}, "topic:orders", false},
		{Alerted{Kind: "rule_crossed", Subject: "r", ObjectKind: "group", Items: []string{"orders"}}, "topic:orders", false},
		{Alerted{Kind: "partitions_offline", ObjectKind: "topic", ObjectName: "orders", Items: []string{"orders"}}, "topic:orders", true},
		{Alerted{Kind: "partitions_offline", ObjectKind: "topic", ObjectName: "orders", Items: []string{"orders"}}, "group:orders", false},
		{Alerted{Kind: "machine_lost", Subject: "kafka-a", ObjectKind: "machine", Items: []string{"orders"}}, "group:orders", false},
	} {
		on, err := ParseOn(c.on)
		if err != nil || About(c.a, on[0]) != c.want {
			t.Errorf("%+v on %s: want %v (%v)", c.a, c.on, c.want, err)
		}
	}
}
