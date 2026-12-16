# atlas-engine

The Atlas Engine: a curated-knowledge engine — ingest → enrich → cluster → serve over SQLite — extracted from bobbybookmarks per the split map at `~/workspace/bobbybookmarks-curation/atlas-engine-split-map.md` (Dec 16, 2026).

**What it is today (honest state):** a read-only serving layer over precomputed enrichment. The Go backend serves embeddings, clusters, and nebula coordinates that an earlier Python pipeline produced; that pipeline was deleted Apr 28, 2026. Extraction step 2 (the embed/cluster stage, reimplemented **in Go**) is code-complete with a CLI (`backend/cmd/enrich`) — see `EXTRACTION.md`. It was first built against the NVIDIA NIM-hosted embedder API, but that premise was corrected Dec 16, 2026, and Robert ruled the same day: atlas mirrors production — a local all-MiniLM-L6-v2 ONNX pipeline (hugot), in-process, no key. The full clean re-embed is verified on a corpus copy (EXTRACTION.md, step 2); the NIM client remains in the tree as non-production code. The first live NIM embed run still needs an API key / NIM host, so until that run lands, nobody should call this a running pipeline.

## Layout

- `backend/` — Go module `atlasengine` (Fiber + pure-Go SQLite, `CGO_ENABLED=0`)
  - `cmd/api` — server entry (port `PORT`, default 5000)
  - `cmd/worker` — research worker stub (marks pending items; the real enrichment worker is extraction step 2's territory, not this stub)
  - `internal/corpus` — the corpus contract: a corpus = primary store (item table + tags + embeddings + clusters + import_sessions) + optional satellite stores
  - `internal/database` — storage layer; the optional-DB registry, now driven by the corpus contract (`InitDBForCorpus`)
  - `internal/api` — the 20-route API surface (corpus, enrichment control, analytics, atlas dataset, peripheral)
  - `internal/models` — item/tag/cluster/import-session/skill models

## Corpus #1: bookmarks

The original bobbybookmarks corpus (10,820 bookmarks, 3,942 embeddings, 17 clusters), plugged back in through the corpus contract. Databases are **not** tracked in this repo — place `bookmarks.db` (plus optional `atlas.db`, `borg.db`, `catalog.db`, `bookmarks_archive.db`) at the repo root or set up your own corpus store.

## Build & test

```bash
cd backend
CGO_ENABLED=0 go build -buildvcs=false ./...
CGO_ENABLED=0 go test -buildvcs=false ./internal/...
```

## Provenance

Extracted Dec 16, 2026 from the bobmarks-restored last-good state (bobmarks `6021e441`, v1.3.0 lineage = bobbybookmarks v1.2.0 restored database layer), **not** from bobbybookmarks live main (broken by the Dec 5 leader-sync merge, per the split-map record). Bobmarks' manager-specific additions (Netscape import/export, category-as-collection filter) were removed — they belong to the bookmarks-manager product, not the engine. Acceptance evidence is in `EXTRACTION.md`.
