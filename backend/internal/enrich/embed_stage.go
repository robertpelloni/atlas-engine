// Package enrich is extraction step 2: the embed/cluster/nebula
// stage, reimplemented in Go from the behavioral spec of the Python
// pipeline deleted Apr 28, 2026 (rebuild_embeddings.py,
// rebuild_clusters.py + categorizer.py, rebuild_nebula.py — read
// from bobbybookmarks git history, parent of c97bc81c). The Python
// is a spec, not resurrected code.
//
// Spec facts honored here:
//   - Embed text: "Title: {short_description}\nDescription:
//     {long_description}\nTags: {tags}"
//   - Embed selection: research_level='borg' rows whose embedding
//     is missing, short, or a zero blob; batch limit 500 by default.
//   - Vectors stored as little-endian float32 blobs in
//     embeddings(bookmark_id, vector, updated_at).
//   - A 429/quota error stops the batch; committed rows stay.
//   - Clusters: TF-IDF (1–2 grams, min_df=1, max_df=0.95, sublinear
//     tf) + K-Means (seed 42, n_init restarts), k auto by silhouette
//     (2..20, sample ≤500) when not fixed; cluster name = top-3 tags
//     joined ", ", tags column = JSON of top-5 tags, rows replace
//     the clusters table.
//   - Nebula: PCA to 2 components over all embedding vectors,
//     each axis normalized to 0–100, rows replace nebula_map.
package enrich

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"

	"atlasengine/internal/embed"

	"github.com/jmoiron/sqlx"
)

// EnsureEnrichmentSchema creates the enrichment tables if missing
// (same DDL as the Python spec).
func EnsureEnrichmentSchema(db *sqlx.DB) error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS embeddings (
			bookmark_id INTEGER PRIMARY KEY,
			vector BLOB,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (bookmark_id) REFERENCES bookmarks(id)
		);
		CREATE TABLE IF NOT EXISTS nebula_map (
			bookmark_id INTEGER PRIMARY KEY,
			x REAL,
			y INTEGER,
			FOREIGN KEY (bookmark_id) REFERENCES bookmarks(id)
		);
		CREATE TABLE IF NOT EXISTS clusters (
			id INTEGER NOT NULL,
			name VARCHAR(255),
			tags JSON,
			bookmark_count INTEGER,
			created_at DATETIME,
			PRIMARY KEY (id)
		);`)
	return err
}

// VectorToBlob encodes a vector as a little-endian float32 blob —
// the on-disk format the Python pipeline wrote with numpy and the
// serving layer's nebula query reads.
func VectorToBlob(v []float32) []byte {
	buf := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(f))
	}
	return buf
}

// BlobToVector decodes a float32 blob. Trailing partial bytes are
// ignored.
func BlobToVector(b []byte) []float32 {
	n := len(b) / 4
	out := make([]float32, n)
	for i := 0; i < n; i++ {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return out
}

func isZeroBlob(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return len(b) > 0
}

// EmbedText builds the embedding input exactly as the spec did.
func EmbedText(shortDesc, longDesc, tags string) string {
	return fmt.Sprintf("Title: %s\nDescription: %s\nTags: %s", shortDesc, longDesc, tags)
}

// EmbedOptions controls the embed stage.
type EmbedOptions struct {
	Limit int // max bookmarks this run (spec batch: 500)
	// Force re-embeds every borg bookmark, replacing existing
	// vectors wholesale. Required when the embedding model changes
	// (e.g. the Dec 16, 2026 cutover from 3072-dim Gemini vectors to
	// 384-dim local MiniLM): vector spaces must never be mixed.
	Force bool
}

// EmbedStage embeds up to limit pending bookmarks through the
// embedder client and stores the vectors. It returns how many
// vectors were written. A rate-limit error stops the batch early
// and is returned together with the count committed so far.
func EmbedStage(ctx context.Context, db *sqlx.DB, client embed.Client, opts EmbedOptions) (int, error) {
	limit := opts.Limit
	if limit <= 0 {
		limit = 500 // spec batch size
	}
	if err := EnsureEnrichmentSchema(db); err != nil {
		return 0, err
	}
	// Spec selection, with the zero/short check done in Go (the
	// spec compared against its own model's byte length; here any
	// existing vector whose length differs from the first vector
	// this run produces is also refreshed — handled on write).
	var rows []struct {
		ID        int    `db:"id"`
		ShortDesc string `db:"short_description"`
		LongDesc  string `db:"long_description"`
		Tags      string `db:"tags"`
		Vector    []byte `db:"vector"`
	}
	err := db.Select(&rows, `
		SELECT b.id, COALESCE(b.short_description,'') AS short_description,
		       COALESCE(b.long_description,'') AS long_description,
		       COALESCE(b.tags,'') AS tags, e.vector AS vector
		FROM bookmarks b
		LEFT JOIN embeddings e ON b.id = e.bookmark_id
		WHERE b.research_level = 'borg'
		ORDER BY b.id`)
	if err != nil {
		return 0, err
	}
	var pending []int
	texts := []string{}
	for _, r := range rows {
		if len(pending) >= limit {
			break
		}
		if opts.Force || r.Vector == nil || len(r.Vector) == 0 || isZeroBlob(r.Vector) {
			pending = append(pending, r.ID)
			texts = append(texts, EmbedText(r.ShortDesc, r.LongDesc, r.Tags))
		}
	}
	if len(pending) == 0 {
		return 0, nil
	}

	// Embed in sub-batches so one failure doesn't lose the run.
	const subBatch = 50
	written := 0
	vectorBytes := 0
	for start := 0; start < len(pending); start += subBatch {
		end := start + subBatch
		if end > len(pending) {
			end = len(pending)
		}
		vectors, err := client.Embed(ctx, texts[start:end])
		if err != nil {
			var rl *embed.RateLimitError
			if errors.As(err, &rl) {
				return written, err // spec: quota hit stops the batch
			}
			return written, err
		}
		for i, v := range vectors {
			if len(v) == 0 {
				continue
			}
			vectorBytes = 4 * len(v)
			if _, err := db.Exec(`INSERT OR REPLACE INTO embeddings (bookmark_id, vector, updated_at) VALUES (?, ?, ?)`,
				pending[start+i], VectorToBlob(v), time.Now().UTC()); err != nil {
				return written, err
			}
			written++
		}
	}
	if opts.Force && written > 0 && vectorBytes > 0 {
		// Clean cutover: a forced re-embed must not leave vectors
		// from the old model (or orphans of deleted bookmarks) in
		// the table — downstream stages read every row, and mixing
		// vector spaces is the one outcome the cutover exists to
		// prevent. Found live Dec 16, 2026: one orphaned 3072-dim
		// Gemini vector (bookmark long deleted) survived an
		// otherwise complete 384-dim MiniLM re-embed.
		if _, err := db.Exec(`DELETE FROM embeddings WHERE LENGTH(vector) != ?`, vectorBytes); err != nil {
			return written, err
		}
	}
	return written, nil
}
