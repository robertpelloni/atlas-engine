package api

import (
	"atlasengine/internal/corpus"
	"atlasengine/internal/database"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

// TestStandaloneCapabilityAtlasBoot proves the engine can boot on
// corpus #2 alone (InitDBForCorpus(CapabilityAtlas()), no bookmarks
// DB, AtlasDB satellite nil) and serve the corpus-#2 routes from
// the primary handle. Added Dec 18, 2026 under Robert's "ATLAS FIX
// IF CAN" board — before this test, corpus #2 had only ever been
// served as a satellite of corpus #1.
func TestStandaloneCapabilityAtlasBoot(t *testing.T) {
	dir := t.TempDir()
	atlas, err := sqlx.Open("sqlite", filepath.Join(dir, "atlas.db"))
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`CREATE TABLE entries (id INTEGER PRIMARY KEY, url TEXT, page_title TEXT DEFAULT '', short_description TEXT DEFAULT '', long_description TEXT DEFAULT '', main_features TEXT DEFAULT '', tags TEXT DEFAULT '', owner TEXT DEFAULT '', repo TEXT DEFAULT '', is_github INTEGER DEFAULT 0, innovation_raw REAL DEFAULT 0, innovation REAL DEFAULT 0, quality REAL DEFAULT 0, signal REAL DEFAULT 0, is_standout INTEGER DEFAULT 0, verdict TEXT DEFAULT '', created_at TEXT DEFAULT '')`,
		`CREATE TABLE layers (name TEXT PRIMARY KEY, emoji TEXT DEFAULT '', sort_order INTEGER DEFAULT 0, is_canonical INTEGER DEFAULT 0, description TEXT DEFAULT '', subtitle TEXT DEFAULT '')`,
		`CREATE TABLE layer_membership (entry_id INTEGER, layer TEXT, subcategory TEXT DEFAULT '', is_primary INTEGER DEFAULT 0, match_score REAL DEFAULT 0, PRIMARY KEY (entry_id, layer))`,
		`INSERT INTO entries (id, url, page_title, short_description, tags, innovation) VALUES (1, 'https://x.dev/mcp-a', 'MCP A', 'an mcp server', '["mcp"]', 9.0)`,
		`INSERT INTO layers (name) VALUES ('Connectivity / MCP / A2A')`,
		`INSERT INTO layer_membership (entry_id, layer) VALUES (1, 'Connectivity / MCP / A2A')`,
	}
	for _, s := range stmts {
		if _, err := atlas.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	atlas.Close()

	// ResolveRootPath looks relative to the working directory.
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)

	prevAtlas, prevDB := database.AtlasDB, database.DB
	defer func() { database.AtlasDB, database.DB = prevAtlas, prevDB }()
	database.AtlasDB = nil
	database.InitDBForCorpus(corpus.CapabilityAtlas())
	if database.DB == nil {
		t.Fatal("standalone boot: primary DB nil")
	}

	app := fiber.New()
	RegisterRoutes(app)
	resp, err := app.Test(httptest.NewRequest("GET", "/api/corpus/atlas/summary", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var sum map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&sum); err != nil {
		t.Fatal(err)
	}
	if sum["entries"].(float64) != 1 || sum["layers"].(float64) != 1 || sum["memberships"].(float64) != 1 {
		t.Fatalf("standalone summary = %v", sum)
	}
	resp2, err := app.Test(httptest.NewRequest("GET", "/api/corpus/atlas/entries", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	var ents map[string]interface{}
	if err := json.NewDecoder(resp2.Body).Decode(&ents); err != nil {
		t.Fatal(err)
	}
	if ents["total"].(float64) != 1 {
		t.Fatalf("standalone entries = %v", ents)
	}
}
