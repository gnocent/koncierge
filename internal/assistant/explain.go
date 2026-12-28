package assistant

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"koncierge/web"
)

// The explanations of the screens (web/src/lib/aide/*.json, one per screen, written for the person who
// debuts) and the table of the tree (web/src/lib/tree/*.json) are read here too: the assistant explains a
// screen, zone by zone, from the same words as the screen, and opens a screen with steps that light those
// zones one after the other.

type aideText struct {
	Titre    string `json:"titre"`
	Quoi     string `json:"quoi"`
	Regarder string `json:"regarder"`
	Ensuite  string `json:"ensuite"`
}

type aideZone struct {
	Ancre string   `json:"ancre"`
	Objet string   `json:"objet"`
	FR    aideText `json:"fr"`
	EN    aideText `json:"en"`
}

type aideExplanation struct {
	ID    string            `json:"id"`
	Ecran string            `json:"ecran"`
	Quand map[string]string `json:"quand"`
	Zones []aideZone        `json:"zones"`
	// Outil is the call of a tool that gives the figures as the screen draws them.
	Outil string `json:"outil"`
	// Ouvre is what a guide puts in the address: the drawing whose figures Outil gives (the flow by topics, of the two it explains).
	Ouvre map[string]string `json:"ouvre"`
}

// treeLine is the part of a line of the tree that finds a screen from an address or from its name.
type treeLine struct {
	ID     string            `json:"id"`
	Chemin string            `json:"chemin"`
	Quand  map[string]string `json:"quand"`
	MCP    []string          `json:"mcp"`
	// Requete is the query of the address that the menu opens: the default view of the screen.
	Requete map[string]string `json:"requete"`
}

var (
	treeLines    []treeLine
	explanations []aideExplanation
)

func init() {
	treeLines = loadJSONDir[treeLine](web.Tree(), true)
	explanations = loadJSONDir[aideExplanation](web.Aide(), false)
	known := map[string]bool{}
	for _, l := range treeLines {
		known[l.ID] = true
	}
	seen := map[string]bool{}
	for _, e := range explanations {
		if e.ID == "" || seen[e.ID] || !known[e.Ecran] || len(e.Zones) == 0 {
			panic("aide: the explanation " + e.ID + " has no id, a duplicate id, an unknown screen (" + e.Ecran + ") or no zone")
		}
		seen[e.ID] = true
		anchors := map[string]bool{}
		for _, z := range e.Zones {
			if z.Ancre == "" || anchors[z.Ancre] {
				panic("aide: the explanation " + e.ID + " has an empty or repeated zone " + z.Ancre)
			}
			anchors[z.Ancre] = true
			for _, t := range []aideText{z.FR, z.EN} {
				if t.Titre == "" || t.Quoi == "" || t.Regarder == "" {
					panic("aide: the zone " + z.Ancre + " of " + e.ID + " lacks a title, a what or a look_at in one language")
				}
			}
		}
	}
}

// loadJSONDir reads the JSON files of a folder: an array of T (the tree) or one T each (the explanations), in
// the order of the names. A file that does not read is a mistake of the build, not of a person.
func loadJSONDir[T any](dir fs.FS, array bool) []T {
	entries, err := fs.ReadDir(dir, ".")
	if err != nil {
		panic(err)
	}
	var out []T
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := fs.ReadFile(dir, e.Name())
		if err != nil {
			panic(err)
		}
		if array {
			var list []T
			if err := json.Unmarshal(raw, &list); err != nil {
				panic(e.Name() + ": " + err.Error())
			}
			out = append(out, list...)
			continue
		}
		var one T
		if err := json.Unmarshal(raw, &one); err != nil {
			panic(e.Name() + ": " + err.Error())
		}
		out = append(out, one)
	}
	return out
}

// quandMet counts the conditions of a screen met by a query, -1 when one is not (the sense of conditionsMet of
// lib/tree: {present: p}, {absent: p}, or a parameter that has this value).
func quandMet(quand map[string]string, q url.Values) int {
	n := 0
	for k, v := range quand {
		switch {
		case k == "present":
			if !q.Has(v) {
				return -1
			}
		case k == "absent":
			if q.Has(v) {
				return -1
			}
		case !q.Has(k) || q.Get(k) != v:
			return -1
		}
		n++
	}
	return n
}

// treeLineOfPage finds the line of the tree of an address: the path that matches (a segment :name takes any
// value, and counts as a parameter that is there), the most literal first, then the line whose conditions are met
// and ask for the most.
func treeLineOfPage(page string) (treeLine, url.Values, bool) {
	if page == "" {
		return treeLine{}, nil, false // no page is known (MCP): that is not the fleet, whose address is /
	}
	u, err := url.Parse(page)
	if err != nil {
		return treeLine{}, nil, false
	}
	// The path is cut before it is decoded: a name with a / in it (%2F) is one segment, as the router of the page reads it.
	segs := strings.Split(strings.Trim(u.EscapedPath(), "/"), "/")
	if segs[0] == "" {
		segs = nil
	}
	for i, sg := range segs {
		d, err := url.PathUnescape(sg)
		if err != nil {
			return treeLine{}, nil, false
		}
		segs[i] = d
	}
	q := u.Query()
	// The reading of one topic by one group (/c/:cluster/g/:group/t/:topic) is the screen of the group, as routes.ts has it.
	if len(segs) == 6 && segs[0] == "c" && segs[2] == "g" && segs[4] == "t" {
		q.Set("topic", segs[5])
		segs = segs[:4]
	}
	var best treeLine
	found := false
	bestLit, bestN := -1, -1
	for _, l := range treeLines {
		pat := strings.Split(strings.Trim(l.Chemin, "/"), "/")
		if pat[0] == "" {
			pat = nil
		}
		if len(pat) != len(segs) {
			continue
		}
		seen := url.Values{}
		for k, v := range q {
			seen[k] = v
		}
		lit, ok := 0, true
		for i, p := range pat {
			if name, isParam := strings.CutPrefix(p, ":"); isParam {
				if segs[i] == "" {
					ok = false
				}
				seen.Set(name, segs[i])
			} else if p != segs[i] {
				ok = false
			} else {
				lit++
			}
		}
		if !ok {
			continue
		}
		n := quandMet(l.Quand, seen)
		if n < 0 {
			continue
		}
		if lit > bestLit || (lit == bestLit && n > bestN) {
			best, found, bestLit, bestN = l, true, lit, n
		}
	}
	return best, q, found
}

// screenNameOf is the name of a line of the tree for open_screen and the MCP: its first name, else its id.
func (l treeLine) screenName() string {
	if len(l.MCP) > 0 {
		return l.MCP[0]
	}
	return l.ID
}

// treeIDOfName finds the line of the tree that open_screen's screen name belongs to.
func treeIDOfName(name string) (string, bool) {
	for _, l := range treeLines {
		if slices.Contains(l.MCP, name) {
			return l.ID, true
		}
	}
	return "", false
}

// explanationsOf lists the explanations of a screen, by id.
func explanationsOf(id string) []aideExplanation {
	var out []aideExplanation
	for _, e := range explanations {
		if e.Ecran == id {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b aideExplanation) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// defaultQuery is the query of the address that the menu opens for a screen.
func defaultQuery(id string) url.Values {
	q := url.Values{}
	for _, l := range treeLines {
		if l.ID == id {
			for k, v := range l.Requete {
				q.Set(k, v)
			}
			break
		}
	}
	return q
}

// chooseExplanation picks, among the explanations of a screen that the query does not contradict and that have all the
// zones asked, the one of the page looked at when it is the same screen, else the one that the default address of the
// screen satisfies, else the first by id: always the same choice for the same question. With none, the explanations of
// the screen that have the zones (to say what the query contradicts) are given back with found false.
func chooseExplanation(id string, q url.Values, page string, zones []string) (e aideExplanation, withZones []aideExplanation, found bool) {
	var cands []aideExplanation
	for _, c := range explanationsOf(id) {
		if !hasZones(c, zones) {
			continue
		}
		withZones = append(withZones, c)
		if !contradicts(c.Quand, q) {
			cands = append(cands, c)
		}
	}
	if len(cands) == 0 || unexplainedView(id, q) {
		return e, withZones, false
	}
	if line, pq, ok := treeLineOfPage(page); ok && line.ID == id {
		for _, c := range cands {
			if quandMet(c.Quand, pq) >= 0 {
				return c, withZones, true
			}
		}
	}
	dq := defaultQuery(id)
	for _, c := range cands {
		if quandMet(c.Quand, dq) >= 0 {
			return c, withZones, true
		}
	}
	return cands[0], withZones, true
}

// unexplainedView says that the query holds a value for a parameter that the explanations of the screen condition on
// (the view), and that none of them explains: the zones are not those of that view (the physical view of the flow).
func unexplainedView(id string, q url.Values) bool {
	all := explanationsOf(id)
	for k := range q {
		if k == "present" || k == "absent" {
			continue
		}
		conditioned, explained := false, false
		for _, e := range all {
			if _, ok := e.Quand[k]; ok {
				conditioned = true
				if quandMet(map[string]string{k: e.Quand[k]}, q) >= 0 {
					explained = true
				}
			}
			if e.Quand["absent"] == k {
				conditioned = true
			}
		}
		if conditioned && !explained {
			return true
		}
	}
	return false
}

func hasZones(e aideExplanation, zones []string) bool {
	for _, z := range zones {
		if !slices.ContainsFunc(e.Zones, func(w aideZone) bool { return w.Ancre == z }) {
			return false
		}
	}
	return true
}

// zonesByView says the zones of each explanation of a screen with its view, for a refusal.
func zonesByView(id string) string {
	var parts []string
	for _, e := range explanationsOf(id) {
		var names []string
		for _, z := range e.Zones {
			names = append(names, z.Ancre)
		}
		view := "any view"
		if len(e.Quand) > 0 {
			view = queryOf(e.Quand)
		}
		parts = append(parts, fmt.Sprintf("%v (%s)", names, view))
	}
	return strings.Join(parts, "; ")
}

// contradicts says that the query holds a value against a condition (a missing parameter does not contradict
// a value; a {present} that is not there does not either, nothing can say which value to give it).
func contradicts(quand map[string]string, q url.Values) bool {
	for k, v := range quand {
		switch k {
		case "present":
			if !q.Has(v) {
				return true
			}
		case "absent":
			if q.Has(v) {
				return true
			}
		default:
			if q.Has(k) && q.Get(k) != v {
				return true
			}
		}
	}
	return false
}

// zoneNames lists the zones of the explanations of a screen of open_screen, for its highlight.
func zoneNames(screen string) []string {
	id, ok := treeIDOfName(screen)
	if !ok {
		return nil
	}
	var out []string
	for _, e := range explanations {
		if e.Ecran == id {
			for _, z := range e.Zones {
				out = append(out, z.Ancre)
			}
		}
	}
	return out
}

// explainedScreens names the screens that have an explanation, as open_screen names them.
func explainedScreens() []string {
	var out []string
	for _, e := range explanations {
		for _, l := range treeLines {
			if l.ID == e.Ecran && !slices.Contains(out, l.screenName()) {
				out = append(out, l.screenName())
			}
		}
	}
	slices.Sort(out)
	return out
}

func textOf(z aideZone, lang string) aideText {
	if lang == "fr" {
		return z.FR
	}
	return z.EN
}

type explainedZone struct {
	Zone    string `json:"zone"`
	Objects string `json:"objects,omitempty"`
	Title   string `json:"title"`
	What    string `json:"what"`
	LookAt  string `json:"look_at"`
	Next    string `json:"next,omitempty"`
}

const explainHow = "Read the figures of the zones worth showing with the usual tools first, of the whole screen (no filter in the tools, unless the person set one), then open the screen once with open_screen and steps: " +
	"one step per zone (six at most), zone as named here, object only for a zone that has objects (the whole name of one of them), " +
	"say as one short sentence in the language of the person with the figures you read, a duration in days, hours or minutes, never a raw number of seconds beyond 90 (45 s is fine). " +
	"Each say is read alone: it names in full the topic, broker or consumer group it speaks of, and says only what the tools gave, never how the drawing looks, nor an internal word of a tool (bad, warn, stopped_with_lag): late, to watch, stopped. " +
	"Never repeat the steps in the text of the answer: two sentences at most, what is wrong and what to do."

func explainTool() *Tool {
	return &Tool{
		Name: "explain_screen",
		Description: "How to read a screen of Koncierge, zone by zone: what each zone is and what to look at in it. Use it for \"explain this screen\", " +
			"\"what should I look at\", \"what matters here\", \"how do I read this drawing\". Without screen, it is the screen the person is looking at. " +
			"Then read the figures with the usual tools, and open the screen once with open_screen and steps, one per zone worth showing, " +
			"so that the person is shown each zone with what you read. A screen with no explanation yet answers with no zone: answer in text.",
		Params: object(nil, map[string]any{
			"screen": prop("string", "The name of a screen, as open_screen gives them; the screen the person is looking at when left out."),
			"view":   prop("string", "The view of the screen to explain, when it has several (the flow: path)."),
			"lang":   enum("The language of the explanation; the language of the person in the panel, English otherwise.", "fr", "en"),
		}),
		run: explainScreen,
	}
}

func explainScreen(x *exec, a args) (any, error) {
	lang := a.str("lang")
	if lang != "fr" && lang != "en" {
		if lang != "" {
			return nil, fmt.Errorf("lang must be fr or en")
		}
		lang = x.env.AnswerLang
		if lang != "fr" {
			lang = "en"
		}
	}
	var id, name string
	var q url.Values
	var named *aideExplanation // the explanation that the argument view names
	var unknownView string     // a view that no explanation of the screen answers to
	if s := a.str("screen"); s != "" {
		tid, ok := treeIDOfName(s)
		if !ok {
			return nil, fmt.Errorf("screen must be one of: %v", screenNames())
		}
		id, name, q = tid, s, url.Values{}
		// The screen the person looks at, named: its own address says which view.
		if line, pq, ok := treeLineOfPage(x.env.page); ok && line.ID == tid {
			q = pq
		}
		if v := a.str("view"); v != "" {
			// The view names an explanation of the screen: its id, a value of one of its conditions (topics), or that condition (level=topics).
			for _, c := range explanationsOf(tid) {
				if viewNames(c, v) {
					c := c
					named = &c
					break
				}
			}
			if named == nil {
				unknownView = v
			}
		}
	} else if line, pq, ok := treeLineOfPage(x.env.page); ok {
		id, name, q = line.ID, line.screenName(), pq
	} else {
		return map[string]any{"screen": "", "zones": []explainedZone{}, "how": "No screen is open and none is named: name one with screen, or answer in text. Screens with an explanation: " + strings.Join(explainedScreens(), ", ") + "."}, nil
	}
	var e aideExplanation
	var ok bool
	if named != nil {
		e, ok = *named, true
		q = url.Values{}
		for k, v := range e.Quand {
			if k != "present" && k != "absent" {
				q.Set(k, v)
			}
		}
	} else {
		// Nothing agreeing with the address is still explained, by the same order of choice, with how to open that view.
		e, _, ok = chooseExplanation(id, q, x.env.page, nil)
		if !ok {
			if all := explanationsOf(id); len(all) > 0 {
				e, ok = all[0], true
			}
		}
	}
	if !ok {
		return map[string]any{"screen": name, "zones": []explainedZone{}, "how": "This screen has no explanation yet: answer in text from the tools and the guide. Screens with an explanation: " + strings.Join(explainedScreens(), ", ") + "."}, nil
	}
	zones := make([]explainedZone, 0, len(e.Zones))
	for _, z := range e.Zones {
		t := textOf(z, lang)
		zones = append(zones, explainedZone{Zone: z.Ancre, Objects: z.Objet, Title: t.Titre, What: t.Quoi, LookAt: t.Regarder, Next: t.Ensuite})
	}
	how := explainHow
	if e.Outil != "" {
		how += " The figures as this screen draws them: " + e.Outil + "."
	}
	if len(e.Quand) > 0 && quandMet(e.Quand, q) < 0 {
		how += " These zones are on the screen opened with " + queryOf(e.Quand) + ": open_screen adds it itself."
	}
	var others, known []string
	for _, o := range explanationsOf(id) {
		known = append(known, "view="+o.ID+" ("+explainedWith(o.Quand)+")")
		if o.ID != e.ID {
			others = append(others, "view="+o.ID+" ("+explainedWith(o.Quand)+")")
		}
	}
	if unknownView != "" {
		how = "Unknown view " + unknownView + "; known: " + strings.Join(known, "; ") + ". The default explanation is given. " + how
	}
	if len(others) > 0 {
		how += " Also explained: " + strings.Join(others, "; ") + " (name it with view)."
	}
	return map[string]any{"screen": name, "explanation": e.ID, "zones": zones, "how": how}, nil
}

// viewNames says that a view argument names an explanation: by its id, by what its id adds to the one of the screen (topics, of flux-topics),
// by a value of one of its conditions, or as parameter=value.
func viewNames(e aideExplanation, v string) bool {
	k, val, pair := strings.Cut(v, "=")
	own := strings.TrimPrefix(e.ID, e.Ecran+"-")
	if e.ID == v || own == v || (pair && own == val) {
		return true
	}
	for ck, cv := range e.Quand {
		if ck == "present" || ck == "absent" {
			continue
		}
		if cv == v || (pair && ck == k && cv == val) {
			return true
		}
	}
	return false
}

// explainedWith says what opens an explanation, for the list of the others.
func explainedWith(quand map[string]string) string {
	if len(quand) == 0 {
		return "any view"
	}
	return queryOf(quand)
}

// queryOf writes the conditions of an explanation as parameters of an address: the values first, then what is given or left out.
func queryOf(quand map[string]string) string {
	var values, others []string
	for _, k := range sortedKeys(quand) {
		switch k {
		case "present":
			others = append(others, quand[k]+" given")
		case "absent":
			others = append(others, quand[k]+" left out")
		default:
			values = append(values, k+"="+quand[k])
		}
	}
	return strings.Join(append(values, others...), ", ")
}

const (
	maxSteps    = 6
	maxSayChars = 240
)

type guideStep struct {
	Zone   string `json:"zone"`
	Object string `json:"object,omitempty"`
	Say    string `json:"say,omitempty"`
}

// guide is what an answer adds to the screen it opens: the zones of the explanation to show, in order.
type guide struct {
	Explanation string      `json:"explanation"`
	Steps       []guideStep `json:"steps"`
}

// parseSteps reads the steps argument of open_screen: none when absent.
func parseSteps(a args) ([]guideStep, error) {
	raw, given := a["steps"]
	if !given || raw == nil {
		return nil, nil
	}
	list, ok := raw.([]any)
	if ok && len(list) == 0 {
		return nil, nil // no steps are no steps
	}
	if !ok || len(list) > maxSteps {
		return nil, fmt.Errorf("steps: from 1 to %d steps, each {zone, object, say}", maxSteps)
	}
	out := make([]guideStep, 0, len(list))
	for i, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("steps[%d]: expected an object {zone, object, say}", i)
		}
		get := func(k string) (string, error) {
			v, has := m[k]
			if !has || v == nil {
				return "", nil
			}
			s, ok := v.(string)
			if !ok {
				return "", fmt.Errorf("steps[%d].%s: expected a string", i, k)
			}
			return strings.TrimSpace(strings.ReplaceAll(s, `\'`, "'")), nil // small models escape the apostrophe, which JSON does not
		}
		var st guideStep
		var err error
		if st.Zone, err = get("zone"); err != nil {
			return nil, err
		}
		if st.Object, err = get("object"); err != nil {
			return nil, err
		}
		if st.Say, err = get("say"); err != nil {
			return nil, err
		}
		if st.Zone == "" {
			return nil, fmt.Errorf("steps[%d]: zone is required", i)
		}
		if utf8.RuneCountInString(st.Say) > maxSayChars {
			return nil, fmt.Errorf("steps[%d].say: %d characters at most, one short sentence", i, maxSayChars)
		}
		if utf8.RuneCountInString(st.Object) > maxSayChars {
			return nil, fmt.Errorf("steps[%d].object: the name of one object", i)
		}
		out = append(out, st)
	}
	return out, nil
}

// framing are the parameters that say which view of a screen, and when: neither a filter nor an object.
var framing = []string{"tab", "view", "level", "at", "win", "cmp", "vs"}

// keepLooked keeps in the link what the person was looking at, when the guide explains the view they have in front of them: the level, the
// filters, the date and the chosen object stay, unless the link says otherwise. What replaces the drawing (a table) goes. A call that
// chooses an object or a filter of its own is not crossed with those of the person: only the view and the date stay. A total counted
// without the filters that come from the page would not be that of the list opened: it goes.
func keepLooked(e aideExplanation, u *url.URL, page string, out map[string]any) {
	looked, err := url.Parse(page)
	if err != nil || looked.EscapedPath() != u.EscapedPath() {
		return
	}
	pq, q := looked.Query(), u.Query()
	if quandMet(e.Quand, pq) < 0 {
		return
	}
	frames := func(k string) bool {
		_, cond := e.Quand[k]
		return cond || slices.Contains(framing, k)
	}
	chosen := false
	for k := range q {
		chosen = chosen || !frames(k)
	}
	for k, v := range pq {
		if k == "hl" || k == "as" || k == "form" || q.Has(k) || (chosen && !frames(k)) {
			continue
		}
		q[k] = v
		if !frames(k) {
			delete(out, "total")
		}
	}
	u.RawQuery = q.Encode()
	out["link"] = u.String()
}

// withGuide puts the explanation of a screen in the answer of open_screen it follows: the steps are checked against the zones of the
// explanation, and the conditions of that explanation are put in the address, so that the zones are on the screen. A highlight
// that is a zone of the registry needs the same conditions, and no steps.
func withGuide(name string, steps []guideStep, hl, page string, out map[string]any) error {
	link, _ := out["link"].(string)
	id, ok := treeIDOfName(name)
	if !ok {
		return fmt.Errorf("the screen %s has no explanation", name)
	}
	u, err := url.Parse(link)
	if err != nil {
		return err
	}
	q := u.Query()
	if len(explanationsOf(id)) == 0 {
		return fmt.Errorf("the screen %s has no explanation yet: answer in text. Screens with an explanation: %s", name, strings.Join(explainedScreens(), ", "))
	}
	var asked []string
	for _, s := range steps {
		asked = append(asked, s.Zone)
	}
	if hl != "" && len(steps) == 0 {
		asked = append(asked, hl)
	}
	e, withZones, ok := chooseExplanation(id, q, page, asked)
	if !ok {
		if len(withZones) == 0 {
			bad := asked[0]
			for _, z := range asked {
				if !slices.ContainsFunc(explanationsOf(id), func(c aideExplanation) bool { return hasZones(c, []string{z}) }) {
					bad = z
					break
				}
			}
			if len(steps) == 0 {
				return fmt.Errorf("highlight %q is not a zone of the screen %s: %s", hl, name, zonesByView(id))
			}
			return fmt.Errorf("the zone %q is not one of the screen %s: %s", bad, name, zonesByView(id))
		}
		return fmt.Errorf("the zones of the screen %s are on its view with %s: leave out what says otherwise", name, queryOf(withZones[0].Quand))
	}
	if quandMet(e.Quand, q) < 0 {
		for k, v := range e.Quand {
			switch k {
			case "present":
				return fmt.Errorf("the zones of the screen %s need %s to be given", name, v)
			case "absent":
				q.Del(v)
			default:
				q.Set(k, v)
			}
		}
		u.RawQuery = q.Encode()
		out["link"] = u.String()
	}
	if len(steps) > 0 {
		for k, v := range e.Ouvre {
			if !q.Has(k) {
				q.Set(k, v)
			}
		}
		u.RawQuery = q.Encode()
		out["link"] = u.String()
	}
	keepLooked(e, u, page, out)
	// The guide is for the screen that the final address opens: another view of the same name (the spread opened by the map
	// of the overview, the versions of the operations) has other zones, and a table has not those of the drawing.
	final, fq, found := treeLineOfPage(out["link"].(string))
	if !found || final.ID != e.Ecran {
		if len(steps) > 0 {
			return fmt.Errorf("the screen %s opens here as another screen (%s), which has not the zones of its explanation: leave out what changes the screen, or steps", name, u.Path)
		}
		return nil
	}
	// These zones of the messages are those of the topic chosen: without one the screen has only the sentence and the button.
	if e.ID == "messages-lire" && !fq.Has("topic") {
		for _, z := range asked {
			if slices.Contains([]string{"quand", "partitions", "lecteurs"}, z) {
				return fmt.Errorf("the zone %q of the screen %s exists once a topic is chosen: give topic, or leave the zone out", z, name)
			}
		}
	}
	if as := fq.Get("as"); replacesDrawing(e.Ecran, as) {
		what := "steps"
		if len(steps) == 0 {
			what = "highlight"
		}
		return fmt.Errorf("%s does not go with as=%s: that presentation has not the zones of the drawing (leave out as, or %s)", what, as, what)
	}
	if len(steps) == 0 {
		return nil
	}
	out["guide"] = guide{Explanation: e.ID, Steps: steps}
	return nil
}

// otherDrawings are the values of as that replace the drawing of an explained screen by another presentation, which has not its zones
// (the table everywhere; web/src/pages, query.get('as')).
var otherDrawings = map[string][]string{
	"evenements": {"list"},
	"connect":    {"workers"},
	"brokers":    {"time"},
	"topics":     {"time"},
	"groupes":    {"time", "topology"},
}

func replacesDrawing(screen, as string) bool {
	return as == "table" || slices.Contains(otherDrawings[screen], as)
}

// guideOf reads the guide that an answer of open_screen carries.
func guideOf(out json.RawMessage) *guide {
	var r struct {
		Guide *guide `json:"guide"`
	}
	json.Unmarshal(out, &r)
	return r.Guide
}
