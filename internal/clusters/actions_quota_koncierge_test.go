package clusters

import (
	"testing"

	"koncierge/internal/security"
)

func quotaOn(entity ...security.QuotaEntity) security.Quota {
	return security.Quota{Entity: entity, Values: map[string]float64{"request_percentage": 50}}
}

func qUser(name string) security.QuotaEntity {
	return security.QuotaEntity{Type: security.QuotaUser, Name: name}
}

func qClient(name string) security.QuotaEntity {
	return security.QuotaEntity{Type: security.QuotaClientID, Name: name}
}

var qIP = security.QuotaEntity{Type: security.QuotaIP, Name: "10.0.0.1"}

// Which entities throttle Koncierge, which signs in as kon and names itself koncierge:
// those that name its user or its client id, and the defaults that apply to it
// while no quota that is more specific is set for it.
func TestWhichQuotasReachKoncierge(t *testing.T) {
	for name, tc := range map[string]struct {
		entity []security.QuotaEntity
		quotas []security.Quota
		want   bool
	}{
		"its user":                         {[]security.QuotaEntity{qUser("kon")}, nil, true},
		"its client id":                    {[]security.QuotaEntity{qClient("koncierge")}, nil, true},
		"its user and its client id":       {[]security.QuotaEntity{qUser("kon"), qClient("koncierge")}, nil, true},
		"its user, whatever the client id": {[]security.QuotaEntity{qUser("kon"), qClient("")}, nil, true},
		"another user":                     {[]security.QuotaEntity{qUser("alice")}, nil, false},
		"another client id":                {[]security.QuotaEntity{qClient("etl")}, nil, false},
		"another user with its client id":  {[]security.QuotaEntity{qUser("alice"), qClient("koncierge")}, nil, false},
		"its user with another client id":  {[]security.QuotaEntity{qUser("kon"), qClient("etl")}, nil, false},
		"an address":                       {[]security.QuotaEntity{qIP}, nil, false},
		"the default of users":             {[]security.QuotaEntity{qUser("")}, nil, true},
		"the default of clients":           {[]security.QuotaEntity{qClient("")}, nil, true},
		"the default of users and clients": {[]security.QuotaEntity{qUser(""), qClient("")}, nil, true},
		// A quota of its own is the one the brokers use: a default does not reach it.
		"the default of users, its user has its own": {[]security.QuotaEntity{qUser("")}, []security.Quota{quotaOn(qUser("kon"))}, false},
		"the default of users, its user and client":  {[]security.QuotaEntity{qUser("")}, []security.Quota{quotaOn(qUser("kon"), qClient("koncierge"))}, false},
		"the default of clients, a user default":     {[]security.QuotaEntity{qClient("")}, []security.Quota{quotaOn(qUser(""))}, false},
		"the default of users, a client of its own":  {[]security.QuotaEntity{qUser("")}, []security.Quota{quotaOn(qClient("koncierge"))}, true}, // a client id comes after a user
		"the default of users, another user's own":   {[]security.QuotaEntity{qUser("")}, []security.Quota{quotaOn(qUser("alice"))}, true},
		"the default of users, an empty quota":       {[]security.QuotaEntity{qUser("")}, []security.Quota{{Entity: []security.QuotaEntity{qUser("kon")}}}, true},
		// Named, it is aimed at the account whatever else is set.
		"its user, with a quota that is more specific": {[]security.QuotaEntity{qUser("kon")}, []security.Quota{quotaOn(qUser("kon"), qClient("koncierge"))}, true},
	} {
		if got := quotaReaches("kon", "koncierge", tc.entity, tc.quotas); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	// Without SASL the user is not known: only the client id and the defaults are left.
	if quotaReaches("", "koncierge", []security.QuotaEntity{qUser("kon")}, nil) {
		t.Error("a user, when Koncierge does not know its own")
	}
	if !quotaReaches("", "koncierge", []security.QuotaEntity{qUser("")}, nil) || !quotaReaches("", "koncierge", []security.QuotaEntity{qClient("koncierge")}, nil) {
		t.Error("the default of users and its client id reach it without SASL too")
	}
}

// A plan that sets a limit on the account of Koncierge, or on a default that
// applies to it, warns; it does not block, and it says nothing of the others.
func TestAQuotaOnTheAccountOfKonciergeWarns(t *testing.T) {
	r, _ := secureRig(t, "root")
	set := func(limit string, entity ...security.QuotaEntity) actionBody {
		return actionBody{Kind: actQuotaSet, Entity: entity, Limits: map[string]float64{limit: 1}}
	}

	// Its user: a warning that says who it is, and no blocker.
	p := r.plan(set("request_percentage", qUser("root")))
	if !p.warns("koncierge_quota") || len(p.Blockers) != 0 || p.warning("koncierge_quota") != "user=root client-id=koncierge" {
		t.Errorf("user=root: %+v", p)
	}
	if p := r.plan(set("producer_byte_rate", qClient("koncierge"))); !p.warns("koncierge_quota") || len(p.Blockers) != 0 {
		t.Errorf("client-id=koncierge: %+v", p)
	}
	// Somebody else.
	for name, body := range map[string]actionBody{
		"another user":      set("request_percentage", qUser("alice")),
		"another client id": set("request_percentage", qClient("etl")),
		"an address":        {Kind: actQuotaSet, Entity: []security.QuotaEntity{qIP}, Limits: map[string]float64{"connection_creation_rate": 5}},
	} {
		if p := r.plan(body); p.warns("koncierge_quota") || len(p.Blockers) != 0 {
			t.Errorf("%s: %+v", name, p)
		}
	}
	// Removing a limit is not setting one.
	if p := r.plan(actionBody{Kind: actQuotaDelete, Entity: []security.QuotaEntity{qUser("root")}}); p.warns("koncierge_quota") {
		t.Errorf("a removal warns: %+v", p)
	}

	// The default of users reaches it while it has no quota of its own, and no longer once it has;
	// the warning on any default is still there.
	if p := r.plan(set("request_percentage", qUser(""))); !p.warns("koncierge_quota") || !p.warns("quota_default") || len(p.Blockers) != 0 {
		t.Errorf("the default of users: %+v", p)
	}
	r.apply(set("request_percentage", qUser("root")))
	if p := r.plan(set("request_percentage", qUser(""))); p.warns("koncierge_quota") || !p.warns("quota_default") {
		t.Errorf("the default of users, when it has its own quota: %+v", p)
	}
}
