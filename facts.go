package main

import (
	_ "embed"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

//go:embed skills.txt
var skillsFile string

type spelling struct {
	text  string
	exact bool
	skill string
}

var (
	spellings []spelling
	proves    = map[string][]string{}
	broad     = map[string]bool{}
)

func init() {
	for _, line := range strings.Split(skillsFile, "\n") {
		if line = strings.TrimSpace(line); line == "" || line[0] == '#' {
			continue
		}
		head, others, _ := strings.Cut(line, ": ")
		name, implied, _ := strings.Cut(head, " > ")
		if rest, ok := strings.CutPrefix(name, "~"); ok {
			name = rest
			broad[name] = true
		}
		for _, s := range strings.Split(implied, ", ") {
			if s != "" {
				proves[name] = append(proves[name], s)
			}
		}
		// A name whose "=" spelling exists is an ordinary word too, so it only counts with its capitals.
		all := strings.Split(others, ", ")
		strict := false
		for _, s := range all {
			strict = strict || strings.EqualFold(strings.TrimPrefix(s, "="), name) && strings.HasPrefix(s, "=")
		}
		if !strict {
			all = append(all, name)
		}
		for _, s := range all {
			if s == "" {
				continue
			}
			exact := s[0] == '='
			s = strings.TrimPrefix(s, "=")
			if !exact {
				s = strings.ToLower(s)
			}
			spellings = append(spellings, spelling{s, exact, name})
		}
	}
	// Longest first, so "React Native" isn't also read as "React" by its first word.
	sort.SliceStable(spellings, func(i, j int) bool { return len(spellings[i].text) > len(spellings[j].text) })
}

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// lower keeps every byte where it was, so positions fit both versions of the text.
func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// skillsIn returns the skills a text names, without the ones they imply.
func skillsIn(text string) []string {
	low := lower(text)
	taken := make([]bool, len(text))
	found := map[string]bool{}
	for _, s := range spellings {
		in := low
		if s.exact {
			in = text
		}
		for at := 0; ; {
			i := strings.Index(in[at:], s.text)
			if i < 0 {
				break
			}
			i += at
			end := i + len(s.text)
			at = end
			before, _ := utf8.DecodeLastRuneInString(text[:i])
			after, _ := utf8.DecodeRuneInString(text[end:])
			if i > 0 && wordRune(before) || end < len(text) && (wordRune(after) || after == '+' || after == '#') || taken[i] {
				continue
			}
			for k := i; k < end; k++ {
				taken[k] = true
			}
			found[s.skill] = true
		}
	}
	out := make([]string, 0, len(found))
	for s := range found {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// shows reports whether naming skill a proves skill b, e.g. Laravel proves PHP.
func shows(a, b string) bool {
	if a == b {
		return true
	}
	for _, p := range proves[a] {
		if shows(p, b) {
			return true
		}
	}
	return false
}

const (
	month   = `(?:(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.?,?\s*|(\d{1,2})\s*[/.]\s*)?`
	yearNum = `((?:19|20)\d\d)`
)

var (
	dateRange  = regexp.MustCompile(`(?i)\b` + month + yearNum + `\s*(?:-|–|—|to|until|till)\s*(?:` + month + yearNum + `\b|(present|current|now|today|date|ongoing|running))`)
	fullDate   = regexp.MustCompile(`\b(\d{1,2})[/.-](\d{1,2})[/.-]((?:19|20)\d\d)\b`)
	dayAfter   = regexp.MustCompile(`(?i)\b((?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.?)\s+\d{1,2}(?:st|nd|rd|th)?,?\s+((?:19|20)\d\d)\b`)
	yearFirst  = regexp.MustCompile(`(?i)\b((?:19|20)\d\d)\s+((?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*)(\s*(?:-|–|—|to|until|till)\s*)(?:((?:19|20)\d\d)\s+((?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*))?`)
	tillDate   = regexp.MustCompile(`(?i)\b(?:to|until|-|–|—)\s*till\s+(?:date|now|today)\b`)
	studyHead  = regexp.MustCompile(`(?i)\b(education\w*|academics?|qualifications?|certificat\w+|trainings?|courses?|coursework)\b`)
	saysYears  = regexp.MustCompile(`(?i)\b(\d{1,2})(?:\.(\d))?\s*\+?\s*(?:years?|yrs?)\b[^.]{0,40}\bexperience`)
	needsYears = regexp.MustCompile(`(?i)\b(\d{1,2})\s*\+?\s*(?:(?:-|–|to)\s*\d{1,2}\s*\+?\s*)?(?:years?|yrs?)\b`)
	workHead   = regexp.MustCompile(`(?i)\b(experiences?|employment|work history|career history|internships?)\b`)
	courseHead = regexp.MustCompile(`(?i)\b(certificat\w+|certified|trainings?|courses?|licen[cs]es?)\b`)
	webLink    = regexp.MustCompile(`(?i)\b(?:https?://)?(?:www\.)?(?:linkedin\.com/in|github\.com|gitlab\.com|behance\.net|dribbble\.com|medium\.com|kaggle\.com|stackoverflow\.com/users)/[\w@%./-]+|\bhttps?://[^\s<>()"'|]+`)
	months     = map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}

	masters   = regexp.MustCompile(`(?i)\b(master(?:['’]?s\b|\s+(?:degree|of|in))|m\.?sc|mba|mca|m\.?tech|mbs|mbm|m\.?e\.?\s+in|post[- ]?graduate)\b`)
	bachelors = regexp.MustCompile(`(?i)\b(bachelor'?’?s?|undergraduate|b\.?sc|bca|bit|bim|bba|bbs|bbm|bhm|b\.?tech|b\.?e\.?\s+(?:in\s+)?(?:computer|civil|electr\w+|software|it)|b\.?com|csit|honours|hons)\b`)
	anyDegree = regexp.MustCompile(`(?i)\b(degree|graduates?|graduation)\b`)
	computing = regexp.MustCompile(`(?i)\b(csit|bca|bit|bim|mca|computing|computer|software|information (?:technology|systems?|management))\b`)
)

// Every word of a heading comes from this list, so "Projects" is one and "Project Manager" is a job.
var headingWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields("about academic academics achievement achievements activities additional and awards background career certificate certificates certification certifications competencies contact core course courses coursework declaration details education educational employment experience experiences expertise extracurricular hobbies history honors honours information interests internship internships key language languages license licenses links me my objective other personal portfolio professional profile project projects publications qualification qualifications reference references relevant skill skills soft summary technical technologies tools training trainings volunteer volunteering work") {
		headingWords[w] = true
	}
}

// headingParts finds the words in "workexperience", for headings whose spaces were lost. Empty if it isn't one.
func headingParts(s string) string {
	for i := len(s); i > 1; i-- {
		if !headingWords[s[:i]] {
			continue
		}
		if i == len(s) {
			return s
		}
		if rest := headingParts(s[i:]); rest != "" {
			return s[:i] + " " + rest
		}
	}
	return ""
}

func startsSection(line string) bool {
	if !isHeading(line) {
		return false
	}
	for _, w := range plainWord.FindAllString(lower(line), -1) {
		if !headingWords[w] {
			return false
		}
	}
	return true
}

// Job is one dated job.
type Job struct {
	Title  string `json:"title"`
	From   string `json:"from"` // 2024-03, or 2024 if the CV gives no month
	To     string `json:"to"`   // empty = now
	Months int    `json:"months"`
	Text   string `json:"text"`
	Source string `json:"source"`
	Page   int    `json:"page,omitempty"`
}

func monthName(m int, known bool) string {
	if !known {
		return fmt.Sprintf("%04d", m/12)
	}
	return fmt.Sprintf("%04d-%02d", m/12, m%12+1)
}

// plainDates rewrites the ways people print a date as month and year: "23/05/2025 to till date",
// "May 7, 2026 – July 6, 2026", "2021 August - 2026 March".
func plainDates(line string) string {
	line = fullDate.ReplaceAllString(line, "$2/$3")
	line = dayAfter.ReplaceAllString(line, "$1 $2")
	line = yearFirst.ReplaceAllString(line, "$2 $1$3$5 $4")
	return tillDate.ReplaceAllString(line, "to date")
}

// jobTitle is what stands beside the dates, or else on the line above or below them.
func jobTitle(raw []Line, i int, line, dates string) string {
	const marks = " -–—|,()[]·•:/"
	if rest := strings.Trim(strings.Join(strings.Fields(strings.Replace(line, dates, " ", 1)), " "), marks); letters(rest) >= 4 {
		return clip(strings.TrimLeft(rest, bullets+" "), 120)
	}
	for _, step := range []int{-1, 1} {
		for k := i + step; k >= 0 && k < len(raw) && k-i <= 2 && i-k <= 2; k += step {
			t := raw[k].Text
			if letters(t) < 4 || startsSection(t) {
				continue
			}
			if dateRange.MatchString(plainDates(t)) {
				break
			}
			return clip(strings.Trim(strings.TrimLeft(t, bullets+" "), marks), 120)
		}
	}
	return ""
}

// newSource: the form starts here, so the CV's last heading no longer applies.
func newSource(raw []Line, i int) bool { return i > 0 && raw[i].Source != raw[i-1].Source }

// under returns the lines below the headings that match.
func under(raw []Line, head *regexp.Regexp, limit int) []Line {
	out, in := []Line{}, false
	for i, l := range raw {
		in = in && !newSource(raw, i)
		if startsSection(l.Text) {
			in = head.MatchString(l.Text)
		} else if t := strings.TrimLeft(l.Text, bullets+" "); in && letters(webLink.ReplaceAllString(t, "")) >= 4 && len(out) < limit {
			out = append(out, Line{clip(t, 160), l.Source, l.Page})
		}
	}
	return out
}

func links(raw []Line) []string {
	out := []string{}
	for _, l := range raw {
		for _, u := range webLink.FindAllString(l.Text, -1) {
			if u = strings.TrimRight(u, ".,;:/"); !strings.HasPrefix(lower(u), "http") {
				u = "https://" + u
			}
			if len(u) <= 200 && len(out) < 8 && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, u) }) {
				out = append(out, u)
			}
		}
	}
	return out
}

// isHeading: a short line without sentence marks, such as "Work Experience" or "EDUCATION:".
func isHeading(line string) bool {
	line = strings.TrimRight(strings.TrimSpace(line), ": ")
	return line != "" && len(line) <= 45 && len(strings.Fields(line)) <= 5 && !strings.ContainsAny(line, ".,;@0123456789")
}

func monthOf(name, number string) int {
	if m := months[strings.ToLower(name)]; m > 0 {
		return m
	}
	if n, _ := strconv.Atoi(number); n >= 1 && n <= 12 {
		return n
	}
	return 1
}

// yearOf turns a Nepali (Bikram Sambat) year into a Gregorian one. Close enough for counting years.
func yearOf(s string, now time.Time) int {
	y, _ := strconv.Atoi(s)
	if y > now.Year()+20 {
		y -= 57
	}
	return y
}

// workYears lists the dated jobs and adds them up, counting overlapping ones once. -1 means it couldn't be worked out.
func workYears(raw []Line, now time.Time) (float64, string, []Job) {
	jobs := []Job{}
	worked := map[int]bool{}
	working, bare := false, false // bare: nothing stands under the work heading yet
	stated, statedLine := -1.0, ""
	for i, l := range raw {
		line := plainDates(l.Text)
		working = working && !newSource(raw, i)
		if startsSection(line) || isHeading(line) && workHead.MatchString(line) {
			work := workHead.MatchString(line) && !strings.Contains(lower(line), "volunteer")
			// Pages with two columns can print the next column's heading before the jobs.
			if !work && working && bare && !studyHead.MatchString(line) {
				continue
			}
			working, bare = work, work
			continue
		}
		bare = bare && letters(line) == 0
		if m := saysYears.FindStringSubmatch(line); m != nil {
			if y, _ := strconv.ParseFloat(m[1]+"."+m[2]+"0", 64); y > stated && y < 50 {
				stated, statedLine = y, line
			}
		}
		if !working {
			continue
		}
		for _, m := range dateRange.FindAllStringSubmatch(line, -1) {
			from := yearOf(m[3], now)*12 + monthOf(m[1], m[2]) - 1
			today := now.Year()*12 + int(now.Month()) - 1
			to := today
			if m[6] != "" {
				to = yearOf(m[6], now)*12 + monthOf(m[4], m[5]) - 1
				if m[4] != "" || m[5] != "" {
					to++ // the last month was worked too
				}
			}
			if from >= today || to <= from || to-from >= 50*12 {
				continue
			}
			for k := from; k < min(to, today); k++ {
				worked[k] = true
			}
			if len(jobs) < 15 {
				j := Job{Title: jobTitle(raw, i, line, m[0]), From: monthName(from, m[1] != "" || m[2] != ""), Months: min(to, today) - from, Text: clip(l.Text, 200), Source: l.Source, Page: l.Page}
				if m[6] != "" && to < today {
					if exact := m[4] != "" || m[5] != ""; exact {
						j.To = monthName(to-1, true)
					} else {
						j.To = monthName(to, false)
					}
				}
				jobs = append(jobs, j)
			}
		}
	}
	slices.SortStableFunc(jobs, func(a, b Job) int { return strings.Compare(b.From, a.From) })
	if len(worked) > 0 {
		return math.Round(float64(len(worked))/12*10) / 10, "added up from the dates of each job", jobs
	}
	if stated >= 0 {
		return stated, "“" + clip(statedLine, 160) + "”", jobs
	}
	return -1, "", jobs
}

func degreeLevel(s string) int {
	switch {
	case masters.MatchString(s):
		return 2
	case bachelors.MatchString(s):
		return 1
	}
	return 0
}

func education(lines []Line) []string {
	out := []string{}
	for _, l := range lines {
		if degreeLevel(l.Text) > 0 && len(out) < 4 {
			out = append(out, clip(l.Text, 200))
		}
	}
	return out
}

func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return strings.TrimSpace(string(r[:n])) + "…"
}

func yearsText(y float64) string {
	if y == 1 {
		return "1 year"
	}
	return fmt.Sprintf("%g years", y)
}
