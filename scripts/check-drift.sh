#!/usr/bin/env bash
# check-drift.sh — count borg bookmarks that have no embedding.
# Prints exactly one line: the count. Exit 0 always (the count is
# the signal; the scheduled drift check reports only when > 0).
# Usage: check-drift.sh [path-to-bookmarks.db]
set -euo pipefail
DB="${1:-$HOME/workspace/bobmarks/bookmarks.db}"
python3 - "$DB" <<'PY'
import sqlite3, sys
c = sqlite3.connect(f"file:{sys.argv[1]}?mode=ro", uri=True)
n = c.execute("""SELECT COUNT(*) FROM bookmarks b
                 LEFT JOIN embeddings e ON e.bookmark_id = b.id
                 WHERE b.research_level = 'borg' AND e.bookmark_id IS NULL""").fetchone()[0]
print(n)
PY
