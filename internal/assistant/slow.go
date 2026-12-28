package assistant

import (
	"fmt"
	"math"
	"slices"
)

// memberAdvice is what the page of a topic advises for a group that reads late (diag.TopicAdvice). The assistant makes no
// rule of its own on the members: adding some is said only when the screens say it.
type memberAdvice struct {
	Code    string   `json:"code"`
	Group   string   `json:"group"`
	Host    string   `json:"host"`
	Share   *float64 `json:"share"`
	Members int      `json:"members"`
	Need    int      `json:"need"`
	Capped  bool     `json:"capped"`
	By      string   `json:"by"`
	Cap     int      `json:"cap"`
}

// adviceOfMembers gives that of the group; the zero value when nothing is said of its members.
func adviceOfMembers(all []memberAdvice, group string) memberAdvice {
	i := slices.IndexFunc(all, func(a memberAdvice) bool {
		return a.Group == group && (a.Code == "add_members" || a.Code == "look_machine")
	})
	if i < 0 {
		return memberAdvice{}
	}
	return all[i]
}

// remedy says what to do about a group that reads slower than what is written.
func (a memberAdvice) remedy(fr bool) string {
	say := func(en, inFrench string) string {
		if fr {
			return inFrench
		}
		return en
	}
	switch a.Code {
	case "look_machine":
		if a.Share == nil {
			return fmt.Sprintf(say("Look at machine %s: nothing comes to it, but some lag remains there.",
				"Regarder la machine %s : rien ne lui arrive, mais du retard lui reste."), a.Host)
		}
		return fmt.Sprintf(say("Look at machine %s: it reads %d %% of what comes to it.",
			"Regarder la machine %s : elle lit %d %% de ce qui lui arrive."), a.Host, int(math.Round(*a.Share*100)))
	case "add_members":
		switch {
		case a.Need <= a.Members && a.By == "widest_topic":
			return fmt.Sprintf(say("Speed up the processing: it already has as many members as its widest topic has partitions (%d), the most that the range assignor lets work, so more of them would not be enough.",
				"Accélérer le traitement : il a déjà autant de membres que son topic le plus large a de partitions (%d), le plus que l’assignor range fait travailler, en ajouter ne suffira pas."), a.Cap)
		case a.Need <= a.Members:
			return say("Speed up the processing: it already has a member per partition, so more of them would not be enough.",
				"Accélérer le traitement : il a déjà un membre par partition, en ajouter ne suffira pas.")
		case a.Capped && a.By == "widest_topic":
			return fmt.Sprintf(say("Speed up the processing, or add consumers: %d instead of %d, the most that its widest topic allows (%d partitions, the range assignor cuts each topic on its own), and that will not be enough.",
				"Accélérer le traitement, ou ajouter des consommateurs : %d au lieu de %d, le plus que permet son topic le plus large (%d partitions, l’assignor range découpe chaque topic à part), et cela ne suffira pas."), a.Need, a.Members, a.Cap)
		case a.Capped:
			return fmt.Sprintf(say("Speed up the processing, or add consumers: %d instead of %d, the most that its partitions allow, and that will not be enough.",
				"Accélérer le traitement, ou ajouter des consommateurs : %d au lieu de %d, le plus que ses partitions permettent, et cela ne suffira pas."), a.Need, a.Members)
		}
		return fmt.Sprintf(say("Speed up the processing, or add consumers: %d instead of %d.",
			"Accélérer le traitement, ou ajouter des consommateurs : %d au lieu de %d."), a.Need, a.Members)
	}
	return say("Speed up the processing, or look at the members of the consumer group: nothing establishes that adding some would help.",
		"Accélérer le traitement, ou regarder les membres du consumer group : rien n’établit qu’en ajouter aiderait.")
}
