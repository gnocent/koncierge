package security

import (
	"reflect"
	"testing"
)

func quotaEnt(pairs ...string) []QuotaEntity {
	var out []QuotaEntity
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, QuotaEntity{Type: pairs[i], Name: pairs[i+1]})
	}
	return out
}

const conn = "connection_creation_rate"

func quotaLimitsOf(qs []Quota) []map[string]QuotaLimit { return QuotaLimits(qs, QuotaScopes(qs)) }

// A limit that an entry does not set is the first of the precedence of Kafka that covers it, not none.
func TestQuotaFallback(t *testing.T) {
	qs := []Quota{
		{Entity: quotaEnt(QuotaUser, "alice"), Values: map[string]float64{prod: 10}},
		{Entity: quotaEnt(QuotaUser, ""), Values: map[string]float64{cons: 20}},
		{Entity: quotaEnt(QuotaClientID, ""), Values: map[string]float64{cons: 30, prod: 40}},
		{Entity: quotaEnt(QuotaClientID, "web"), Values: map[string]float64{"request_percentage": 50}},
		{Entity: quotaEnt(QuotaIP, ""), Values: map[string]float64{conn: 5}},
		{Entity: quotaEnt(QuotaIP, "10.0.0.1"), Values: map[string]float64{conn: 1}},
	}
	got := quotaLimitsOf(qs)
	alice := got[0]
	if l := alice[prod]; l.Value == nil || *l.Value != 10 || l.Fallback != nil || l.Masked != nil || l.ByAccount {
		t.Errorf("alice, her own: %+v", l)
	}
	if l := alice[cons]; l.Value != nil || l.Fallback == nil || l.Fallback.Value != 20 || l.Fallback.Level != LevelUserDefault || !l.Fallback.Default {
		t.Errorf("alice, consumer: %+v", l)
	}
	if _, ok := alice[conn]; ok {
		t.Errorf("an account has no limit of addresses: %+v", alice)
	}
	if _, ok := alice["request_percentage"]; ok {
		t.Errorf("a quota of a client that covers only a part is no fallback: %+v", alice)
	}
	// The default of the users is read before the default of the clients.
	if l := got[2][cons]; l.Masked == nil || l.Masked.Level != LevelUserDefault || l.ByAccount {
		t.Errorf("default of the clients, consumer: %+v", l)
	}
	// The limit of a client that a quota of an account takes in part depends on the account.
	if l := got[2][prod]; !l.ByAccount || l.Masked != nil {
		t.Errorf("default of the clients, producer: %+v", l)
	}
	if l := got[3][prod]; !l.ByAccount || l.Value != nil || l.Fallback == nil || l.Fallback.Value != 40 {
		t.Errorf("web, producer: %+v", l)
	}
	if l := got[3]["request_percentage"]; l.ByAccount {
		t.Errorf("no account sets it: %+v", l)
	}
	if len(got[4]) != 1 || len(got[5]) != 1 || got[5][conn].Fallback != nil {
		t.Errorf("addresses: %+v %+v", got[4], got[5])
	}
}

func TestQuotaSummary(t *testing.T) {
	qs := []Quota{
		{Entity: quotaEnt(QuotaUser, "alice"), Values: map[string]float64{prod: 10}},
		{Entity: quotaEnt(QuotaUser, ""), Values: map[string]float64{prod: 20}},
		{Entity: quotaEnt(QuotaClientID, "web"), Values: map[string]float64{prod: 1, cons: 30}},
	}
	users := []SCRAMUser{{Name: "alice"}, {Name: "bob"}, {Name: "carol"}}
	got := SummarizeQuotas(qs, QuotaScopes(qs), users, true)
	want := QuotaSummary{Quotas: 3, Limits: 4, Masked: 1, Own: 1,
		AtDefault: &QuotaAtDefault{Count: 2, Names: []string{"bob", "carol"}, Limited: true},
		Lowest:    &QuotaLowest{Value: 10, Entity: qs[0].Entity, Key: prod}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("summary %+v %+v %+v", got, got.AtDefault, got.Lowest)
	}
	unread := SummarizeQuotas(qs[:1], QuotaScopes(qs[:1]), nil, false)
	if unread.AtDefault != nil {
		t.Errorf("accounts not read: %+v", unread.AtDefault)
	}
	if s := SummarizeQuotas(qs[:1], QuotaScopes(qs[:1]), users, true); s.AtDefault.Limited {
		t.Errorf("no default of the accounts: %+v", s.AtDefault)
	}
}
