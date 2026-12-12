package security

import (
	"reflect"
	"testing"
)

func quotaOf(entity []QuotaEntity, values map[string]float64) Quota {
	return Quota{Entity: entity, Values: values}
}

func u(name string) QuotaEntity { return QuotaEntity{Type: QuotaUser, Name: name} }
func c(name string) QuotaEntity { return QuotaEntity{Type: QuotaClientID, Name: name} }

func TestEffectiveQuotasFollowKafkaPrecedence(t *testing.T) {
	p := func(v float64) map[string]float64 { return map[string]float64{"producer_byte_rate": v} }
	// Every entry sets a different rate, so the one that wins says its level.
	all := []Quota{
		quotaOf([]QuotaEntity{u("alice"), c("app")}, p(1)),
		quotaOf([]QuotaEntity{u("alice"), c("")}, p(2)),
		quotaOf([]QuotaEntity{u("alice")}, p(3)),
		quotaOf([]QuotaEntity{u(""), c("app")}, p(4)),
		quotaOf([]QuotaEntity{u(""), c("")}, p(5)),
		quotaOf([]QuotaEntity{u("")}, p(6)),
		quotaOf([]QuotaEntity{c("app")}, p(7)),
		quotaOf([]QuotaEntity{c("")}, p(8)),
		quotaOf([]QuotaEntity{{Type: QuotaIP, Name: "10.0.0.1"}}, p(9)),
	}
	app, other := "app", "other"
	// without drops the entries that were applied so far, in the order of the table.
	without := func(n int) []Quota { return all[n:] }
	tests := []struct {
		name   string
		quotas []Quota
		user   string
		client *string
		level  string
		value  float64
		dflt   bool
	}{
		{"user and client", without(0), "alice", &app, LevelUserClient, 1, false},
		{"user and default client", without(1), "alice", &app, LevelUserClientDefault, 2, false},
		{"user", without(2), "alice", &app, LevelUser, 3, false},
		{"default user and client", without(3), "alice", &app, LevelUserDefaultClient, 4, true},
		{"default user and default client", without(4), "alice", &app, LevelUserDefaultClientDefault, 5, true},
		{"default user", without(5), "alice", &app, LevelUserDefault, 6, true},
		{"client", without(6), "alice", &app, LevelClient, 7, false},
		{"default client", without(7), "alice", &app, LevelClientDefault, 8, true},
		// Another client does not take the entry that names app.
		{"other client skips named client", without(0), "alice", &other, LevelUserClientDefault, 2, false},
		// Another user takes the defaults only.
		{"other user", without(0), "bob", &app, LevelUserDefaultClient, 4, true},
		// No client asked: entries naming a client-id are left out, the default-client ones apply to every client.
		{"no client, default client of the user", without(0), "alice", nil, LevelUserClientDefault, 2, false},
		{"no client, user", without(2), "alice", nil, LevelUser, 3, false},
		{"no client, default user", without(3), "alice", nil, LevelUserDefaultClientDefault, 5, true},
		{"no client, nothing but a client entry", []Quota{all[6]}, "alice", nil, "", 0, false},
		{"address quotas never count", []Quota{all[8]}, "alice", &app, "", 0, false},
	}
	for _, tt := range tests {
		got := EffectiveQuotas(tt.quotas, tt.user, tt.client)["producer_byte_rate"]
		if got.Level != tt.level || got.Value != tt.value || got.Default != tt.dflt {
			t.Errorf("%s: got %+v, want level %q value %v default %v", tt.name, got, tt.level, tt.value, tt.dflt)
		}
	}
}

func TestEffectiveQuotasDecideLimitByLimit(t *testing.T) {
	quotas := []Quota{
		quotaOf([]QuotaEntity{u("alice")}, map[string]float64{"producer_byte_rate": 100}),
		quotaOf([]QuotaEntity{u("")}, map[string]float64{"producer_byte_rate": 500, "consumer_byte_rate": 700}),
	}
	got := EffectiveQuotas(quotas, "alice", nil)
	if p := got["producer_byte_rate"]; p.Value != 100 || p.Level != LevelUser || p.Default {
		t.Errorf("producer: %+v", p)
	}
	// The user entry says nothing of the consumer rate: the default of users sets it.
	if c := got["consumer_byte_rate"]; c.Value != 700 || c.Level != LevelUserDefault || !c.Default || !reflect.DeepEqual(c.Entity, []QuotaEntity{u("")}) {
		t.Errorf("consumer: %+v", c)
	}
	if len(EffectiveQuotas(nil, "alice", nil)) != 0 {
		t.Error("no quota, no limit")
	}
}
