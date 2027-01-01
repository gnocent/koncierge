package assistant

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"koncierge/internal/diag"
)

// The diagnosis of the alerts in French, when assistant.language is fr. The
// English stays the default and is worded where each thing is built; this file
// holds what French needs beside it: the figures as the interface writes them
// (toLocaleString of fr-FR), the labels, the headlines of the problems, and the
// words of the states and trends. The words are those of the interface
// (web/src/lib/i18n.ts). The tools of the panel never speak French: only the
// diagnosis of the alerts asks them to (Env.Lang).

// groupSep separates the thousands in French: a narrow no-break space, as the
// interface does.
const groupSep = " "

// groupDigits writes the thousands of a string of digits apart.
func groupDigits(s string) string {
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + groupSep + s[i:]
	}
	return s
}

// frInt writes a count as the French interface does: 12 345 678.
func frInt[T ~int | ~int32 | ~int64](n T) string {
	s := strconv.FormatInt(int64(n), 10)
	if strings.HasPrefix(s, "-") {
		return "-" + groupDigits(s[1:])
	}
	return groupDigits(s)
}

// frDec writes a rate with one decimal and a comma: 1 234,5.
func frDec(f float64) string {
	whole, frac, _ := strings.Cut(strconv.FormatFloat(f, 'f', 1, 64), ".")
	if strings.HasPrefix(whole, "-") {
		return "-" + groupDigits(whole[1:]) + "," + frac
	}
	return groupDigits(whole) + "," + frac
}

// frPlural picks the singular for 0 and 1, as French does.
func frPlural[T ~int | ~int32 | ~int64](n T, one, many string) string {
	if n < 2 {
		return one
	}
	return many
}

// lowerFirst begins a sentence that follows a colon with a small letter.
func lowerFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToLower(r)) + s[n:]
}

// frStates are the states of a consumer group, as Kafka names them; an unknown
// one is told as it comes.
var frStates = map[string]string{
	"Stable":              "Stable",
	"Empty":               "Vide",
	"Dead":                "Mort",
	"PreparingRebalance":  "Préparation du rebalance",
	"CompletingRebalance": "Fin du rebalance",
}

func frState(s string) string {
	if w, ok := frStates[s]; ok {
		return w
	}
	return s
}

// frTrends are the directions of the lag over 6 hours, said of a trend.
var frTrends = map[string]string{
	"growing":   "croissante",
	"shrinking": "décroissante",
	"steady":    "stable",
	"unknown":   "inconnue",
}

func frTrend(direction string) string {
	if w, ok := frTrends[direction]; ok {
		return w
	}
	return direction
}

// frLoss says "of one" level of the placement, in the loss of which a topic is
// exposed.
var frLoss = map[string]string{"broker": "d’un broker", "machine": "d’une machine", "rack": "d’un rack"}

// frLabels are the labels of the figures and of the links of a diagnosis, by
// their English word. A label that is the same in French (Topic, Partitions,
// Brokers, Rebalances, "Broker 3") is not here.
var frLabels = map[string]string{
	"Problem":                   "Problème",
	"Rule":                      "Règle",
	"Group":                     "Groupe",
	"Groups":                    "Groupes",
	"State":                     "État",
	"Lag":                       "Retard",
	"Total lag":                 "Retard total",
	"Trend (6 h)":               "Tendance (6 h)",
	"Most behind":               "Le plus en retard",
	"Partitions without member": "Partitions sans membre",
	"What to look at":           "Où regarder",
	"Without leader":            "Sans leader",
	"Below min.insync.replicas": "Sous min.insync.replicas",
	"Out of sync":               "Hors ISR",
	"Under-replicated":          "Sous-répliquées",
	"Readers":                   "Lecteurs",
	"Reason":                    "Raison",
	"Right missing":             "Droit manquant",
	"Cluster id kept":           "Identifiant gardé",
	"Cluster id answered":       "Identifiant reçu",
	"Voters answering":          "Votants qui répondent",
	"Voters known":              "Votants connus",
	"Reassignments":             "Réassignations",
	"Replays":                   "Rejeux",
	"Host":                      "Machine",
	"Since":                     "Depuis",
	"Connector":                 "Connecteur",
	"Failed tasks":              "Tâches en échec",
	"Dead letter queue":         "File de rebut",
	"Entries in the last hour":  "Entrées sur la dernière heure",
	"Worker":                    "Worker",
	"Workers":                   "Workers",
	"Observed":                  "Constat",
	"Common cause":              "Cause commune",
	"Tasks without a worker":    "Tâches sans worker",
	"Topics lacking":            "Topics manquants",
	"Partitions lacking":        "Partitions manquantes",
	"Broker that holds them":    "Broker qui les connaît",
	"Topics without position":   "Topics sans position",
}

// whichFR names the objects of a problem in French: the one ("topic X", "le
// topic X" to begin a sentence), or how many ("3 topics").
func whichFR(iss diag.Issue, noun string, begins bool) string {
	if iss.Total == 1 && len(iss.Items) == 1 {
		if begins {
			return "Le " + noun + " " + iss.Items[0].Name
		}
		return noun + " " + iss.Items[0].Name
	}
	return frInt(iss.Total) + " " + noun + "s"
}

// headlineFR is the headline of a problem in French, as headline is in English:
// the counts come after a colon where the sentence would have to agree with
// them, and the verb agrees with the one object or the several otherwise.
func headlineFR(iss diag.Issue) string {
	c := iss.Counts
	one := iss.Total == 1 && len(iss.Items) == 1
	// pick gives the verb of one object or of several.
	pick := func(sing, plur string) string {
		if one {
			return sing
		}
		return plur
	}
	switch iss.Kind {
	case diag.KindRackLost:
		return fmt.Sprintf("Le rack %s est perdu ; partitions touchées : %s.", iss.Subject, frInt(c.Partitions))
	case diag.KindMachineLost:
		return fmt.Sprintf("La machine %s est perdue ; partitions touchées : %s.", iss.Subject, frInt(c.Partitions))
	case diag.KindBrokerLost:
		return fmt.Sprintf("Le broker %s est perdu ; partitions touchées : %s.", iss.Subject, frInt(c.Partitions))
	case diag.KindBrokerFenced:
		return fmt.Sprintf("Le broker %s est isolé : il tourne et répond encore, mais le contrôleur l’a écarté ; partitions touchées : %s.", iss.Subject, frInt(c.Partitions))
	case diag.KindBrokerMute:
		return fmt.Sprintf("Le broker %s ne répond plus : il est écarté de la collecte, ses valeurs datent d’avant.", iss.Subject)
	case diag.KindLogDirOffline:
		return fmt.Sprintf("Le broker %s signale %s : le broker tourne, ses réplicas sur %s sont hors ligne.", iss.Subject, pick("un répertoire de logs hors ligne", fmt.Sprintf("%s répertoires de logs hors ligne", frInt(iss.Total))), pick("lui", "eux"))
	case diag.KindOffline:
		return fmt.Sprintf("Partitions sans leader : %s (%s).", frInt(c.Offline), whichFR(iss, "topic", false))
	case diag.KindUnderMinISR:
		return fmt.Sprintf("Partitions sous min.insync.replicas : %s (%s).", frInt(c.UnderMinISR), whichFR(iss, "topic", false))
	case diag.KindOutOfISR:
		return fmt.Sprintf("Partitions avec un réplica hors ISR : %s (%s).", frInt(c.UnderReplicated), whichFR(iss, "topic", false))
	case diag.KindReassignment:
		return fmt.Sprintf("Une réassignation est en cours ; partitions en mouvement : %s (%s).", frInt(c.Partitions), whichFR(iss, "topic", false))
	case diag.KindExposedBroker, diag.KindExposedMachine, diag.KindExposedRack:
		return fmt.Sprintf("%s %s par la perte %s.", whichFR(iss, "topic", true), pick("serait arrêté", "seraient arrêtés"), frLoss[strings.TrimPrefix(iss.Kind, "exposed_")])
	case diag.KindStoppedWithLag:
		if !allStopped(iss) {
			return fmt.Sprintf("%s %s en retard sans lecteur (%s) ; messages en attente : %s.", whichFR(iss, "consumer group", true), pick("est", "sont"), verdictCounts(iss, true), frInt(c.Lag))
		}
		return fmt.Sprintf("%s %s avec %s %s en attente.", whichFR(iss, "consumer group", true), pick("est arrêté", "sont arrêtés"), frInt(c.Lag), frPlural(c.Lag, "message", "messages"))
	case diag.KindGrowingLag:
		return fmt.Sprintf("%s %s de plus en plus de retard : %s %s en attente.", whichFR(iss, "consumer group", true), pick("prend", "prennent"), frInt(c.Lag), frPlural(c.Lag, "message", "messages"))
	case diag.KindGroupLate:
		return fmt.Sprintf("%s %s en retard : le plus ancien message non lu a plus de 5 minutes ; messages en attente : %s.", whichFR(iss, "consumer group", true), pick("est", "sont"), frInt(c.Lag))
	case diag.KindGroupStuck:
		return fmt.Sprintf("%s %s : des membres sont présents, mais aucune position n’avance ; messages en attente : %s.", whichFR(iss, "consumer group", true), pick("est bloqué", "sont bloqués"), frInt(c.Lag))
	case diag.KindRetentionRisk:
		if !overrun(iss) {
			return fmt.Sprintf("%s %s par la rétention : des messages non lus approchent de leur suppression, ou sont déjà supprimés.", whichFR(iss, "consumer group", true), pick("est menacé", "sont menacés"))
		}
		return fmt.Sprintf("%s %s par la rétention : des messages non lus sont en train d’être supprimés.", whichFR(iss, "consumer group", true), pick("est rattrapé", "sont rattrapés"))
	case diag.KindRebalancing:
		return fmt.Sprintf("%s %s trop souvent ou trop longtemps.", whichFR(iss, "consumer group", true), pick("se rééquilibre", "se rééquilibrent"))
	case diag.KindMemberLagging:
		return fmt.Sprintf("%s %s un membre en retard sur l’époque du consumer group, ou qui tient encore ce qui n’est plus dans sa cible.", whichFR(iss, "consumer group", true), pick("a", "ont"))
	case diag.KindNoReader:
		return fmt.Sprintf("%s %s des données qu’aucun consumer group ne lit.", whichFR(iss, "topic", true), pick("contient", "contiennent"))
	case diag.KindDiskFull:
		if one {
			return fmt.Sprintf("Le disque du broker %s est presque plein.", iss.Items[0].Name)
		}
		return fmt.Sprintf("%s disques sont presque pleins.", frInt(iss.Total))
	case diag.KindDiskImbalance:
		return "Les disques des brokers sont très inégalement remplis."
	case diag.KindDiskSaturation:
		if one {
			return fmt.Sprintf("Le disque du broker %s sera plein dans %s à ce rythme.", iss.Items[0].Name, inHoursFR(iss.Items[0].Value))
		}
		return fmt.Sprintf("%s disques seront pleins à ce rythme, le premier dans %s.", frInt(iss.Total), inHoursFR(iss.Items[0].Value))
	case diag.KindProducerSilent:
		if one {
			return fmt.Sprintf("Le topic %s est muet depuis %s (%s msg/min d’habitude).", iss.Items[0].Name, silentFor(iss.Items[0].Value, true), silentRate(iss.Items[0], true))
		}
		return fmt.Sprintf("%s topics habituellement alimentés sont devenus muets.", frInt(iss.Total))
	case diag.KindRuleCrossed:
		return ruleHeadlineFR(iss)
	case diag.KindCertExpiring:
		return certHeadline(iss, true)
	case diag.KindCollectionFailed:
		return "Koncierge ne peut pas lire le cluster."
	case diag.KindCollectionPartial:
		return "Une partie du cluster n’a pas pu être lue."
	case diag.KindClusterChanged:
		return "L’adresse du cluster répond pour un autre cluster que celui que l’historique garde : rien n’est enregistré ni modifié."
	case diag.KindReadingIncomplete:
		return readingHeadline(iss, true)
	case diag.KindGroupNoPosition:
		return noPositionHeadline(iss, true)
	case diag.KindStorageFailed:
		return "Koncierge ne peut pas écrire son historique."
	case diag.KindMovePaused:
		return "Une réassignation est en pause."
	case diag.KindReplayPaused:
		return "Un rejeu de messages est en pause."
	case diag.KindConnectorFailed:
		if c.FailedTasks > 0 {
			return fmt.Sprintf("Le connecteur %s est en échec ; tâches en échec : %s.", iss.Subject, frInt(c.FailedTasks))
		}
		return fmt.Sprintf("Le connecteur %s est en échec.", iss.Subject)
	case diag.KindConnectUnreachable:
		return fmt.Sprintf("Kafka Connect %s ne répond pas : ses connecteurs sont montrés tels qu’ils ont été lus en dernier.", iss.Subject)
	case diag.KindConnectorDLQ:
		return fmt.Sprintf("Le connecteur %s a mis des messages dans sa file de rebut ces 15 dernières minutes ; il continue et rien n’apparaît en échec.", iss.Subject)
	case diag.KindConnectWorkerUnusable:
		return fmt.Sprintf("Le worker Connect %s semble ne rien servir (constat, pas une cause).", iss.Subject)
	case diag.KindConnectTasksUnassigned:
		return fmt.Sprintf("Kafka Connect %s a des tâches sans worker depuis plus longtemps que le délai de rééquilibrage.", iss.Subject)
	case diag.KindMetadataLogUnreadable:
		if iss.Subject != "" {
			return fmt.Sprintf("Le journal des métadonnées n’est pas lisible : le contrôleur refuse le compte (droit %s manquant) ; les événements gardent les dates des captures.", iss.Subject)
		}
		return "Le journal des métadonnées n’est pas lisible : le contrôleur ne répond pas ou échoue ; les événements gardent les dates des captures."
	case diag.KindQuorumUnreadable:
		if iss.Subject != "" {
			return fmt.Sprintf("Quorum non lisible : les contrôleurs ne sont pas surveillés (droit %s manquant sur le cluster).", iss.Subject)
		}
		return "Quorum non lisible : les contrôleurs ne sont pas surveillés."
	case diag.KindControllerLost:
		return controllerHeadlineFR(iss)
	case diag.KindAgentSilent:
		if one {
			return fmt.Sprintf("L’agent de métriques du broker %s ne répond pas.", iss.Items[0].Name)
		}
		return fmt.Sprintf("Les agents de métriques de %s brokers ne répondent pas.", frInt(iss.Total))
	case diag.KindHostAgentSilent:
		if one {
			return fmt.Sprintf("Le node_exporter de la machine %s ne répond pas.", iss.Items[0].Name)
		}
		return fmt.Sprintf("Les node_exporter de %s machines ne répondent pas.", frInt(iss.Total))
	case diag.KindThreadsSaturated:
		if one {
			return fmt.Sprintf("Les threads de requêtes du broker %s sont saturés : %s %% d’inactivité.", iss.Items[0].Name, frInt(iss.Items[0].Value))
		}
		return fmt.Sprintf("Les threads de requêtes de %s brokers sont saturés.", frInt(iss.Total))
	case diag.KindNetworkThreadsSaturated:
		if one {
			return fmt.Sprintf("Les threads réseau du broker %s sont saturés : %s %% d’inactivité.", iss.Items[0].Name, frInt(iss.Items[0].Value))
		}
		return fmt.Sprintf("Les threads réseau de %s brokers sont saturés.", frInt(iss.Total))
	case diag.KindHostDiskFull:
		if one {
			return fmt.Sprintf("Le système de fichiers %s est presque plein : %s %% occupé.", iss.Items[0].Name, frInt(iss.Items[0].Value))
		}
		return fmt.Sprintf("%s systèmes de fichiers de machines sont presque pleins.", frInt(iss.Total))
	case diag.KindHostDiskSaturation:
		if one {
			return fmt.Sprintf("Le système de fichiers %s sera plein dans %s à ce rythme.", iss.Items[0].Name, inHoursFR(iss.Items[0].Value))
		}
		return fmt.Sprintf("%s systèmes de fichiers de machines seront pleins à ce rythme, le premier dans %s.", frInt(iss.Total), inHoursFR(iss.Items[0].Value))
	}
	if s := moreHeadline(iss, true); s != "" {
		return s
	}
	return strings.ReplaceAll(iss.Kind, "_", " ") + "."
}

// controllerHeadlineFR is controllerHeadline in French.
func controllerHeadlineFR(iss diag.Issue) string {
	if q := iss.Quorum; q != nil && q.Unread {
		s := fmt.Sprintf("Le quorum des contrôleurs ne répond plus (%s %s) : plus aucun changement de métadonnées (ni topic créé, ni leader élu).", frInt(q.Voters), frPlural(q.Voters, "votant connu", "votants connus"))
		if len(iss.Items) > 0 {
			s += " Déjà muets avant : " + itemNames(iss.Items) + "."
		}
		return s
	}
	who := fmt.Sprintf("%s contrôleurs sont muets", frInt(iss.Total))
	if iss.Total == 1 && len(iss.Items) == 1 {
		who = "Le contrôleur " + iss.Items[0].Name + " est muet"
	}
	if q := iss.Quorum; q != nil {
		if iss.Severity == diag.Severe {
			return fmt.Sprintf("%s : %s %s sur %s, le quorum est perdu, plus aucun changement de métadonnées (ni topic créé, ni leader élu).", who, frInt(q.Responding), frPlural(q.Responding, "votant", "votants"), frInt(q.Voters))
		}
		return fmt.Sprintf("%s : le quorum tient avec %s votants sur %s.", who, frInt(q.Responding), frInt(q.Voters))
	}
	return who + "."
}

// inHoursFR is inHours in French.
func inHoursFR(h int64) string {
	if h < 48 {
		return fmt.Sprintf("%s h", frInt(max(h, 1)))
	}
	return fmt.Sprintf("%s jours", frInt((h+12)/24))
}
