package assistant

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// The thresholds of the operators (alerts.rules): a problem of the kind rule_crossed carries the
// rule it comes from (diag.Issue.Rule) and a reading for each object, in the unit of the metric.

// ruleOf is the rule of a problem, as the API gives it.
type ruleOf struct {
	Metric string  `json:"metric"`
	Op     string  `json:"op"`
	Value  float64 `json:"value"`
	Unit   string  `json:"unit"`
	For    int64   `json:"for"`
	// Vs and Floor, for a relative rule: Value is then a variation in %, from the same measure an
	// hour ("1h") or a day ("1d") earlier, and Floor the reference (in Unit) under which it says nothing.
	Vs    string  `json:"vs"`
	Floor float64 `json:"floor"`
	// And are the conditions added to the main one: all hold at once on the same object.
	And []ruleAnd `json:"and"`
}

// ruleAnd is a condition added to a rule, its value in Unit.
type ruleAnd struct {
	Metric string  `json:"metric"`
	Op     string  `json:"op"`
	Value  float64 `json:"value"`
	Unit   string  `json:"unit"`
}

// andWords says the added conditions after the main one: " and broker.process_cpu > 80%", in French " et ...".
func andWords(and []ruleAnd, fr bool) string {
	word := " and "
	if fr {
		word = " et "
	}
	var s string
	for _, c := range and {
		s += word + c.Metric + " " + c.Op + " " + ruleValue(c.Value, c.Unit, fr)
	}
	return s
}

// vsWords says what a relative rule compares with: "yesterday", "an hour earlier"; in French
// "hier", "une heure plus tôt" (the words of the interface, rule.vs.* in i18n.ts).
func vsWords(vs string, fr bool) string {
	switch {
	case vs == "peers" && fr:
		return "aux autres brokers du rack" // after "par rapport " (à + les)
	case vs == "peers":
		return "the other brokers of the rack"
	case vs == "1h" && fr:
		return "une heure plus tôt"
	case vs == "1h":
		return "an hour earlier"
	case fr:
		return "hier"
	}
	return "yesterday"
}

// signed writes a variation in %, with its sign: "-75%", "+300%"; fr writes the space before the sign of percent.
func signed(change float64, fr bool) string {
	s := strconv.FormatFloat(math.Round(change), 'f', 0, 64)
	if change > 0 {
		s = "+" + s
	}
	if fr {
		return s + " %"
	}
	return s + "%"
}

// relativeCondition words a relative rule: "topic.produced fell by more than 50% compared with
// yesterday", in French "topic.produced a chuté de plus de 50 % par rapport à hier". A
// threshold that is not a fall under zero or a rise over it is the variation, compared as it is.
func relativeCondition(r *ruleOf, fr bool) string {
	n := strconv.FormatFloat(math.Abs(r.Value), 'f', -1, 64)
	pct, ref, against := n+"%", vsWords(r.Vs, fr), " compared with "
	atLeast := r.Op == "<=" || r.Op == ">="
	if fr {
		n = strings.Replace(n, ".", ",", 1)
		pct, against = n+" %", " par rapport à "
		if r.Vs == "peers" {
			against = " par rapport "
		}
	}
	fell, rose := (r.Op == "<" || r.Op == "<=") && r.Value < 0, (r.Op == ">" || r.Op == ">=") && r.Value > 0
	var s string
	switch {
	case fell && fr && atLeast:
		s = r.Metric + " a chuté d’au moins " + pct
	case fell && fr:
		s = r.Metric + " a chuté de plus de " + pct
	case fell && atLeast:
		s = r.Metric + " fell by at least " + pct
	case fell:
		s = r.Metric + " fell by more than " + pct
	case rose && fr && atLeast:
		s = r.Metric + " a augmenté d’au moins " + pct
	case rose && fr:
		s = r.Metric + " a augmenté de plus de " + pct
	case rose && atLeast:
		s = r.Metric + " rose by at least " + pct
	case rose:
		s = r.Metric + " rose by more than " + pct
	case fr:
		s = r.Metric + " : variation " + r.Op + " " + signed(r.Value, true)
	default:
		s = r.Metric + ": change " + r.Op + " " + signed(r.Value, false)
	}
	return s + against + ref
}

// relativeReading words the reading of an object of a relative rule, with its reference and its
// variation: "120 messages/s against 480 messages/s yesterday at the same time (-75%)".
func relativeReading(r *ruleOf, reading, reference float64, fr bool) string {
	return relativeReadingWith(r, reading, reference, fr, func(v float64) string { return ruleValue(v, r.Unit, fr) })
}

// relativeReadingWith is relativeReading with the values written by say: the webhook keeps the units of the metrics, the clear text says them in words.
func relativeReadingWith(r *ruleOf, reading, reference float64, fr bool, say func(float64) string) string {
	against, when := " against ", vsWords(r.Vs, false)
	if fr {
		against, when = " contre ", vsWords(r.Vs, true)
	}
	sep := " "
	switch r.Vs {
	case "peers": // the median of the others, at the same reading
		sep, when = ", the median of "+when, ""
		if fr {
			sep = ", la médiane des autres brokers du rack"
		}
	case "1h":
	default:
		when += " at the same time"
		if fr {
			when = "hier à la même heure"
		}
	}
	// A rate is read in the last slice of 5 minutes that is over, and compared with the same slice: it is
	// neither the speed of this very moment (the topic's own figure) nor the mean of the window of a curve.
	slice := ""
	if r.Unit == "messages/s" {
		slice = " over 5 min"
		if fr {
			slice = " sur 5 min"
		}
	}
	s := say(reading) + slice + against + say(reference)
	if sep == " " {
		s += sep + when
	} else {
		s += sep
	}
	if reference > 0 {
		s += " (" + signed((reading-reference)/reference*100, fr) + ")"
	}
	return s
}

// condition writes what a rule compares: "broker.network_idle < 0.3 ratio for 5 min". Empty without
// a rule (a method on a nil pointer, so that the problems of the other kinds can ask).
func (r *ruleOf) condition() string {
	if r == nil {
		return ""
	}
	s := fmt.Sprintf("%s %s %s %s", r.Metric, r.Op, strconv.FormatFloat(r.Value, 'g', -1, 64), r.Unit)
	if r.Vs != "" {
		s = relativeCondition(r, false)
		if r.Floor > 0 {
			s += ", ignored when the reference is under " + ruleValue(r.Floor, r.Unit, false)
		}
	}
	s += andWords(r.And, false)
	if r.For > 0 {
		s += " for " + shortDuration(time.Duration(r.For)*time.Millisecond, false)
	}
	return s
}

// ruleScreen is the screen of the objects of a rule, by the scope of its metric: the page of a
// broker, the zoom on a host, a group or a topic.
func ruleScreen(r *ruleOf) string {
	if r != nil {
		switch scope, _, _ := strings.Cut(r.Metric, "."); scope {
		case "broker":
			return "/b/"
		case "host":
			return "/m/"
		case "group":
			return "/g/"
		}
	}
	return "/t/"
}

// shortDuration writes a delay in the units of the interface (duration in format.ts) without cutting what is under a unit: "45 s",
// "5 min", "1 min 30 s", "1 h", "1 h 30 min", "2 j 3 h" ("2 d 3 h" in English).
func shortDuration(d time.Duration, fr bool) string {
	s := int(d.Round(time.Second) / time.Second)
	day := "d"
	if fr {
		day = "j"
	}
	var parts []string
	for _, u := range []struct {
		n    int
		unit string
	}{{86400, day}, {3600, "h"}, {60, "min"}, {1, "s"}} {
		if n := s / u.n; n > 0 {
			parts = append(parts, strconv.Itoa(n)+" "+u.unit)
			s -= n * u.n
		}
	}
	if len(parts) == 0 {
		return "0 s"
	}
	return strings.Join(parts, " ")
}

// ruleValue words a value in the unit of its metric: a ratio as a share, bytes in binary units, a
// delay in seconds, minutes or hours. fr writes the decimal comma and the narrow space.
func ruleValue(v float64, unit string, fr bool) string {
	dec := func(x float64, digits int) string {
		s := strconv.FormatFloat(x, 'f', digits, 64)
		if digits > 0 {
			s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
		}
		if fr {
			s = strings.Replace(s, ".", ",", 1)
		}
		return s
	}
	pct := "%"
	if fr {
		pct = " %"
	}
	switch unit {
	case "messages/s":
		// As the interface writes a rate: one decimal under 10, none above.
		if math.Abs(v) < 10 {
			return dec(v, 1) + " " + unit
		}
		return dec(v, 0) + " " + unit
	case "ratio":
		return dec(v*100, 1) + pct
	case "bytes", "bytes/s":
		per := ""
		if unit == "bytes/s" {
			per = "/s"
		}
		units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
		if fr {
			units = []string{"o", "Kio", "Mio", "Gio", "Tio"}
		}
		i := 0
		for a := math.Abs(v); a >= 1024 && i < len(units)-1; a /= 1024 {
			v /= 1024
			i++
		}
		return dec(v, 1) + " " + units[i] + per
	case "seconds":
		switch {
		case v < 120:
			return dec(v, 0) + " s"
		case v < 7200:
			return dec(v/60, 0) + " min"
		default:
			return dec(v/3600, 1) + " h"
		}
	}
	if unit == "" {
		return dec(v, 2)
	}
	return dec(v, 2) + " " + unit
}

// conditionIn words the condition of a rule with its value in the unit of the metric.
func conditionIn(r *ruleOf, fr bool) string {
	if r == nil {
		return ""
	}
	s := r.Metric + " " + r.Op + " " + ruleValue(r.Value, r.Unit, fr)
	if r.Vs != "" {
		s = relativeCondition(r, fr)
	}
	s += andWords(r.And, fr)
	if r.For > 0 {
		word := " for "
		if fr {
			word = " pendant "
		}
		s += word + shortDuration(time.Duration(r.For)*time.Millisecond, fr)
	}
	return s
}

// ruleOfIssue is the rule of a problem of the engine (diag.RuleInfo) as the helpers above take it.
func ruleOfIssue(iss diag.Issue) *ruleOf {
	if iss.Rule == nil {
		return nil
	}
	out := &ruleOf{Metric: iss.Rule.Metric, Op: iss.Rule.Op, Value: iss.Rule.Value, Unit: iss.Rule.Unit, For: iss.Rule.For, Vs: iss.Rule.Vs, Floor: iss.Rule.Floor}
	for _, c := range iss.Rule.And {
		out.And = append(out.And, ruleAnd{Metric: c.Metric, Op: c.Op, Value: c.Value, Unit: c.Unit})
	}
	return out
}

// ruleObjects names what the objects of a rule are, by the scope of its metric.
func ruleObjects(r *ruleOf) (one, many string) {
	switch ruleScreen(r) {
	case "/b/":
		return "broker", "brokers"
	case "/m/":
		return "host", "hosts"
	case "/g/":
		return "group", "groups"
	}
	return "topic", "topics"
}

// writesSentence says an alert of the writes with its broker and the brokers that wait, never the bare condition: "Broker 5 makes 8
// brokers wait, 55 ms per write." Correlation only: what the verdict of the writes says. Empty when the problem is not one of the writes
// or says no time.
func writesSentence(iss diag.Issue, fr bool) string {
	return writesSentenceWith(iss, fr, func(v float64) string { return ruleValue(v, "ms", fr) })
}

// writesSentenceWith is writesSentence with the time written by duration: the clear text puts the thousands apart in it, and only in it
// (the number of a broker is not a quantity).
func writesSentenceWith(iss diag.Issue, fr bool, duration func(float64) string) string {
	r := ruleOfIssue(iss)
	if r == nil || len(iss.Items) == 0 || iss.Items[0].Reading == nil {
		return ""
	}
	v := *iss.Items[0].Reading
	if v >= 10 {
		v = math.Round(v) // as the screens say it: 38 ms, not 38.11 ms
	}
	ms := duration(v)
	say := func(en, f string) string {
		if fr {
			return f
		}
		return en
	}
	if iss.Subject == "writes_throttled" {
		return say("Producers are throttled: "+ms+" per write ("+which(iss, "broker", "brokers")+").", "Producteurs bridés : "+ms+" par écriture ("+whichFR(iss, "broker", false)+").")
	}
	if iss.Subject != "slow_writes" {
		return ""
	}
	if iss.Total > 1 {
		return say(fmt.Sprintf("Slow writes: %d brokers, %s at most.", iss.Total, ms), fmt.Sprintf("Écritures lentes : %s brokers, %s au plus.", frInt(iss.Total), ms))
	}
	id := iss.Items[0].Name
	// The cause of the cluster is said only of the broker it is about: the alert of another broker does not take it.
	if w := iss.Writes; w != nil {
		switch {
		case w.Broker == nil && w.Step == "copies":
			return say("Broker "+id+": waits for its copies, "+ms+" per write.", "Broker "+id+" : attend ses copies, "+ms+" par écriture.")
		case w.Broker != nil && strconv.Itoa(int(*w.Broker)) == id:
			// The time is that of the whole write, not of the step: the step is said as where most of it goes.
			switch w.Step {
			case "copies":
				n := 0
				for _, b := range w.Waiting {
					if strconv.Itoa(int(b)) != id {
						n++
					}
				}
				switch {
				case n == 0:
					return say("Broker "+id+": waits for its copies, "+ms+" per write.", "Broker "+id+" : attend ses copies, "+ms+" par écriture.")
				case n == 1:
					return say("Broker "+id+" makes 1 broker wait, "+ms+" per write.", "Le broker "+id+" fait attendre 1 broker, "+ms+" par écriture.")
				}
				return say(fmt.Sprintf("Broker %s makes %d brokers wait, %s per write.", id, n, ms), fmt.Sprintf("Le broker %s fait attendre %d brokers, %s par écriture.", id, n, ms))
			case "queue":
				return say("Broker "+id+": "+ms+" per write, mostly in its queue.", "Broker "+id+" : "+ms+" par écriture, surtout en file d’attente.")
			case "leader":
				return say("Broker "+id+": "+ms+" per write, mostly on its own side.", "Broker "+id+" : "+ms+" par écriture, surtout chez lui.")
			case "response":
				return say("Broker "+id+": "+ms+" per write, mostly the response.", "Broker "+id+" : "+ms+" par écriture, surtout la réponse.")
			}
		}
	}
	// No cause said of this broker: the time of the alert may be another broker's, held by the 5 minutes of the return to calm.
	return say("Slow writes around broker "+id+": "+ms+" per write when last over the limit.", "Écritures lentes autour du broker "+id+" : "+ms+" par écriture au dernier dépassement.")
}

func ruleHeadline(iss diag.Issue) string {
	if s := writesSentence(iss, false); s != "" {
		return s
	}
	one, many := ruleObjects(ruleOfIssue(iss))
	return fmt.Sprintf("The rule %s is crossed: %s (%s).", iss.Subject, conditionIn(ruleOfIssue(iss), false), which(iss, one, many))
}

func ruleHeadlineFR(iss diag.Issue) string {
	if s := writesSentence(iss, true); s != "" {
		return s
	}
	r := ruleOfIssue(iss)
	one, many := ruleObjects(r)
	obj := fmt.Sprintf("%s %s", frInt(iss.Total), map[string]string{"brokers": "brokers", "hosts": "machines", "groups": "consumer groups", "topics": "topics"}[many])
	if iss.Total == 1 && len(iss.Items) == 1 {
		obj = map[string]string{"broker": "broker", "host": "machine", "group": "consumer group", "topic": "topic"}[one] + " " + iss.Items[0].Name
	}
	return fmt.Sprintf("La règle %s est franchie : %s (%s).", iss.Subject, conditionIn(r, true), obj)
}

// ruleFacts gives the figures of a rule that is crossed: the rule, then its worst objects, each
// with its reading and the link of its screen.
func (d *diagnosing) ruleFacts(iss diag.Issue, home string) []store.Fact {
	r := ruleOfIssue(iss)
	d.fact("Rule", d.say(iss.Subject+": ", iss.Subject+" : ")+conditionIn(r, d.fr), "")
	screen := ruleScreen(r)
	var plain []store.Fact
	d.first(iss, func(it diag.Item) {
		name := it.Name
		if screen == "/m/" {
			name, _, _ = strings.Cut(name, ":")
		}
		value := ""
		if it.Reading != nil && r != nil {
			value = ruleValue(*it.Reading, r.Unit, d.fr)
			if r.Vs != "" && it.Ref != nil {
				value = relativeReading(r, *it.Reading, *it.Ref, d.fr)
			}
		}
		if it.Unmeasured {
			// The last value, said as such: the object is still in the problem, nothing measures it now.
			value += d.say(", no longer measured", ", plus mesuré")
			if it.MeasuredAt > 0 {
				at := time.UnixMilli(it.MeasuredAt).UTC().Format("2006-01-02 15:04 MST")
				value += d.say(" since "+at, " depuis "+at)
			}
		}
		if r != nil && it.Added != nil {
			// What each added condition measured on the object: "; broker.network_idle 12%".
			for i, c := range r.And {
				if i < len(*it.Added) {
					value += "; " + c.Metric + " " + ruleValue((*it.Added)[i], c.Unit, d.fr)
				}
			}
		}
		label := it.Name
		if screen == "/b/" {
			label = "Broker " + it.Name
		}
		d.fact(label, value, home+screen+esc(name))
		if v := d.plainItemValue(r, it); v != "" {
			plain = append(plain, store.Fact{Label: d.label(label), Value: v})
		}
	})
	if n := iss.Total - len(plain); n > 0 && len(plain) > 0 {
		plain = append(plain, store.Fact{Label: d.say("Others", "Autres"), Value: d.num(int64(n))})
	}
	return plain
}
