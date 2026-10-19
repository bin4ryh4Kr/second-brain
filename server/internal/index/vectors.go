package index

import (
	"encoding/binary"
	"math"
	"sort"
	"strings"
)

type chunkVec struct {
	path  string
	text  string
	model string    // embedding model that produced vec
	vec   []float32 // normalized to unit length so dot product == cosine
}

// EmbedKey is what a note's stored chunks are keyed by: its content hash plus
// the embedding model. Vectors from different models live in different
// spaces, so switching models must re-embed even unchanged notes.
func EmbedKey(hash, model string) string { return hash + "@" + model }

// modelOf extracts the model from an EmbedKey. Chunks stored before keys
// carried a model return "", which never matches, so they get re-embedded.
func modelOf(key string) string {
	if _, m, ok := strings.Cut(key, "@"); ok {
		return m
	}
	return ""
}

type Chunk struct {
	Path  string  `json:"path"`
	Text  string  `json:"text"`
	Score float64 `json:"score"`
}

// EmbeddedHash reports a note's current content hash and the EmbedKey its
// stored chunks were made with, so unchanged notes are never re-embedded.
func (ix *Index) EmbeddedHash(path string) (current, embedded string) {
	ix.db.QueryRow(`SELECT hash FROM notes WHERE path = ?`, path).Scan(&current)
	ix.db.QueryRow(`SELECT hash FROM chunks WHERE path = ? LIMIT 1`, path).Scan(&embedded)
	return
}

// PutChunks replaces a note's embedded chunks. key is an EmbedKey.
func (ix *Index) PutChunks(path, key string, texts []string, vecs [][]float32) error {
	tx, err := ix.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM chunks WHERE path = ?`, path); err != nil {
		return err
	}
	mem := make([]chunkVec, 0, len(texts))
	for i, t := range texts {
		v := normalize(vecs[i])
		if _, err := tx.Exec(`INSERT INTO chunks(path, idx, hash, text, vec) VALUES(?,?,?,?,?)`,
			path, i, key, t, encode(v)); err != nil {
			return err
		}
		mem = append(mem, chunkVec{path: path, text: t, model: modelOf(key), vec: v})
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// Until loadVecs has run, the database is the only copy: appending here
	// too would count these chunks twice once it loads them.
	ix.vecMu.Lock()
	if ix.loaded {
		ix.vecs = append(filterOut(ix.vecs, path), mem...)
	}
	ix.vecMu.Unlock()
	return nil
}

func (ix *Index) dropVecs(path string) {
	ix.vecMu.Lock()
	if ix.loaded {
		ix.vecs = filterOut(ix.vecs, path)
	}
	ix.vecMu.Unlock()
}

func filterOut(vs []chunkVec, path string) []chunkVec {
	out := vs[:0]
	for _, v := range vs {
		if v.path != path {
			out = append(out, v)
		}
	}
	return out
}

func (ix *Index) loadVecs() error {
	ix.vecMu.Lock()
	defer ix.vecMu.Unlock()
	if ix.loaded {
		return nil
	}
	rows, err := ix.db.Query(`SELECT path, text, hash, vec FROM chunks`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var c chunkVec
		var key string
		var blob []byte
		if err := rows.Scan(&c.path, &c.text, &key, &blob); err != nil {
			return err
		}
		c.model = modelOf(key)
		c.vec = decode(blob)
		ix.vecs = append(ix.vecs, c)
	}
	ix.loaded = true
	return rows.Err()
}

// Semantic returns the chunks most similar to the query vector, considering
// only chunks embedded with the same model as the query. A brute-force scan
// is fine into the tens of thousands of chunks and needs no extension.
func (ix *Index) Semantic(query []float32, model string, limit int) ([]Chunk, error) {
	if err := ix.loadVecs(); err != nil {
		return nil, err
	}
	q := normalize(query)
	ix.vecMu.RLock()
	scored := make([]Chunk, 0, len(ix.vecs))
	for _, c := range ix.vecs {
		if c.model != model || len(c.vec) != len(q) {
			continue // embedded with another model; ignored until re-embedded
		}
		var dot float64
		for i := range q {
			dot += float64(q[i] * c.vec[i])
		}
		scored = append(scored, Chunk{Path: c.path, Text: c.text, Score: dot})
	}
	ix.vecMu.RUnlock()
	sort.Slice(scored, func(i, j int) bool { return scored[i].Score > scored[j].Score })
	if len(scored) > limit {
		scored = scored[:limit]
	}
	return scored, nil
}

// ChunkCount counts chunks embedded with model.
func (ix *Index) ChunkCount(model string) int {
	ix.loadVecs()
	ix.vecMu.RLock()
	defer ix.vecMu.RUnlock()
	n := 0
	for _, c := range ix.vecs {
		if c.model == model {
			n++
		}
	}
	return n
}

func normalize(v []float32) []float32 {
	var sum float64
	for _, x := range v {
		sum += float64(x * x)
	}
	n := float32(math.Sqrt(sum))
	if n == 0 {
		return v
	}
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = x / n
	}
	return out
}

func encode(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(x))
	}
	return b
}

func decode(b []byte) []float32 {
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v
}
