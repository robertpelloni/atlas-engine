// Command atlas-enrich runs the Atlas Engine enrichment stage
// (extraction step 2): embed → cluster → nebula, in Go, against
// the NIM-hosted embedder.
//
// Usage:
//
//	atlas-enrich -db bookmarks.db -stage all|embed|cluster|nebula \
//	             [-limit 500] [-clusters 0] [-dry-run]
//
// The embed stage needs a NIM endpoint: ATLAS_NIM_BASE_URL /
// ATLAS_EMBED_MODEL / NVIDIA_API_KEY (see internal/embed).
// Cluster and nebula stages are fully local and need no key.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"

	"atlasengine/internal/database"
	"atlasengine/internal/embed"
	"atlasengine/internal/enrich"

	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

func main() {
	dbPath := flag.String("db", "", "path to the corpus bookmarks.db (default: engine resolution)")
	stage := flag.String("stage", "all", "stage to run: embed, cluster, nebula, or all")
	limit := flag.Int("limit", 500, "embed stage batch limit (spec default 500)")
	clusters := flag.Int("clusters", 0, "cluster count; 0 = auto by silhouette (spec)")
	dryRun := flag.Bool("dry-run", false, "embed stage: report how many bookmarks are pending, embed none")
	flag.Parse()

	var db *sqlx.DB
	var err error
	if *dbPath != "" {
		db, err = sqlx.Connect("sqlite", *dbPath)
		if err != nil {
			log.Fatalf("connect %s: %v", *dbPath, err)
		}
	} else {
		database.InitDB()
		db = database.DB
	}
	defer db.Close()

	ctx := context.Background()
	run := func(name string) bool { return *stage == "all" || *stage == name }

	if run("embed") {
		cfg := embed.ConfigFromEnv()
		if *dryRun {
			var pending int
			_ = db.Get(&pending, `SELECT COUNT(*) FROM bookmarks b LEFT JOIN embeddings e ON b.id = e.bookmark_id
				WHERE b.research_level = 'borg' AND (e.bookmark_id IS NULL OR LENGTH(e.vector) = 0)`)
			fmt.Printf("embed: %d borg bookmarks have no embedding (limit %d, model %s)\n", pending, *limit, cfg.Model)
		} else {
			client := embed.NewNIMClient(cfg)
			n, err := enrich.EmbedStage(ctx, db, client, *limit)
			if err != nil {
				fmt.Fprintf(os.Stderr, "embed: wrote %d vectors, stopped: %v\n", n, err)
				os.Exit(1)
			}
			fmt.Printf("embed: wrote %d vectors (model %s)\n", n, cfg.Model)
		}
	}
	if run("cluster") {
		n, err := enrich.ClusterStage(db, enrich.ClusterOptions{K: *clusters})
		if err != nil {
			log.Fatalf("cluster: %v", err)
		}
		fmt.Printf("cluster: wrote %d clusters\n", n)
	}
	if run("nebula") {
		n, err := enrich.NebulaStage(db)
		if err != nil {
			log.Fatalf("nebula: %v", err)
		}
		fmt.Printf("nebula: wrote %d points\n", n)
	}
}
