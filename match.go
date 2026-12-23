package main

import (
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	Found    = "found"
	Possible = "possible"
	Missing  = "missing"

	// The model finds the closest line but can't tell a true match from a near one,
	// so above this it may only suggest "possible". See README, "What the model may decide".
	suggestAt = 0.61
	// Long sentences are all a little alike, so they need more.
	suggestLongAt = 0.68
	searchAt      = 0.64
)

type Requirement struct {
	Name   string  `json:"name"`
	Weight float64 `json:"weight"`
}

type Result struct {
	Requirement string   `json:"requirement"`
	Label       string   `json:"label"` // the requirement in a few words, for a table
	Weight      float64  `json:"weight"`
	Verdict     string   `json:"verdict"`
	Quote       string   `json:"quote,omitempty"`
	Source      string   `json:"source,omitempty"`
	Page        int      `json:"page,omitempty"`
	Skills      []string `json:"skills,omitempty"` // named in the CV, and what proves the requirement
	Note        string   `json:"note,omitempty"`
	Counted     bool     `json:"counted"` // in the score: only what a rule could decide
}

var (
	either    = regexp.MustCompile(`(?i)\b(?:or|such as|like|e\.g|any of)\b|/`)
	plainWord = regexp.MustCompile(`[\p{L}\p{N}+#.]+`)
	filler    = map[string]bool{}
)

func init() {
	for _, w := range strings.Fields("a an and any are as at be by can etc for from good has have in including into is it knowledge like must of on or other our plus related strong such that the their to using we well with within work working years year experience experienced understanding ability basic excellent proficient proficiency familiarity familiar skills skill required preferred minimum least field people person who find candidate candidates someone developer") {
		filler[w] = true
	}
}

func contentWords(s string) []string {
	var out []string
	for _, w := range plainWord.FindAllString(lower(s), -1) {
		if w = strings.Trim(w, "."); len(w) > 1 && !filler[w] && !(w[0] >= '0' && w[0] <= '9') {
			out = append(out, w)
		}
	}
	return out
}

// lineWith finds the first line naming the skill, or something that proves it, and what that is.
func (d *Document) lineWith(skill string) (Line, string) {
	proof, by := -1, ""
	for i, l := range d.Lines {
		for _, s := range d.skillsAt[i] {
			if s == skill {
				return l, s
			}
			if proof < 0 && shows(s, skill) {
				proof, by = i, s
			}
		}
	}
	if proof >= 0 {
		return d.Lines[proof], by
	}
	return Line{}, ""
}

func (d *Document) has(skill string) bool { _, by := d.lineWith(skill); return by != "" }

func dot(a, b []float32) (s float64) {
	for i := range min(len(a), len(b)) {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

func (d *Document) closest(v []float32) (Line, float64) {
	best, at := -1.0, -1
	for i := range d.Vectors {
		if isHeading(d.Lines[i].Text) {
			continue // "Work Experience" is close to everything and proves nothing
		}
		if first, _ := utf8.DecodeRuneInString(d.Lines[i].Text); unicode.IsLower(first) && len(strings.Fields(d.Lines[i].Text)) < 8 {
			continue // the end of a sentence that the page layout broke off
		}
		if s := dot(v, d.Vectors[i]); s > best {
			best, at = s, i
		}
	}
	if at < 0 {
		return Line{}, 0
	}
	return d.Lines[at], best
}

// check decides by what the CV says. vec may be nil when the model is unavailable.
func (d *Document) check(req Requirement, vec []float32) Result {
	r := Result{Requirement: req.Name, Weight: req.Weight, Label: label(req.Name), Verdict: Missing, Counted: true}
	use := func(l Line) {
		if r.Quote == "" {
			r.Quote, r.Source, r.Page = clip(l.Text, 240), l.Source, l.Page
		}
	}
	rules := []string{}

	named := skillsIn(req.Name)
	if len(named) > 0 {
		var yes, no []string
		for _, s := range named {
			if l, by := d.lineWith(s); by != "" {
				yes = append(yes, s)
				r.Skills = append(r.Skills, by)
				use(l)
			} else {
				no = append(no, s)
			}
		}
		switch {
		case len(no) == 0 || len(yes) > 0 && either.MatchString(req.Name):
			rules = append(rules, Found)
		case len(yes) > 0:
			rules = append(rules, Possible)
			r.Note = "Mentions " + strings.Join(yes, ", ") + ", but not " + strings.Join(no, ", ")
		default:
			rules = append(rules, Missing)
		}
	}

	if m := needsYears.FindStringSubmatch(req.Name); m != nil {
		need, _ := strconv.ParseFloat(m[1], 64)
		switch {
		case d.Years < 0:
			rules = append(rules, Possible)
			r.Note = "The CV doesn't show clear dates for past jobs"
		case d.Years < need:
			rules = append(rules, Missing)
			r.Note = "About " + yearsText(d.Years) + " in all, " + d.YearsFrom
		case len(named) > 0 || len(contentWords(needsYears.ReplaceAllString(req.Name, ""))) > 0:
			rules = append(rules, Possible)
			r.Note = "About " + yearsText(d.Years) + " in all, " + d.YearsFrom + ". Check that it's in this kind of work"
		default:
			rules = append(rules, Found)
			r.Note = "About " + yearsText(d.Years) + ", " + d.YearsFrom
		}
	} else if need := degreeLevel(req.Name); need > 0 || anyDegree.MatchString(req.Name) {
		verdict := Missing
		for _, l := range d.Lines {
			if degreeLevel(l.Text) < max(need, 1) {
				continue
			}
			sameField := computing.MatchString(req.Name) && computing.MatchString(l.Text)
			words := contentWords(req.Name)
			fields := 0
			for _, w := range words {
				if degreeLevel(w) == 0 && !anyDegree.MatchString(w) && len(w) > 3 {
					fields++
					sameField = sameField || strings.Contains(lower(l.Text), w)
				}
			}
			if sameField || fields == 0 {
				verdict = Found
				r.Quote, r.Source, r.Page, r.Note = clip(l.Text, 240), l.Source, l.Page, ""
				break
			}
			if verdict == Missing {
				verdict = Possible
				r.Note = "Has a degree. Check that the subject fits"
				use(l)
			}
		}
		rules = append(rules, verdict)
	}

	// Nothing names it, but it is work people describe in their own words: let the model look.
	if len(rules) == 1 && rules[0] == Missing && len(named) > 0 && !slices.ContainsFunc(named, func(s string) bool { return !broad[s] }) {
		rules = nil
	}
	if len(rules) > 0 {
		// Every part of the requirement has to hold, so the weakest part decides.
		r.Verdict = Found
		for _, v := range rules {
			if v == Missing || v == Possible && r.Verdict == Found {
				r.Verdict = v
			}
		}
		if r.Verdict == Missing {
			r.Quote, r.Source, r.Page, r.Skills = "", "", 0, nil
		}
		return r
	}

	words := contentWords(req.Name)
	if len(words) > 0 {
		phrase := strings.Join(strings.Fields(lower(req.Name)), " ")
		for _, l := range d.Lines {
			if containsWord(lower(l.Text), phrase) {
				r.Verdict = Found
				use(l)
				return r
			}
		}
	}
	// A short name such as "Webpack" that isn't there is missing. "Willingness to learn" can't be judged from a CV.
	long := len(words) > 3
	r.Counted = !long
	at := suggestAt
	if long {
		at = suggestLongAt
	}
	if l, s := d.closest(vec); s >= at {
		r.Verdict, r.Counted, r.Note = Possible, false, "Similar in meaning, so it isn't counted. Check this line"
		use(l)
	} else if long {
		r.Note = "Not counted: a CV rarely shows this"
	}
	return r
}

// label says a requirement in a few words: "Flutter, Dart", "2+ years", "Degree".
func label(req string) string {
	parts := skillsIn(req)
	if len(parts) > 2 {
		parts = append(parts[:2:2], "…")
	}
	if m := needsYears.FindStringSubmatch(req); m != nil {
		parts = append(parts, m[1]+"+ years")
	} else if degreeLevel(req) > 0 || anyDegree.MatchString(req) {
		parts = append(parts[:0], "Degree")
	}
	if len(parts) == 0 {
		words := contentWords(req)
		parts = []string{strings.Join(words[:min(3, len(words))], " ")}
	}
	s := []rune(strings.ReplaceAll(strings.Join(parts, ", "), ", …", " …"))
	if len(s) == 0 {
		return clip(req, 30)
	}
	return string(unicode.ToUpper(s[0])) + string(s[1:])
}

func containsWord(text, w string) bool {
	for at := 0; ; {
		i := strings.Index(text[at:], w)
		if i < 0 {
			return false
		}
		i += at
		at = i + len(w)
		b, a := []rune(text[:i]), []rune(text[at:])
		if (len(b) == 0 || !wordRune(b[len(b)-1])) && (len(a) == 0 || !wordRune(a[0])) {
			return true
		}
	}
}

// score is the share of counted requirements met, by weight. "Possible" counts half. nil = nothing could be judged.
func score(rs []Result) *int {
	var got, all float64
	for _, r := range rs {
		if !r.Counted {
			continue
		}
		all += r.Weight
		switch r.Verdict {
		case Found:
			got += r.Weight
		case Possible:
			got += r.Weight / 2
		}
	}
	if all == 0 {
		return nil
	}
	n := int(math.Round(got / all * 100))
	return &n
}

type Hit struct {
	ID     string   `json:"id"`
	Score  float64  `json:"score"`
	Has    []string `json:"has"`
	Lacks  []string `json:"lacks"`
	Years  float64  `json:"years"`
	Quotes []Line   `json:"quotes"`
}

// search ranks by the skills and words a question names, then by closeness in meaning.
func search(docs []*Document, q string, vec []float32, limit int) []Hit {
	named, words := skillsIn(q), contentWords(q)
	hits, near := []Hit{}, map[string]float64{}
	for _, d := range docs {
		_, near[d.ID] = d.closest(vec)
		near[""] = max(near[""], near[d.ID])
	}
	for _, d := range docs {
		h := Hit{ID: d.ID, Has: []string{}, Lacks: []string{}, Years: d.Years, Quotes: []Line{}}
		seen := map[string]bool{}
		quote := func(l Line) {
			if !seen[l.Text] && len(h.Quotes) < 3 {
				seen[l.Text] = true
				h.Quotes = append(h.Quotes, Line{clip(l.Text, 240), l.Source, l.Page})
			}
		}
		for _, s := range named {
			if l, by := d.lineWith(s); by != "" {
				h.Has = append(h.Has, s)
				quote(l)
			} else {
				h.Lacks = append(h.Lacks, s)
			}
		}
		if m := needsYears.FindStringSubmatch(q); m != nil {
			need, _ := strconv.ParseFloat(m[1], 64)
			if d.Years >= need {
				h.Has = append(h.Has, m[0])
			} else {
				h.Lacks = append(h.Lacks, m[0])
			}
		}
		line, sim := d.closest(vec)
		var hitWords float64
		for _, w := range words {
			for _, l := range d.Lines {
				if containsWord(lower(l.Text), w) {
					hitWords++
					quote(l)
					break
				}
			}
		}
		if len(words) > 0 {
			hitWords /= float64(len(words))
		}
		if len(h.Has) == 0 && hitWords == 0 && (sim < max(searchAt, near[""]-0.05) || slices.ContainsFunc(named, func(s string) bool { return !broad[s] })) {
			continue
		}
		if sim >= searchAt {
			quote(line)
		}
		if n := len(h.Has) + len(h.Lacks); n > 0 {
			h.Score = 2 * float64(len(h.Has)) / float64(n)
		}
		h.Score = math.Round((h.Score+hitWords+sim)*1000) / 1000
		hits = append(hits, h)
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	return hits[:min(limit, len(hits))]
}
