package assistant

import (
	"fmt"
	"net/url"
	"strconv"
)

// versionTools reads what the climb of a version and a restart ask: the versions of the brokers over a period, whether a unit can be
// restarted now, and the leaders that a demotion still has to take off the brokers set aside. Reading only: nothing is written to the cluster.
func versionTools() []*Tool {
	return []*Tool{{
		Name: "versions",
		Description: "The version that each broker ran over a period, from the base and the journal (nothing is read from the cluster): per broker the stretches (line, patch when the agent gives it, and where it was read from: agent, protocol or guess), " +
			"the stops (from its leaving to its return; with `early` the leaving is not read and `from` is only the earliest date of the stop, never its date), the machines with their rack and whether a machine runs mixed versions, `lost` for a broker that the map no longer lists (its last version is not one it runs). A version never read is unknown, never a guess. " +
			"`partial` says that the recall is bounded and some broker has no version read at the start (what it ran before, and a stop begun earlier, are unknown). `upgrade` says that a version_upgrade was in progress at the end of the period (the mix is expected). " +
			"`mixed_since` dates the mix of versions by the rule of the alert (`mixed_at_least`: no moment without it is known, so it is the first date read); `read_at` is the date of the capture that the answer rests on and `stale` says that it is older than five minutes. " +
			"`climb` (absent without a mix, a declared upgrade or metadata to finalise) gives the version left and the one gone to, the brokers done, left, off the plan and unread, and, for the present alone, the order proposed, the rhythm, the end when it can be told and the next unit with what restart_ready says of it. " +
			"`finalized` is the finalised line, `opens` and `back` what finalising on `finalized.can` opens and whether it can go back (absent: the documentation does not say), `nexts` the lines of Kafka reachable in one step (`nexts_why` when none is listed). " +
			"Answers \"which version does each broker run\", \"is the climb under way\", \"when did broker 3 come back on 4.0\". Reading only.",
		Params: object(nil, map[string]any{
			"cluster": argCluster,
			"from":    prop("string", "Period start: RFC 3339 with its offset or a duration before now such as -168h; the whole journal when left out."),
			"to":      prop("string", "Period end, same forms; now when left out."),
		}),
		run: versionsRead,
	}, {
		Name: "restart_ready",
		Description: "Can this broker, machine or rack be stopped now? Answers from the last capture alone, never from the cluster, with one verdict: unknown (no recent reading, or something unread), no (a partition would have no replica or fall under its minimum even once everything is back, " +
			"or the quorum would be lost), wait (a partition would fall under its minimum or offline because a replica has yet to come back, a replica of the unit is out of sync, another unit is down), yes_but (writes with acks=all would be refused on the topics counted, or partitions, at_mercy, have or would be left with a single replica in sync: the unit is then neither ready nor safe; or quorum_unplaced: dedicated controllers run nobody knows where, or the quorum is not read, say to check that none is on this machine or rack) and yes. " +
			"The counts (offline, under_min, acks_all_refused, already) and the leaders (leaders_stuck: those of them nobody can take over), group coordinators and transactions that the unit holds are given: those are said, never blocking. Give exactly one of broker, machine and rack. wider also judges the machine and the rack that hold the unit, others lists the brokers outside it that share its partitions, topics the topics it holds. Koncierge gives no order and writes nothing.",
		Params: object(nil, map[string]any{
			"cluster": argCluster,
			"broker":  prop("integer", "A broker id."),
			"machine": prop("string", "A machine (host), as list_brokers gives it."),
			"rack":    prop("string", "A rack."),
			"wider":   prop("boolean", "Also judge the machine and the rack that hold the whole unit."),
			"others":  prop("boolean", "Also list the brokers outside the unit that hold a copy of its partitions."),
			"topics":  prop("boolean", "Also list the topics that the unit holds."),
		}),
		run: restartReadyRead,
	}, {
		Name: "leadership_away",
		Description: "The demotions of leaders (placement.leaders with away) that are still open at the last capture: for each, its job, its state (running, paused, cancelled, done with refusals), the brokers set aside, how many leaders the job still holds, how many leaders the brokers set aside lead in all (away_leaders) and how many of them the job does not hold (left: partitions left, or created since); when the capture is old or the journal unreadable, the answer says unknown and gives no count, which is not 0, " +
			"and the partitions left undone. Do not restart a broker set aside while it still holds leaders. Reading only; to demote, or to give a demotion back, see plan_demote and plan_demote_back.",
		Params: object(nil, map[string]any{"cluster": argCluster}),
		run:    leadershipAwayRead,
	}}
}

func versionsRead(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	for _, name := range []string{"from", "to"} {
		at, err := x.when(a, name)
		if err != nil {
			return nil, err
		}
		if at > 0 {
			q.Set(name, strconv.FormatInt(at, 10))
		}
	}
	var out map[string]any
	if err := x.get("/clusters/"+esc(id)+"/versions", q, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func restartReadyRead(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if n, ok := a.num("broker"); ok {
		q.Set("broker", strconv.Itoa(int(n)))
	}
	for _, name := range []string{"machine", "rack"} {
		if v := a.str(name); v != "" {
			q.Set(name, v)
		}
	}
	if len(q) != 1 {
		return nil, fmt.Errorf("give exactly one of broker, machine and rack")
	}
	for _, name := range []string{"wider", "others", "topics"} {
		if a.flag(name) {
			q.Set(name, "true")
		}
	}
	var out map[string]any
	if err := x.get("/clusters/"+esc(id)+"/restart-ready", q, &out); err != nil {
		return nil, err
	}
	return fitLists(out), nil
}

func leadershipAwayRead(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := x.get("/clusters/"+esc(id)+"/leadership-away", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}
