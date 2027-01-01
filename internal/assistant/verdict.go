package assistant

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"koncierge/internal/diag"
)

// The verdict of a group, as the API gives it (summary.verdict of the page of the group): the diagnosis
// of a group begins with it, and its causes are what its proofs say, not what the figures say again.

type apiVerdict struct {
	Name   string     `json:"name"`
	Proofs []apiProof `json:"proofs"`
}

// apiProof is what decided a verdict: a code, its values and a sentence in English.
type apiProof struct {
	Code   string         `json:"code"`
	Values map[string]any `json:"values"`
	Text   string         `json:"text"`
	loc    *time.Location // of the hours of the French sentence; UTC when nil
}

// n reads a whole value of a proof (JSON gives numbers as float64), 0 when absent.
func (p apiProof) n(key string) int64 {
	f, _ := p.Values[key].(float64)
	return int64(f)
}

func (p apiProof) s(key string) string {
	s, _ := p.Values[key].(string)
	return s
}

func (p apiProof) has(key string) bool { _, ok := p.Values[key]; return ok }

func (p apiProof) f(key string) float64 {
	f, _ := p.Values[key].(float64)
	return f
}

// has tells whether a proof of this code decided or goes with the verdict; a nil verdict has none.
func (v *apiVerdict) has(code string) bool {
	return v != nil && slices.ContainsFunc(v.Proofs, func(p apiProof) bool { return p.Code == code })
}

// erased writes into the proof of the lost messages how many the retention deleted (summary.lost of the
// page of the group). Nil when the start of a log was not read: the number is then unknown, not said.
func (v *apiVerdict) erased(lost *int64) {
	if v == nil || lost == nil || *lost <= 0 {
		return
	}
	for i := range v.Proofs {
		if p := &v.Proofs[i]; p.Code == "retention_lost" {
			if p.Values == nil {
				p.Values = map[string]any{}
			}
			p.Values["lost"] = float64(*lost)
			p.Text += " " + erasedEN(*lost)
		}
	}
}

// atLeast says in the proof of the rebalances that their count is a minimum: the list the stream keeps was cut within the hour.
func (v *apiVerdict) atLeast(r *diag.RebalanceSummary) {
	if v == nil || r == nil || !r.AtLeast {
		return
	}
	for i := range v.Proofs {
		if p := &v.Proofs[i]; p.Code == "rebalancing_often" {
			if p.Values == nil {
				p.Values = map[string]any{}
			}
			p.Values["at_least"] = true
			p.Text = strings.Replace(p.Text, ": ", ": at least ", 1)
		}
	}
}

func erasedEN(n int64) string {
	if n == 1 {
		return "1 message deleted before it was read."
	}
	return fmt.Sprintf("%d messages deleted before they were read.", n)
}

func erasedFR(n int64) string {
	return frInt(n) + " " + frPlural(n, "message effacé avant d’être lu.", "messages effacés avant d’être lus.")
}

// sinceFR says since when, from a date in ms; empty without a date. A short length of time reads as one
// (" depuis 18 min"); from an hour and a half, "10 h 04" would read as a time of the day, so the hour is
// said, with its date on another day.
func (p apiProof) sinceFR(at, now int64) string {
	if at <= 0 || now <= at {
		return ""
	}
	if s := float64(now-at) / 1000; s < 5399.5 { // under the hours of durationDays
		return " depuis " + durationDays(s, "j")
	}
	loc := p.loc
	if loc == nil {
		loc = time.UTC
	}
	then := time.UnixMilli(at).In(loc)
	if then.Format(time.DateOnly) == time.UnixMilli(now).In(loc).Format(time.DateOnly) {
		return " depuis " + then.Format("15:04")
	}
	return " depuis le " + then.Format("02/01 à 15:04")
}

// french writes the sentence of a proof in French, now being the date the delays are counted to; the
// English one is the text of the API.
func (p apiProof) french(now int64) string {
	lag := frInt(p.n("lag"))
	switch p.Code {
	case "retention_lost":
		on := p.s("topic")
		if n := p.n("topics") - 1; n > 0 {
			on += fmt.Sprintf(" et %s %s", frInt(n), frPlural(n, "autre topic", "autres topics"))
		}
		text := fmt.Sprintf("Sur %s, la position est avant le début du log : la rétention a supprimé des messages que le consumer group n’avait pas lus.", on)
		if n := p.n("lost"); n > 0 {
			text += " " + erasedFR(n)
		}
		return text
	case "retention_close":
		return fmt.Sprintf("Le plus ancien message non lu sur %s (%s) sera purgé dans environ %s (rétention %s) : des messages seront perdus avant d’être lus.",
			p.s("topic"), durationDays(float64(p.n("age_ms"))/1000, "j"), durationDays(float64(p.n("remaining_ms"))/1000, "j"), durationDays(float64(p.n("retention_ms"))/1000, "j"))
	case "retention_deadline":
		return fmt.Sprintf("Au rythme actuel, la rétention rejoint la position du consumer group sur %s partition %s dans environ %s : des messages seront perdus avant d’être lus.",
			p.s("topic"), frInt(p.n("partition")), durationDays(float64(p.n("remaining_ms"))/1000, "j"))
	case "retention_near":
		on := p.s("topic")
		if n := p.n("topics") - 1; n > 0 {
			on += fmt.Sprintf(" et %s %s", frInt(n), frPlural(n, "autre topic", "autres topics"))
		}
		return fmt.Sprintf("Le plus ancien message non lu sur %s a %s, pour une rétention de %s : peu de marge avant que des messages soient perdus.",
			on, durationDays(float64(p.n("age_ms"))/1000, "j"), durationDays(float64(p.n("retention_ms"))/1000, "j"))
	case "frozen_partitions":
		unit := "partitions"
		if p.s("unit") == "topics" {
			unit = "topics"
		}
		return fmt.Sprintf("Aucune position n’avance%s sur %s %s sur %s, avec %s messages en attente.", p.sinceFR(p.n("since"), now), frInt(p.n("stalled")), unit, frInt(p.n("of")), lag)
	case "members_present":
		return fmt.Sprintf("Les %s membres sont présents et le consumer group n’est pas arrêté : un traitement bloqué, pas un arrêt.", frInt(p.n("members")))
	case "no_member":
		last := ""
		if at := p.n("last_advance"); at > 0 && now > at {
			last = " ; son dernier avancement date d’il y a " + durationDays(float64(now-at)/1000, "j")
		}
		return fmt.Sprintf("Aucun membre n’est connecté et %s messages attendent%s : rien ne lit, le retard ne peut que croître.", lag, last)
	case "manual_inactive":
		return fmt.Sprintf("Il affecte lui-même ses partitions (aucun membre dans Kafka) et ses commits n’avancent pas%s : %s messages attendent.", p.sinceFR(p.n("last_advance"), now), lag)
	case "hot_partition":
		return fmt.Sprintf("La partition %s de %s porte %s %% du retard (%s sur %s), sur %s partitions.", frInt(p.n("partition")), p.s("topic"), frInt(p.n("share")), lag, frInt(p.n("total")), frInt(p.n("partitions")))
	case "lag_growing":
		text := fmt.Sprintf("Le retard de %s croît%s", p.s("topic"), p.sinceFR(p.n("since"), now))
		switch {
		case p.has("read") && p.has("produced"):
			text += fmt.Sprintf(" : il lit %s msg/s pour %s produits", frDec(p.f("read")), frDec(p.f("produced")))
		case p.has("read"):
			text += fmt.Sprintf(" : il lit %s msg/s", frDec(p.f("read")))
		}
		return text + "."
	case "up_to_date":
		return "À jour : rien n’attend."
	case "catching_up":
		if p.has("eta_ms") {
			text := fmt.Sprintf("En rattrapage : %s messages attendent, environ %s au rythme où il lit par rapport à ce qui est produit", lag, durationDays(float64(p.n("eta_ms"))/1000, "j"))
			if p.has("read") && p.has("produced") {
				text += fmt.Sprintf(" (il lit %s msg/s pour %s produits)", frDec(p.f("read")), frDec(p.f("produced")))
			}
			return text + "."
		}
		return fmt.Sprintf("%s messages attendent, sans hausse continue du retard sur les derniers relevés.", lag)
	case "keeping_pace":
		text := fmt.Sprintf("Il suit la production : %s messages attendent, retard stable", lag)
		if p.has("read") && p.has("produced") {
			text += fmt.Sprintf(" (il lit %s msg/s pour %s produits, à 5 %% près)", frDec(p.f("read")), frDec(p.f("produced")))
		}
		return text + "."
	case "no_position":
		return "Des membres sont connectés et le consumer group n’a commité aucune position : il n’y a pas de retard à comparer."
	case "position_unread":
		return "Des membres sont connectés et le consumer group n’a commité aucune position sur un topic qui reçoit des messages, depuis plus que le délai de grâce : il n’y a pas de retard à comparer, et on ne peut pas dire s’il lit."
	case "no_member_no_lag":
		return "Aucun membre et rien à lire : le consumer group ne consomme pas, et rien ne l’attend."
	case "not_judged":
		return fmt.Sprintf("Il affecte lui-même ses partitions et %s messages attendent, mais ses commits ne sont pas jugés (pas encore, ou pas à cette date) : on ne peut pas dire s’il tourne.", lag)
	case "no_advance_seen":
		return fmt.Sprintf("%s messages attendent mais moins de deux avancées de sa position ont été vues : on ne peut pas encore dire s’il lit ou s’il est bloqué.", lag)
	case "indiscernible":
		return fmt.Sprintf("Sa position n’avance pas%s et %s messages attendent, mais Koncierge ne lit ici qu’une position toutes les 15 s, pas __consumer_offsets : arrêté, bloqué ou commitant rarement, on ne peut pas les distinguer.", p.sinceFR(p.n("last_advance"), now), lag)
	case "not_described":
		return fmt.Sprintf("%s messages attendent et le consumer group n’a pas pu être décrit : on ne peut pas dire si quelqu’un lit.", lag)
	case "positions_unknown":
		return "Les positions des consumer groups ne sont pas encore lues (ou inconnues à cette date) : rien ne peut être dit du retard."
	case "lag_unreadable":
		return fmt.Sprintf("Le broker n’a pas donné le retard du groupe (%s) : on ne peut pas dire si quelque chose attend.", p.s("cause"))
	case "lag_not_falling":
		return fmt.Sprintf("%s messages attendent et le retard croît alors que %s membres sont connectés : ensemble, ils acquittent moins que ce qui est produit. Un share group n’a pas de position par membre : on ne peut pas dire lequel est lent, ni si l’un est bloqué.", lag, frInt(p.n("members")))
	case "rebalancing":
		return fmt.Sprintf("Le consumer group se rééquilibre (%s) : ses membres ne tiennent aucune partition et aucune position n’avance alors que %s messages attendent ; on ne peut pas dire s’il lit avant la fin du rééquilibrage.", p.s("state"), lag)
	case "oldest_unread":
		on := p.s("topic")
		if n := p.n("topics") - 1; n > 0 {
			on += fmt.Sprintf(" et %s %s", frInt(n), frPlural(n, "autre topic", "autres topics"))
		}
		age := durationDays(float64(p.n("age_ms"))/1000, "j")
		if p.has("open") {
			age = "plus de " + age
		}
		text := fmt.Sprintf("Le plus ancien message non lu de %s a %s, %s messages en attente.", on, age, lag)
		rates := ""
		if p.has("read") && p.has("produced") {
			rates = fmt.Sprintf(" (il lit %s msg/s pour %s produits)", frDec(p.f("read")), frDec(p.f("produced")))
		}
		switch {
		case p.has("eta_ms"):
			text += fmt.Sprintf(" Le retard se résorbe, environ %s%s.", durationDays(float64(p.n("eta_ms"))/1000, "j"), rates)
		case p.has("steady"):
			text += " Le retard est stable" + rates + "."
		}
		return text
	case "rebalancing_often":
		n := p.n("count")
		least := ""
		if p.has("at_least") {
			least = "au moins "
		}
		return fmt.Sprintf("Le consumer group ne se stabilise pas : %s%s %s sur la dernière heure, le plus long %s.", least, frInt(n), frPlural(n, "rééquilibrage", "rééquilibrages"), durationDays(float64(p.n("longest_ms"))/1000, "j"))
	case "member_lagging":
		n := p.n("members")
		return fmt.Sprintf("%s %s pas convergé%s ; partitions sans lecteur : %s.", frInt(n), frPlural(n, "membre n’a", "membres n’ont"), p.sinceFR(p.n("since"), now), frInt(p.n("unread")))
	case "beyond_end":
		return fmt.Sprintf("%s partitions sont commitées au-delà de la fin du log : le retard affiche 0 et ne dit rien de la lecture ; le consumer group ne lira rien avant que le log atteigne ce point.", frInt(p.n("partitions")))
	}
	return p.Text
}

// causeOf is the cause that a proof is told as, with its remedy in both languages, its plan tool and
// its sheet. The names that the diagnosis had before the verdict keep them.
type causeOf struct {
	cause, remedy, remedyFR, plan, sheet string
}

var proofCauses = map[string]causeOf{
	"retention_lost": {"messages_lost",
		"Those messages are gone. To read what is left, a reset to earliest (the group stopped); then catch up faster than the retention.",
		"Ces messages sont perdus. Pour lire ce qui reste, remettre le consumer group au début du log (consumer group arrêté) ; puis rattraper le retard plus vite que la rétention.", "plan_offsets_reset", sheetLag},
	"retention_close": {"retention_risk",
		"Catch up quickly. If those messages are not needed, a reset to latest or to a date skips them (the group stopped).",
		"Rattraper vite le retard. Si ces messages sont inutiles, remettre le consumer group à la fin du log ou à une date les saute (consumer group arrêté).", "plan_offsets_reset", sheetLag},
	"retention_deadline": {"retention_risk",
		"Catch up quickly. If those messages are not needed, a reset to latest or to a date skips them (the group stopped).",
		"Rattraper vite le retard. Si ces messages sont inutiles, remettre le consumer group à la fin du log ou à une date les saute (consumer group arrêté).", "plan_offsets_reset", sheetLag},
	"retention_near": {"retention_risk",
		"Catch up quickly. If those messages are not needed, a reset to latest or to a date skips them (the group stopped).",
		"Rattraper vite le retard. Si ces messages sont inutiles, remettre le consumer group à la fin du log ou à une date les saute (consumer group arrêté).", "plan_offsets_reset", sheetLag},
	"frozen_partitions": {"stuck",
		"Find the member that holds the frozen partitions (their assignment is on the page of the group), read its logs and a thread dump, look at the message at its position for a poison message, then restart that member. Do not reset the positions first: it skips messages.",
		"Trouver le membre qui tient les partitions figées (leur affectation est sur la page du consumer group), lire ses journaux et un thread dump, regarder le message à sa position (un message empoisonné), puis redémarrer ce membre. Ne pas remettre les positions à zéro d’abord : cela saute des messages.", "", sheetLag},
	"no_member": {"stopped",
		"Start the consumers again. If the messages waiting are not needed, a reset to latest (or to a date) skips them; the group must stay stopped while it runs.",
		"Relancer les consommateurs. Si les messages en attente sont inutiles, remettre le consumer group à la fin du log (ou à une date) les saute ; le consumer group doit rester arrêté pendant l’opération.", "plan_offsets_reset", sheetLag},
	"manual_inactive": {"stopped_manual",
		"Check the application that runs it (it is not visible to Kafka). If the messages waiting are not needed, a reset skips them, but only once the application is stopped: it would write its positions again.",
		"Vérifier l’application qui le fait tourner (Kafka ne la voit pas). Si les messages en attente sont inutiles, une remise à zéro les saute, mais seulement une fois l’application arrêtée : elle réécrirait ses positions.", "plan_offsets_reset", sheetLag},
	"hot_partition": {"one_partition_behind",
		"A slow consumer or a key that weighs more than the others: look at the member that reads it, and at the spread of the keys.",
		"Un consommateur lent ou une clé plus lourde que les autres : regarder le membre qui la lit, et la répartition des clés.", "", sheetLag},
	"lag_growing": {"slower_than_producers", "", "", "", sheetLag}, // the remedy counts the partitions of the topic
	"rebalancing_often": {"rebalancing",
		"Look for consumers that restart or leave (crashes, deployments, processing longer than max.poll.interval.ms).",
		"Chercher les consommateurs qui redémarrent ou qui partent (plantages, déploiements, traitement plus long que max.poll.interval.ms).", "", sheetGroups},
	"member_lagging": {"member_lagging",
		"Look at the members that lag behind the group (group_detail names them): a poll loop that is blocked or partitions that are not revoked; then restart those members.",
		"Regarder les membres en retard sur le consumer group (group_detail les nomme) : une boucle de poll bloquée ou des partitions qui ne sont pas rendues ; puis redémarrer ces membres.", "", sheetGroups},
	"not_judged": {"manual_not_judged", "Ask again in a minute.", "Interroger à nouveau dans une minute.", "", sheetLag},
	"no_advance_seen": {"not_judged_yet",
		"Ask again in a minute: two advances of its position must be seen to tell whether it reads.",
		"Interroger à nouveau dans une minute : il faut voir deux avancées de sa position pour dire s’il lit.", "", sheetLag},
	"indiscernible": {"stopped_or_stuck",
		"Check the application that runs it (Kafka does not see it). To tell stopped from stuck, Koncierge must read __consumer_offsets (collect.consumer_offsets).",
		"Vérifier l’application qui le fait tourner (Kafka ne la voit pas). Pour distinguer arrêté de bloqué, Koncierge doit lire __consumer_offsets (collect.consumer_offsets).", "", sheetLag},
	"not_described": {"group_not_described",
		"Ask again after the next capture; if it stays so, the description of the group fails: look at the errors of the collection.",
		"Interroger à nouveau après la prochaine capture ; si cela dure, la description du consumer group échoue : regarder les erreurs de la collecte.", "", sheetLag},
	"positions_unknown": {"positions_unknown", "Ask again in a minute: the positions are not read yet.", "Interroger à nouveau dans une minute : les positions ne sont pas encore lues.", "", sheetLag},
	"lag_unreadable": {"lag_unreadable",
		"The cause is in the evidence (a right missing on the group, a broker that does not answer the request): Koncierge shows no lag for this share group until the broker gives it.",
		"La cause est dans la preuve (un droit manquant sur le groupe, un broker qui ne répond pas à la requête) : Koncierge n’affiche aucun retard pour ce share group tant que le broker ne le donne pas.", "", sheetGroups},
	"lag_not_falling": {"share_lag_not_falling",
		"The group acknowledges less than what is produced: add members, or look at the application. Koncierge has no position per member of a share group, so it cannot tell a slow member from a stuck one: check the members' own logs and what they acknowledge.",
		"Le groupe acquitte moins que ce qui est produit : ajouter des membres, ou regarder l’application. Koncierge n’a pas de position par membre pour un share group, il ne peut pas distinguer un membre lent d’un membre bloqué : voir les journaux des membres et ce qu’ils acquittent.", "", sheetGroups},
	"beyond_end": {"position_beyond_end",
		"A commit above the end of the log: a reset to a wrong offset, or a tool that writes offsets. Check the positions of the group; once its consumers are stopped, a reset to a valid offset puts them right.",
		"Un commit au-delà de la fin du log : une remise à zéro vers un mauvais offset, ou un outil qui écrit des offsets. Vérifier les positions du consumer group ; une fois ses consommateurs arrêtés, une remise à zéro vers un offset valide les remet d’aplomb.", "plan_offsets_reset", sheetLag},
}

// notJudgedAtDate is the remedy of a manual group not judged in a view at a date.
const (
	notJudgedAtDate   = "Ask for the group now (without a date) to see whether it runs; at this date its lag is all there is to say."
	notJudgedAtDateFR = "Interroger le consumer group maintenant (sans date) pour savoir s’il tourne ; à cette date, seul son retard est connu."
)

// sentence is the sentence of a proof in the language of the call.
func (x *exec) sentence(p apiProof, now int64) string {
	if x.env.Lang == "fr" {
		p.loc = x.env.Loc
		return p.french(now)
	}
	return p.Text
}

// out is the verdict as the answer of the diagnosis gives it: its name and its proofs, each with its
// code, its values and its sentence in the language of the call.
func (v *apiVerdict) out(x *exec, now int64) map[string]any {
	proofs := make([]map[string]any, 0, len(v.Proofs))
	for _, p := range v.Proofs {
		m := map[string]any{"code": p.Code, "text": x.sentence(p, now)}
		if len(p.Values) > 0 {
			m["values"] = p.Values
		}
		proofs = append(proofs, m)
	}
	return map[string]any{"name": v.Name, "proofs": proofs}
}

// findings tells the proofs of a verdict as causes, the decisive first, in the order of the proofs. The
// members of a stuck group are told with its frozen partitions. slow words the remedy of a slow group; readBy names
// the member that reads a partition ("" when none does); told are the causes that the figures told already, not told
// twice. A proof that is no problem (up to date, idle) is no cause, and one that this version does not know is left
// to the verdict.
func (v *apiVerdict) findings(x *exec, now int64, atDate bool, readBy func(topic string, partition int64) string, slow memberAdvice, told map[string]bool) []finding {
	var out []finding
	seen := maps.Clone(told)
	if seen == nil {
		seen = map[string]bool{}
	}
	for _, p := range v.Proofs {
		c, ok := proofCauses[p.Code]
		if !ok || seen[c.cause] {
			continue
		}
		seen[c.cause] = true
		evidence, remedy := p.Text, c.remedy
		p.loc = x.env.Loc
		fr := x.env.Lang == "fr"
		if fr {
			evidence, remedy = p.french(now), c.remedyFR
		}
		switch p.Code {
		case "frozen_partitions":
			for _, q := range v.Proofs {
				if q.Code == "members_present" {
					evidence += " " + x.sentence(q, now)
				}
			}
		case "hot_partition":
			if who := readBy(p.s("topic"), p.n("partition")); who != "" {
				evidence = strings.TrimSuffix(evidence, ".")
				if fr {
					evidence += ", lue par " + who + "."
				} else {
					evidence += ", read by " + who + "."
				}
			}
		case "lag_growing":
			remedy = slow.remedy(fr)
		case "not_judged":
			if atDate {
				remedy = notJudgedAtDate
				if fr {
					remedy = notJudgedAtDateFR
				}
			}
		}
		out = append(out, finding{c.cause, evidence, remedy, c.plan, c.sheet})
	}
	return out
}

// quiet is what the proofs of a verdict that has no cause say, as the evidence of "nothing abnormal":
// those of a group that is up to date, catching up or idle. Empty when there is none.
func (v *apiVerdict) quiet(x *exec, now int64) string {
	var s []string
	for _, p := range v.Proofs {
		if _, ok := proofCauses[p.Code]; !ok {
			s = append(s, x.sentence(p, now))
		}
	}
	return strings.Join(s, " ")
}
