// Command atlas-enrich runs the Atlas Engine enrichment stage
// (extraction step 2): embed → cluster → nebula, in Go.
//
// Usage:
//
//	atlas-enrich -db bookmarks.db -stage all|embed|cluster|nebula \
//	             [-limit 500] [-clusters 0] [-force] [-dry-run]
//
// The production embedder (Robert's Dec 16, 2026 ruling) is the
// local all-MiniLM-L6-v2 ONNX pipeline (-embedder local, the
// default): in-process, no network, no key; it needs a build with
// CGO_ENABLED=1 -tags ORT and the model directory located via
// ATLAS_EMBED_MODEL_PATH / HYPERNEXUS_EMBED_MODEL_PATH (see
// internal/embed). The NIM client (-embedder nim) remains in the
// tree as built-and-tested code but is not the production path.
// Cluster and nebula stages are fully local either way.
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
	embedder := flag.String("embedder", "local", "embedder: local (MiniLM-ONNX, production per Dec 16 ruling) or nim (hosted API, non-production)")
	force := flag.Bool("force", false, "embed stage: re-embed every borg bookmark, replacing existing vectors wholesale (required on any model change)")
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
			var client embed.Client
			if *embedder == "nim" {
				client = embed.NewNIMClient(cfg)
			} else {
				local, err := embed.NewLocalMiniLMClient(embed.LocalConfigFromEnv())
				if err != nil {
					log.Fatalf("local embedder: %v", err)
				}
				defer local.Close()
				client = local
			}
			n, err := enrich.EmbedStage(ctx, db, client, enrich.EmbedOptions{Limit: *limit, Force: *force})
			if err != nil {
				fmt.Fprintf(os.Stderr, "embed: wrote %d vectors, stopped: %v\n", n, err)
				os.Exit(1)
			}
			fmt.Printf("embed: wrote %d vectors (embedder %s, model %s)\n", n, *embedder, client.Model())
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
