package database

import (
	"atlasengine/internal/corpus"
	"log"
	"os"
	"path/filepath"

	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

var (
	DB              *sqlx.DB
	ArchiveDB       *sqlx.DB
	BorgDB          *sqlx.DB
	AtlasDB         *sqlx.DB
	CatalogDB       *sqlx.DB
	BookmarksDBPath string
	IsBorgSchema    bool
)

// ResolveRootPath locates an existing file/directory across the workspace root
// (., .., ../.., ../../..) first, falling back to container volume (/data).
func ResolveRootPath(rel string) string {
	candidates := []string{
		rel,
		filepath.Join("..", rel),
		filepath.Join("..", "..", rel),
		filepath.Join("..", "..", "..", rel),
		filepath.Join("/data", rel),
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil {
			if info.IsDir() || info.Size() > 0 {
				return c
			}
		}
	}
	for _, c := range candidates[:4] {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return rel
}

func connectOptionalDB(rel string) *sqlx.DB {
	p := ResolveRootPath(rel)
	if info, err := os.Stat(p); err != nil || info.Size() == 0 {
		return nil
	}
	db, err := sqlx.Connect("sqlite", p)
	if err != nil {
		log.Printf("Optional DB %s not connected: %v", p, err)
		return nil
	}
	return db
}

func DetectSchema(db *sqlx.DB, itemTable string) bool {
	type colInfo struct {
		Cid        int     `db:"cid"`
		Name       string  `db:"name"`
		Type       string  `db:"type"`
		NotNull    int     `db:"notnull"`
		DfltValue  *string `db:"dflt_value"`
		PrimaryKey int     `db:"pk"`
	}
	var cols []colInfo
	if err := db.Select(&cols, "PRAGMA table_info("+itemTable+")"); err != nil {
		return false
	}
	hasShortDesc := false
	hasResearchStatus := false
	for _, c := range cols {
		if c.Name == "short_description" || c.Name == "research_level" {
			hasShortDesc = true
		}
		if c.Name == "research_status" {
			hasResearchStatus = true
		}
	}
	return hasShortDesc && !hasResearchStatus
}

// ActiveCorpus is the corpus the engine is currently serving.
// Step 1 of the extraction parameterizes the corpus: handlers still
// read the package-level handles below (preserving byte-identical
// responses), but which files those handles open is now driven by
// the corpus contract in atlasengine/internal/corpus.
var ActiveCorpus corpus.Corpus

func InitDB() {
	InitDBForCorpus(corpus.Bookmarks())
}

func InitDBForCorpus(c corpus.Corpus) {
	ActiveCorpus = c
	var err error
	BookmarksDBPath = ResolveRootPath(c.PrimaryFile)
	log.Printf("Connecting to main database at %s...", BookmarksDBPath)
	DB, err = sqlx.Connect("sqlite", BookmarksDBPath)
	if err != nil {
		log.Fatalf("CRITICAL: Failed to connect to database %s: %v", BookmarksDBPath, err)
	}
	IsBorgSchema = DetectSchema(DB, c.ItemTable)
	log.Printf("Main database connected (BorgSchema=%v).", IsBorgSchema)

	ArchiveDB = connectOptionalDB(c.Satellites["archive"])
	BorgDB = connectOptionalDB(c.Satellites["borg"])
	AtlasDB = connectOptionalDB(c.Satellites["atlas"])
	CatalogDB = connectOptionalDB(c.Satellites["catalog"])

	if BorgDB != nil {
		_ = InitSkillEngine(BorgDB.DB)
	} else {
		_ = InitSkillEngine(DB.DB)
	}
	log.Println("Database initialization complete.")
}

func EnsureSchema() {
	t := ActiveCorpus.ItemTable
	var tableCount int
	_ = DB.Get(&tableCount, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='"+t+"'")
	if tableCount == 0 {
		schema := `
		CREATE TABLE IF NOT EXISTS ` + t + ` (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			url TEXT UNIQUE,
			category TEXT,
			short_description TEXT,
			long_description TEXT,
			tags TEXT,
			main_features TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			research_level TEXT DEFAULT 'heuristic',
			innovation_score INTEGER DEFAULT 0
		);`
		DB.MustExec(schema)
		IsBorgSchema = true
	}

	auxSchema := `
	CREATE TABLE IF NOT EXISTS clusters (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT UNIQUE
	);
	CREATE TABLE IF NOT EXISTS tags (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT UNIQUE
	);
	CREATE TABLE IF NOT EXISTS import_sessions (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		source_type VARCHAR(50),
		source_name VARCHAR(255),
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		total_count INTEGER,
		imported_count INTEGER,
		duplicate_count INTEGER
	);`
	DB.MustExec(auxSchema)
}
