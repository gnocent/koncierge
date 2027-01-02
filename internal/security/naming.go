package security

import (
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode/utf8"
)

// NameRules are the rules of `ssl.principal.mapping.rules` of a listener: the text that Kafka
// applies to the name of a certificate (CertName.String) to get the name of the principal. The
// first rule that covers the whole name wins, and no rule that does is a refused connection.
//
// Kafka reads the expressions as Java does. What Go reads in another way, or cannot read, is not
// guessed: the rule says why it cannot be computed (Unreadable), and a name that reaches it is
// Unreadable too.
type NameRules struct {
	rules []nameRule
}

type nameRule struct {
	def          bool // DEFAULT: the name itself
	lower, upper bool
	fold         bool // the expression ignores the case, somewhere
	text         string
	patWhy       string // why the expression cannot be computed; "" when it can
	replWhy      string // why the replacement cannot, when the expression takes a name
	whole, find  *regexp.Regexp
	groups       int
	repl         []replPart
	back         ruleBack // what CanGive reads of it
}

// A replPart is a text, or the group of the expression that Java's replacement puts (group >= 0).
type replPart struct {
	text  string
	group int
}

// NameOutcome says how the rules received a name.
type NameOutcome int

const (
	NameGiven      NameOutcome = iota // a rule took the name and gave Name
	NameRefused                       // no rule covers the name: Kafka refuses the connection
	NameUnreadable                    // a rule that cannot be computed stands before any that takes the name
)

// A NameResult is what the rules do with the name of a certificate. Rule is the position of the
// rule that took it, from 1 (DEFAULT counts as a rule), 0 when none did.
type NameResult struct {
	Outcome NameOutcome
	Name    string
	Rule    int
	Why     string
}

// ParseNameRules reads the text of `ssl.principal.mapping.rules`, which is "DEFAULT" when the
// setting is missing. An invalid text is an error: Kafka would not start with it. An expression
// that Kafka accepts and that cannot be computed here is not: see Unreadable.
func ParseNameRules(text string) (NameRules, error) {
	var out NameRules
	s := strings.TrimSpace(text)
	for i := 0; ; {
		for i < len(s) && strings.IndexByte(" \t\n\v\f\r", s[i]) >= 0 {
			i++
		}
		j := strings.IndexByte(s[i:], ',')
		if j < 0 {
			j = len(s) - i
		}
		token := s[i : i+j]
		if rest, ok := strings.CutPrefix(s[i:], "RULE:"); ok {
			p, n, ok := slashed(rest, 0)
			if !ok {
				return NameRules{}, fmt.Errorf("invalid rule: %q", s[i:])
			}
			r, n2, ok := slashed(rest, n)
			if !ok {
				return NameRules{}, fmt.Errorf("invalid rule: %q", s[i:])
			}
			tail := rest[n2:]
			if k := strings.IndexByte(tail, ','); k >= 0 {
				tail = tail[:k]
			}
			flag := strings.TrimRight(tail, " \t\n\v\f\r")
			if flag != "" && flag != "L" && flag != "U" {
				return NameRules{}, fmt.Errorf("invalid rule: %q, unmatched substring: %q", s[i:], flag)
			}
			token = "RULE:" + rest[:n2] + flag
			out.rules = append(out.rules, newNameRule(token, p, r, flag))
			i += len("RULE:") + n2 + len(tail)
		} else {
			switch strings.TrimRight(token, " \t\n\v\f\r") {
			case "DEFAULT":
				out.rules = append(out.rules, nameRule{def: true, text: "DEFAULT"})
			case "": // an empty rule is ignored
			default:
				return NameRules{}, fmt.Errorf("invalid rule: %q", token)
			}
			i += j
		}
		if i >= len(s) {
			return out, nil
		}
		i++ // the comma
	}
}

// slashed reads from s[from:] a text that a slash ends, where a backslash escapes the next
// character, and gives the text and the position after the slash.
func slashed(s string, from int) (string, int, bool) {
	for i := from; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if i+1 >= len(s) {
				return "", 0, false
			}
			i++
		case '/':
			return s[from:i], i + 1, true
		}
	}
	return "", 0, false
}

func newNameRule(text, pat, repl, flag string) nameRule {
	r := nameRule{text: text, lower: flag == "L", upper: flag == "U"}
	if r.patWhy, r.fold = javaReadsDifferently(pat); r.patWhy == "" {
		syn, err := syntax.Parse(pat, syntax.Perl)
		if err != nil {
			r.patWhy = "the expression is refused by Go: " + err.Error()
		} else if r.find, err = regexp.Compile(pat); err != nil {
			r.patWhy = "the expression is refused by Go: " + err.Error()
		} else if r.whole, err = regexp.Compile(`\A(?:` + pat + `)\z`); err != nil {
			r.patWhy = "the expression is refused by Go: " + err.Error()
		} else if r.find.MatchString("") {
			r.patWhy = "the expression accepts the empty text, which Java replaces twice"
		} else if repeatsNothing(syn) {
			r.patWhy = "the expression repeats a group that accepts the empty text: Java keeps the last one, empty, and Go the one before"
		} else {
			r.groups = r.find.NumSubexp()
			if r.repl, r.replWhy = parseReplacement(repl, r.groups); r.replWhy == "" {
				r.back = newRuleBack(syn.Simplify(), r.repl)
			}
		}
	}
	return r
}

// foldedToASCII are the letters that Go takes for an s and a k when the case is ignored. Java ignores the
// case of the ASCII letters alone (without the flag u, which is not read here).
const foldedToASCII = "\u017f\u212a"

// lineBreaks are what Java's dot does not cross and its dollar may stand before; Go knows the first alone.
const lineBreaks = "\n\r\u0085\u2028\u2029"

// javaReadsDifferently finds in an expression what Go reads in another way than Java, or does not
// read: a class inside a class or `&&`, a back reference, an octal character, a flag that Go spells
// otherwise, a word boundary, the case of a letter that is not ASCII. fold says that the case is ignored.
func javaReadsDifferently(p string) (why string, fold bool) {
	inClass := false
	beyond := strings.IndexFunc(p, func(r rune) bool { return r >= utf8.RuneSelf }) >= 0
	for i := 0; i < len(p); i++ {
		switch c := p[i]; {
		case c == '\\' && i+1 < len(p):
			i++
			switch d := p[i]; {
			case d >= '1' && d <= '9':
				return "the expression has a back reference", false
			case strings.IndexByte("0vbBhHRXGQEkN", d) >= 0:
				return `the expression uses \` + string(d) + ", which Java reads in another way", false
			case d == 'x' || d == 'p' || d == 'P':
				beyond = true
			}
		case inClass && c == '[':
			return "the expression has a class inside a class", false
		case inClass && c == '&' && i+1 < len(p) && p[i+1] == '&':
			return "the expression has && in a class, which Java reads as an intersection", false
		case inClass && c == ']':
			inClass = false
		case !inClass && c == '[':
			inClass = true
			if i+1 < len(p) && p[i+1] == '^' {
				i++
			}
			if i+1 < len(p) && p[i+1] == ']' {
				i++
			}
		case !inClass && c == '(' && i+2 < len(p) && p[i+1] == '?':
			for j := i + 2; j < len(p) && strings.IndexByte(":)>=!<", p[j]) < 0; j++ {
				if strings.IndexByte("Uudx", p[j]) >= 0 {
					return "the expression has a flag that Java reads in another way", false
				}
				fold = fold || p[j] == 'i'
			}
		}
	}
	if fold && beyond {
		return "the expression ignores the case of letters that are not ASCII, which Java does not", false
	}
	return "", fold
}

// repeatsNothing says that an expression repeats a part that holds a group and accepts the empty text.
func repeatsNothing(re *syntax.Regexp) bool {
	switch re.Op {
	case syntax.OpStar, syntax.OpPlus, syntax.OpRepeat:
		if s := re.Sub[0]; s.MaxCap() > 0 && acceptsNothing(s) {
			return true
		}
	}
	return slices.ContainsFunc(re.Sub, repeatsNothing)
}

func acceptsNothing(re *syntax.Regexp) bool {
	switch re.Op {
	case syntax.OpNoMatch, syntax.OpCharClass, syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		return false
	case syntax.OpLiteral:
		return len(re.Rune) == 0
	case syntax.OpCapture, syntax.OpPlus:
		return acceptsNothing(re.Sub[0])
	case syntax.OpRepeat:
		return re.Min == 0 || acceptsNothing(re.Sub[0])
	case syntax.OpConcat:
		return !slices.ContainsFunc(re.Sub, func(s *syntax.Regexp) bool { return !acceptsNothing(s) })
	case syntax.OpAlternate:
		return slices.ContainsFunc(re.Sub, acceptsNothing)
	}
	return true // a star, an option, or what stands between two characters
}

// parseReplacement reads the replacement of a rule as Kafka gives it to Java (measured against Kafka
// 4.4.0): `$n` is a group, when its first digit names one (above the last group it is the text
// itself), a backslash escapes the next character.
func parseReplacement(s string, groups int) ([]replPart, string) {
	var parts []replPart
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			parts = append(parts, replPart{text: text.String(), group: -1})
			text.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\':
			if i+1 >= len(s) {
				return nil, "the replacement ends with a backslash, which Java refuses"
			}
			if s[i+1] == '$' {
				return nil, `the replacement has \$, which Kafka rewrites before Java reads it`
			}
			_, size := utf8.DecodeRuneInString(s[i+1:])
			text.WriteString(s[i+1 : i+1+size])
			i += size
		case c == '$':
			// Kafka escapes a dollar whose first digit is above the last group (the text itself); Java
			// takes the first digit otherwise, then the next ones while they still name a group.
			if i+1 >= len(s) || s[i+1] < '0' || s[i+1] > '9' {
				return nil, "the replacement has a $ that no digit follows"
			}
			n := int(s[i+1] - '0')
			if n > groups {
				if groups == 0 {
					return nil, "the replacement reads a group that the expression does not have, which Java refuses"
				}
				text.WriteString(s[i : i+2])
				i++
				continue
			}
			k := i + 2
			for k < len(s) && s[k] >= '0' && s[k] <= '9' && n*10+int(s[k]-'0') <= groups {
				n, k = n*10+int(s[k]-'0'), k+1
			}
			flush()
			parts = append(parts, replPart{group: n})
			i = k - 1
		default:
			text.WriteByte(c)
		}
	}
	flush()
	return parts, ""
}

// Unreadable gives the first rule (from 1) that cannot be computed, and why; 0 when all can.
func (r NameRules) Unreadable() (int, string) {
	for i, x := range r.rules {
		if x.patWhy != "" {
			return i + 1, x.patWhy
		}
		if x.replWhy != "" {
			return i + 1, x.replWhy
		}
	}
	return 0, ""
}

// RuleText gives the text of the rule at a position from 1, as Result.Rule counts; "" when there is none.
func (r NameRules) RuleText(n int) string {
	if n < 1 || n > len(r.rules) {
		return ""
	}
	return r.rules[n-1].text
}

// OnlyDefault tells that the rules are DEFAULT alone (or nothing): the name of a certificate, written
// as Kafka does, or a refusal.
func (r NameRules) OnlyDefault() bool {
	for _, x := range r.rules {
		if !x.def {
			return false
		}
	}
	return true
}

// Apply gives the name that the rules make of the name of a certificate, as CertName.String writes it.
func (r NameRules) Apply(dn string) NameResult {
	for i, x := range r.rules {
		name, took, why := x.apply(dn)
		switch {
		case why != "":
			return NameResult{Outcome: NameUnreadable, Rule: i + 1, Why: why}
		case took:
			return NameResult{Outcome: NameGiven, Name: name, Rule: i + 1}
		}
	}
	return NameResult{Outcome: NameRefused}
}

func (x nameRule) apply(dn string) (name string, took bool, why string) {
	if x.def {
		return dn, true, ""
	}
	if x.patWhy != "" {
		return "", false, x.patWhy
	}
	if strings.ContainsAny(dn, lineBreaks) {
		return "", false, "the name has a line break, which Java and Go do not read in the same way"
	}
	if x.fold && strings.ContainsAny(dn, foldedToASCII) {
		return "", false, "the name has a letter that Go takes for an ASCII one when the case is ignored, and Java does not"
	}
	if !x.whole.MatchString(dn) {
		return "", false, ""
	}
	if x.replWhy != "" {
		return "", false, x.replWhy
	}
	var b strings.Builder
	last := 0
	for _, m := range x.find.FindAllStringSubmatchIndex(dn, -1) {
		b.WriteString(dn[last:m[0]])
		for _, p := range x.repl {
			if p.group < 0 {
				b.WriteString(p.text)
			} else if m[2*p.group] >= 0 {
				b.WriteString(dn[m[2*p.group]:m[2*p.group+1]])
			}
		}
		last = m[1]
	}
	b.WriteString(dn[last:])
	name = b.String()
	if x.lower || x.upper {
		for i := 0; i < len(name); i++ {
			if name[i] >= utf8.RuneSelf {
				return "", false, "the result has a letter that is not ASCII, which Java changes the case of in its own way"
			}
		}
		if x.lower {
			name = strings.ToLower(name)
		} else {
			name = strings.ToUpper(name)
		}
	}
	return name, true, ""
}
