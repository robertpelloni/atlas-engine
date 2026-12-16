package enrich

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"atlasengine/internal/embed"

	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

func testDB(t *testing.T) *sqlx.DB {
	t.Helper()
	db, err := sqlx.Connect("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE bookmarks (
		id INTEGER PRIMARY KEY AUTOINCREMENT, url TEXT UNIQUE, category TEXT,
		short_description TEXT, long_description TEXT, tags TEXT, main_features TEXT,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		research_level TEXT DEFAULT 'heuristic', innovation_score INTEGER DEFAULT 0)`)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// fakeNIM serves the OpenAI-compatible embeddings surface and
// returns deterministic 4-dim vectors derived from the input text.
func fakeNIM(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Input []string `json:"input"`
			Model string   `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		type datum struct {
			Embedding []float32 `json:"embedding"`
			Index     int       `json:"index"`
		}
		resp := struct {
			Data []datum `json:"data"`
		}{}
		for i, text := range req.Input {
			h := float32(len(text)%7+1) / 7
			resp.Data = append(resp.Data, datum{Embedding: []float32{h, 1 - h, float32(i%3) / 3, 0.5}, Index: i})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
}

func TestEmbedStageAgainstFakeNIM(t *testing.T) {
	db := testDB(t)
	defer db.Close()
	for i := 0; i < 3; i++ {
		_, err := db.Exec(`INSERT INTO bookmarks (url, short_description, long_description, tags, research_level)
			VALUES (?, ?, ?, ?, 'borg')`, fmt.Sprintf("https://example.com/%d", i), "Title X", "Desc Y", "a,b")
		if err != nil {
			t.Fatal(err)
		}
	}
	// One non-borg row must be ignored by the spec selection.
	_, _ = db.Exec(`INSERT INTO bookmarks (url, research_level) VALUES ('https://example.com/skip', 'heuristic')`)

	srv := fakeNIM(t)
	defer srv.Close()
	client := embed.NewNIMClient(embed.Config{BaseURL: srv.URL + "/v1", Model: "test-model", InputType: "passage", Truncate: "END"})

	n, err := EmbedStage(context.Background(), db, client, EmbedOptions{Limit: 500})
	if err != nil {
		t.Fatalf("EmbedStage: %v", err)
	}
	if n != 3 {
		t.Fatalf("expected 3 vectors written, got %d", n)
	}
	var count int
	_ = db.Get(&count, "SELECT COUNT(*) FROM embeddings")
	if count != 3 {
		t.Fatalf("expected 3 embedding rows, got %d", count)
	}
	var blob []byte
	_ = db.Get(&blob, "SELECT vector FROM embeddings WHERE bookmark_id = 1")
	if len(blob) != 16 {
		t.Fatalf("expected 4-dim float32 blob (16 bytes), got %d", len(blob))
	}
	// Second run: nothing pending (spec selection skips completed rows).
	n, err = EmbedStage(context.Background(), db, client, EmbedOptions{Limit: 500})
	if err != nil || n != 0 {
		t.Fatalf("second run: n=%d err=%v, expected 0/nil", n, err)
	}
	// Force mode: a stale vector from another model (different
	// dimension) on an orphan row must be cleaned out — vector
	// spaces never mix.
	_, err = db.Exec(`INSERT INTO embeddings (bookmark_id, vector) VALUES (999, ?)`, VectorToBlob([]float32{1, 2}))
	if err != nil {
		t.Fatal(err)
	}
	n, err = EmbedStage(context.Background(), db, client, EmbedOptions{Limit: 500, Force: true})
	if err != nil || n != 3 {
		t.Fatalf("force run: n=%d err=%v, expected 3/nil", n, err)
	}
	_ = db.Get(&count, "SELECT COUNT(*) FROM embeddings WHERE LENGTH(vector) != 16")
	if count != 0 {
		t.Fatalf("force run left %d stale-dimension vectors", count)
	}
	// Embed text format matches the spec exactly.
	if got := EmbedText("S", "L", "T"); got != "Title: S\nDescription: L\nTags: T" {
		t.Fatalf("EmbedText = %q", got)
	}
}

func TestClusterAndNebulaStages(t *testing.T) {
	db := testDB(t)
	defer db.Close()
	groups := []struct {
		tags string
		n    int
	}{
		{"go, sqlite, database, backend", 12},
		{"music, synth, audio, daw", 12},
		{"game, rpg, pixel, indie", 12},
	}
	id := 0
	for _, g := range groups {
		for i := 0; i < g.n; i++ {
			id++
			_, err := db.Exec(`INSERT INTO bookmarks (url, tags, research_level) VALUES (?, ?, 'borg')`,
				fmt.Sprintf("https://example.com/%d", id), g.tags)
			if err != nil {
				t.Fatal(err)
			}
			vec := []float32{float32(id % 5), float32(len(g.tags)), 1, 2}
			if err := EnsureEnrichmentSchema(db); err != nil {
				t.Fatal(err)
			}
			_, err = db.Exec(`INSERT INTO embeddings (bookmark_id, vector) VALUES (?, ?)`, id, VectorToBlob(vec))
			if err != nil {
				t.Fatal(err)
			}
		}
	}

	written, err := ClusterStage(db, ClusterOptions{K: 3, NInit: 4})
	if err != nil {
		t.Fatalf("ClusterStage: %v", err)
	}
	if written != 3 {
		t.Fatalf("expected 3 clusters, got %d", written)
	}
	var total int
	_ = db.Get(&total, "SELECT SUM(bookmark_count) FROM clusters")
	if total != 36 {
		t.Fatalf("expected cluster bookmark_count sum 36, got %d", total)
	}
	var name string
	_ = db.Get(&name, "SELECT name FROM clusters LIMIT 1")
	if strings.TrimSpace(name) == "" {
		t.Fatal("cluster name empty")
	}

	points, err := NebulaStage(db)
	if err != nil {
		t.Fatalf("NebulaStage: %v", err)
	}
	if points != 36 {
		t.Fatalf("expected 36 nebula points, got %d", points)
	}
	var outOfRange int
	_ = db.Get(&outOfRange, "SELECT COUNT(*) FROM nebula_map WHERE x < 0 OR x > 100 OR y < 0 OR y > 100")
	if outOfRange != 0 {
		t.Fatalf("%d nebula points outside 0-100", outOfRange)
	}
	// Blob round-trip sanity.
	v := BlobToVector(VectorToBlob([]float32{1.5, -2.25}))
	if len(v) != 2 || math.Abs(float64(v[0]-1.5)) > 1e-6 || math.Abs(float64(v[1]+2.25)) > 1e-6 {
		t.Fatalf("blob round-trip failed: %v", v)
	}
}
