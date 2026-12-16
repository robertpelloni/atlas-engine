# Extraction log — Atlas Engine

Source map: `~/workspace/bobbybookmarks-curation/atlas-engine-split-map.md`
Language policy: `~/workspace/system/language-policy-2026-12-16.md` (Go default; embed/cluster restoration in Go, NIM-hosted embedder)

## Step 1 — parameterize the corpus, prove by re-serving (IN PROGRESS)

### Done (Dec 16, 2026, this lane)

- [x] Local repo `~/workspace/atlas-engine` created (git, local only — GitHub side goes through main: empty repo via Robert's browser + mirror push from pink with bobbi's key; the Muse GitHub App cannot create repos, 403 proven).
- [x] Parent state verified:
  - bobmarks pinned source `6021e441` (v1.3.0) builds clean and its tests pass (`CGO_ENABLED=0 go build/test -buildvcs=false`, Go 1.25.0 installed at `~/workspace/tools/go` on this VM — it had no Go toolchain).
  - The VM's bobbybookmarks snapshot (HEAD `9fc00275`, Nov) also builds — it predates the Dec 5 leader-sync merge, so the recorded live-main breakage is **not reproduced in this snapshot**; it stands as the lane record, not as something this lane re-verified. Extraction therefore used the bobmarks-restored state exactly as instructed.
  - Corpus verified live against the actual DBs: 10,820 bookmarks, 3,942 embeddings, 17 clusters — matching the map.
  - Caught in flight: the bobmarks lane landed slice 2 (`be4b3859`, capture/highlights/collections) while this extraction copied files. All atlas-engine sources were re-pinned to `6021e441` via `git show`, so slice-2 manager work did not leak into the engine.
- [x] Engine lifted into module `atlasengine`: `internal/database` (registry + schema), `internal/models`, `internal/api` (routes), `cmd/api`, `cmd/worker`.
- [x] Corpus parameterization (first cut): `internal/corpus` defines the corpus contract (primary file, item table, satellite map, schema contract); `database.InitDB` now delegates to `InitDBForCorpus(corpus.Bookmarks())`. Handlers still read the package-level handles, preserving response behavior.
- [x] Engine surface trimmed to the map's 20 routes: bobmarks' Netscape import/export (3 routes) and its category-as-collection query filter were removed (manager-product features, not engine).
- [x] **Acceptance run — byte-identical re-serving:** reference binary built from bobmarks `6021e441` and the atlas-engine binary were run side-by-side against identical copies of the real DBs (bookmarks/atlas/borg/catalog):
  - 15 GET endpoints tested (all GET routes, incl. paged/filtered bookmark queries): **14 byte-identical**; `/api/analytics/tags` returns the same set/values with tie order swapped — proven nondeterministic in the *reference itself* (repeated calls to the reference swap the two 2354-count tags), so this is inherited behavior, not an extraction regression.
  - 4 POST stub routes (categories/refresh, deduplicate, research start/stop): byte-identical.
  - Remaining POST routes (`/api/bookmarks`, `/api/import`) share the identical lifted handler and were not run against the live corpus copies to avoid mutating the acceptance DBs; `/api/database/download` serves the same `BookmarksDBPath` file.
- [x] Unit test carried over and passing: `TestBorgSchemaEndpointsAndSkillEngine`.

### Not yet done in step 1

- [ ] Handler-level parameterization: handlers still reference the bookmarks schema by name (Borg/legacy dual-schema paths). Full generic-item handlers are a later slice; the contract + storage seam are in place.
- [ ] GitHub repo (via main) + pink super-repo sync / fleet session (HyperNexus lane, once the GitHub repo exists).

## Step 2 — restore embed/cluster IN GO (CODE COMPLETE Dec 16, 2026; live NIM run pending a key/host)

Reimplement the embed/cluster stage as a Go engine worker calling the NVIDIA NIM-hosted embedder API (SOAK v2, Robert's NIM-only ruling). The deleted Python pipeline (git history, deleted Apr 28, 2026) is the behavioral spec only — formats, chunking, cluster parameters, outputs to match — not code to resurrect.

- [x] Behavioral spec extracted from git history (parent of `c97bc81c` in the shared history): `rebuild_embeddings.py` (text format, borg-only selection, 500 batch, float32 blob, 429-stop), `rebuild_clusters.py` + `categorizer.py` (TF-IDF 1–2 grams / min_df 1 / max_df 0.95 / sublinear tf; K-Means seed 42, n_init 10; k auto by silhouette 2..20 sample ≤500; name = top-3 tags, tags JSON = top-5), `rebuild_nebula.py` (PCA-2, axes normalized 0–100).
- [x] `internal/embed`: NIM client for the OpenAI-compatible `POST /embeddings` surface (hosted `integrate.api.nvidia.com/v1` or a self-hosted NIM), config from env only (`ATLAS_NIM_BASE_URL`, `ATLAS_EMBED_MODEL` default `nvidia/nv-embedqa-e5-v5`, `NVIDIA_API_KEY`/`NIM_API_KEY` — never stored). 429 surfaces as a typed `RateLimitError`.
- [x] `internal/enrich`: EmbedStage (spec selection + text format + float32 LE blobs + sub-batches of 50 + 429-stop), ClusterStage (TF-IDF + K-Means + silhouette auto-k in pure Go, sparse vectors), NebulaStage (PCA-2 by power iteration/deflation). `cmd/enrich` CLI: `-stage embed|cluster|nebula|all`, `-limit`, `-clusters`, `-dry-run`.
- [x] Tests pass: embed stage against a fake NIM HTTP server (selection, blob format, idempotent second run), cluster+nebula on a synthetic 3-group corpus.
- [x] **Real-corpus verification (on a copy — the live DBs were not touched):** cluster at k=17 wrote 17 clusters covering 10,805 tagged bookmarks in ~57s; top clusters reproduce the original's character (two match the Apr 22 originals exactly in name+count: "other, assimilated, auto-pulse" = 1,365 and "development tools & libraries, …" = 716). Nebula rebuilt all 3,942 points in ~1.7s, ranges exactly 0–100 on both axes. Embed dry-run: 6,870 borg bookmarks have no embedding yet (3,942 exist) — that's the backlog a live NIM run would work through, 500 per batch per the spec.
- [x] **RULING + LIVE RUN (Dec 16, 2026): Robert ruled (a) — mirror production, local MiniLM.** Implemented `embed.LocalMiniLMClient` behind the existing `embed.Client` seam: hugot v0.7.0 (newest hugot matching this module's Go 1.25; v0.8+ forces a toolchain bump) ORT feature-extraction pipeline over all-MiniLM-L6-v2, in-process, no network, no key; `HYPERNEXUS_EMBED_MODEL_PATH` honored (atlas override `ATLAS_EMBED_MODEL_PATH`). The NIM client stays in the tree as built-and-tested, non-production code. Non-ORT builds compile a stub that errors clearly, so the engine's default pure-Go build/tests stay green; the ORT build is `CGO_ENABLED=1 go build -tags ORT ./cmd/enrich` with `CGO_LDFLAGS=-L<dir with libtokenizers.a>` (daulet/tokenizers v1.26.0 static lib) and `ATLAS_ORT_LIB=<onnxruntime 1.24.1 lib dir>` at runtime (yalue v1.27 bindings require ORT API 24 — 1.20.1 fails init, verified). Model files (model.onnx 87 MB + tokenizer.json, from HF sentence-transformers/all-MiniLM-L6-v2) and runtimes live under `~/workspace/tools/` on this VM, never in the repo.
  **Full clean re-embed, verified on a corpus copy (live DBs untouched):** force mode re-embedded all **10,811** borg bookmarks in 6m28s → every embedding row is now 1536 bytes (384-dim); a force-mode cleanup (added after inspection caught it) deletes any vector whose byte length differs from the run's — it removed one orphaned 3072-dim Gemini vector whose bookmark no longer exists. Cluster rebuild: **17 clusters over 11,432 tagged bookmarks** (~52s). Nebula rebuild: **10,811 points**, axes exactly 0–100 (~1.4s). Semantic sanity: an MCP-servers bookmark's nearest neighbors are the corpus's other MCP directories at cosine 0.92 / 0.89 / 0.84 — the space is real, not just well-formed. Note on counts: the source DB was bobmarks' *working* bookmarks.db, which their lane has since grown with a Raindrop.io import (11,447 total bookmarks now) — the numbers above are against that current copy, reconciled row-by-row, not against the older 10,820 snapshot.
- [ ] **Live embed run on the production corpus** — the run above proves the pipeline end-to-end on a copy; pointing it at a production bookmarks.db is a separate act for the owning lane/Robert, not done here.
- [ ] *(Superseded premise, kept for the record:)* **Live embed run — HELD pending Robert's ruling (premise correction, Dec 16, 2026):** the "SOAK v2 embedder = NVIDIA NIM-hosted" premise this step was built under was **wrong**. The HyperNexus lane verified against pink's live tree (sheet: `~/workspace/fleet-build/h1/pending-report-nim-facts.md`, on pink/main's side — not present on this VM, and this VM's tormentnexus clone has no `local_embed.go`, so this lane could not independently re-verify; the correction is taken from that lane's verified report via main): **there is no NIM endpoint in production.** The kernel's embedder is a local ONNX hugot pipeline (`go/internal/memorystore/local_embed.go`), model all-MiniLM-L6-v2, 384-dim, no network call, no credential — the only env var is `HYPERNEXUS_EMBED_MODEL_PATH`. The Dec 15 NIM-hosted line was a delegated recommendation never implemented in the kernel line; the in-force NIM-only ruling belongs to freellm's backbone (Dec 13) — a cross-filing that propagated into the split map and into this lane's instructions.
  Robert's options, being put to him by main: **(a)** mirror the kernel's proven local MiniLM-ONNX approach (zero keys, matches production exactly, 384-dim), or **(b)** provision a fresh NVIDIA API key via the vault and run atlas against `integrate.api.nvidia.com` with the NIM client already built. The `embed.Client` interface is the seam either way: option (a) is a new Client implementation (hugot/ONNX), option (b) is the existing one — **no stage code changes under either**. Live run held until Robert rules. Under either option the corpus gets a clean full re-embed (never mix vector spaces).
- Honest limits: Go K-Means cannot be bit-identical to sklearn's (different RNG/init internals) — parameters, formats, and outputs match the spec, cluster *assignments* will differ in detail. The original embeddings are 3072-dim Gemini vectors; NIM vectors will have the model's own dimension — the blob format is dimension-agnostic, and nebula/cluster stages don't care, but old and new vectors must not be mixed in one nebula build (a full re-embed is the clean cutover).

## Step 3 — second corpus as proof (DONE Dec 16, 2026)

atlas.db's capability entries are served through the engine as a
second corpus. `corpus.CapabilityAtlas()` defines it (item table
`entries`; column mapping in code: page_title→title; tags stored as
a JSON array string vs corpus #1's CSV). New additive routes under
`/api/corpus/atlas/` — summary, entries (paged, `q` search, `layer`
filter), layers — query the real atlas.db schema (layers.name /
layer_membership.layer). Corpus #1's 20 routes are untouched; their
byte-identical acceptance stands.

**Latent bug found and documented, deliberately not fixed:**
corpus #1's existing `/api/atlas/summary` joins layers on (id, slug,
layer_id) columns that don't exist in the real atlas.db, so its
`layers` list silently returns [] while its counts are correct —
verified live against the real DB (total_entries 17533,
total_layers 14, layers []). The corpus-#2 routes return the layers
properly; fixing the old route would change corpus #1's accepted
responses and belongs to that corpus's owner.

Verified against a copy of the real atlas.db: summary 17,533
entries / 14 layers / 24,248 memberships; per-layer counts sum
exactly to 24,248; entries paging, search, and layer filter all
return real rows; unit tests cover the routes on a fixture built in
the real schema.
