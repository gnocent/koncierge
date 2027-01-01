package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// verdictBodies are the answers of an API that says a group has a verdict, over positions that would
// say nothing by themselves: whatever the diagnosis tells comes from the verdict.
func verdictBodies(verdict map[string]any, lags ...int) map[string]any {
	var positions []any
	for i, l := range lags {
		positions = append(positions, map[string]any{"topic": "a", "partition": i, "lag": l, "member": "m1"})
	}
	return map[string]any{
		"/clusters/c/groups/g": map[string]any{"at": t0.UnixMilli(),
			"summary":   map[string]any{"state": "Stable", "members": 1, "lag": 300, "verdict": verdict},
			"positions": positions, "positions_total": len(lags),
			"readings": []any{map[string]any{"topic": "a", "lag": 300, "health": "ok"}}},
		"/clusters/c/issues": map[string]any{"items": []any{}},
	}
}

func proofs(ps ...map[string]any) []any {
	var out []any
	for _, p := range ps {
		out = append(out, p)
	}
	return out
}

func causeNamed(d map[string]any, name string) map[string]any {
	for _, c := range d["causes"].([]any) {
		if m := c.(map[string]any); m["cause"] == name {
			return m
		}
	}
	return nil
}

func diagnoseIn(t *testing.T, bodies map[string]any, lang string) map[string]any {
	t.Helper()
	out, err := New(&fakeAPI{bodies: bodies}).Run(context.Background(), Env{Now: t0, Lang: lang}, "diagnose_group", json.RawMessage(`{"cluster":"c","group":"g"}`))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// The diagnosis gives the verdict of the API with its proofs, and its first cause is what the verdict
// says: the causes that the verdict covers are not deduced again from the figures.
func TestDiagnoseGroupStartsFromTheVerdictOfTheAPI(t *testing.T) {
	hot := map[string]any{"code": "hot_partition", "values": map[string]any{"topic": "a", "partition": 1, "lag": 60000, "total": 90000, "share": 66, "partitions": 3},
		"text": "Partition 1 of a holds 66% of the lag (60000 of 90000), over 3 partitions."}
	// The positions are even: only the verdict says there is a hot partition.
	d := diagnoseIn(t, verdictBodies(map[string]any{"name": "hot_partition", "proofs": proofs(hot)}, 100, 100, 100), "")
	if v, _ := d["verdict"].(map[string]any); v["name"] != "hot_partition" || len(v["proofs"].([]any)) != 1 {
		t.Errorf("verdict: %v", d["verdict"])
	}
	first := d["causes"].([]any)[0].(map[string]any)
	if first["cause"] != "one_partition_behind" || !strings.HasPrefix(first["evidence"].(string), "Partition 1 of a holds 66% of the lag (60000 of 90000), over 3 partitions") || !strings.Contains(first["evidence"].(string), "read by m1") {
		t.Errorf("first cause: %v", first)
	}
	fr := diagnoseIn(t, verdictBodies(map[string]any{"name": "hot_partition", "proofs": proofs(hot)}, 100, 100, 100), "fr")
	if c := fr["causes"].([]any)[0].(map[string]any); !strings.HasPrefix(c["evidence"].(string), "La partition 1 de a porte 66 % du retard (60\u202f000 sur 90\u202f000), sur 3 partitions") || !strings.Contains(c["evidence"].(string), "lue par m1") {
		t.Errorf("French: %v", c)
	}

	// Lopsided positions but a healthy verdict: no hot partition is deduced from the figures.
	healthy := map[string]any{"name": "healthy", "proofs": proofs(map[string]any{"code": "catching_up", "text": "Catching up."})}
	d = diagnoseIn(t, verdictBodies(healthy, 60000, 100, 100), "")
	if v, _ := d["verdict"].(map[string]any); causeNamed(d, "one_partition_behind") != nil || v["name"] != "healthy" {
		t.Errorf("healthy: %v", d["causes"])
	}

	// Stuck: the frozen partitions and the members are one cause.
	stuck := map[string]any{"name": "stuck", "proofs": proofs(
		map[string]any{"code": "frozen_partitions", "values": map[string]any{"stalled": 4, "of": 6, "unit": "partitions", "since": t0.UnixMilli() - 18*60*1000, "lag": 42310}, "text": "No position moves for 18 min on 4 of 6 partitions, with 42310 messages waiting."},
		map[string]any{"code": "members_present", "values": map[string]any{"members": 3}, "text": "The 3 members are present and the group is not stopped: a processing that is stuck, not a stop."})}
	d = diagnoseIn(t, verdictBodies(stuck, 100, 100, 100), "")
	c := causeNamed(d, "stuck")
	if c == nil || d["causes"].([]any)[0].(map[string]any)["cause"] != "stuck" || !strings.Contains(c["evidence"].(string), "4 of 6 partitions") || !strings.Contains(c["evidence"].(string), "The 3 members are present") || c["remedy"] == "" {
		t.Errorf("stuck: %v", d["causes"])
	}
	fr = diagnoseIn(t, verdictBodies(stuck, 100, 100, 100), "fr")
	if c := causeNamed(fr, "stuck"); c == nil || !strings.Contains(c["evidence"].(string), "depuis 18 min sur 4 partitions sur 6") || !strings.Contains(c["evidence"].(string), "Les 3 membres sont présents") {
		t.Errorf("stuck in French: %v", fr["causes"])
	}

	// The retention: lost, then close, and the stop that also applies, each its cause, in the order of the proofs.
	retention := map[string]any{"name": "retention", "proofs": proofs(
		map[string]any{"code": "retention_lost", "values": map[string]any{"topics": 1, "topic": "a", "lag": 300}, "text": "On a, the position stands before the start of the log: the retention deleted messages the group had not read."},
		map[string]any{"code": "no_member", "values": map[string]any{"lag": 300}, "text": "No member is connected and 300 messages wait: nothing reads, the lag can only grow."})}
	bodies := verdictBodies(retention, 100, 100, 100)
	bodies["/clusters/c/groups/g"].(map[string]any)["summary"].(map[string]any)["members"] = 0
	d = diagnoseIn(t, bodies, "")
	cs := d["causes"].([]any)
	if cs[0].(map[string]any)["cause"] != "messages_lost" || cs[0].(map[string]any)["plan_tool"] != "plan_offsets_reset" || cs[1].(map[string]any)["cause"] != "stopped" {
		t.Errorf("retention then stopped: %v", cs)
	}

	// The corridor's deadline and the closeness for a group that reads: the cause of retention_close, with the sentence in French.
	for code, vals := range map[string]map[string]any{
		"retention_deadline": {"topic": "a", "partition": 1, "at": t0.UnixMilli() + 3*3600*1000, "remaining_ms": 3 * 3600 * 1000},
		"retention_near":     {"topic": "a", "topics": 2, "age_ms": 20 * 3600 * 1000, "retention_ms": 24 * 3600 * 1000, "lag": 300},
	} {
		rv := map[string]any{"name": "retention", "proofs": proofs(map[string]any{"code": code, "values": vals, "text": "English of " + code})}
		for lang, say := range map[string]string{"": "English of " + code, "fr": map[string]string{"retention_deadline": "Au rythme actuel, la rétention rejoint la position du consumer group sur a partition 1 dans environ 3 h", "retention_near": "Le plus ancien message non lu sur a et 1 autre topic a 20 h 0 min, pour une rétention de 24 h 0 min"}[code]} {
			c := causeNamed(diagnoseIn(t, verdictBodies(rv, 100, 100, 100), lang), "retention_risk")
			if c == nil || c["plan_tool"] != "plan_offsets_reset" || !strings.Contains(c["evidence"].(string), say) {
				t.Errorf("%s (%q): %v", code, lang, c)
			}
		}
	}

	// What is no verdict stays: partitions without member.
	bodies = verdictBodies(healthy, 100, 100, 100)
	bodies["/clusters/c/groups/g"].(map[string]any)["positions"].([]any)[2].(map[string]any)["member"] = ""
	if d = diagnoseIn(t, bodies, ""); causeNamed(d, "partitions_without_member") == nil {
		t.Errorf("partitions without member: %v", d["causes"])
	}
	// A verdict with nothing wrong says so in its own words.
	d = diagnoseIn(t, verdictBodies(map[string]any{"name": "idle", "proofs": proofs(map[string]any{"code": "no_member_no_lag", "text": "No member and nothing to read."})}, 0, 0, 0), "")
	if c := causeNamed(d, "nothing_abnormal"); c == nil || !strings.Contains(c["evidence"].(string), "No member and nothing to read") {
		t.Errorf("idle: %v", d["causes"])
	}
}

// The verdict that the assistant gives is the one of the API, for a group of each verdict.
func TestTheVerdictOfTheAssistantIsThatOfTheAPI(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: verdicts\n    collect: {consumer_offsets: true}\n")
	b.collect(40) // ten minutes: the window of the stuck group has passed
	want := map[string]string{
		"archivage-sessions": "retention", "commandes-facturation": "stuck", "reporting-mensuel": "stopped", "signaux-fraude": "hot_partition",
		"notifications-push": "slow", "suivi-livraisons": "unsettled", "paiements-svc": "healthy", "referentiel-clients": "idle", "ancien-chargeur": "unknown",
	}
	for group, name := range want {
		var api struct {
			Summary struct {
				Verdict struct {
					Name   string
					Proofs []struct{ Code string }
				}
			}
		}
		b.apiGet("/clusters/prod/groups/"+group, &api)
		d := b.run("diagnose_group", `{"group":"`+group+`"}`)
		v, _ := d["verdict"].(map[string]any)
		if api.Summary.Verdict.Name != name || v["name"] != name || len(v["proofs"].([]any)) != len(api.Summary.Verdict.Proofs) {
			t.Errorf("%s: API %q, assistant %v, want %q", group, api.Summary.Verdict.Name, d["verdict"], name)
		}
		if len(d["causes"].([]any)) == 0 {
			t.Errorf("%s: no cause", group)
		}
	}
	// The first cause of a stopped group and of a stuck one is the verdict's.
	if c := b.run("diagnose_group", `{"group":"reporting-mensuel"}`)["causes"].([]any)[0].(map[string]any); c["cause"] != "stopped" {
		t.Errorf("stopped: %v", c)
	}
	if c := b.run("diagnose_group", `{"group":"commandes-facturation"}`)["causes"].([]any)[0].(map[string]any); c["cause"] != "stuck" {
		t.Errorf("stuck: %v", c)
	}
	if c := b.run("diagnose_group", `{"group":"signaux-fraude"}`)["causes"].([]any)[0].(map[string]any); c["cause"] != "one_partition_behind" {
		t.Errorf("hot partition: %v", c)
	}
}

// The diagnosis says of a consumer group what the API says of it: that it does not settle, with its proofs, how many
// messages the retention deleted, and an hour, not a length of time, after a "since" that would read as one.
func TestDiagnoseGroupSaysAnUnsettledGroupTheErasedMessagesAndTheHourSinceWhen(t *testing.T) {
	proof := func(code, text string, values map[string]any) map[string]any {
		return map[string]any{"code": code, "text": text, "values": values}
	}
	bodies := verdictBodies(map[string]any{"name": "unsettled", "proofs": proofs(
		proof("rebalancing_often", "The group does not settle: 60 rebalances in the last 60 min, the longest 48 s.", map[string]any{"count": 60, "longest_ms": 48000}),
		proof("member_lagging", "2 members have not converged for 12 min; 1 partitions have no reader.", map[string]any{"members": 2, "since": t0.Add(-12 * time.Minute).UnixMilli(), "unread": 1}),
	)}, 10)
	for lang, want := range map[string][]string{
		"fr": {"60 rééquilibrages sur la dernière heure, le plus long 48 s", "2 membres n’ont pas convergé depuis 12 min ; partitions sans lecteur : 1."},
		"en": {"60 rebalances in the last 60 min", "2 members have not converged for 12 min"},
	} {
		m := diagnoseIn(t, bodies, lang)
		for i, cause := range []string{"rebalancing", "member_lagging"} {
			if c := causeNamed(m, cause); c == nil || !strings.Contains(c["evidence"].(string), want[i]) {
				t.Errorf("%s %s: %v", lang, cause, m["causes"])
			}
		}
		if causeNamed(m, "nothing_abnormal") != nil || m["verdict"].(map[string]any)["name"] != "unsettled" {
			t.Errorf("%s: %v", lang, m)
		}
	}

	lost := verdictBodies(map[string]any{"name": "retention", "proofs": proofs(
		proof("retention_lost", "On a, the position stands before the start of the log: the retention deleted messages the group had not read.", map[string]any{"topics": 1, "topic": "a", "lag": 300}),
	)}, 10)
	summary := lost["/clusters/c/groups/g"].(map[string]any)["summary"].(map[string]any)
	for lang, want := range map[string]string{"fr": "758\u202f378 messages effacés avant d’être lus.", "en": "758378 messages deleted before they were read."} {
		summary["lost"] = 758378
		m := diagnoseIn(t, lost, lang)
		c := causeNamed(m, "messages_lost")
		p := m["verdict"].(map[string]any)["proofs"].([]any)[0].(map[string]any)
		if c == nil || !strings.HasSuffix(c["evidence"].(string), want) || p["text"] != c["evidence"] {
			t.Errorf("%s: %v %v", lang, c, p)
		}
		delete(summary, "lost") // not known: no number, not 0
		if c := causeNamed(diagnoseIn(t, lost, lang), "messages_lost"); c == nil || strings.Contains(c["evidence"].(string), "0 message") {
			t.Errorf("%s without the number: %v", lang, c)
		}
	}

	// Past the hour and a half, "depuis 10 h 04" reads as an hour of the day: the hour (the date too on another day) is said.
	for ago, want := range map[time.Duration]string{
		18 * time.Minute: " depuis 18 min",
		10 * time.Hour:   " depuis " + t0.Add(-10*time.Hour).UTC().Format("15:04"),
		50 * time.Hour:   " depuis le " + t0.Add(-50*time.Hour).UTC().Format("02/01 à 15:04"),
	} {
		p := apiProof{Code: "lag_growing", Values: map[string]any{"topic": "a", "since": float64(t0.Add(-ago).UnixMilli())}}
		if got := p.french(t0.UnixMilli()); got != "Le retard de a croît"+want+"." {
			t.Errorf("%s: %s", ago, got)
		}
	}
}

// The two halves of the sentence are parted as French parts them, with a space before the semicolon.
func TestTheStoppedGroupInFrench(t *testing.T) {
	p := apiProof{Code: "no_member", Values: map[string]any{"lag": 300.0, "last_advance": 1_000_000.0}}
	if got, want := p.french(4_600_000), "Aucun membre n’est connecté et 300 messages attendent ; son dernier avancement date d’il y a 60 min : rien ne lit, le retard ne peut que croître."; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
