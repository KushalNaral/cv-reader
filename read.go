package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

type Line struct {
	Text   string `json:"text"`
	Source string `json:"source"`         // cv or form
	Page   int    `json:"page,omitempty"` // of a PDF, from 1
}

var errType = errors.New("only PDF and Word (.docx) files can be read")

const (
	maxPages = 15
	maxText  = 400_000
	maxLines = 400
)

// readFile returns the text and whether it had to be read from a picture (a scanned CV).
func readFile(ctx context.Context, data []byte) (string, bool, error) {
	switch {
	case bytes.HasPrefix(data, []byte("%PDF-")):
		return readPDF(ctx, data)
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		t, err := readDocx(data)
		return t, false, err
	}
	return "", false, errType
}

func readPDF(ctx context.Context, data []byte) (string, bool, error) {
	dir, err := os.MkdirTemp("", "cv")
	if err != nil {
		return "", false, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "cv.pdf")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		return "", false, err
	}
	pages := fmt.Sprint(maxPages)
	out, err := run(ctx, "pdftotext", "-q", "-enc", "UTF-8", "-l", pages, file, "-")
	if err == nil && letters(out) >= 100 {
		return out, false, nil
	}
	if ctx.Err() != nil {
		return "", false, ctx.Err()
	}
	// Almost no text: a scan. Turn its pages into pictures and read those.
	if _, perr := run(ctx, "pdftoppm", "-q", "-r", "170", "-gray", "-scale-to", "2200", "-l", "5", file, filepath.Join(dir, "p")); perr != nil {
		return "", false, fmt.Errorf("the PDF is damaged or locked: %w", errors.Join(err, perr))
	}
	pics, _ := filepath.Glob(filepath.Join(dir, "p-*.pgm"))
	sort.Strings(pics)
	var all strings.Builder
	for _, p := range pics {
		t, terr := run(ctx, "tesseract", p, "-", "-l", "eng")
		if terr != nil {
			return "", true, terr
		}
		all.WriteString(strings.Trim(t, "\f") + "\n\f")
	}
	if letters(all.String()) < letters(out) {
		return out, false, nil
	}
	return all.String(), true, nil
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "OMP_THREAD_LIMIT=1")
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	out, _ := io.ReadAll(io.LimitReader(pipe, maxText))
	io.Copy(io.Discard, pipe)
	if err := cmd.Wait(); err != nil {
		return string(out), fmt.Errorf("%s: %w", name, err)
	}
	return string(out), nil
}

func readDocx(data []byte) (string, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", errType
	}
	f, err := z.Open("word/document.xml")
	if err != nil {
		return "", errType
	}
	defer f.Close()
	// The limit stops a small file that unpacks into gigabytes.
	dec := xml.NewDecoder(io.LimitReader(f, 20<<20))
	var out strings.Builder
	inText := false
	for out.Len() < maxText {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("the Word file is damaged: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			inText = t.Name.Local == "t"
			if t.Name.Local == "tab" || t.Name.Local == "br" {
				out.WriteByte(' ')
			}
		case xml.EndElement:
			inText = false
			if t.Name.Local == "p" {
				out.WriteByte('\n')
			}
		case xml.CharData:
			if inText {
				out.Write(t)
			}
		}
	}
	return out.String(), nil
}

func letters(s string) (n int) {
	for _, r := range s {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return n
}

const bullets = "•●▪◦‣∙·○■□¢➢➤✓✔*-–—"

var wideGap = regexp.MustCompile(` {2,}`)
var spacedOut = regexp.MustCompile(`^(?:\pL ){2,}\pL(?: {2,}(?:\pL ){2,}\pL)*$`)

// closeUp mends headings that lost or gained spaces: "W O R K  E X P E R I E N C E", or
// "WORKEXPERIENCE", which is what pdftotext makes of it.
func closeUp(l string) string {
	l = strings.TrimSpace(l)
	spaced := spacedOut.MatchString(l)
	if spaced || !strings.Contains(l, " ") {
		if parts := headingParts(lower(strings.ReplaceAll(l, " ", ""))); parts != "" {
			return strings.ToUpper(parts)
		}
	}
	if !spaced {
		return l
	}
	words := wideGap.Split(l, -1)
	for i, w := range words {
		words[i] = strings.ReplaceAll(w, " ", "")
	}
	return strings.Join(words, " ")
}

// pages splits a text into cleaned lines that know their page. Only PDFs have pages.
func pages(text, source string, numbered bool) (raw, joined []Line) {
	for i, p := range strings.Split(text, "\f") {
		n := 0
		if numbered {
			n = i + 1
		}
		lines := rawLines(p)
		for _, l := range lines {
			raw = append(raw, Line{l, source, n})
		}
		for _, l := range sentences(lines, source) {
			if l.Page = n; len(joined) < maxLines {
				joined = append(joined, l)
			}
		}
	}
	return raw, joined
}

// rawLines cleans up the text line by line, as printed.
func rawLines(text string) []string {
	var out []string
	text = strings.NewReplacer("\u00a0", " ", "\u200b", "", "\r", "", "\f", "\n\n", "ﬁ", "fi", "ﬂ", "fl").Replace(strings.ToValidUTF8(text, ""))
	for _, l := range strings.Split(text, "\n") {
		l = closeUp(l)
		out = append(out, strings.Join(strings.Fields(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) && r != '\t' {
				return -1
			}
			// Private symbols some CV templates use as icons.
			if r >= 0xE000 && r <= 0xF8FF {
				return ' '
			}
			return r
		}, l)), " "))
	}
	return out
}

// sentences joins lines that were only wrapped, so a quote reads as the person wrote it.
func sentences(raw []string, source string) []Line {
	var out []Line
	open := false
	for _, l := range raw {
		clean := strings.TrimSpace(strings.TrimLeft(l, bullets+" "))
		if clean == "" {
			open = false
			continue
		}
		first := []rune(clean)[0]
		joined := clean == l && open && (unicode.IsLower(first) || first == '(' || first == '&')
		if joined && len(out) > 0 && len(out[len(out)-1].Text)+len(clean) < 400 {
			out[len(out)-1].Text += " " + clean
		} else {
			for _, part := range chunks(clean, 400) {
				if letters(part) >= 2 && len(out) < maxLines {
					out = append(out, Line{Text: part, Source: source})
				}
			}
		}
		open = !strings.HasSuffix(clean, ".") && !strings.HasSuffix(clean, ":")
	}
	return out
}

func chunks(s string, n int) []string {
	r := []rune(s)
	var out []string
	for len(r) > n {
		cut := n
		for cut > n/2 && r[cut] != ' ' {
			cut--
		}
		out = append(out, strings.TrimSpace(string(r[:cut])))
		r = r[cut:]
	}
	return append(out, strings.TrimSpace(string(r)))
}
