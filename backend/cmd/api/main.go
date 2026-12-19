package main

import (
	"atlasengine/internal/api"
	"atlasengine/internal/corpus"
	"atlasengine/internal/database"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
)

func main() {
	// Corpus selection: default is corpus #1 (bookmarks). With
	// ATLAS_CORPUS=capability-atlas the engine boots standalone on
	// corpus #2 (atlas.db as the primary DB) and serves the
	// /api/corpus/atlas/* routes from it. EnsureSchema is corpus
	// #1-only: it would create bookmarks tables in atlas.db.
	if os.Getenv("ATLAS_CORPUS") == "capability-atlas" {
		database.InitDBForCorpus(corpus.CapabilityAtlas())
	} else {
		database.InitDB()
		database.EnsureSchema()
	}
	app := fiber.New()
	app.Use(cors.New())

	api.RegisterRoutes(app)

	atlasPath := database.ResolveRootPath("atlas.html")
	app.Get("/atlas", func(c *fiber.Ctx) error {
		return c.SendFile(atlasPath)
	})
	app.Get("/atlas.html", func(c *fiber.Ctx) error {
		return c.SendFile(atlasPath)
	})

	distDir := database.ResolveRootPath("dist")
	indexFile := filepath.Join(distDir, "index.html")
	app.Static("/", distDir)

	app.Get("/*", func(c *fiber.Ctx) error {
		if strings.HasPrefix(c.Path(), "/api/") {
			return c.Status(404).JSON(fiber.Map{"error": "endpoint not found"})
		}
		return c.SendFile(indexFile)
	})

	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "5000"
	}

	log.Printf("Atlas Engine server starting on port %s (dist=%s)...", port, distDir)
	log.Fatal(app.Listen(":" + port))
}
