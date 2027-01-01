package assistant

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/diag"
)

// moreHeadline words the problems that the headlines of the alerts had left to the name of their kind
// ("brokers versions mixed"); empty for any other kind.
func moreHeadline(iss diag.Issue, fr bool) string {
	say := func(en, f string) string {
		if fr {
			return f
		}
		return en
	}
	num := func(n int) string {
		if fr {
			return frInt(n)
		}
		return fmt.Sprint(n)
	}
	n, p := iss.Total, iss.Counts.Partitions
	one := n == 1 && len(iss.Items) == 1
	x := ""
	if len(iss.Items) > 0 {
		x = iss.Items[0].Name
	}
	switch iss.Kind {
	case diag.KindBrokersVersionsMixed:
		return say(fmt.Sprintf("The %d brokers do not all run the same version.", n), fmt.Sprintf("Les %s brokers ne tournent pas tous dans la même version.", num(n)))
	case diag.KindControllersActive:
		return say(fmt.Sprintf("%d controllers active at once, instead of one.", n), fmt.Sprintf("%s contrôleurs actifs en même temps, au lieu d’un seul.", num(n)))
	case diag.KindEagerRebalances:
		if one {
			return say("Consumer group "+x+" rebalances often, and its assignor stops every member at each rebalance.",
				"Le consumer group "+x+" se rééquilibre souvent, et son assignor arrête tous les membres à chaque rééquilibrage.")
		}
		return say(fmt.Sprintf("%d consumer groups rebalance often, and their assignor stops every member at each rebalance.", n),
			fmt.Sprintf("%s consumer groups se rééquilibrent souvent, et leur assignor arrête tous les membres à chaque rééquilibrage.", num(n)))
	case diag.KindFutureTimestamp:
		where := fmt.Sprintf("%s topics", num(n))
		if one {
			where = "topic " + x
		}
		if p == 1 {
			return say("1 partition holds a message dated in the future ("+where+").", "1 partition contient un message daté dans le futur ("+where+").")
		}
		return say(fmt.Sprintf("%d partitions hold a message dated in the future (%s).", p, where),
			fmt.Sprintf("%s partitions contiennent un message daté dans le futur (%s).", num(p), where))
	case diag.KindGroupCoordinatorLost:
		if one {
			return say("Consumer group "+x+" has no reachable coordinator.", "Le consumer group "+x+" n’a plus de coordinateur joignable.")
		}
		return say(fmt.Sprintf("%d consumer groups have no reachable coordinator.", n), fmt.Sprintf("%s consumer groups n’ont plus de coordinateur joignable.", num(n)))
	case diag.KindGroupEmptied:
		if one {
			return say("Consumer group "+x+" was emptied of its members.", "Le consumer group "+x+" s’est vidé de ses membres.")
		}
		return say(fmt.Sprintf("%d consumer groups were emptied of their members.", n), fmt.Sprintf("%s consumer groups se sont vidés de leurs membres.", num(n)))
	case diag.KindLeadershipAway:
		switch {
		case iss.Subject == "unknown":
			return say("Leaders still held by brokers set aside: count unknown.", "Leaders encore tenus par des brokers mis de côté : compte inconnu.")
		case p == 1:
			return say("1 leader is still held by a broker set aside.", "1 leader est encore tenu par un broker mis de côté.")
		}
		return say(fmt.Sprintf("%d leaders are still held by brokers set aside.", p), fmt.Sprintf("%s leaders sont encore tenus par des brokers mis de côté.", num(p)))
	case diag.KindLeadersNotPreferred:
		if p == 1 {
			return say("1 partition is led by another broker than its preferred one.", "1 partition est menée par un autre broker que son préféré.")
		}
		return say(fmt.Sprintf("%d partitions are led by another broker than their preferred one.", p),
			fmt.Sprintf("%s partitions sont menées par un autre broker que leur préféré.", num(p)))
	case diag.KindMembersUnbalanced:
		if one {
			return say("The members of consumer group "+x+" share the partitions unevenly.", "Les membres du consumer group "+x+" se partagent mal les partitions.")
		}
		return say(fmt.Sprintf("The members of %d consumer groups share the partitions unevenly.", n), fmt.Sprintf("Les membres de %s consumer groups se partagent mal les partitions.", num(n)))
	case diag.KindRegistryUnreachable:
		switch iss.Subject {
		case "":
			return say("The Schema Registry is unreachable.", "Le registre de schémas est injoignable.")
		case diag.RegistryNotStarted:
			return say("The Schema Registry is not started: its client could not be built.", "Le registre de schémas n’est pas démarré : son client n’a pas pu être construit.")
		}
		return say("The Schema Registry answers but is unusable (HTTP "+iss.Subject+").", "Le registre de schémas répond mais il est inutilisable (HTTP "+iss.Subject+").")
	case diag.KindStreamsNotCompacted:
		if one {
			return say("State topic "+x+" of a Streams application is never compacted.", "Le topic d’état "+x+" d’une application Streams n’est jamais compacté.")
		}
		return say(fmt.Sprintf("%d state topics of Streams applications are never compacted.", n), fmt.Sprintf("%s topics d’état d’applications Streams ne sont jamais compactés.", num(n)))
	case diag.KindStreamsNotPurged:
		if one {
			return say("The start of repartition topic "+x+" does not move while its end advances.", "Le début du topic de repartition "+x+" ne bouge pas alors que sa fin avance.")
		}
		return say(fmt.Sprintf("%d repartition topics whose start does not move while their end advances.", n),
			fmt.Sprintf("%s topics de repartition dont le début ne bouge pas alors que la fin avance.", num(n)))
	case diag.KindStreamsSingleCopy:
		if one {
			return say("State topic "+x+" of a Streams application has a single copy.", "Le topic d’état "+x+" d’une application Streams n’a qu’une copie.")
		}
		return say(fmt.Sprintf("%d state topics of Streams applications have a single copy.", n), fmt.Sprintf("%s topics d’état d’applications Streams n’ont qu’une copie.", num(n)))
	}
	return ""
}

// maxMoreFacts bounds the versions that versionFacts names.
const maxMoreFacts = 4

// moreFacts gives the figures of the problems that the diagnosis left to the generic ones (a list of "Topics" that were
// brokers or consumer groups); false for any other kind.
func (d *diagnosing) moreFacts(iss diag.Issue, home string) bool {
	each := func(f func(it diag.Item)) { d.first(iss, f) }
	first := ""
	if len(iss.Items) > 0 {
		first = iss.Items[0].Name
	}
	switch iss.Kind {
	case diag.KindBrokersVersionsMixed:
		d.versionFacts(iss)
	case diag.KindControllersActive:
		d.fact(d.say("Controllers", "Contrôleurs"), d.objectNames(iss, 5, false), "")
	case diag.KindAgentSilent:
		d.fact("Brokers", d.objectNames(iss, 5, false), home+"/b/"+esc(first))
	case diag.KindHostAgentSilent:
		d.fact(d.say("Hosts", "Machines"), d.objectNames(iss, 5, false), home+"/m/"+esc(first))
	case diag.KindThreadsSaturated, diag.KindNetworkThreadsSaturated:
		each(func(it diag.Item) {
			d.fact("Broker "+it.Name, d.say(fmt.Sprintf("%d%% idle", it.Value), fmt.Sprintf("%s %% d’inactivité", frInt(it.Value))), home+"/b/"+esc(it.Name))
		})
	case diag.KindHostDiskFull:
		each(func(it diag.Item) {
			host, _, _ := strings.Cut(it.Name, " ")
			d.fact(it.Name, d.say(fmt.Sprintf("%d%% used", it.Value), fmt.Sprintf("%s %% occupé", frInt(it.Value))), home+"/m/"+esc(host))
		})
	case diag.KindLeadersNotPreferred:
		each(func(it diag.Item) {
			d.fact("Broker "+it.Name, d.say(fmt.Sprintf("%d %s to give back to it", it.Value, plural(int(it.Value), "partition", "partitions")),
				fmt.Sprintf("%s %s à lui rendre", frInt(it.Value), frPlural(it.Value, "partition", "partitions"))), home+"/b/"+esc(it.Name))
		})
	case diag.KindLeadershipAway:
		// The objects are the numbers of jobs, not brokers: the brokers are in the focus.
		d.fact("Brokers", d.brokerNames(iss.Focus.Brokers), home+"/moves")
	case diag.KindEagerRebalances:
		d.fact(d.say("Rebalances in 24 h", "Rééquilibrages en 24 h"), d.objectNames(iss, 3, true), "")
	case diag.KindMembersUnbalanced:
		each(func(it diag.Item) {
			var parts []string
			if it.Reading != nil {
				parts = append(parts, d.say(fmt.Sprintf("the busiest carries %.1f times its share", *it.Reading), "le plus chargé porte "+frDec(*it.Reading)+" fois sa part"))
			}
			switch it.Cause {
			case "partitions":
				parts = append(parts, d.say("the split allows no better", "le découpage ne permet pas mieux"))
			case "assignment":
				parts = append(parts, d.say("a better split exists", "un meilleur partage existe"))
			case "idle":
				parts = append(parts, d.say("a member does nothing", "un membre ne fait rien"))
			}
			d.fact(it.Name, strings.Join(parts, ", "), home+"/g/"+esc(it.Name))
		})
	case diag.KindGroupEmptied, diag.KindGroupCoordinatorLost:
		d.fact("Consumer groups", d.objectNames(iss, 3, false), home+"/g/"+esc(first))
	case diag.KindFutureTimestamp:
		// Value is the date of the latest message, not a count.
		if p := iss.Counts.Partitions; p > 0 {
			d.fact("Partitions", d.num(int64(p)), "")
		}
		d.fact("Topics", d.objectNames(iss, 3, false), home+"/t/"+esc(first))
	case diag.KindRegistryUnreachable:
		d.fact("Reason", iss.Detail, "")
	default:
		return false
	}
	return true
}

// versionFacts says, for each version that the brokers run, which brokers run it; the most common first.
func (d *diagnosing) versionFacts(iss diag.Issue) {
	var versions []string
	brokers := map[string][]int32{}
	for _, r := range iss.Releases {
		v := cmp.Or(r.Patch, r.Line)
		if _, ok := brokers[v]; !ok {
			versions = append(versions, v)
		}
		brokers[v] = append(brokers[v], r.Broker)
	}
	slices.SortStableFunc(versions, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(brokers[b]), len(brokers[a])), diag.CompareVersions(b, a))
	})
	for i, v := range versions {
		if i == maxMoreFacts {
			break
		}
		ids := brokers[v]
		slices.Sort(ids)
		var who string
		if len(ids) > 3 {
			who = fmt.Sprintf("%s brokers", d.num(int64(len(ids))))
		} else {
			strs := make([]string, len(ids))
			for j, id := range ids {
				strs[j] = strconv.Itoa(int(id))
			}
			who = plural(len(ids), "broker ", "brokers ") + strings.Join(strs, ", ")
		}
		d.fact(d.say("On ", "En ")+v, who, "")
	}
}
