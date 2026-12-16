package enrich

import (
	"math"

	"github.com/jmoiron/sqlx"
)

// NebulaStage rebuilds nebula_map: PCA to 2 components over all
// embedding vectors, each axis min-max normalized to 0–100
// (rebuild_nebula.py spec). Returns rows written.
//
// PCA is computed by power iteration with deflation on the
// centered data (equivalent result to sklearn's PCA for the top-2
// components, without materializing the D×D covariance).
func NebulaStage(db *sqlx.DB) (int, error) {
	if err := EnsureEnrichmentSchema(db); err != nil {
		return 0, err
	}
	var rows []struct {
		ID     int    `db:"bookmark_id"`
		Vector []byte `db:"vector"`
	}
	if err := db.Select(&rows, "SELECT bookmark_id, vector FROM embeddings ORDER BY bookmark_id"); err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	dim := len(rows[0].Vector) / 4
	if dim == 0 {
		return 0, nil
	}
	n := len(rows)
	// Centered data, row-major float64.
	data := make([][]float64, n)
	mean := make([]float64, dim)
	for i, r := range rows {
		v := BlobToVector(r.Vector)
		row := make([]float64, dim)
		for j := 0; j < dim && j < len(v); j++ {
			row[j] = float64(v[j])
			mean[j] += row[j]
		}
		data[i] = row
	}
	for j := range mean {
		mean[j] /= float64(n)
	}
	for i := range data {
		for j := 0; j < dim; j++ {
			data[i][j] -= mean[j]
		}
	}

	pc1 := topComponent(data, dim, nil)
	pc2 := topComponent(data, dim, pc1)
	coords := make([][2]float64, n)
	var minX, maxX, minY, maxY float64
	minX, minY = math.Inf(1), math.Inf(1)
	maxX, maxY = math.Inf(-1), math.Inf(-1)
	for i, row := range data {
		var x, y float64
		for j := 0; j < dim; j++ {
			x += row[j] * pc1[j]
			y += row[j] * pc2[j]
		}
		coords[i] = [2]float64{x, y}
		if x < minX {
			minX = x
		}
		if x > maxX {
			maxX = x
		}
		if y < minY {
			minY = y
		}
		if y > maxY {
			maxY = y
		}
	}
	normalize := func(v, lo, hi float64) float64 {
		if hi == lo {
			return 0
		}
		return (v - lo) / (hi - lo) * 100
	}

	tx, err := db.Beginx()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM nebula_map"); err != nil {
		return 0, err
	}
	for i, r := range rows {
		if _, err := tx.Exec(`INSERT INTO nebula_map (bookmark_id, x, y) VALUES (?, ?, ?)`,
			r.ID, normalize(coords[i][0], minX, maxX), normalize(coords[i][1], minY, maxY)); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

// topComponent returns the leading eigenvector of X^T X by power
// iteration, orthogonalized against `against` (deflation for the
// second component).
func topComponent(data [][]float64, dim int, against []float64) []float64 {
	v := make([]float64, dim)
	for j := range v {
		v[j] = 1
	}
	orthogonalize(v, against)
	normalizeVec(v)
	for iter := 0; iter < 200; iter++ {
		// w = X^T (X v)
		xv := make([]float64, len(data))
		for i, row := range data {
			var s float64
			for j := 0; j < dim; j++ {
				s += row[j] * v[j]
			}
			xv[i] = s
		}
		w := make([]float64, dim)
		for i, row := range data {
			if xv[i] == 0 {
				continue
			}
			for j := 0; j < dim; j++ {
				w[j] += row[j] * xv[i]
			}
		}
		orthogonalize(w, against)
		norm := normalizeVec(w)
		if norm == 0 {
			break
		}
		var delta float64
		for j := 0; j < dim; j++ {
			d := math.Abs(w[j] - v[j])
			if d > delta {
				delta = d
			}
		}
		copy(v, w)
		if delta < 1e-10 {
			break
		}
	}
	return v
}

func orthogonalize(v, against []float64) {
	if against == nil {
		return
	}
	var dot float64
	for j := range v {
		dot += v[j] * against[j]
	}
	for j := range v {
		v[j] -= dot * against[j]
	}
}

func normalizeVec(v []float64) float64 {
	var norm float64
	for _, x := range v {
		norm += x * x
	}
	norm = math.Sqrt(norm)
	if norm == 0 {
		return 0
	}
	for j := range v {
		v[j] /= norm
	}
	return norm
}
