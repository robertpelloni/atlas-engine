// Package corpus defines the Atlas Engine corpus contract.
//
// A corpus is a single primary SQLite store holding the generic engine
// schema — an item table plus tags, embeddings, and clusters — together
// with any number of optional satellite stores that are opened only if
// present on disk (the optional-DB registry pattern lifted from the
// original bobbybookmarks db.go).
//
// The bookmarks corpus is corpus #1. The Capability Atlas dataset
// (atlas.db) is the planned corpus #2 (split-map extraction step 3);
// it is currently served as a satellite of corpus #1, exactly as in
// the original code.
package corpus

// Corpus describes one corpus the engine can serve.
type Corpus struct {
	// Name is the corpus identifier (e.g. "bookmarks").
	Name string
	// PrimaryFile is the corpus's primary SQLite file, resolved
	// relative to the workspace root (see database.ResolveRootPath).
	PrimaryFile string
	// ItemTable is the corpus's item table. The engine's analytics and
	// corpus handlers are written against this shape.
	ItemTable string
	// Satellites maps a satellite role to its SQLite file. Satellites
	// are optional: a missing or empty file yields a nil handle.
	Satellites map[string]string
}

// Bookmarks is corpus #1: the original bobbybookmarks corpus
// (10,820 bookmarks, 3,942 embeddings, 17 clusters — precomputed rows
// served read-only until extraction step 2 restores the embed/cluster
// stage in Go).
func Bookmarks() Corpus {
	return Corpus{
		Name:        "bookmarks",
		PrimaryFile: "bookmarks.db",
		ItemTable:   "bookmarks",
		Satellites: map[string]string{
			"archive": "bookmarks_archive.db",
			"borg":    "borg.db",
			"atlas":   "atlas.db",
			"catalog": "catalog.db",
		},
	}
}

// CapabilityAtlas is corpus #2 (extraction step 3): the Capability
// Atlas dataset in atlas.db — 17,533 entries across 14 layers.
// Its item table is `entries`, whose columns map onto the contract
// as follows: id→id, url→url, page_title→title, short_description,
// long_description, tags (a JSON array string here, vs the CSV the
// bookmarks corpus stores — a corpus-data difference, handled at
// read time), created_at. atlas.db has no embeddings/clusters/
// nebula tables: enrichment has never been run for this corpus,
// and the layers + layer_membership tables play the grouping role
// clusters play for corpus #1.
func CapabilityAtlas() Corpus {
	return Corpus{
		Name:        "capability-atlas",
		PrimaryFile: "atlas.db",
		ItemTable:   "entries",
		Satellites:  map[string]string{},
	}
}

// SchemaContract lists the tables the engine requires in a corpus's
// primary store. EnsureSchema in the database package creates the
// auxiliary tables (clusters, tags, import_sessions) when missing;
// the item table and the precomputed enrichment tables (embeddings,
// nebula_map) are corpus content, produced by the enrichment stage.
var SchemaContract = []string{
	"bookmarks",       // item table (corpus #1 name; see Corpus.ItemTable)
	"tags",            // generic: tag vocabulary
	"embeddings",      // generic: (item_id, vector blob, updated_at)
	"clusters",        // generic: cluster vocabulary
	"import_sessions", // generic: import accounting
}
