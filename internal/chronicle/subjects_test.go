package chronicle

import "testing"

func TestACLAboutTopicsAndGroups(t *testing.T) {
	topic := Object{Kind: KindTopic, Name: "orders"}
	group := Object{Kind: KindGroup, Name: "orders"}
	cases := []struct {
		d    string
		o    Object
		want bool
	}{
		{`{"resource_type":"topic","resource_name":"orders","pattern":"literal"}`, topic, true},
		{`{"resource_type":"topic","resource_name":"ord","pattern":"prefixed"}`, topic, true},
		{`{"resource_type":"topic","resource_name":"ord","pattern":"literal"}`, topic, false},
		{`{"resource_type":"topic","resource_name":"*","pattern":"literal"}`, topic, true},
		{`{"resource_type":"group","resource_name":"orders","pattern":"literal"}`, topic, false},
		{`{"resource_type":"group","resource_name":"orders","pattern":"literal"}`, group, true},
		{`{"resource_type":"topic","resource_name":"orders","pattern":"literal"}`, group, false},
		{`{"resource_type":"cluster","resource_name":"kafka-cluster"}`, topic, false},
		{`{"others":12}`, topic, false},
	}
	for _, c := range cases {
		if got := ACLAbout(c.o, []byte(c.d)); got != c.want {
			t.Errorf("%s about %v: %v", c.d, c.o, got)
		}
	}
}
