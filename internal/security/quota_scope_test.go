package security

import (
	"fmt"
	"reflect"
	"testing"
)

func rate(keys ...string) map[string]float64 {
	m := map[string]float64{}
	for _, k := range keys {
		m[k] = 1
	}
	return m
}

const (
	prod = "producer_byte_rate"
	cons = "consumer_byte_rate"
)

func TestQuotaScopeOfAccountsWithoutExceptions(t *testing.T) {
	got := QuotaScopes([]Quota{
		quotaOf([]QuotaEntity{u("alice")}, rate(prod)),
		quotaOf([]QuotaEntity{c("app")}, rate(cons)), // another limit: the user does not take it
	})
	want := []QuotaScope{
		{Level: LevelUser, Except: [][]QuotaEntity{}},
		{Level: LevelClient, Except: [][]QuotaEntity{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}

func TestQuotaScopeNamesTheMorePreciseEntries(t *testing.T) {
	pair := []QuotaEntity{u("svc-commandes"), c("producer-web")}
	quotas := []Quota{
		quotaOf(pair, rate(prod)),
		quotaOf([]QuotaEntity{u("svc-commandes")}, rate(prod)),
		quotaOf([]QuotaEntity{u("svc-paiements")}, rate(prod)),
		quotaOf([]QuotaEntity{c("connect")}, rate(prod)),
		quotaOf([]QuotaEntity{u("")}, rate(prod)),
	}
	got := QuotaScopes(quotas)
	// The user: the pair of this user and a client-id.
	if got[1].Level != LevelUser || got[1].Default || got[1].Nobody || !reflect.DeepEqual(got[1].Except, [][]QuotaEntity{pair}) {
		t.Errorf("user: %+v", got[1])
	}
	// The pair is the most precise: nothing before it.
	if len(got[0].Except) != 0 || got[0].Level != LevelUserClient {
		t.Errorf("pair: %+v", got[0])
	}
	// The client-id connect: every user that has its own quota is read first, and so is every pair with a user; but the
	// default of the users precedes it for all connections, so it is read by nobody for this limit.
	if !got[3].Nobody || got[3].Level != LevelClient {
		t.Errorf("client-id under a default of the users: %+v", got[3])
	}
	// The default of the users: the users that have their own quota, the pair, and no one covers it whole.
	d := got[4]
	if d.Level != LevelUserDefault || !d.Default || d.Nobody || d.ExceptMore != 0 || len(d.Except) != 3 {
		t.Errorf("default of the users: %+v", d)
	}
	// The order of the exceptions is that of the precedence: the pair, then the users in the order received.
	if !reflect.DeepEqual(d.Except[0], pair) || d.Except[1][0].Name != "svc-commandes" || d.Except[2][0].Name != "svc-paiements" {
		t.Errorf("order: %+v", d.Except)
	}
}

func TestQuotaScopeOfAClientIDWithoutAUserDefault(t *testing.T) {
	got := QuotaScopes([]Quota{
		quotaOf([]QuotaEntity{c("connect")}, rate(prod)),
		quotaOf([]QuotaEntity{u("alice")}, rate(prod)),
		quotaOf([]QuotaEntity{u("bob"), c("connect")}, rate(prod)),
		quotaOf([]QuotaEntity{u("bob"), c("other")}, rate(prod)),
	})
	// The users that have their own quota read it first for their connections, and a pair with this client-id too;
	// a pair with another client-id never meets it.
	s := got[0]
	if s.Nobody || len(s.Except) != 2 || s.Except[0][0].Name != "bob" || s.Except[1][0].Name != "alice" {
		t.Errorf("connect: %+v", s)
	}
}

func TestQuotaScopeNobodyReadsAClientIDBehindTheDefaultOfTheUsers(t *testing.T) {
	got := QuotaScopes([]Quota{
		quotaOf([]QuotaEntity{u("")}, rate(prod, cons)),
		quotaOf([]QuotaEntity{c("web")}, rate(prod)),
		quotaOf([]QuotaEntity{c("web2")}, rate(prod, "request_percentage")),
	})
	if !got[1].Nobody || len(got[1].Except) != 0 {
		t.Errorf("same limit: %+v", got[1])
	}
	// One limit is still free: it is read, and the default of the users is its exception.
	if got[2].Nobody || len(got[2].Except) != 1 {
		t.Errorf("a free limit: %+v", got[2])
	}
}

func TestQuotaScopeIgnoresAMorePreciseEntryOfAnotherLimit(t *testing.T) {
	got := QuotaScopes([]Quota{
		quotaOf([]QuotaEntity{u("alice")}, rate(prod)),
		quotaOf([]QuotaEntity{u("alice"), c("app")}, rate(cons)),
	})
	if len(got[0].Except) != 0 || got[0].Nobody {
		t.Errorf("another limit: %+v", got[0])
	}
}

func TestQuotaScopeOfAnAddress(t *testing.T) {
	got := QuotaScopes([]Quota{
		quotaOf([]QuotaEntity{{Type: QuotaIP, Name: "10.0.0.1"}}, rate("connection_creation_rate")),
		quotaOf([]QuotaEntity{u("")}, rate(prod)),
	})
	if got[0].Level != LevelIP || got[0].Default || got[0].Nobody || len(got[0].Except) != 0 {
		t.Errorf("ip: %+v", got[0])
	}
	// An address is never an exception of the accounts.
	if len(got[1].Except) != 0 {
		t.Errorf("default of the users: %+v", got[1])
	}
}

func TestQuotaScopeCountsWhatBeyondFiveExceptions(t *testing.T) {
	quotas := []Quota{quotaOf([]QuotaEntity{u("")}, rate(prod))}
	for i := range 8 {
		quotas = append(quotas, quotaOf([]QuotaEntity{u(fmt.Sprintf("u%d", i))}, rate(prod)))
	}
	got := QuotaScopes(quotas)[0]
	if len(got.Except) != 5 || got.ExceptMore != 3 || got.Nobody {
		t.Errorf("%d exceptions, %d more", len(got.Except), got.ExceptMore)
	}
}

// A limit is masked by the first entry before it that covers all its connections; the other limits of the entry are not.
func TestQuotaMaskedByLimit(t *testing.T) {
	userDefault := []QuotaEntity{u("")}
	got := QuotaScopes([]Quota{
		quotaOf([]QuotaEntity{c("app")}, rate(prod, cons)),
		quotaOf(userDefault, rate(prod)),
		quotaOf([]QuotaEntity{u("alice")}, rate(cons)), // a part of the connections of the client only
	})
	want := map[string]QuotaMask{prod: {Level: LevelUserDefault, Entity: userDefault}}
	if !reflect.DeepEqual(got[0].Masked, want) || got[0].Nobody {
		t.Errorf("client: %+v", got[0])
	}
	if len(got[1].Masked)+len(got[2].Masked) != 0 {
		t.Errorf("read: %+v %+v", got[1].Masked, got[2].Masked)
	}
	// The first of the precedence is named, whatever the order of the list.
	pairDefault := []QuotaEntity{u(""), c("app")}
	got = QuotaScopes([]Quota{
		quotaOf([]QuotaEntity{c("app")}, rate(prod)),
		quotaOf(userDefault, rate(prod)),
		quotaOf(pairDefault, rate(prod)),
	})
	if m := got[0].Masked[prod]; m.Level != LevelUserDefaultClient || !reflect.DeepEqual(m.Entity, pairDefault) || !got[0].Nobody {
		t.Errorf("two entries before: %+v", got[0])
	}
}
