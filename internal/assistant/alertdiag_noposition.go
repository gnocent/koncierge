package assistant

import (
	"fmt"
	"strings"
	"time"

	"koncierge/internal/diag"
)

// topicsOf are the topics that an item of a problem group_no_position says the group has no position on.
func topicsOf(it diag.Item) []string {
	if it.Topics == nil {
		return nil
	}
	return *it.Topics
}

// noPositionHeadline is the first words of the diagnosis of a problem group_no_position: the group has members
// assigned a topic that is written to and has committed nothing on it. With the one group and its topics, the
// topics are named; with several groups, only how many.
func noPositionHeadline(iss diag.Issue, fr bool) string {
	var topics []string
	if iss.Total == 1 && len(iss.Items) == 1 {
		topics = topicsOf(iss.Items[0])
	}
	if fr {
		switch {
		case len(topics) == 1:
			return fmt.Sprintf("Le consumer group %s a des membres affectés au topic %s, qui reçoit des messages, et n’a commité aucune position dessus.", iss.Items[0].Name, topics[0])
		case len(topics) > 1:
			return fmt.Sprintf("Le consumer group %s a des membres affectés à %s topics qui reçoivent des messages, et n’a commité aucune position sur ces topics.", iss.Items[0].Name, frInt(len(topics)))
		case iss.Total == 1 && len(iss.Items) == 1:
			return fmt.Sprintf("Le consumer group %s a des membres affectés à un topic qui reçoit des messages, et n’a commité aucune position dessus.", iss.Items[0].Name)
		}
		return fmt.Sprintf("%s consumer groups ont des membres affectés à un topic qui reçoit des messages, et n’ont commité aucune position dessus.", frInt(iss.Total))
	}
	switch {
	case len(topics) == 1:
		return fmt.Sprintf("Group %s has members assigned topic %s, which is written to, and no committed position on it.", iss.Items[0].Name, topics[0])
	case len(topics) > 1:
		return fmt.Sprintf("Group %s has members assigned %d topics that are written to, and no committed position on them.", iss.Items[0].Name, len(topics))
	case iss.Total == 1 && len(iss.Items) == 1:
		return fmt.Sprintf("Group %s has members assigned a topic that is written to, and no committed position on it.", iss.Items[0].Name)
	}
	return fmt.Sprintf("%d groups have members assigned a topic that is written to, and no committed position on it.", iss.Total)
}

// noPositionAction says what to do about a problem group_no_position, and its limit: a consumer that never commits
// by choice is told too.
func noPositionAction(iss diag.Issue, fr bool) string {
	one := iss.Total == 1
	if fr {
		who := "du consumer group"
		if !one {
			who = "de chaque consumer group"
		}
		return "Redémarrez les consommateurs " + who + " : un client qui redémarre redemande le topic au broker. Un consommateur qui ne commite jamais par choix est signalé aussi."
	}
	who := "of the group"
	if !one {
		who = "of each group"
	}
	return "Restart the consumers " + who + ": a client that starts again asks the broker for the topic afresh. A consumer that never commits by choice is reported too."
}

// noPositionFacts are the figures of a problem group_no_position: the group, the topics it has no position on and since
// when. The group is not asked of the diagnostic tool: it has no lag to explain, and the problem says what is known.
func (d *diagnosing) noPositionFacts(iss diag.Issue, now time.Time) {
	home := "/c/" + esc(d.cluster)
	if len(iss.Items) == 0 {
		return
	}
	worst := iss.Items[0]
	if iss.Total > 1 {
		d.fact("Groups", d.objectNames(iss, 3, false), "")
	}
	d.fact("Group", worst.Name, home+"/g/"+esc(worst.Name))
	if topics := topicsOf(worst); len(topics) > 0 {
		list := strings.Join(topics[:min(len(topics), 3)], ", ")
		if more := len(topics) - 3; more > 0 {
			list += d.say(fmt.Sprintf(" and %d more", more), fmt.Sprintf(" et %s %s", frInt(more), frPlural(more, "autre", "autres")))
		}
		d.fact("Topics without position", list, home+"/t/"+esc(topics[0]))
	}
	since := iss.Since
	if since == 0 {
		since = worst.Since
	}
	if since > 0 {
		at := time.UnixMilli(since).UTC()
		value := at.Format("2006-01-02 15:04 MST")
		if ago := max(now.Sub(at), 0); ago > 0 {
			value += d.say(" ("+duration(ago.Seconds())+" ago)", " (il y a "+durationDays(ago.Seconds(), "j")+")")
		}
		d.fact("Since", value, "")
	}
	d.link("Group", home+"/g/"+esc(worst.Name))
}
