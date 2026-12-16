package enrich

import (
	"encoding/json"
	"math"
	"math/rand"
	"sort"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

// sparseVec is a TF-IDF document vector.
type sparseVec map[int]float64

func splitTags(tags string) []string {
	var out []string
	for _, t := range strings.Split(tags, ",") {
		t = strings.TrimSpace(strings.ToLower(t))
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

// tfidf builds TF-IDF vectors per the spec: documents are the
// space-joined tag lists, terms are unigrams + bigrams of the tag
// sequence, min_df=1, max_df=0.95, sublinear tf (1+ln tf), idf =
// ln((1+n)/(1+df))+1 (sklearn's smoothed idf), L2-normalized rows.
func tfidf(docs [][]string) []sparseVec {
	n := len(docs)
	df := map[string]int{}
	docTerms := make([]map[string]int, n)
	for i, tags := range docs {
		terms := map[string]int{}
		for j, t := range tags {
			terms[t]++
			if j+1 < len(tags) {
				terms[tags[j]+" "+tags[j+1]]++
			}
		}
		docTerms[i] = terms
		for term := range terms {
			df[term]++
		}
	}
	maxDF := 0.95 * float64(n)
	vocab := map[string]int{}
	for term, d := range df {
		if float64(d) <= maxDF {
			vocab[term] = len(vocab)
		}
	}
	out := make([]sparseVec, n)
	for i, terms := range docTerms {
		v := sparseVec{}
		var norm float64
		for term, tf := range terms {
			idx, ok := vocab[term]
			if !ok {
				continue
			}
			idf := math.Log((1+float64(n))/(1+float64(df[term]))) + 1
			w := (1 + math.Log(float64(tf))) * idf
			v[idx] = w
			norm += w * w
		}
		if norm > 0 {
			norm = math.Sqrt(norm)
			for k := range v {
				v[k] /= norm
			}
		}
		out[i] = v
	}
	return out
}

func sparseDist2(a, b sparseVec) float64 {
	// ||a-b||^2 = ||a||^2 + ||b||^2 - 2 a·b
	var aa, bb, ab float64
	for _, v := range a {
		aa += v * v
	}
	for _, v := range b {
		bb += v * v
	}
	small, large := a, b
	if len(b) < len(a) {
		small, large = b, a
	}
	for k, v := range small {
		ab += v * large[k]
	}
	d := aa + bb - 2*ab
	if d < 0 {
		d = 0
	}
	return d
}

// kmeans runs Lloyd's algorithm with k-means++ seeding from a
// seeded RNG (spec: random_state=42, n_init restarts — the best
// inertia wins). Deterministic for a given seed.
func kmeans(vecs []sparseVec, k, nInit, maxIter int, rng *rand.Rand) ([]int, float64) {
	n := len(vecs)
	var bestLabels []int
	bestInertia := math.Inf(1)
	for restart := 0; restart < nInit; restart++ {
		centroids := make([]sparseVec, k)
		// k-means++ seeding
		first := rng.Intn(n)
		centroids[0] = copyVec(vecs[first])
		chosen := map[int]bool{first: true}
		for c := 1; c < k; c++ {
			weights := make([]float64, n)
			var total float64
			for i, v := range vecs {
				d := math.Inf(1)
				for j := 0; j < c; j++ {
					if dj := sparseDist2(v, centroids[j]); dj < d {
						d = dj
					}
				}
				weights[i] = d
				total += d
			}
			pick := 0
			if total > 0 {
				r := rng.Float64() * total
				var acc float64
				for i, w := range weights {
					acc += w
					if acc >= r {
						pick = i
						break
					}
				}
			} else {
				for chosen[pick] {
					pick = rng.Intn(n)
				}
			}
			chosen[pick] = true
			centroids[c] = copyVec(vecs[pick])
		}
		labels := make([]int, n)
		var inertia float64
		// Precompute norms: document norms once, centroid norms per
		// iteration. sparseDist2 recomputing the centroid norm (the
		// centroid is near-dense over the whole vocabulary) for every
		// doc–centroid pair made the real corpus intractably slow.
		docNorms := make([]float64, n)
		for i, v := range vecs {
			var s float64
			for _, w := range v {
				s += w * w
			}
			docNorms[i] = s
		}
		centroidNorms := make([]float64, k)
		recomputeNorms := func() {
			for j := 0; j < k; j++ {
				var s float64
				for _, w := range centroids[j] {
					s += w * w
				}
				centroidNorms[j] = s
			}
		}
		recomputeNorms()
		distTo := func(v sparseVec, docNorm float64, j int) float64 {
			var ab float64
			c := centroids[j]
			small, large := v, c
			if len(c) < len(v) {
				small, large = c, v
			}
			for term, w := range small {
				ab += w * large[term]
			}
			d := docNorm + centroidNorms[j] - 2*ab
			if d < 0 {
				d = 0
			}
			return d
		}
		for iter := 0; iter < maxIter; iter++ {
			inertia = 0
			changed := false
			for i, v := range vecs {
				best, bd := 0, math.Inf(1)
				for j := 0; j < k; j++ {
					if d := distTo(v, docNorms[i], j); d < bd {
						bd, best = d, j
					}
				}
				if labels[i] != best {
					changed = true
				}
				labels[i] = best
				inertia += bd
			}
			// recompute centroids
			sums := make([]sparseVec, k)
			counts := make([]int, k)
			for j := range sums {
				sums[j] = sparseVec{}
			}
			for i, v := range vecs {
				l := labels[i]
				counts[l]++
				for term, w := range v {
					sums[l][term] += w
				}
			}
			for j := 0; j < k; j++ {
				if counts[j] == 0 {
					continue // keep old centroid; empty cluster
				}
				for term := range sums[j] {
					sums[j][term] /= float64(counts[j])
				}
				centroids[j] = sums[j]
			}
			recomputeNorms()
			if !changed {
				break
			}
		}
		if inertia < bestInertia {
			bestInertia = inertia
			bestLabels = append([]int(nil), labels...)
		}
	}
	return bestLabels, bestInertia
}

func copyVec(v sparseVec) sparseVec {
	out := make(sparseVec, len(v))
	for k, x := range v {
		out[k] = x
	}
	return out
}

// silhouette computes the mean silhouette score over a sample of
// points (spec: sample_size = min(500, n)), euclidean distance.
func silhouette(vecs []sparseVec, labels []int, k int, rng *rand.Rand) float64 {
	n := len(vecs)
	idx := rng.Perm(n)
	sample := idx
	if len(sample) > 500 {
		sample = sample[:500]
	}
	inSample := make(map[int]bool, len(sample))
	for _, i := range sample {
		inSample[i] = true
	}
	members := map[int][]int{}
	for _, i := range sample {
		members[labels[i]] = append(members[labels[i]], i)
	}
	var total float64
	var counted int
	for _, i := range sample {
		own := members[labels[i]]
		if len(own) < 2 {
			continue
		}
		var a float64
		for _, j := range own {
			if j != i {
				a += math.Sqrt(sparseDist2(vecs[i], vecs[j]))
			}
		}
		a /= float64(len(own) - 1)
		b := math.Inf(1)
		for l := 0; l < k; l++ {
			if l == labels[i] || len(members[l]) == 0 {
				continue
			}
			var d float64
			for _, j := range members[l] {
				d += math.Sqrt(sparseDist2(vecs[i], vecs[j]))
			}
			d /= float64(len(members[l]))
			if d < b {
				b = d
			}
		}
		if math.IsInf(b, 1) {
			continue
		}
		denom := math.Max(a, b)
		if denom == 0 {
			continue
		}
		total += (b - a) / denom
		counted++
	}
	if counted == 0 {
		return 0
	}
	return total / float64(counted)
}

// ClusterOptions controls the cluster stage.
type ClusterOptions struct {
	K       int // 0 = auto by silhouette (spec: 2..20)
	NInit   int // k-means restarts (spec: 10)
	MaxIter int
	Seed    int64
}

type clusterRow struct {
	ID   int
	Name string
	Tags []string
	IDs  []int
}

// ClusterStage rebuilds the clusters table from bookmark tags,
// per the spec. It returns the number of clusters written.
func ClusterStage(db *sqlx.DB, opts ClusterOptions) (int, error) {
	if opts.NInit <= 0 {
		opts.NInit = 10
	}
	if opts.MaxIter <= 0 {
		opts.MaxIter = 100
	}
	if opts.Seed == 0 {
		opts.Seed = 42
	}
	if err := EnsureEnrichmentSchema(db); err != nil {
		return 0, err
	}
	var rows []struct {
		ID   int    `db:"id"`
		Tags string `db:"tags"`
	}
	if err := db.Select(&rows, "SELECT id, tags FROM bookmarks WHERE tags IS NOT NULL AND tags != ''"); err != nil {
		return 0, err
	}
	var ids []int
	var docs [][]string
	for _, r := range rows {
		tags := splitTags(r.Tags)
		if len(tags) == 0 {
			continue
		}
		ids = append(ids, r.ID)
		docs = append(docs, tags)
	}
	if len(ids) < 2 {
		return 0, nil
	}
	vecs := tfidf(docs)
	rng := rand.New(rand.NewSource(opts.Seed))

	k := opts.K
	if k <= 0 {
		maxK := len(ids)
		if maxK > 20 {
			maxK = 20
		}
		bestK, bestScore := 2, -1.0
		for cand := 2; cand <= maxK; cand++ {
			labels, _ := kmeans(vecs, cand, opts.NInit, opts.MaxIter, rng)
			score := silhouette(vecs, labels, cand, rng)
			if score > bestScore {
				bestScore, bestK = score, cand
			}
		}
		k = bestK
	}
	if k < 2 {
		k = 2
	}
	if k > len(ids) {
		k = len(ids)
	}
	labels, _ := kmeans(vecs, k, opts.NInit, opts.MaxIter, rng)

	byLabel := map[int]*clusterRow{}
	for i, label := range labels {
		cr, ok := byLabel[label]
		if !ok {
			cr = &clusterRow{ID: label}
			byLabel[label] = cr
		}
		cr.IDs = append(cr.IDs, ids[i])
	}
	// top tags per cluster, spec order: frequency, ties keep first-seen
	for _, cr := range byLabel {
		counts := map[string]int{}
		var order []string
		idSet := map[int]bool{}
		for _, id := range cr.IDs {
			idSet[id] = true
		}
		for i, id := range ids {
			if !idSet[id] {
				continue
			}
			for _, t := range docs[i] {
				if counts[t] == 0 {
					order = append(order, t)
				}
				counts[t]++
			}
		}
		sort.SliceStable(order, func(a, b int) bool { return counts[order[a]] > counts[order[b]] })
		top := order
		if len(top) > 5 {
			top = top[:5]
		}
		cr.Tags = top
		nameTags := top
		if len(nameTags) > 3 {
			nameTags = nameTags[:3]
		}
		cr.Name = strings.Join(nameTags, ", ")
		if cr.Name == "" {
			cr.Name = "Cluster " + itoa(cr.ID+1)
		}
	}

	tx, err := db.Beginx()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM clusters"); err != nil {
		return 0, err
	}
	now := time.Now().Format("2006-01-02T15:04:05.000000")
	written := 0
	for label := 0; label < k; label++ {
		cr, ok := byLabel[label]
		if !ok {
			continue
		}
		tagsJSON, _ := json.Marshal(cr.Tags)
		if _, err := tx.Exec(`INSERT INTO clusters (id, name, tags, bookmark_count, created_at) VALUES (?, ?, ?, ?, ?)`,
			cr.ID, cr.Name, string(tagsJSON), len(cr.IDs), now); err != nil {
			return 0, err
		}
		written++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return written, nil
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [8]byte
	pos := len(buf)
	for i > 0 {
		pos--
		buf[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(buf[pos:])
}
