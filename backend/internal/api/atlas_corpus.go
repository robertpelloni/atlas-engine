package api

import (
	"atlasengine/internal/corpus"
	"atlasengine/internal/database"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jmoiron/sqlx"
)

// Corpus #2 — the Capability Atlas (extraction step 3).
//
// These routes serve atlas.db's entries through the engine as a
// second corpus, under /api/corpus/atlas/*. They are additive:
// corpus #1's 20 routes are untouched (their byte-identical
// acceptance stands), including the existing /api/atlas/summary —
// which, note, has a latent bug against the real atlas.db schema:
// it joins layers on (id, slug, layer_id) columns that don't exist
// there, so its layers list silently comes back empty while its
// counts are correct. The corpus-#2 routes below query the real
// schema (layers.name, layer_membership.layer) and return the
// layers properly. Fixing the old route is deliberately NOT done
// here: it would change corpus #1's accepted responses.

// atlasHandle resolves the DB handle corpus #2's routes read:
// the satellite AtlasDB when the engine serves corpus #1, or the
// primary DB when the engine is booted standalone on corpus #2
// (ATLAS_CORPUS=capability-atlas — see cmd/api and the standalone
// boot test). Nil when neither applies.
func atlasHandle() *sqlx.DB {
	if database.AtlasDB != nil {
		return database.AtlasDB
	}
	if database.ActiveCorpus.Name == corpus.CapabilityAtlas().Name {
		return database.DB
	}
	return nil
}

func registerAtlasCorpusRoutes(api fiber.Router) {
	g := api.Group("/corpus/atlas")
	g.Get("/summary", getAtlasCorpusSummary)
	g.Get("/entries", getAtlasCorpusEntries)
	g.Get("/layers", getAtlasCorpusLayers)
}

type atlasLayerRow struct {
	Name  string `db:"name" json:"name"`
	Count int    `db:"count" json:"count"`
}

func atlasLayers() []atlasLayerRow {
	layers := []atlasLayerRow{}
	h := atlasHandle()
	if h == nil {
		return layers
	}
	_ = h.Select(&layers, `
		SELECT l.name AS name, COUNT(m.entry_id) AS count
		FROM layers l
		LEFT JOIN layer_membership m ON m.layer = l.name
		GROUP BY l.name
		ORDER BY count DESC`)
	if layers == nil {
		layers = []atlasLayerRow{}
	}
	return layers
}

func getAtlasCorpusLayers(c *fiber.Ctx) error {
	return c.JSON(atlasLayers())
}

func getAtlasCorpusSummary(c *fiber.Ctx) error {
	var entries, layers, memberships int
	if h := atlasHandle(); h != nil {
		_ = h.Get(&entries, "SELECT COUNT(*) FROM entries")
		_ = h.Get(&layers, "SELECT COUNT(*) FROM layers")
		_ = h.Get(&memberships, "SELECT COUNT(*) FROM layer_membership")
	}
	return c.JSON(fiber.Map{
		"corpus":      "capability-atlas",
		"entries":     entries,
		"layers":      layers,
		"memberships": memberships,
		"layer_list":  atlasLayers(),
	})
}

type atlasEntry struct {
	ID               int     `db:"id" json:"id"`
	URL              string  `db:"url" json:"url"`
	Title            string  `db:"page_title" json:"title"`
	ShortDescription string  `db:"short_description" json:"short_description"`
	LongDescription  string  `db:"long_description" json:"long_description,omitempty"`
	Tags             string  `db:"tags" json:"tags"`
	Owner            string  `db:"owner" json:"owner,omitempty"`
	Repo             string  `db:"repo" json:"repo,omitempty"`
	Innovation       float64 `db:"innovation" json:"innovation"`
	CreatedAt        string  `db:"created_at" json:"created_at"`
}

func getAtlasCorpusEntries(c *fiber.Ctx) error {
	h := atlasHandle()
	if h == nil {
		return c.JSON(fiber.Map{"entries": []atlasEntry{}, "total": 0, "page": 1, "pages": 0})
	}
	q := strings.TrimSpace(c.Query("q", ""))
	layer := strings.TrimSpace(c.Query("layer", ""))
	page, _ := strconv.Atoi(c.Query("page", "1"))
	if page < 1 {
		page = 1
	}
	perPage, _ := strconv.Atoi(c.Query("per_page", c.Query("limit", "50")))
	if perPage < 1 || perPage > 500 {
		perPage = 50
	}
	offset := (page - 1) * perPage

	where := " WHERE 1=1"
	args := []interface{}{}
	if q != "" {
		like := "%" + q + "%"
		where += " AND (e.url LIKE ? OR e.page_title LIKE ? OR e.short_description LIKE ? OR e.tags LIKE ?)"
		args = append(args, like, like, like, like)
	}
	from := " FROM entries e"
	if layer != "" {
		from += " JOIN layer_membership m ON m.entry_id = e.id AND m.layer = ?"
		args = append([]interface{}{layer}, args...)
	}
	var total int
	_ = h.Get(&total, "SELECT COUNT(*)"+from+where, args...)
	queryArgs := append(append([]interface{}{}, args...), perPage, offset)
	var entries []atlasEntry
	err := h.Select(&entries, `
		SELECT e.id, e.url, COALESCE(e.page_title,'') AS page_title,
		       COALESCE(e.short_description,'') AS short_description,
		       COALESCE(e.long_description,'') AS long_description,
		       COALESCE(e.tags,'') AS tags, COALESCE(e.owner,'') AS owner,
		       COALESCE(e.repo,'') AS repo, COALESCE(e.innovation,0) AS innovation,
		       COALESCE(e.created_at,'') AS created_at
		`+from+where+" ORDER BY e.innovation DESC, e.id LIMIT ? OFFSET ?", queryArgs...)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	if entries == nil {
		entries = []atlasEntry{}
	}
	return c.JSON(fiber.Map{
		"entries": entries,
		"total":   total,
		"page":    page,
		"pages":   (total + perPage - 1) / perPage,
	})
}
