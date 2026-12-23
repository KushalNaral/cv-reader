# cv-reader

A small, self-hosted service that reads CVs, compares them with a job's requirements, and lets you search them.

- **Light:** Go with only the standard library, plus a 37 MB open model. Under 100 MB of memory in our tests, no graphics card.
- **Private:** CVs stay on your server. No outside AI service is called.
- **Shows its proof:** each answer comes with the line of the CV behind it. It never writes text of its own, so it can't make things up.

It is an assistant, not a judge. Don't reject people because of a score.

## Quick start

You need Docker.

```sh
git clone https://github.com/KushalNaral/cv-reader.git && cd cv-reader
export CV_READER_TOKEN=$(openssl rand -hex 32)
docker compose up -d --build
```

If port 8080 is taken, set `PORT` too. Read a CV, compare it, then search:

```sh
A="Authorization: Bearer $CV_READER_TOKEN"

curl -X PUT -H "$A" -F file=@cv.pdf http://127.0.0.1:8080/documents/1

curl -H "$A" http://127.0.0.1:8080/documents/1/match \
  -d '{"requirements":[{"name":"PHP","weight":2},{"name":"2+ years of experience","weight":1}]}'

curl -H "$A" http://127.0.0.1:8080/search -d '{"query":"someone who has worked with a bank"}'
```

A comparison answers like this:

```json
{
  "score": 83,
  "results": [
    { "requirement": "PHP", "weight": 2, "verdict": "found", "label": "PHP", "quote": "Wrote REST services in Laravel", "page": 1, "source": "cv", "skills": ["Laravel"], "counted": true },
    { "requirement": "2+ years of experience in retail", "label": "2+ years", "weight": 1, "verdict": "possible",
      "note": "About 2.8 years in all, added up from the dates of each job. Check that it's in this kind of work", "counted": true }
  ]
}
```

## How it decides

| Verdict | When | Counts |
|---|---|---|
| `found` | The CV names the skill, something that proves it (Laravel proves PHP), enough dated work, or a fitting degree | in full |
| `possible` | Part of it is there, or a person must check a detail | half |
| `possible`, similar in meaning | The model found a line close to it | not counted |
| `missing` | The CV doesn't say it. That doesn't mean the person can't do it | nothing |

Long, soft requirements such as "Willingness to learn and adapt" aren't counted unless the CV says exactly that: `counted` is false.

**Rules decide; the model only suggests.** In our test the model scored "Kubernetes" 0.70 against a CV that never mentions it,
and a true match 0.71. It is good at putting lines in order and bad at saying yes or no, so it can never produce `found`.

On four made-up CVs with 47 known answers it got 41 right. That is a small test: check it with your own CVs.

Name, age, gender, photo and address are not compared.

## API

Every call except `/health` needs `Authorization: Bearer $CV_READER_TOKEN`. Errors are `{"error": "..."}`.

| Call | Send | Get |
|---|---|---|
| `PUT /documents/{id}` | multipart `file` (the CV) and/or `form` (text the person typed) | `skills`, `evidence` (the line for each skill), `years` (-1 = unknown), `years_from`, `jobs`, `education`, `certificates`, `links`, `scanned`, `problem` |
| `POST /documents/{id}/match` | `requirements`: 1 to 40 of `{name, weight}` | `score` 0 to 100, or null if nothing could be judged, and `results` |
| `POST /search` | `query`, and optionally `ids` to look only at those, `limit` up to 100 | `hits`: `id`, `has`, `lacks`, `years`, `quotes` |
| `GET /documents` | | `ids` |
| `DELETE /documents/{id}` | | 204 |
| `GET /health` | | 200 once the model is ready |

Quotes from a PDF have a `page`. Links are shown as the CV has them, so don't fetch them.

An `id` is up to 64 letters, digits or dashes. Files may be 12 MB. If a file can't be read, the answer is still 200 and `problem` says why:
don't show a score then, because it would be unfair.

## Settings

| Variable | Default | |
|---|---|---|
| `CV_READER_TOKEN` | none, required | At least 32 characters |
| `LISTEN` | `:8080` | |
| `DATA_DIR` | `/data` | One file per CV. It can be made again by sending the CVs again |
| `MODEL_FILE`, `LLAMA_SERVER` | set in the image | |

There is no TLS and no rate limit: keep it on a private network, behind your own application.
CVs come from strangers, so the container runs as a normal user with a read-only disk and no extra rights. Keep it that way.

## Development

```sh
go test ./...   # needs only Go
```

| File | |
|---|---|
| `skills.txt` | Skills, their spellings, and what each proves. The first lines explain the format |
| `read.go` | Text from PDF, scans and Word |
| `facts.go` | Skills, years and education |
| `match.go` | Verdicts, score and search |
| `store.go`, `model.go`, `main.go` | Storage, the model, the API |

After changing `skills.txt`, read the CVs again.

`docker-compose.prod.yml`, `Jenkinsfile` and `clean-build-cache.sh` are our own deployment. You don't need them.

## Limits

- English only. Other languages can be searched by exact words but aren't understood.
- The first 15 pages of a file, or 5 of a scan.
- Years are counted only from dates under a heading such as "Experience". Nepali (Bikram Sambat) years are converted.
- Search goes through every CV in memory, which is fine to about 10,000.

## Built with

[bge-small-en-v1.5](https://huggingface.co/BAAI/bge-small-en-v1.5) (MIT) · [llama.cpp](https://github.com/ggml-org/llama.cpp) (MIT) · [Poppler](https://poppler.freedesktop.org) · [Tesseract](https://github.com/tesseract-ocr/tesseract)
