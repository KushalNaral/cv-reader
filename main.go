// cv-reader reads CVs, checks them against what an opening asks for, and searches them.
// It never writes text of its own: every answer is a rule plus a line quoted from the CV.
package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const (
	maxFile = 12 << 20
	maxReqs = 40
)

type embedder interface {
	embed(context.Context, []string) ([][]float32, error)
	ready(context.Context) bool
}

type Server struct {
	store *Store
	model embedder
	token string
	busy  chan struct{} // one CV at a time: the server is small
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	reply(w, code, map[string]string{"error": msg})
}

func (s *Server) routes() http.Handler {
	private := http.NewServeMux()
	private.HandleFunc("GET /documents", s.list)
	private.HandleFunc("PUT /documents/{id}", s.put)
	private.HandleFunc("DELETE /documents/{id}", s.remove)
	private.HandleFunc("POST /documents/{id}/match", s.match)
	private.HandleFunc("POST /search", s.search)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if !s.model.ready(r.Context()) {
			fail(w, http.StatusServiceUnavailable, "the model is starting")
			return
		}
		reply(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.token)) != 1 {
			fail(w, http.StatusUnauthorized, "wrong token")
			return
		}
		if id := strings.Split(strings.TrimPrefix(r.URL.Path, "/documents/"), "/")[0]; strings.HasPrefix(r.URL.Path, "/documents/") && !goodID.MatchString(id) {
			fail(w, 422, "bad id")
			return
		}
		private.ServeHTTP(w, r)
	})
	return mux
}

func (s *Server) list(w http.ResponseWriter, _ *http.Request) {
	ids := []string{}
	for _, d := range s.store.all() {
		ids = append(ids, d.ID)
	}
	reply(w, 200, map[string]any{"ids": ids})
}

// put reads a CV (form field "file") and what the person typed (form field "form"). Either may be missing.
func (s *Server) put(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFile)
	if err := r.ParseMultipartForm(maxFile); err != nil {
		fail(w, 422, "the file is too big or the request is broken")
		return
	}
	ctx, stop := context.WithTimeout(r.Context(), 50*time.Second)
	defer stop()
	select {
	case s.busy <- struct{}{}:
		defer func() { <-s.busy }()
	case <-ctx.Done():
		fail(w, http.StatusServiceUnavailable, "busy, try again")
		return
	}

	d := &Document{ID: r.PathValue("id"), ReadAt: time.Now().UTC()}
	var raw []Line
	problem := ""
	if f, _, err := r.FormFile("file"); err == nil {
		data, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			fail(w, 422, "the file didn't arrive whole")
			return
		}
		text, scanned, err := readFile(ctx, data)
		switch {
		case ctx.Err() != nil:
			fail(w, http.StatusServiceUnavailable, "reading took too long")
			return
		case errors.Is(err, errType):
			problem = err.Error()
		case err != nil:
			log.Printf("document %s: %v", d.ID, err)
			problem = "the file is damaged or locked with a password"
		case letters(text) < 100:
			problem = "no readable text was found in the file"
		}
		d.Scanned = scanned
		if problem == "" {
			raw, d.Lines = pages(text, "cv", bytes.HasPrefix(data, []byte("%PDF-")))
		}
	}
	form, typed := pages(r.FormValue("form"), "form", false)
	raw, d.Lines = append(raw, form...), append(d.Lines, typed...)
	var jobs []Job
	d.Years, d.YearsFrom, jobs = workYears(raw, time.Now())
	d.Education = education(d.Lines)
	texts := make([]string, len(d.Lines))
	for i, l := range d.Lines {
		texts[i] = l.Text
	}
	var err error
	if d.Vectors, err = s.model.embed(ctx, texts); err != nil {
		log.Printf("document %s: %v", d.ID, err)
		fail(w, http.StatusServiceUnavailable, "the model isn't available")
		return
	}
	d.prepare()
	if err := s.store.put(d); err != nil {
		log.Printf("document %s: %v", d.ID, err)
		fail(w, 500, "couldn't save")
		return
	}
	reply(w, 200, map[string]any{"skills": d.skills(), "years": d.Years, "years_from": d.YearsFrom,
		"jobs": jobs, "certificates": under(raw, courseHead, 8), "links": links(raw), "evidence": d.evidence(),
		"education": d.Education, "scanned": d.Scanned, "lines": len(d.Lines), "problem": problem})
}

func (s *Server) remove(w http.ResponseWriter, r *http.Request) {
	if err := s.store.remove(r.PathValue("id")); err != nil {
		log.Print(err)
		fail(w, 500, "couldn't delete")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) match(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Requirements []Requirement `json:"requirements"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil || len(in.Requirements) == 0 || len(in.Requirements) > maxReqs {
		fail(w, 422, "send 1 to 40 requirements")
		return
	}
	d := s.store.get(r.PathValue("id"))
	if d == nil {
		fail(w, 404, "this CV hasn't been read")
		return
	}
	names := []string{}
	for i, q := range in.Requirements {
		in.Requirements[i].Name = clip(q.Name, 400)
		if in.Requirements[i].Name == "" || q.Weight < 0 {
			fail(w, 422, "a requirement needs a name and a weight of 0 or more")
			return
		}
		names = append(names, in.Requirements[i].Name)
	}
	vecs, err := s.model.embed(r.Context(), names)
	if err != nil {
		log.Print(err)
		fail(w, http.StatusServiceUnavailable, "the model isn't available")
		return
	}
	out := []Result{}
	for i, q := range in.Requirements {
		out = append(out, d.check(q, vecs[i]))
	}
	reply(w, 200, map[string]any{"score": score(out), "results": out})
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Query string   `json:"query"`
		Limit int      `json:"limit"`
		IDs   []string `json:"ids"` // look only at these; missing means all
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in); err != nil || clip(in.Query, 400) == "" {
		fail(w, 422, "send a query")
		return
	}
	in.Query = clip(in.Query, 400)
	if in.Limit < 1 || in.Limit > 100 {
		in.Limit = 20
	}
	vecs, err := s.model.embed(r.Context(), []string{in.Query})
	if err != nil {
		log.Print(err)
		fail(w, http.StatusServiceUnavailable, "the model isn't available")
		return
	}
	docs := s.store.all()
	if in.IDs != nil {
		docs = docs[:0]
		for _, id := range in.IDs {
			if d := s.store.get(id); d != nil {
				docs = append(docs, d)
			}
		}
	}
	reply(w, 200, map[string]any{"hits": search(docs, in.Query, vecs[0], in.Limit)})
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "health" { // for Docker: the image has no curl
		if !(&Model{"http://127.0.0.1:8080"}).ready(context.Background()) {
			os.Exit(1)
		}
		return
	}
	token := os.Getenv("CV_READER_TOKEN")
	if len(token) < 32 {
		log.Fatal("set CV_READER_TOKEN to a secret of at least 32 characters")
	}
	store, err := openStore(env("DATA_DIR", "data"))
	if err != nil {
		log.Fatal(err)
	}
	model, died, err := startModel(env("LLAMA_SERVER", "llama-server"), env("MODEL_FILE", "bge-small.gguf"))
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Addr: env("LISTEN", ":8080"), Handler: (&Server{store, model, token, make(chan struct{}, 1)}).routes(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 60 * time.Second, WriteTimeout: 120 * time.Second}
	stop, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	log.Printf("ready with %d CVs", len(store.docs))
	select {
	case err = <-died:
		log.Fatal(err)
	case err = <-failed:
		log.Fatal(err)
	case <-stop.Done():
	}
	ctx, done := context.WithTimeout(context.Background(), 60*time.Second)
	defer done()
	srv.Shutdown(ctx) // finishes the CV being read
}
