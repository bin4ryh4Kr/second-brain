// Package index is a derived SQLite view of the vault: full-text search,
// the link graph and embeddings. Note-derived tables can always be rebuilt
// from the Markdown files; agent state (seen feed items, run history) lives
// in the same DB but is not derived.
package index

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/secondbrain/server/internal/vault"
	_ "modernc.org/sqlite" // pure Go: cross-compiles to Linux with no cgo
)

const schema = `
CREATE TABLE IF NOT EXISTS notes(
	path TEXT PRIMARY KEY, key TEXT NOT NULL, title TEXT, tags TEXT,
	modified INTEGER, hash TEXT, tasks_open INTEGER DEFAULT 0,
	alias TEXT NOT NULL DEFAULT '', ltitle TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS notes_key ON notes(key);
CREATE VIRTUAL TABLE IF NOT EXISTS notes_fts USING fts5(path UNINDEXED, title, body);
CREATE TABLE IF NOT EXISTS links(src TEXT NOT NULL, dst TEXT NOT NULL, PRIMARY KEY(src, dst));
CREATE INDEX IF NOT EXISTS links_dst ON links(dst);
CREATE TABLE IF NOT EXISTS chunks(
	path TEXT NOT NULL, idx INTEGER NOT NULL, hash TEXT NOT NULL, text TEXT NOT NULL, vec BLOB NOT NULL,
	PRIMARY KEY(path, idx));
CREATE TABLE IF NOT EXISTS seen(agent TEXT NOT NULL, item TEXT NOT NULL, at INTEGER NOT NULL, PRIMARY KEY(agent, item));
CREATE TABLE IF NOT EXISTS runs(
	id INTEGER PRIMARY KEY AUTOINCREMENT, agent TEXT NOT NULL, started INTEGER NOT NULL,
	finished INTEGER, status TEXT NOT NULL, message TEXT, outputs TEXT);
CREATE INDEX IF NOT EXISTS runs_agent ON runs(agent, started);
`

// indexVersion is bumped whenever what Upsert derives from a note changes.
const indexVersion = 2

type Index struct {
	db *sql.DB

	vecMu  sync.RWMutex
	vecs   []chunkVec // in-memory copy of chunks for brute-force cosine search
	loaded bool
}

type Summary struct {
	Path     string   `json:"path"`
	Title    string   `json:"title"`
	Tags     []string `json:"tags"`
	Modified int64    `json:"modified"`
}

type Hit struct {
	Path    string  `json:"path"`
	Title   string  `json:"title"`
	Snippet string  `json:"snippet"`
	Score   float64 `json:"score"`
}

func Open(file string) (*Index, error) {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", file+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite has one writer; serialize instead of retrying
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	// Columns added after the first release; errors mean they already exist.
	db.Exec(`ALTER TABLE notes ADD COLUMN alias TEXT NOT NULL DEFAULT ''`)
	db.Exec(`ALTER TABLE notes ADD COLUMN ltitle TEXT NOT NULL DEFAULT ''`)
	db.Exec(`CREATE INDEX IF NOT EXISTS notes_alias ON notes(alias)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS notes_ltitle ON notes(ltitle)`)
	// When indexing rules change, forget the derived note rows so the next
	// Sync re-reads every file. Embeddings are kept (they're keyed by hash).
	var v int
	db.QueryRow(`PRAGMA user_version`).Scan(&v)
	if v != indexVersion {
		db.Exec(`DELETE FROM notes`)
		db.Exec(`DELETE FROM notes_fts`)
		db.Exec(`DELETE FROM links`)
		db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, indexVersion))
	}
	return &Index{db: db}, nil
}

func (ix *Index) Close() error { return ix.db.Close() }

func Hash(n *vault.Note) string {
	h := sha256.Sum256([]byte(n.Title + "\x00" + n.Body))
	return hex.EncodeToString(h[:8])
}

func (ix *Index) Upsert(n *vault.Note) error {
	tx, err := ix.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := removeNote(tx, n.Path); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO notes(path, key, title, tags, modified, hash, tasks_open, alias, ltitle)
		VALUES(?,?,?,?,?,?,?,?,?)`,
		n.Path, vault.Key(n.Path), n.Title, strings.Join(n.Tags, ","), n.Modified.Unix(), Hash(n),
		openTasks(n), Alias(vault.Key(n.Path)), strings.ToLower(strings.TrimSpace(n.Title))); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO notes_fts(path, title, body) VALUES(?,?,?)`, n.Path, n.Title, n.Body); err != nil {
		return err
	}
	for _, dst := range n.Links {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO links(src, dst) VALUES(?,?)`, n.Path, dst); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// openTasks counts unchecked boxes in notes the user wrote. Agent output is
// excluded so suggestions don't flood the to-do list.
func openTasks(n *vault.Note) int {
	if _, byAgent := n.Meta["agent"]; byAgent {
		return 0
	}
	return strings.Count(n.Body, "- [ ]")
}

// Remove drops a note and its embeddings.
func (ix *Index) Remove(path string) error {
	tx, err := ix.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := removeNote(tx, path); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM chunks WHERE path = ?`, path); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	ix.dropVecs(path)
	return nil
}

func removeNote(tx *sql.Tx, path string) error {
	for _, q := range []string{
		`DELETE FROM notes WHERE path = ?`,
		`DELETE FROM notes_fts WHERE path = ?`,
		`DELETE FROM links WHERE src = ?`,
	} {
		if _, err := tx.Exec(q, path); err != nil {
			return err
		}
	}
	return nil
}

// Sync brings the index in line with the vault on disk, touching only notes
// whose modification time changed (so edits made in Obsidian, vim or rsync
// show up). It returns the paths that were added or changed.
func (ix *Index) Sync(v *vault.Vault) (changed []string, removed int, err error) {
	known := map[string]int64{}
	rows, err := ix.db.Query(`SELECT path, modified FROM notes`)
	if err != nil {
		return nil, 0, err
	}
	for rows.Next() {
		var p string
		var m int64
		rows.Scan(&p, &m)
		known[p] = m
	}
	rows.Close()

	err = v.Walk(func(n *vault.Note) error {
		m, ok := known[n.Path]
		delete(known, n.Path)
		if ok && m == n.Modified.Unix() {
			return nil
		}
		changed = append(changed, n.Path)
		return ix.Upsert(n)
	})
	if err != nil {
		return changed, 0, err
	}
	for p := range known {
		if err := ix.Remove(p); err != nil {
			return changed, removed, err
		}
		removed++
	}
	return changed, removed, nil
}

func scanSummaries(rows *sql.Rows, err error) ([]Summary, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Summary{}
	for rows.Next() {
		var s Summary
		var tags string
		if err := rows.Scan(&s.Path, &s.Title, &tags, &s.Modified); err != nil {
			return nil, err
		}
		s.Tags = splitTags(tags)
		out = append(out, s)
	}
	return out, rows.Err()
}

func splitTags(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, ",")
}

// List returns notes newest first, optionally limited to a folder prefix
// such as "feed/" or "ideas/".
func (ix *Index) List(prefix string, limit int) ([]Summary, error) {
	return scanSummaries(ix.db.Query(`
		SELECT path, title, tags, modified FROM notes
		WHERE path LIKE ? ESCAPE '\' ORDER BY modified DESC LIMIT ?`, likePrefix(prefix), limit))
}

func likePrefix(p string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(p) + "%"
}

// Since returns notes modified at or after unix time t (newest first).
func (ix *Index) Since(t int64, limit int) ([]Summary, error) {
	return scanSummaries(ix.db.Query(`
		SELECT path, title, tags, modified FROM notes WHERE modified >= ?
		ORDER BY modified DESC LIMIT ?`, t, limit))
}

func (ix *Index) Count(prefix string, since int64) (int, error) {
	var n int
	err := ix.db.QueryRow(`SELECT count(*) FROM notes WHERE path LIKE ? ESCAPE '\' AND modified >= ?`,
		likePrefix(prefix), since).Scan(&n)
	return n, err
}

// WithOpenTasks lists notes containing unchecked "- [ ]" items.
func (ix *Index) WithOpenTasks(limit int) ([]Summary, error) {
	return scanSummaries(ix.db.Query(`
		SELECT path, title, tags, modified FROM notes WHERE tasks_open > 0
		ORDER BY modified DESC LIMIT ?`, limit))
}

// Keyword runs an FTS5 search.
func (ix *Index) Keyword(query string, limit int) ([]Hit, error) {
	q := ftsQuery(query)
	if q == "" {
		return []Hit{}, nil
	}
	rows, err := ix.db.Query(`
		SELECT path, title, snippet(notes_fts, 2, '**', '**', '…', 16), rank
		FROM notes_fts WHERE notes_fts MATCH ? ORDER BY rank LIMIT ?`, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Hit{}
	for rows.Next() {
		var h Hit
		if err := rows.Scan(&h.Path, &h.Title, &h.Snippet, &h.Score); err != nil {
			return nil, err
		}
		h.Score = -h.Score // bm25 rank is negative; bigger is better after flip
		out = append(out, h)
	}
	return out, rows.Err()
}

// ftsQuery quotes each term so user input like `c++ "foo` can't trigger FTS5
// syntax errors. The last term gets a prefix match for search-as-you-type.
func ftsQuery(s string) string {
	var terms []string
	for _, t := range strings.Fields(strings.ToLower(s)) {
		t = strings.Trim(t, ".,;:!?()[]{}'")
		if t == "" || stopwords[t] {
			continue
		}
		terms = append(terms, `"`+strings.ReplaceAll(t, `"`, `""`)+`"`)
	}
	if n := len(terms); n > 0 {
		terms[n-1] += "*"
	}
	return strings.Join(terms, " OR ")
}

// Common words would match every note in an OR query, so they're dropped.
var stopwords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a an and are as at be but by can do does for from has have how i if in is it
		its me my no not of on or our so than that the their them then there these this to was we what when where
		which who why will with you your about into over just also should would could`) {
		stopwords[w] = true
	}
}

func (ix *Index) Title(path string) string {
	var t string
	ix.db.QueryRow(`SELECT title FROM notes WHERE path = ?`, path).Scan(&t)
	return t
}

var datePrefix = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}( \d{4})? `)

// Alias is a note key without a leading "2026-10-17 " (or "2026-10-17 0930 ")
// date stamp, so [[Some Title]] finds "feed/2026-10-17 Some Title.md".
func Alias(key string) string { return datePrefix.ReplaceAllString(key, "") }

// Resolve finds the note a [[link]] points to: exact file name first, then
// the name without its date prefix, then the note title. Newest wins ties.
func (ix *Index) Resolve(name string) (string, bool) {
	k := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(name, ".md")))
	if i := strings.LastIndex(k, "/"); i >= 0 {
		k = k[i+1:]
	}
	var p string
	err := ix.db.QueryRow(`
		SELECT path FROM notes WHERE key = ? OR alias = ? OR ltitle = ?
		ORDER BY (key = ?) DESC, (alias = ?) DESC, modified DESC LIMIT 1`, k, k, k, k, k).Scan(&p)
	return p, err == nil
}

// Backlinks returns notes that link to the note at path, by file name,
// undated name or title.
func (ix *Index) Backlinks(path string) ([]Summary, error) {
	key := vault.Key(path)
	return scanSummaries(ix.db.Query(`
		SELECT DISTINCT n.path, n.title, n.tags, n.modified FROM links l JOIN notes n ON n.path = l.src
		WHERE l.dst IN (?, ?, (SELECT ltitle FROM notes WHERE path = ?)) AND l.src != ?
		ORDER BY n.modified DESC`, key, Alias(key), path, path))
}

type GraphNode struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Group string `json:"group"` // top-level folder, used for colouring
	Links int    `json:"links"`
}

type GraphEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

// Graph returns all notes and resolved wikilinks between them.
func (ix *Index) Graph() ([]GraphNode, []GraphEdge, error) {
	rows, err := ix.db.Query(`SELECT path, key, title, alias, ltitle FROM notes ORDER BY modified`)
	if err != nil {
		return nil, nil, err
	}
	nodes := []GraphNode{}
	byKey := map[string]string{}
	pos := map[string]int{}
	for rows.Next() {
		var p, k, t, alias, lt string
		rows.Scan(&p, &k, &t, &alias, &lt)
		// Weaker matches first so an exact file-name match overwrites them.
		if lt != "" {
			byKey[lt] = p
		}
		byKey[alias] = p
		group := ""
		if i := strings.Index(p, "/"); i > 0 {
			group = p[:i]
		}
		pos[p] = len(nodes)
		nodes = append(nodes, GraphNode{ID: p, Title: t, Group: group})
		byKey[k] = p
	}
	rows.Close()

	rows, err = ix.db.Query(`SELECT src, dst FROM links`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	edges := []GraphEdge{}
	for rows.Next() {
		var src, dst string
		rows.Scan(&src, &dst)
		if target, ok := byKey[dst]; ok && target != src {
			edges = append(edges, GraphEdge{Source: src, Target: target})
			nodes[pos[src]].Links++
			nodes[pos[target]].Links++
		}
	}
	return nodes, edges, rows.Err()
}
