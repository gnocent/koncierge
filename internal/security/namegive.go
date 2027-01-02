package security

import (
	"maps"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Gives says whether a listener can give a name to a client.
type Gives string

const (
	GivesYes      Gives = "yes"      // proven: a certificate is known that gets it
	GivesNo       Gives = "no"       // proven: no certificate gets it
	GivesUnproven Gives = "unproven" // neither
	GivesUnknown  Gives = "unknown"  // a rule cannot be computed
)

// A Possibility is the answer of a listener about a name. When the name has the form of a
// certificate, Name and Rule say what the certificate of that very name gets (Name is empty when it
// is refused); otherwise, the name and the rule that gives it. Why names the certificate found, or
// what is not computed.
type Possibility struct {
	Gives Gives
	Name  string
	Rule  int
	Why   string
}

// CanGive says whether a listener with these rules can give the name to a client. Nothing is
// inverted: each answer that is not "unproven" is a proof, since "no" is an accusation (the ACLs of
// a name that no one can get are said to serve nothing).
//
//   - yes: the rules, applied in order, turn a certificate that is known into this name. It is the
//     certificate of that very name, or one that an expression makes (see ruleBack.made).
//   - no: each rule is excluded (see excluded). DEFAULT gives a name to the certificate of that name
//     alone, which was tried first, and never a name without an equals sign.
//
// The certificates whose name holds a line break are left out of the proof, which was checked against
// what the class of Kafka answers to rules and names drawn at random (testdata/naming-java.txt keeps some).
func (r NameRules) CanGive(name string) Possibility {
	p := Possibility{Gives: GivesUnproven}
	excluded := name != "" && strings.IndexFunc(name, unicode.IsControl) < 0 && !strings.ContainsAny(name, lineBreaks)
	own, err := ParseCertName(name)
	if err == nil {
		res := r.Apply(own.String())
		p.Name, p.Rule = res.Name, res.Rule
		switch {
		case res.Outcome == NameGiven && res.Name == name:
			p.Gives = GivesYes
			return p
		case res.Outcome == NameUnreadable: // the certificate of that very name may get it
			excluded, p.Gives, p.Why = false, GivesUnknown, res.Why
		}
	}
	tries := maxTries
	for _, x := range r.rules {
		if x.def {
			// A name with an equals sign that is not read as the one of a certificate: Java may know better.
			excluded = excluded && (err == nil || !strings.Contains(name, "="))
			continue
		}
		if x.patWhy != "" || x.replWhy != "" {
			continue
		}
		ways, all := x.contents(name)
		if w, rule, ok := r.witness(x, ways, name, &tries); ok {
			p.Gives, p.Why = GivesYes, "the certificate "+w
			if err != nil {
				p.Name, p.Rule = name, rule
			}
			return p
		}
		excluded = excluded && all && x.excluded(ways)
	}
	if n, why := r.Unreadable(); n > 0 {
		p.Gives, p.Why = GivesUnknown, why
		if err != nil {
			p.Rule = n
		}
	} else if excluded {
		p.Gives = GivesNo
	}
	return p
}

// ruleBack is what is read of an expression to go from a name back to a certificate.
type ruleBack struct {
	toEnd    bool                   // what the expression takes goes to the end of the name of the certificate: nothing is left beside the replacement
	afterKey map[int]bool           // the groups that always begin right after an equals sign
	group    map[int]*regexp.Regexp // the expression of each group of the replacement, alone
	made     [][]replPart           // names of certificates that the expression takes, the groups of the replacement left open
}

func newRuleBack(syn *syntax.Regexp, repl []replPart) ruleBack {
	b := ruleBack{toEnd: toTheEnd(syn), afterKey: map[int]bool{}, group: map[int]*regexp.Regexp{}}
	for _, p := range repl {
		if p.group < 1 || b.group[p.group] != nil {
			continue
		}
		if g := groupOf(syn, p.group); g != nil {
			if re, err := regexp.Compile(`\A(?:` + g.String() + `)\z`); err == nil {
				b.group[p.group] = re
			}
		}
		var before []rune
		runesBefore(syn, p.group, 0, &before)
		b.afterKey[p.group] = len(before) > 0 && strings.Trim(string(before), "=") == ""
	}
	b.made = madeNames(syn, repl)
	return b
}

const (
	maxWays     = 256    // ways to cut a name along a replacement
	maxCutSteps = 20_000 // steps to find them
	maxTries    = 500    // certificates tried for a name, all rules together
	maxTried    = 400    // texts made of an expression
	maxMade     = 40     // and how many are kept, which are the name of a certificate
)

// contents gives what each group of the replacement must hold for the rule to write the name: each
// way to cut the name along the replacement. all is false when some may be missing.
func (x nameRule) contents(name string) (ways []map[int]string, all bool) {
	text := func(s string) string { return s }
	if x.lower || x.upper {
		beyond := func(s string) bool { return strings.IndexFunc(s, func(r rune) bool { return r >= utf8.RuneSelf }) >= 0 }
		if beyond(name) || slices.ContainsFunc(x.repl, func(p replPart) bool { return beyond(p.text) }) {
			return nil, false // Java's own case
		}
		if text = strings.ToLower; x.upper {
			text = strings.ToUpper
		}
		if text(name) != name {
			return nil, true
		}
	}
	if !x.back.toEnd {
		return nil, false
	}
	all = true
	steps, held := 0, map[int]string{}
	var cut func(parts []replPart, rest string)
	cut = func(parts []replPart, rest string) {
		if steps++; steps > maxCutSteps || len(ways) >= maxWays {
			all = false
			return
		}
		if len(parts) == 0 {
			if rest == "" {
				ways = append(ways, maps.Clone(held))
			}
			return
		}
		p := parts[0]
		if p.group < 0 {
			if after, ok := strings.CutPrefix(rest, text(p.text)); ok {
				cut(parts[1:], after)
			}
			return
		}
		if s, ok := held[p.group]; ok {
			if after, ok := strings.CutPrefix(rest, s); ok {
				cut(parts[1:], after)
			}
			return
		}
		for i := 0; i <= len(rest) && all; i++ {
			if len(parts) == 1 {
				i = len(rest)
			}
			if i < len(rest) && !utf8.RuneStart(rest[i]) {
				continue
			}
			held[p.group] = rest[:i]
			cut(parts[1:], rest[i:])
		}
		delete(held, p.group)
	}
	cut(x.repl, name)
	return ways, all
}

// excluded proves that no certificate fills the groups in one of these ways:
//   - the expression of the group does not take the text (an empty one may come of a group that took no
//     part; with L or U the text is not the one that the group held; a letter that Go folds and Java
//     does not proves nothing);
//   - the group begins right after an equals sign, so in a value, where Java escapes each equals sign,
//     and the text begins with the key of an attribute ("CN=a" cannot follow "CN=").
func (x nameRule) excluded(ways []map[int]string) bool {
	for _, held := range ways {
		possible := true
		for g, s := range held {
			re := x.back.group[g]
			judged := re != nil && s != "" && !x.lower && !x.upper && !(x.fold && strings.ContainsAny(s, foldedToASCII))
			if judged && !re.MatchString(s) || x.back.afterKey[g] && beginsInKey(s) {
				possible = false
			}
		}
		if possible {
			return false
		}
	}
	return true
}

// beginsInKey says that the first separator of a text that no backslash escapes is an equals sign.
func beginsInKey(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '=':
			return true
		case ',', '+':
			return false
		}
	}
	return false
}

// witness looks, among the names that the expression of x makes, filled in each of the ways, for the
// one of a certificate that the rules, applied in order, turn into the name. tries is what is left to try.
func (r NameRules) witness(x nameRule, ways []map[int]string, name string, tries *int) (string, int, bool) {
	for _, held := range ways {
		for _, made := range x.back.made {
			if *tries--; *tries < 0 {
				return "", 0, false
			}
			cert := fill(made, func(g int) string { return held[g] })
			if !isCertName(cert) {
				continue
			}
			if res := r.Apply(cert); res.Outcome == NameGiven && res.Name == name {
				return cert, res.Rule, true
			}
		}
	}
	return "", 0, false
}

func fill(parts []replPart, held func(int) string) string {
	var b strings.Builder
	for _, p := range parts {
		if p.group < 0 {
			b.WriteString(p.text)
		} else {
			b.WriteString(held(p.group))
		}
	}
	return b.String()
}

// isCertName says that a text is the name of a certificate, as Java writes it.
func isCertName(s string) bool {
	n, err := ParseCertName(s)
	return err == nil && n.String() == s
}

// toTheEnd says that a match which begins the name of a certificate goes to its end: a dot alone does not
// prove it, it stops at a line break.
func toTheEnd(re *syntax.Regexp) bool {
	switch re.Op {
	case syntax.OpEndText:
		return true
	case syntax.OpStar, syntax.OpPlus:
		return re.Flags&syntax.NonGreedy == 0 && re.Sub[0].Op == syntax.OpAnyChar
	case syntax.OpCapture, syntax.OpConcat:
		return toTheEnd(re.Sub[len(re.Sub)-1])
	case syntax.OpAlternate:
		for _, s := range re.Sub {
			if !toTheEnd(s) {
				return false
			}
		}
		return true
	}
	return false
}

func groupOf(re *syntax.Regexp, g int) *syntax.Regexp {
	if re.Op == syntax.OpCapture && re.Cap == g {
		return re.Sub[0]
	}
	for _, s := range re.Sub {
		if found := groupOf(s, g); found != nil {
			return found
		}
	}
	return nil
}

// runesBefore adds, for each place of the group g in the expression, the character that always stands
// right before it: 0 when it changes, or when nothing stands there. before is the one that stands
// before re; the character that ends re is returned.
func runesBefore(re *syntax.Regexp, g int, before rune, out *[]rune) rune {
	switch re.Op {
	case syntax.OpLiteral:
		return re.Rune[len(re.Rune)-1]
	case syntax.OpEmptyMatch, syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText, syntax.OpEndText:
		return before
	case syntax.OpCapture:
		if re.Cap == g {
			*out = append(*out, before)
		}
		return runesBefore(re.Sub[0], g, before, out)
	case syntax.OpConcat:
		for _, s := range re.Sub {
			before = runesBefore(s, g, before, out)
		}
		return before
	case syntax.OpAlternate:
		last := runesBefore(re.Sub[0], g, before, out)
		for _, s := range re.Sub[1:] {
			if runesBefore(s, g, before, out) != last {
				last = 0
			}
		}
		return last
	}
	for _, s := range re.Sub { // repeated or optional: what stands before changes
		runesBefore(s, g, 0, out)
	}
	return 0
}

// fillers are what stands for a `.*` of an expression in the names that are made.
var fillers = []string{"", "a", "OU=a", ",OU=a", "OU=a,", "O=a,OU=b"}

// madeNames makes names that an expression takes, the groups of the replacement left open, and keeps
// the ones that are the name of a certificate when the groups hold a word or an attribute.
func madeNames(syn *syntax.Regexp, repl []replPart) [][]replPart {
	open := map[int]bool{}
	for _, p := range repl {
		if p.group >= 0 {
			open[p.group] = true
		}
	}
	var out [][]replPart
	w := &nameMaker{open: open}
	for range maxTried {
		if w.run(syn); !w.failed {
			for _, held := range []string{"a", "CN=a"} {
				if isCertName(fill(w.out, func(int) string { return held })) {
					out = append(out, w.out)
					break
				}
			}
		}
		if len(out) == maxMade || !w.next() {
			break
		}
	}
	return out
}

// nameMaker walks the syntax of an expression and writes a text that it takes, going at each choice
// the way that its sequence of choices says; next goes to the following sequence.
type nameMaker struct {
	open    map[int]bool
	out     []replPart
	failed  bool
	choices []int
	arity   []int
	at      int
}

func (w *nameMaker) run(re *syntax.Regexp) {
	w.out, w.failed, w.arity, w.at = nil, false, w.arity[:0], 0
	if w.open[0] { // $0 is the whole name
		w.out = []replPart{{group: 0}}
		return
	}
	w.emit(re)
}

func (w *nameMaker) write(s string) { w.out = append(w.out, replPart{text: s, group: -1}) }

func (w *nameMaker) pick(n int) int {
	w.arity = append(w.arity, n)
	c := 0
	if w.at < len(w.choices) {
		c = w.choices[w.at]
	}
	w.at++
	return c
}

// next moves to the following sequence of choices, and says false when there is none.
func (w *nameMaker) next() bool {
	for j := len(w.arity) - 1; j >= 0; j-- {
		c := 0
		if j < len(w.choices) {
			c = w.choices[j]
		}
		if c+1 < w.arity[j] {
			next := make([]int, j+1)
			copy(next, w.choices[:min(j, len(w.choices))])
			next[j] = c + 1
			w.choices = next
			return true
		}
	}
	return false
}

func (w *nameMaker) emit(re *syntax.Regexp) {
	switch re.Op {
	case syntax.OpNoMatch:
		w.failed = true
	case syntax.OpLiteral:
		w.write(string(re.Rune))
	case syntax.OpCharClass:
		w.write(string(sampleOfClass(re.Rune)))
	case syntax.OpAnyCharNotNL, syntax.OpAnyChar:
		w.write("a")
	case syntax.OpCapture:
		if w.open[re.Cap] {
			w.out = append(w.out, replPart{group: re.Cap})
		} else {
			w.emit(re.Sub[0])
		}
	case syntax.OpStar, syntax.OpPlus, syntax.OpQuest:
		sub := re.Sub[0]
		if sub.Op == syntax.OpAnyCharNotNL || sub.Op == syntax.OpAnyChar {
			skip := 0
			if re.Op == syntax.OpPlus {
				skip = 1
			}
			w.write(fillers[skip+w.pick(len(fillers)-skip)])
			return
		}
		n := w.pick(2)
		if re.Op == syntax.OpPlus {
			n++
		}
		for ; n > 0; n-- {
			w.emit(sub)
		}
	case syntax.OpConcat:
		for _, s := range re.Sub {
			w.emit(s)
		}
	case syntax.OpAlternate:
		w.emit(re.Sub[w.pick(len(re.Sub))])
	}
}

// sampleOfClass gives a character of a class, a letter when it has one.
func sampleOfClass(ranges []rune) rune {
	for _, c := range "aA0x-._" {
		for i := 0; i+1 < len(ranges); i += 2 {
			if ranges[i] <= c && c <= ranges[i+1] {
				return c
			}
		}
	}
	for i := 0; i+1 < len(ranges); i += 2 {
		for c := max(ranges[i], 0x21); c <= ranges[i+1] && c < 0x7f; c++ {
			return c
		}
	}
	if len(ranges) > 0 {
		return ranges[0]
	}
	return 'a'
}
