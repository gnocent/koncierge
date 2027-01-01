package assistant

import (
	"fmt"
	"strings"
	"time"

	"koncierge/internal/diag"
)

// The diagnosis of cert_expiring, worded from the problem alone: its objects are sorted by their end, so the
// first one is the source that is nearest to it (or past it). No relative date: the headline is a pure
// function of the problem, so it names the day.

// certNames are the sources of a certificate in a few words, in English and in French.
var certNames = map[string][2]string{
	"broker":     {"broker", "broker"},
	"controller": {"controller", "contrôleur"},
	"registry":   {"Schema Registry", "Schema Registry"},
	"connect":    {"Kafka Connect", "Kafka Connect"},
	"agent":      {"metrics agent", "agent de métriques"},
	"client":     {"client certificate of Koncierge", "certificat client de Koncierge"},
	"authority":  {"authority file", "fichier d’autorité"},
}

// certPlurals are the sources said of several.
var certPlurals = map[string][2]string{
	"broker":     {"brokers", "brokers"},
	"controller": {"controllers", "contrôleurs"},
	"registry":   {"Schema Registry addresses", "adresses de Schema Registry"},
	"connect":    {"Kafka Connect addresses", "adresses de Kafka Connect"},
	"agent":      {"metrics agents", "agents de métriques"},
	"client":     {"client certificates of Koncierge", "certificats clients de Koncierge"},
	"authority":  {"authority files", "fichiers d’autorité"},
}

func certLang(fr bool) int {
	if fr {
		return 1
	}
	return 0
}

// certWhat names what an object of the problem is: "broker kafka-1:9093", "3 brokers (a, b, c)", "client
// certificate of Koncierge (CN=koncierge)".
func certWhat(it diag.Item, fr bool) string {
	l := certLang(fr)
	names, ok := certNames[it.Source]
	if !ok {
		names = [2]string{"certificate", "certificat"}
	}
	if g := it.Group; g != nil && g.Count > 1 {
		plural := certPlurals[it.Source]
		if plural[l] == "" {
			plural = [2]string{"certificates", "certificats"}
		}
		list := strings.Join(g.Targets, ", ")
		if g.Count > len(g.Targets) {
			list += ", …"
		}
		return fmt.Sprintf("%d %s (%s)", g.Count, plural[l], list)
	}
	if it.Source == "client" && it.Subject != "" {
		return names[l] + " (" + it.Subject + ")"
	}
	return names[l] + " " + it.Name
}

// certDay words the day an object ends, in UTC.
func certDay(it diag.Item, fr bool) string {
	t := time.UnixMilli(it.NotAfter).UTC()
	if fr {
		return t.Format("02/01/2006")
	}
	return t.Format("2006-01-02")
}

// certCount is how many certificates the objects stand for.
func certCount(items []diag.Item) int {
	n := 0
	for _, it := range items {
		n += max(1, certGroupSize(it))
	}
	return n
}

func certGroupSize(it diag.Item) int {
	if it.Group != nil {
		return it.Group.Count
	}
	return 1
}

// certEnds words that an object ends (or ended) on its day, the verb agreeing with it.
func certEnds(it diag.Item, fr bool) string {
	many := certGroupSize(it) > 1
	var verb string
	switch {
	case fr && it.Expired && many:
		verb = "ont expiré le"
	case fr && it.Expired:
		verb = "a expiré le"
	case fr && many:
		verb = "expirent le"
	case fr:
		verb = "expire le"
	case it.Expired:
		verb = "ended on"
	case many:
		verb = "end on"
	default:
		verb = "ends on"
	}
	return verb + " " + certDay(it, fr)
}

// certHeadline is the first words of the diagnosis of a problem cert_expiring.
func certHeadline(iss diag.Issue, fr bool) string {
	if len(iss.Items) == 0 {
		if fr {
			return "Des certificats expirent."
		}
		return "Certificates end soon."
	}
	first := iss.Items[0]
	n := certCount(iss.Items)
	if iss.Total <= len(iss.Items) && n == certGroupSize(first) {
		return fmt.Sprintf("%s %s.", upperFirst(certWhat(first, fr)), certEnds(first, fr))
	}
	if fr {
		return fmt.Sprintf("%d certificats expirent bientôt ou ont expiré ; le plus proche : %s, %s.", n, certWhat(first, fr), certEnds(first, fr))
	}
	return fmt.Sprintf("%d certificates end soon or have ended; the nearest: %s, %s.", n, certWhat(first, fr), certEnds(first, fr))
}

// certAction says what to do about the source that ends first.
func certAction(iss diag.Issue, fr bool) string {
	if len(iss.Items) == 0 {
		return ""
	}
	first := iss.Items[0]
	var out string
	switch first.Source {
	case "client":
		out = certSay(fr, "Renew the file of the client certificate: Koncierge reads it again without a restart.",
			"Renouvelez le fichier du certificat client : Koncierge le relit sans redémarrage.")
	case "authority":
		out = certSay(fr, "Replace the file of authorities before then: Koncierge reads it again only when it restarts.",
			"Remplacez le fichier d’autorités avant cette date : Koncierge ne le relit qu’au redémarrage.")
	case "broker", "controller":
		out = certSay(fr, "Renew the certificate of that listener (a rolling restart of the brokers); Koncierge reads the new end within the hour.",
			"Renouvelez le certificat de ce listener (redémarrage progressif des brokers) ; Koncierge lit la nouvelle échéance dans l’heure.")
	default:
		out = certSay(fr, "Renew the https certificate of that service; Koncierge sees the new one at its next answer.",
			"Renouvelez le certificat https de ce service ; Koncierge voit le nouveau à sa prochaine réponse.")
	}
	if first.Expired {
		out = certSay(fr, "Connections to it fail until then. ", "Les connexions qui en dépendent échouent d’ici là. ") + out
	}
	if (first.Role == "intermediate" || first.Role == "root") && first.Source != "authority" && first.Subject != "" {
		out += certSay(fr, " The one that ends first is the "+first.Role+" "+first.Subject+".", " Celui qui expire en premier est le certificat "+certRoleFR(first.Role)+" "+first.Subject+".")
	}
	return out
}

func certRoleFR(role string) string {
	if role == "root" {
		return "racine"
	}
	return "intermédiaire"
}

func certSay(fr bool, en, french string) string {
	if fr {
		return french
	}
	return en
}

// certFacts gives the first sources of a problem cert_expiring with their end.
func (d *diagnosing) certFacts(iss diag.Issue) {
	for i, it := range iss.Items {
		if i == 4 {
			break
		}
		label := upperFirst(certWhat(it, d.fr))
		d.fact(label, certEnds(it, d.fr), "")
	}
	d.others(certCount(iss.Items[min(4, len(iss.Items)):])) // certificates, as the title counts them
}
