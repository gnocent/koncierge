package fake

import (
	"time"
)

// A scenario of fifteen days of a Connect cluster that is not left alone: the connectors of Demo fail on Monday
// mornings, are restarted by people through Koncierge or by nobody, are paused, resumed, stopped, moved from a worker to
// another, configured through Connect itself, created and deleted, and one change is made while the audit trail cannot
// be read. It is played by the seed of the end-to-end tests (web/e2e/seed), reading the cluster as the server does and
// writing the history with the very code the server runs; it ends in the state that Demo gives, so that the server that
// starts afterwards finds no difference.

// Gesture is an action of Koncierge that the audit trail holds: the person, the action (connector.restart, task.restart,
// connector.pause...), and its target without the identifier of the cluster. A gesture that Connect refused is Failed.
type Gesture struct {
	Actor, Action, Target string
	Failed                bool
}

// Step is what happens at one date: a change at Connect, the gesture of Koncierge that is behind it, if any.
type Step struct {
	At time.Time
	Do func(c *Connect)
	// Gesture is written in the audit trail a few seconds after At, as Koncierge writes it when the action ends.
	Gesture *Gesture
	// NoAudit: the audit trail cannot be read at the reading that sees this step.
	NoAudit bool
	// Outage: Connect does not answer for that long after this step, and answers again at the end of it.
	Outage time.Duration
}

// Legacy is an event that an earlier version wrote, before the history of Connect was kept whole: a connector that failed or
// ran again, with the start of its trace and nothing else.
type Legacy struct {
	At        time.Time
	Connector string
	Failed    bool
}

// ScenarioStart is how far before its end the scenario starts: the date of the first reading of the Connect cluster.
const ScenarioStart = 15 * 24 * time.Hour

// Scenario gives the steps of the scenario that ends at end, in date order, and the events of the older versions that
// stand before it. The steps that would stand in the future of end are left out.
func Scenario(end time.Time) (steps []Step, legacy []Legacy) {
	end = end.UTC().Truncate(time.Minute)
	day := end.Truncate(24 * time.Hour)
	at := func(back int, hour, min int) time.Time {
		return day.AddDate(0, 0, -back).Add(time.Duration(hour)*time.Hour + time.Duration(min)*time.Minute)
	}
	start := end.Add(-ScenarioStart)
	add := func(s Step) {
		if s.At.After(start.Add(time.Hour)) && s.At.Before(end.Add(-time.Hour)) {
			steps = append(steps, s)
		}
	}
	g := func(actor, action, target string) *Gesture {
		return &Gesture{Actor: actor, Action: action, Target: target}
	}
	const (
		orders, wh, clicks, audit = "orders-source", SinkConnector, "clickstream-archive", "audit-sink"
	)
	fail := func(c *Connect) { c.FailTask(audit, 1, FailedTrace) }
	heal := func(c *Connect) { c.Heal(audit) }

	// The Mondays: the sink fails at 08:10, the same cause each time.
	mondays := 0
	for back := 0; back < 15 && mondays < 2; back++ {
		if day.AddDate(0, 0, -back).Weekday() != time.Monday || !at(back, 9, 30).Before(end.Add(-2*time.Hour)) {
			continue
		}
		if mondays++; mondays == 1 {
			// The last Monday: restarted by anne, which holds six minutes, fails again, restarted by bob with its tasks.
			add(Step{At: at(back, 8, 10), Do: fail})
			add(Step{At: at(back, 8, 38), Do: heal, Gesture: g("anne", "task.restart", "main/"+audit+"/1")})
			add(Step{At: at(back, 8, 44), Do: fail})
			add(Step{At: at(back, 9, 20), Do: heal, Gesture: g("bob", "connector.restart", "main/"+audit)})
		} else {
			// The Monday before: it runs again by itself, on another worker.
			add(Step{At: at(back, 8, 12), Do: fail})
			add(Step{At: at(back, 10, 5), Do: func(c *Connect) { heal(c); c.SetWorker(audit, 1, "connect-1:8083") }})
		}
	}
	// A configuration changed through Connect itself: a setting added, a password put where a reference stood.
	original, _ := Demo().Config(wh)
	add(Step{At: at(9, 15, 20), Do: func(c *Connect) {
		cfg, _ := c.Config(wh)
		cfg["batch.size"], cfg["max.in.flight.requests"], cfg["connection.password"] = "5000", "5", "typed-in-the-clear-by-someone"
		c.SetConfig(wh, cfg)
	}})
	// A worker that leaves: the tasks of the source start on the other.
	add(Step{At: at(8, 3, 12), Do: func(c *Connect) { c.SetWorker(orders, 0, "connect-2:8083"); c.SetWorker(orders, 1, "connect-2:8083") }})
	// A pause and a resume, by two people.
	add(Step{At: at(7, 11, 0), Do: func(c *Connect) { pause(c, orders) }, Gesture: g("anne", "connector.pause", "main/"+orders)})
	add(Step{At: at(7, 11, 30), Do: func(c *Connect) { resume(c, orders) }, Gesture: g("bob", "connector.resume", "main/"+orders)})
	// A connector made by Koncierge, and taken away by Koncierge.
	add(Step{At: at(6, 10, 0), Do: func(c *Connect) {
		c.Add(Spec{Name: "tmp-export", Type: "sink", Topics: []string{"payments"}, Config: map[string]string{"connector.class": "io.confluent.connect.jdbc.JdbcSinkConnector", "topics": "payments", "tasks.max": "1"}})
	}, Gesture: g("anne", "connector.create", "main/tmp-export")})
	add(Step{At: at(5, 17, 0), Do: func(c *Connect) { c.Remove("tmp-export") }, Gesture: g("bob", "connector.delete", "main/tmp-export")})
	// Stopped through Connect, then paused again by carl.
	add(Step{At: at(5, 10, 0), Do: func(c *Connect) { c.SetState(clicks, "STOPPED"); c.SetTaskState(clicks, 0, "STOPPED") }})
	add(Step{At: at(4, 9, 0), Do: func(c *Connect) { pause(c, clicks) }, Gesture: g("carl", "connector.pause", "main/"+clicks)})
	// A restart that the readings catch in the middle: RESTARTING, then running.
	add(Step{At: at(3, 14, 0), Do: func(c *Connect) { c.SetState(wh, "RESTARTING") }, Gesture: g("anne", "connector.restart", "main/"+wh)})
	add(Step{At: at(3, 14, 1), Do: func(c *Connect) { c.SetState(wh, "RUNNING") }})
	// A gesture that Connect refused: it is in the audit trail, and it changed nothing.
	add(Step{At: at(2, 10, 0), Gesture: &Gesture{Actor: "bob", Action: "connector.restart", Target: "main/" + orders, Failed: true}})
	// The configuration put back as it was, by anne.
	add(Step{At: at(1, 9, 0), Do: func(c *Connect) { c.SetConfig(wh, original) }, Gesture: g("anne", "connector.config", "main/"+wh)})
	// A change made while the audit trail cannot be read.
	add(Step{At: at(1, 16, 0), Do: func(c *Connect) { c.SetWorker(orders, 1, "connect-1:8083") }, NoAudit: true})
	add(Step{At: at(1, 18, 0), Do: func(c *Connect) { c.SetWorker(orders, 0, "connect-1:8083"); c.SetWorker(orders, 1, "connect-2:8083") }})
	// Connect that does not answer for four minutes.
	add(Step{At: at(1, 21, 30), Outage: 4 * time.Minute})
	// The end: the task of audit-sink that fails, whose cause stays (Demo).
	steps = append(steps, Step{At: end.Add(-3 * time.Hour), Do: func(c *Connect) { fail(c); c.Poison(audit, 1, PoisonDelay) }})
	sortSteps(steps)
	// Before the first reading: what the earlier version wrote.
	legacy = []Legacy{
		{At: start.Add(-10*24*time.Hour + 9*time.Hour), Connector: audit, Failed: true},
		{At: start.Add(-9*24*time.Hour + 9*time.Hour), Connector: audit},
	}
	return steps, legacy
}

// Initial gives the Connect cluster at the start of the scenario: Demo, with its sink mended.
func Initial() *Connect {
	c := Demo()
	c.Heal("audit-sink")
	return c
}

func pause(c *Connect, name string) {
	c.SetState(name, Paused)
	_, tasks, _ := c.State(name)
	for i := range tasks {
		c.SetTaskState(name, i, Paused)
	}
}

func resume(c *Connect, name string) {
	c.SetState(name, Running)
	_, tasks, _ := c.State(name)
	for i := range tasks {
		c.SetTaskState(name, i, Running)
	}
}

func sortSteps(s []Step) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j].At.Before(s[j-1].At); j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
