package main

import (
	"archive/zip"
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)

const cvText = `Sita Example
sita@example.com

SUMMARY
Mobile developer who likes clean code and has worked with
several product teams.

WORK EXPERIENCE
Mobile Developer, Some Company
Jan 2023 - Present
• Built three apps with Flutter and published them on both stores,
including a payment app
Junior Developer, Other Company
06/2021 – 06/2023
• Wrote REST services in Laravel

EDUCATION
BSc CSIT, Tribhuvan University
2016 - 2020

SKILLS
JavaScript, MySQL, GitHub Actions`

func doc(id, text string) *Document {
	raw, lines := pages(text, "cv", true)
	d := &Document{ID: id, Lines: lines}
	d.Years, d.YearsFrom, _ = workYears(raw, now)
	d.prepare()
	return d
}

func TestSkills(t *testing.T) {
	for text, want := range map[string]string{
		"JavaScript and MySQL": "JavaScript,MySQL",
		"React Native":         "React Native",
		"I excel at teamwork and express myself in spring": "",
		"MS Excel, C++ and C#, .NET":                       ".NET,C#,C++,Microsoft Excel",
		"Node.js/Express, k8s":                             "Express,Kubernetes,Node.js",
		"digital":                                          "",
	} {
		if got := strings.Join(skillsIn(text), ","); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
	if !shows("Laravel", "PHP") || shows("PHP", "Laravel") || !shows("Next.js", "JavaScript") {
		t.Error("what one skill proves about another is wrong")
	}
	for a, list := range proves {
		for _, b := range list {
			if _, known := proves[b]; !known && !slices.ContainsFunc(spellings, func(s spelling) bool { return s.skill == b }) {
				t.Errorf("%s proves %q, which isn't in the list", a, b)
			}
		}
	}
}

func TestYears(t *testing.T) {
	for text, want := range map[string]float64{
		cvText:                    5.5, // June 2021 to today; overlapping months count once and study doesn't count
		"Experience\n2075 - 2078": 3,
		"W O R K  E X P E R I E N C E\nProject Manager\n01/2020 - 12/2021":                          2,
		"W O R K E X P E R I E N C E\nCook, 01/2020 - 12/2021":                                      2,
		"WORKEXPERIENCE\nCook\n01/2020 - 12/2021":                                                   2,
		"Experience\nAcme: Clerk (23/05/2025 to till date)\nBeta: Clerk (13/04/2024 to 25/05/2025)": 2.7,
		"Experience\nMay 7, 2024 – July 6th, 2025":                                                  1.3,
		"Experience\nCook\n2021 August- 2026 March":                                                 4.7,
		"EXPERIENCE\nSKILLS\nIntern\nJan 2025 — Jun 2026\nEDUCATION\n2019 - 2024":                   1.5,
		"EXPERIENCE\nEDUCATION\nBSc\n2019 - 2023":                                                   -1,
		"Experience\nSold phones\nSkills\n2019 - 2023":                                              -1,
		"Projects\nShop, 2020 - 2024":                                                               -1,
		"Education\n2016 - 2020":                                                                    -1,
		"I have 4+ years of experience in sales":                                                    4,
		"Work Experience\nMarch 2024 to April 2024\n2030-2031":                                      0.2,
	} {
		raw, _ := pages(text, "cv", true)
		if got, _, _ := workYears(raw, now); got != want {
			t.Errorf("%.40q: got %v, want %v", text, got, want)
		}
	}
}

func TestFactsWithTheirPlace(t *testing.T) {
	raw, lines := pages(cvText+"\n\fCERTIFICATIONS\nISTQB Foundation, 2024\nLinks\nlinkedin.com/in/sita-example, https://shop.example.com/app.\nsee javascript:alert(1)", "cv", true)
	_, _, jobs := workYears(raw, now)
	if len(jobs) != 2 || jobs[0].Title != "Mobile Developer, Some Company" || jobs[0].From != "2023-01" || jobs[0].To != "" || jobs[1].To != "2023-06" || jobs[1].Months != 25 || jobs[0].Page != 1 {
		t.Errorf("%+v", jobs)
	}
	if _, _, j := workYears([]Line{{Text: "Experience"}, {Text: "Clerk, 2019 - 2021"}}, now); j[0].From != "2019" || j[0].To != "2021" || j[0].Months != 24 || j[0].Title != "Clerk" {
		t.Errorf("%+v", j)
	}
	if c := under(raw, courseHead, 8); len(c) == 0 || c[0].Text != "ISTQB Foundation, 2024" || c[0].Page != 2 {
		t.Errorf("%+v", c)
	}
	form := Line{Text: "I studied there 2015 - 2019", Source: "form"}
	if c := under(append(raw, Line{Text: "Certifications", Source: "cv"}, form), courseHead, 8); len(c) != 1 {
		t.Errorf("the form or a bare link is listed as a course: %+v", c)
	}
	if y, _, _ := workYears([]Line{{"Experience", "cv", 1}, {"Clerk, 2019 - 2021", "cv", 1}, form}, now); y != 2 {
		t.Errorf("dates in the form counted as work: %v", y)
	}
	if l := links(raw); strings.Join(l, " ") != "https://linkedin.com/in/sita-example https://shop.example.com/app" {
		t.Error(l)
	}
	d := &Document{Lines: lines}
	d.prepare()
	r := d.check(Requirement{"PHP", 1}, nil)
	if r.Page != 1 || strings.Join(r.Skills, "") != "Laravel" {
		t.Errorf("%+v", r)
	}
	if e := d.evidence(); e[0].Skill != "Flutter" || !strings.Contains(e[0].Text, "Built three apps") {
		t.Errorf("%+v", e[0])
	}
	for req, want := range map[string]string{
		"Minimum 1 year of hands-on experience in Flutter mobile application development.": "Flutter, Mobile development, 1+ years",
		"Bachelor's degree in Computer Science":                                            "Degree", "Knowledge of Jira, MySQL, Figma or similar": "Figma, Jira …", "Willingness to learn quickly": "Willingness learn quickly",
	} {
		if got := label(req); got != want {
			t.Errorf("label %q: %q", req, got)
		}
	}
}

func TestCheck(t *testing.T) {
	d := doc("1", cvText)
	for req, want := range map[string]string{
		"Flutter": Found, "PHP": Found, "Kubernetes": Missing, "Basic Javascript knowledge": Found,
		"React or Laravel": Found, "Tools such as MySQL, MongoDB": Found, "MySQL, MongoDB and Redis": Possible,
		"2+ years of experience": Found, "2+ years of experience in mobile development": Possible, "8+ years of experience": Missing,
		"Bachelor's degree in Computer Science or a related field": Found, "Bachelor's degree in Civil Law": Possible, "Master's degree": Missing,
		"clean code": Found, "Recruitment": Missing, "Nursing licence": Missing,
	} {
		r := d.check(Requirement{req, 1}, nil)
		if r.Verdict != want {
			t.Errorf("%q: got %s (%s, %q), want %s", req, r.Verdict, r.Note, r.Quote, want)
		}
		if r.Verdict == Found && r.Quote == "" && r.Note == "" {
			t.Errorf("%q: found without proof", req)
		}
	}
	if q := d.check(Requirement{"Flutter", 1}, nil).Quote; !strings.HasSuffix(q, "including a payment app") {
		t.Errorf("a wrapped line was cut: %q", q)
	}
	// However close the model says a line is, it can't turn a missing skill or a guess into "found".
	d.Vectors = make([][]float32, len(d.Lines))
	for i := range d.Vectors {
		d.Vectors[i] = []float32{1}
	}
	if v := d.check(Requirement{"Kubernetes", 1}, []float32{1}).Verdict; v != Missing {
		t.Error("the model overruled the skill rule:", v)
	}
	if v := d.check(Requirement{"Nursing licence", 1}, []float32{1}).Verdict; v != Possible {
		t.Error("the model may suggest, not decide:", v)
	}
	if v := d.check(Requirement{"Recruitment", 1}, []float32{1}).Verdict; v != Possible {
		t.Error("broad work may be suggested:", v)
	}
	if r := d.check(Requirement{"Nursing licence", 1}, []float32{1}); r.Counted {
		t.Error("a suggestion was counted")
	}
	if r := d.check(Requirement{"Nursing licence", 1}, nil); !r.Counted {
		t.Error("a short name that isn't there should count")
	}
	if r := d.check(Requirement{"Willingness to take responsibility and adapt quickly to change", 1}, nil); r.Counted {
		t.Error("a CV can't prove this, so it shouldn't count")
	}
	if got := score([]Result{{Weight: 3, Verdict: Found, Counted: true}, {Weight: 1, Verdict: Missing, Counted: true}, {Weight: 2, Verdict: Possible, Counted: true}, {Weight: 9, Verdict: Possible}}); got == nil || *got != 67 {
		t.Error("score", got)
	}
	if score([]Result{{Weight: 1, Verdict: Missing}}) != nil {
		t.Error("nothing could be judged, so there is no score")
	}
}

func TestSearchPutsTheRightPersonFirst(t *testing.T) {
	docs := []*Document{doc("tester", "SKILLS\nSelenium and manual testing"), doc("sita", cvText)}
	hits := search(docs, "Flutter developer with payment experience", nil, 5)
	if len(hits) != 1 || hits[0].ID != "sita" || !strings.Contains(hits[0].Quotes[0].Text, "Flutter") {
		t.Errorf("%+v", hits)
	}
}

type fakeModel struct{}

func (fakeModel) ready(context.Context) bool { return true }
func (fakeModel) embed(_ context.Context, t []string) ([][]float32, error) {
	out := make([][]float32, len(t))
	for i := range out {
		out[i] = []float32{0.1}
	}
	return out, nil
}

func docx(body string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, _ := z.Create("word/document.xml")
	f.Write([]byte(`<w:document xmlns:w="x"><w:body>` + body + `</w:body></w:document>`))
	z.Close()
	return b.Bytes()
}

func TestServer(t *testing.T) {
	dir := t.TempDir()
	st, _ := openStore(dir)
	h := (&Server{st, fakeModel{}, "secret", make(chan struct{}, 1)}).routes()
	call := func(method, path, kind, token string, body []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", kind)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	upload := func(id string, file []byte) *httptest.ResponseRecorder {
		var b bytes.Buffer
		m := multipart.NewWriter(&b)
		if file != nil {
			f, _ := m.CreateFormFile("file", "cv")
			f.Write(file)
		}
		m.WriteField("form", "I also know Docker")
		m.Close()
		return call("PUT", "/documents/"+id, m.FormDataContentType(), "secret", b.Bytes())
	}
	if w := call("GET", "/documents", "", "guess", nil); w.Code != http.StatusUnauthorized {
		t.Error("let in with a wrong token", w.Code)
	}
	if w := upload("..%2F..%2Fetc", nil); w.Code == 200 {
		t.Error("accepted a path as an id")
	}
	w := upload("7", docx("<w:p><w:r><w:t>Developer with Laravel, building web shops for clients in Kathmandu, Pokhara and abroad since school. </w:t></w:r></w:p><w:p><w:r><w:t>Also teaches evening classes to beginners.</w:t></w:r></w:p>"))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"Laravel","Docker"`) || !strings.Contains(w.Body.String(), `"problem":""`) {
		t.Fatal(w.Code, w.Body)
	}
	if w := upload("8", []byte("MZ not a cv")); w.Code != 200 || !strings.Contains(w.Body.String(), "only PDF and Word") || !strings.Contains(w.Body.String(), "Docker") {
		t.Error("an unreadable file should be reported and the form still kept", w.Code, w.Body)
	}
	match := call("POST", "/documents/7/match", "application/json", "secret", []byte(`{"requirements":[{"name":"PHP","weight":2},{"name":"Redis","weight":2}]}`))
	if !strings.Contains(match.Body.String(), `"score":50`) {
		t.Error(match.Body)
	}
	if again, _ := openStore(dir); len(again.docs) != 2 || !again.get("7").has("PHP") {
		t.Error("CVs were lost by a restart")
	}
	if w := call("POST", "/search", "application/json", "secret", []byte(`{"query":"docker","ids":["8"]}`)); strings.Contains(w.Body.String(), `"id":"7"`) || !strings.Contains(w.Body.String(), `"id":"8"`) {
		t.Error("the search left its limits", w.Body)
	}
	call("DELETE", "/documents/7", "", "secret", nil)
	if again, _ := openStore(dir); again.get("7") != nil || st.get("7") != nil {
		t.Error("a deleted CV is still there")
	}
}
