package main

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Document is what we keep about one CV. It can always be made again from the CV itself.
type Document struct {
	ID        string      `json:"id"`
	Lines     []Line      `json:"lines"`
	Vectors   [][]float32 `json:"vectors"`
	Years     float64     `json:"years"`
	YearsFrom string      `json:"years_from"`
	Education []string    `json:"education"`
	Scanned   bool        `json:"scanned"`
	ReadAt    time.Time   `json:"read_at"`

	skillsAt [][]string
}

func (d *Document) prepare() {
	d.skillsAt = make([][]string, len(d.Lines))
	for i, l := range d.Lines {
		d.skillsAt[i] = skillsIn(l.Text)
	}
}

func (d *Document) skills() []string {
	out := []string{}
	for _, at := range d.skillsAt {
		for _, s := range at {
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

type Evidence struct {
	Skill string `json:"skill"`
	Line
}

// evidence gives each skill with the first line that names it.
func (d *Document) evidence() []Evidence {
	out := []Evidence{}
	for i, at := range d.skillsAt {
		for _, s := range at {
			if !slices.ContainsFunc(out, func(e Evidence) bool { return e.Skill == s }) {
				l := d.Lines[i]
				out = append(out, Evidence{s, Line{clip(l.Text, 240), l.Source, l.Page}})
			}
		}
	}
	return out
}

var goodID = regexp.MustCompile(`^[a-zA-Z0-9-]{1,64}$`)

// Store keeps one file per CV and all of them in memory.
// shortcut: search looks at every line of every CV, fine to about 10,000 CVs; then use a vector database.
type Store struct {
	dir  string
	mu   sync.RWMutex
	docs map[string]*Document
}

func openStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, docs: map[string]*Document{}}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		d := &Document{}
		if err == nil {
			err = json.Unmarshal(b, d)
		}
		if err != nil || d.ID+".json" != filepath.Base(f) {
			log.Printf("skipped a damaged file: %s", filepath.Base(f))
			continue
		}
		d.prepare()
		s.docs[d.ID] = d
	}
	return s, nil
}

func (s *Store) put(d *Document) error {
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	path := filepath.Join(s.dir, d.ID+".json")
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return err
	}
	s.docs[d.ID] = d
	return nil
}

func (s *Store) get(id string) *Document {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.docs[id]
}

func (s *Store) all() []*Document {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Document, 0, len(s.docs))
	for _, d := range s.docs {
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b *Document) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (s *Store) remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(filepath.Join(s.dir, id+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	delete(s.docs, id)
	return nil
}
