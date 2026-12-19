package api

import (
	"atlasengine/internal/database"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

// buildAtlasCorpusFixture creates a temp dir holding a minimal
// corpus-#1 bookmarks.db (so InitDB succeeds) and a small atlas.db
// in the real atlas.db schema.
func buildAtlasCorpusFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	primary, err := sqlx.Open("sqlite", filepath.Join(dir, "bookmarks.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = primary.Exec(`CREATE TABLE bookmarks (id INTEGER PRIMARY KEY, url TEXT, page_title TEXT, short_description TEXT, tags TEXT, created_at TEXT);
	CREATE TABLE categories (id INTEGER PRIMARY KEY, name TEXT, slug TEXT, icon TEXT, color TEXT, description TEXT, sort_order INTEGER, bookmark_count INTEGER, created_at TEXT, updated_at TEXT);
	CREATE TABLE collections (id INTEGER PRIMARY KEY, name TEXT, description TEXT, icon TEXT, color TEXT, sort_order INTEGER, is_public INTEGER, created_at TEXT, updated_at TEXT);
	CREATE TABLE bookmark_categories (bookmark_id INTEGER, category_id INTEGER);
	CREATE TABLE bookmark_collections (bookmark_id INTEGER, collection_id INTEGER);
	CREATE TABLE embeddings (bookmark_id INTEGER, vector BLOB);
	CREATE TABLE clusters (id INTEGER PRIMARY KEY, name TEXT, description TEXT, bookmark_count INTEGER, tags TEXT, created_at TEXT);
	CREATE TABLE nebula_map (bookmark_id INTEGER, x REAL, y REAL, cluster_id INTEGER)`)
	if err != nil {
		t.Fatal(err)
	}
	primary.Close()

	atlas, err := sqlx.Open("sqlite", filepath.Join(dir, "atlas.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer atlas.Close()
	stmts := []string{
		`CREATE TABLE entries (id INTEGER PRIMARY KEY, url TEXT, page_title TEXT DEFAULT '', short_description TEXT DEFAULT '', long_description TEXT DEFAULT '', main_features TEXT DEFAULT '', tags TEXT DEFAULT '', owner TEXT DEFAULT '', repo TEXT DEFAULT '', is_github INTEGER DEFAULT 0, innovation_raw REAL DEFAULT 0, innovation REAL DEFAULT 0, quality REAL DEFAULT 0, signal REAL DEFAULT 0, is_standout INTEGER DEFAULT 0, verdict TEXT DEFAULT '', created_at TEXT DEFAULT '')`,
		`CREATE TABLE layers (name TEXT PRIMARY KEY, emoji TEXT DEFAULT '', sort_order INTEGER DEFAULT 0, is_canonical INTEGER DEFAULT 0, description TEXT DEFAULT '', subtitle TEXT DEFAULT '')`,
		`CREATE TABLE layer_membership (entry_id INTEGER, layer TEXT, subcategory TEXT DEFAULT '', is_primary INTEGER DEFAULT 0, match_score REAL DEFAULT 0, PRIMARY KEY (entry_id, layer))`,
		`INSERT INTO entries (id, url, page_title, short_description, tags, innovation) VALUES (1, 'https://x.dev/mcp-a', 'MCP A', 'an mcp server', '["mcp"]', 9.0)`,
		`INSERT INTO entries (id, url, page_title, short_description, tags, innovation) VALUES (2, 'https://x.dev/other', 'Other', 'something else', '["misc"]', 5.0)`,
		`INSERT INTO layers (name) VALUES ('Connectivity / MCP / A2A')`,
		`INSERT INTO layers (name) VALUES ('Empty Layer')`,
		`INSERT INTO layer_membership (entry_id, layer) VALUES (1, 'Connectivity / MCP / A2A')`,
	}
	for _, s := range stmts {
		if _, err := atlas.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	return dir
}

func TestAtlasCorpusRoutes(t *testing.T) {
	dir := buildAtlasCorpusFixture(t)
	bookmarksDB, err := sqlx.Open("sqlite", filepath.Join(dir, "bookmarks.db"))
	if err != nil {
		t.Fatal(err)
	}
	atlasDB, err := sqlx.Open("sqlite", filepath.Join(dir, "atlas.db"))
	if err != nil {
		t.Fatal(err)
	}
	database.DB = bookmarksDB
	database.AtlasDB = atlasDB
	// Windows cannot unlink a SQLite file while a handle is open; close both
	// before t.TempDir cleanup runs. Capture the handles so later tests that
	// overwrite the package globals don't strand these.
	t.Cleanup(func() {
		_ = bookmarksDB.Close()
		_ = atlasDB.Close()
	})
	app := fiber.New()
	RegisterRoutes(app)
	get := func(path string) (int, []byte) {
		resp, err := app.Test(httptest.NewRequest("GET", path, nil))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		buf := make([]byte, 0)
		tmp := make([]byte, 4096)
		for {
			n, err := resp.Body.Read(tmp)
			buf = append(buf, tmp[:n]...)
			if err != nil {
				break
			}
		}
		return resp.StatusCode, buf
	}
	var sum map[string]interface{}
	code, body := get("/api/corpus/atlas/summary")
	if code != 200 || json.Unmarshal(body, &sum) != nil {
		t.Fatalf("summary code=%d body=%s", code, body)
	}
	if sum["entries"].(float64) != 2 || sum["layers"].(float64) != 2 || sum["memberships"].(float64) != 1 {
		t.Fatalf("summary = %v", sum)
	}
	code, body = get("/api/corpus/atlas/layers")
	var layerRows []map[string]interface{}
	if code != 200 || json.Unmarshal(body, &layerRows) != nil {
		t.Fatalf("layers code=%d body=%s", code, body)
	}
	if len(layerRows) != 2 || layerRows[0]["name"] != "Connectivity / MCP / A2A" || layerRows[0]["count"].(float64) != 1 || layerRows[1]["count"].(float64) != 0 {
		t.Fatalf("layers = %v", layerRows)
	}
	var ents map[string]interface{}
	_, body = get("/api/corpus/atlas/entries?layer=Connectivity%20%2F%20MCP%20%2F%20A2A")
	if json.Unmarshal(body, &ents) != nil || ents["total"].(float64) != 1 {
		t.Fatalf("layer-filtered entries = %s", body)
	}
	_, body = get("/api/corpus/atlas/entries?q=mcp")
	if json.Unmarshal(body, &ents) != nil || ents["total"].(float64) != 1 {
		t.Fatalf("q entries = %s", body)
	}
	_, body = get("/api/corpus/atlas/entries")
	if json.Unmarshal(body, &ents) != nil || ents["total"].(float64) != 2 {
		t.Fatalf("all entries = %s", body)
	}
}
