package main

import (
	_ "embed"
	"fmt"
	"math"
	"regexp"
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
	saysYears  = regexp.MustCompile(`(?i)\b(\d{1,2})(?:\.(\d))?\s*\+?\s*(?:years?|yrs?)\b[^.]{0,40}\bexperience`)
	needsYears = regexp.MustCompile(`(?i)\b(\d{1,2})\s*\+?\s*(?:(?:-|–|to)\s*\d{1,2}\s*\+?\s*)?(?:years?|yrs?)\b`)
	workHead   = regexp.MustCompile(`(?i)\b(experiences?|employment|work history|career history|internships?)\b`)
	otherHead  = regexp.MustCompile(`(?i)\b(education|academics?|qualifications?|certificat\w+|trainings?|projects?|skills|references?|references|languages|hobbies|interests|summary|objective|profile|awards?|achievements?|volunteer\w*|publications?|courses?|declaration)\b`)
	months     = map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}

	masters   = regexp.MustCompile(`(?i)\b(master(?:['’]?s\b|\s+(?:degree|of|in))|m\.?sc|mba|mca|m\.?tech|mbs|mbm|m\.?e\.?\s+in|post[- ]?graduate)\b`)
	bachelors = regexp.MustCompile(`(?i)\b(bachelor'?’?s?|undergraduate|b\.?sc|bca|bit|bim|bba|bbs|bbm|bhm|b\.?tech|b\.?e\.?\s+(?:in\s+)?(?:computer|civil|electr\w+|software|it)|b\.?com|csit|honours|hons)\b`)
	anyDegree = regexp.MustCompile(`(?i)\b(degree|graduates?|graduation)\b`)
	computing = regexp.MustCompile(`(?i)\b(csit|bca|bit|bim|mca|computing|computer|software|information (?:technology|systems?|management))\b`)
)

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

// workYears adds up the dated jobs, counting overlapping ones once. -1 means it couldn't be worked out.
func workYears(raw []string, now time.Time) (float64, string) {
	worked := map[int]bool{}
	working := false
	stated, statedLine := -1.0, ""
	for _, line := range raw {
		if isHeading(line) {
			if workHead.MatchString(line) {
				working = true
			} else if otherHead.MatchString(line) {
				working = false
			}
			continue
		}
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
			for k := from; k < min(to, today) && to-from < 50*12; k++ {
				worked[k] = true
			}
		}
	}
	if len(worked) > 0 {
		return math.Round(float64(len(worked))/12*10) / 10, "added up from the dates of each job"
	}
	if stated >= 0 {
		return stated, "“" + clip(statedLine, 160) + "”"
	}
	return -1, ""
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
	var out []string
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
