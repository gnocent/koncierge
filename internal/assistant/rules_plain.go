package assistant

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"koncierge/internal/diag"
	"koncierge/internal/store"
	kwords "koncierge/internal/words"
)

// The clear text of a threshold that is crossed (store.Diagnosis.Plain): what a mail or a chat message says in place of the summary
// and of the rule, in the words and the formats of the screens. ruleValue and the Rule fact stay as they are: the generic webhook lives on them.

var longNumber = regexp.MustCompile(`(^|[^\d.,])(\d{4,})`)

// plainNums writes the thousands of every whole number apart: 6 088 528 in French, 6,088,528 in English.
func plainNums(s string, fr bool) string {
	return longNumber.ReplaceAllStringFunc(s, func(m string) string {
		sub := longNumber.FindStringSubmatch(m)
		if fr {
			return sub[1] + groupDigits(sub[2])
		}
		digits := sub[2]
		for i := len(digits) - 3; i > 0; i -= 3 {
			digits = digits[:i] + "," + digits[i:]
		}
		return sub[1] + digits
	})
}

// lowerWord lowers the first letter of a name, unless it opens an acronym (CPU, ISR).
func lowerWord(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 || !unicode.IsUpper(r) {
		return s
	}
	if r2, _ := utf8.DecodeRuneInString(s[n:]); unicode.IsUpper(r2) {
		return s
	}
	return string(unicode.ToLower(r)) + s[n:]
}

// plainWhen says a date as the mail does: 30/12 à 19:41 UTC, with the year when it is not the one of now.
func plainWhen(ms int64, now time.Time, fr bool) string {
	t := time.UnixMilli(ms).UTC()
	day := t.Format("02/01")
	if t.Year() != now.UTC().Year() {
		day = t.Format("02/01/2006")
	}
	at := " at "
	if fr {
		at = " à "
	}
	return day + at + t.Format("15:04") + " UTC"
}

// cmpWords says what an operator asks of a value: before and after it ("plus de" 500, 500 "ou plus").
func cmpWords(op string, fr bool) (before, after string) {
	switch op {
	case ">":
		return pick(fr, "more than ", "plus de "), ""
	case ">=":
		return "", pick(fr, " or more", " ou plus")
	case "<":
		return pick(fr, "less than ", "moins de "), ""
	case "<=":
		return "", pick(fr, " or less", " ou moins")
	}
	return op + " ", ""
}

func pick(fr bool, en, f string) string {
	if fr {
		return f
	}
	return en
}

// plainName is the name of a measure as the screens say it; the code when it is not known.
func plainName(metric string, fr bool) string {
	if n, ok := kwords.MetricOf(metric, fr); ok {
		return n
	}
	return metric
}

// plainRates and plainCounted are the units of the metrics that French says in its own words; the counted ones have a singular.
var plainRates = map[string]string{"requests/s": "requêtes/s", "events/s": "événements/s", "elections/s": "élections/s"}
var plainCounted = map[string][2]string{"restarts": {"redémarrage", "redémarrages"}, "descriptors": {"descripteur", "descripteurs"}, "requests": {"requête", "requêtes"}}

// plainValue is ruleValue in the words of a person: the thousands apart, the units said in French, yes or no for a 0/1. ruleValue
// keeps the units of the metrics, which the generic webhook reads.
func plainValue(v float64, unit string, fr bool) string {
	if unit == "0/1" {
		if v == 0 {
			return pick(fr, "no", "non")
		}
		return pick(fr, "yes", "oui")
	}
	if fr {
		if w, ok := plainRates[unit]; ok {
			return plainNums(ruleValue(v, "", fr)+" "+w, fr)
		}
		if w, ok := plainCounted[unit]; ok {
			word := w[1]
			if v >= 0 && v < 2 {
				word = w[0]
			}
			return plainNums(ruleValue(v, "", fr)+" "+word, fr)
		}
	}
	return plainNums(ruleValue(v, unit, fr), fr)
}

// wantedState reads the state that a condition on a 0/1 metric asks for: > 0, >= 1 and == 1 are yes; < 1, <= 0 and == 0 are no; anything
// else is not a state.
func wantedState(op string, value float64) (yes, ok bool) {
	switch {
	case op == ">" && value == 0, op == ">=" && value == 1, op == "==" && value == 1:
		return true, true
	case op == "<" && value == 1, op == "<=" && value == 0, op == "==" && value == 0:
		return false, true
	}
	return false, false
}

// plainCondition says one condition of a rule: "Threads réseau libres : moins de 30 %". A delay is said as such:
// "Plus de 500 messages de retard".
func plainCondition(metric, op string, value float64, unit string, fr bool) string {
	before, after := cmpWords(op, fr)
	v := plainValue(value, unit, fr)
	if unit == "0/1" { // a state is said, not compared: "Contrôleur actif : oui"
		if want, ok := wantedState(op, value); ok {
			return plainName(metric, fr) + pick(fr, ": ", " : ") + pick(fr, map[bool]string{true: "yes", false: "no"}[want], map[bool]string{true: "oui", false: "non"}[want])
		}
		v = plainNums(ruleValue(value, "", fr), fr) // any other value keeps its figure
	}
	switch metric {
	case "group.lag_messages":
		return before + v + after + pick(fr, " behind", " de retard")
	case "group.lag_seconds":
		return before + v + after + pick(fr, " behind", " de retard")
	}
	return plainName(metric, fr) + pick(fr, ": ", " : ") + before + v + after
}

// plainRelative says a relative rule: "Production du topic : baisse de plus de 50 % par rapport à hier".
func plainRelative(r *ruleOf, fr bool) string {
	n := strconv.FormatFloat(math.Abs(r.Value), 'f', -1, 64)
	pct := n + "%"
	if fr {
		pct = strings.Replace(n, ".", ",", 1) + " %"
	}
	atLeast := r.Op == "<=" || r.Op == ">="
	fell, rose := (r.Op == "<" || r.Op == "<=") && r.Value < 0, (r.Op == ">" || r.Op == ">=") && r.Value > 0
	var s string
	switch {
	case fell && atLeast:
		s = pick(fr, "down by at least ", "baisse d’au moins ") + pct
	case fell:
		s = pick(fr, "down by more than ", "baisse de plus de ") + pct
	case rose && atLeast:
		s = pick(fr, "up by at least ", "hausse d’au moins ") + pct
	case rose:
		s = pick(fr, "up by more than ", "hausse de plus de ") + pct
	default:
		before, after := cmpWords(r.Op, fr)
		s = pick(fr, "change ", "variation ") + before + signed(r.Value, fr) + after
	}
	against := pick(fr, " compared with ", " par rapport à ")
	if fr && r.Vs == "peers" {
		against = " par rapport "
	}
	return plainName(r.Metric, fr) + pick(fr, ": ", " : ") + s + against + vsWords(r.Vs, fr)
}

// plainObjects says what a rule counts: "4 consumer groups", or the object when there is one.
func plainObjects(iss diag.Issue, r *ruleOf, fr bool) string {
	one, _ := ruleObjects(r)
	word := map[string][2]string{"broker": {"broker", "brokers"}, "host": {"machine", "machines"}, "group": {"consumer group", "consumer groups"}, "topic": {"topic", "topics"}}[one]
	if one == "host" && r != nil {
		// One object for each mount point or device: those are counted, not the machines.
		switch {
		case r.Metric == "host.fs_used_ratio":
			word = [2]string{pick(fr, "file system", "système de fichiers"), pick(fr, "file systems", "systèmes de fichiers")}
		case strings.HasPrefix(r.Metric, "host.disk_"):
			word = [2]string{pick(fr, "disk", "disque"), pick(fr, "disks", "disques")}
		}
	}
	if iss.Total == 1 && len(iss.Items) == 1 && (one != "host" || !strings.Contains(iss.Items[0].Name, ":")) {
		art := map[string]string{"broker": "le ", "host": "la ", "group": "le ", "topic": "le "}[one]
		return pick(fr, "", art) + word[0] + " " + strings.SplitN(iss.Items[0].Name, ":", 2)[0]
	}
	if iss.Total == 1 {
		return "1 " + word[0]
	}
	return plainNums(strconv.Itoa(iss.Total), fr) + " " + word[1]
}

// plainRule is the summary of a threshold that is crossed, in clear words: "Plus de 500 messages de retard pendant 2 min, sur 4
// consumer groups." The sentence of the slow writes comes first when there is one.
func plainRule(iss diag.Issue, fr bool) string {
	r := ruleOfIssue(iss)
	var s string
	if r == nil {
		s = iss.Subject
	} else {
		if r.Vs != "" {
			s = plainRelative(r, fr)
		} else {
			s = plainCondition(r.Metric, r.Op, r.Value, r.Unit, fr)
		}
		for _, c := range r.And {
			s += pick(fr, ", and ", ", et ") + lowerWord(plainCondition(c.Metric, c.Op, c.Value, c.Unit, fr))
		}
		if r.For > 0 {
			s += pick(fr, " for ", " pendant ") + shortDuration(time.Duration(r.For)*time.Millisecond, fr)
		}
		s += pick(fr, ", on ", ", sur ") + plainObjects(iss, r, fr)
		r, n := utf8.DecodeRuneInString(s)
		s = string(unicode.ToUpper(r)) + s[n:]
	}
	s += "."
	if w := writesSentenceWith(iss, fr, func(v float64) string { return plainValue(v, "ms", fr) }); w != "" {
		return w + " " + s
	}
	return s
}

// plainItemValue is the reading of an object in clear words: the value with the thousands apart, the date of the last measure
// of an object that is no longer measured, and what each added condition measured.
func (d *diagnosing) plainItemValue(r *ruleOf, it diag.Item) string {
	value := ""
	if it.Reading != nil && r != nil {
		value = plainValue(*it.Reading, r.Unit, d.fr)
		if r.Vs != "" && it.Ref != nil {
			value = relativeReadingWith(r, *it.Reading, *it.Ref, d.fr, func(v float64) string { return plainValue(v, r.Unit, d.fr) })
		}
	}
	if it.Unmeasured {
		value += d.say(", not measured", ", plus mesuré")
		if it.MeasuredAt > 0 {
			value += d.say(" since "+plainWhen(it.MeasuredAt, d.now, false), " depuis le "+plainWhen(it.MeasuredAt, d.now, true))
		}
	}
	if r != nil && it.Added != nil {
		for i, c := range r.And {
			if i < len(*it.Added) {
				value += pick(d.fr, "; ", " ; ") + lowerWord(plainName(c.Metric, d.fr)) + " " + plainValue((*it.Added)[i], c.Unit, d.fr)
			}
		}
	}
	return value
}

// plainOf is what the clear text of a threshold says in place of its summary and of its figures.
func (d *diagnosing) plainOf(iss diag.Issue, facts []store.Fact) *store.Plain {
	return &store.Plain{Summary: plainRule(iss, d.fr), Facts: facts}
}
