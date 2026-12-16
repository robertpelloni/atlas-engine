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

## Step 2 — restore embed/cluster IN GO (not started)

Reimplement the embed/cluster stage as a Go engine worker calling the NVIDIA NIM-hosted embedder API (SOAK v2, Robert's NIM-only ruling). The deleted Python pipeline (git history, deleted Apr 28, 2026) is the behavioral spec only — formats, chunking, cluster parameters, outputs to match — not code to resurrect.

## Step 3 — second corpus as proof (not started)

Serve atlas.db's capability entries through the same engine contract before any external consumer is promised.
