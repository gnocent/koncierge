package assistant

import (
	"embed"
	"encoding/json"
	"sort"
	"strings"
	"unicode"
)

// The guide: short sheets on Kafka as Koncierge shows it, its screens, its
// problems and its actions, embedded in the binary for a network without
// Internet. The model asks for them by keywords; there is no index of
// embeddings to keep.

//go:embed guide/*.md
var guideFS embed.FS

// sheet is one page of the guide: "# Title", then "tags: a, b", then the text.
type sheet struct {
	Name  string
	Title string
	Tags  []string
	Text  string
}

var sheets = loadSheets()

func loadSheets() []sheet {
	entries, err := guideFS.ReadDir("guide")
	if err != nil {
		panic(err)
	}
	var out []sheet
	for _, e := range entries {
		b, err := guideFS.ReadFile("guide/" + e.Name())
		if err != nil {
			panic(err)
		}
		lines := strings.SplitN(string(b), "\n", 3)
		if len(lines) < 3 || !strings.HasPrefix(lines[0], "# ") || !strings.HasPrefix(lines[1], "tags: ") {
			panic("guide/" + e.Name() + ": expected a title line and a tags line")
		}
		s := sheet{Name: strings.TrimSuffix(e.Name(), ".md"), Title: strings.TrimPrefix(lines[0], "# "), Text: strings.TrimSpace(lines[2])}
		for _, t := range strings.Split(strings.TrimPrefix(lines[1], "tags: "), ",") {
			s.Tags = append(s.Tags, strings.TrimSpace(t))
		}
		out = append(out, s)
	}
	return out
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '.' && r != '-'
	})
}

// findSheets ranks the sheets on the words of a question: a tag or a word
// of the title weighs more than a word of the text. A kind of problem or of
// action matches its sheet exactly.
func findSheets(query string) []sheet {
	q := words(query)
	type scored struct {
		s     sheet
		score int
	}
	var ranked []scored
	for _, s := range sheets {
		title := strings.ToLower(s.Title)
		text := strings.ToLower(s.Text)
		score := 0
		for _, w := range q {
			if len(w) < 3 {
				continue
			}
			// The best tag of the sheet for the word, once per word.
			best := 0
			for _, t := range s.Tags {
				t = strings.ToLower(t)
				switch {
				case t == w, strings.TrimPrefix(strings.TrimPrefix(t, "issue:"), "action:") == w:
					best = 6
				case strings.Contains(t, w):
					best = max(best, 3)
				}
			}
			score += best
			if strings.Contains(title, w) {
				score += 3
			}
			if strings.Contains(text, w) {
				score++
			}
		}
		if score > 0 {
			ranked = append(ranked, scored{s, score})
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })
	out := make([]sheet, 0, 2)
	for _, r := range ranked {
		if len(out) == 2 {
			break
		}
		out = append(out, r.s)
	}
	return out
}

func guideTool() *Tool {
	return &Tool{
		Name: "guide",
		Description: "The guide of Koncierge: Kafka as Koncierge shows it (lag, delay, ISR, leaders, retention...), its screens, " +
			"the causes and remedies of each kind of problem (such as growing_lag, under_min_isr, exposed_rack) and what each " +
			"action changes and does not change (such as placement.rebalance, offsets.reset). Ask it before explaining a problem " +
			"or proposing an action. It also finds the notes of the organization (written by its operators: procedures, contacts, " +
			"local conventions) that the person may read, each with its link to cite. Without a query, the list of its sheets.",
		Params: object(nil, map[string]any{"query": prop("string", "Keywords, a kind of problem or a kind of action; the notes of the organization are found by the same words.")}),
		run: func(x *exec, a args) (any, error) {
			query := a.str("query")
			if strings.TrimSpace(query) == "" {
				type entry struct {
					Title string   `json:"title"`
					Tags  []string `json:"tags"`
				}
				var index []entry
				for _, s := range sheets {
					index = append(index, entry{s.Title, s.Tags})
				}
				return map[string]any{"sheets": index}, nil
			}
			type page struct {
				Title string `json:"title"`
				Text  string `json:"text"`
			}
			pages := []page{}
			for _, s := range findSheets(query) {
				pages = append(pages, page{s.Title, s.Text})
			}
			// The notes of the organization come after the sheets, within what is left of the answer.
			raw, _ := json.Marshal(pages)
			notes := x.notesFor(query, len(raw))
			if len(pages) == 0 && notes == nil {
				return map[string]any{"query": query, "sheets": pages, "note": "no sheet matches: call guide without a query for the list"}, nil
			}
			ans := map[string]any{"query": query, "sheets": pages}
			if notes != nil {
				ans["notes"] = notes
			}
			return ans, nil
		},
	}
}
