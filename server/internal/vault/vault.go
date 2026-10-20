// Package vault reads and writes the Markdown files that are the brain's
// source of truth. Everything else (index, embeddings) is derived from here.
package vault

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Note struct {
	Path     string    `json:"path"` // vault-relative, slash-separated, ends in .md
	Title    string    `json:"title"`
	Tags     []string  `json:"tags"`
	Body     string    `json:"body"`
	Links    []string  `json:"links"` // normalized wikilink targets
	Modified time.Time `json:"modified"`
	// Meta holds any other frontmatter keys (agent settings, source URLs…).
	// They are preserved on write.
	Meta map[string]any `json:"meta,omitempty"`
}

type Vault struct{ Root string }

var ErrBadPath = errors.New("vault: invalid note path")

func Open(root string) (*Vault, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	return &Vault{Root: abs}, nil
}

// abs resolves a vault-relative path, refusing anything that escapes the root
// or isn't a Markdown file. All API input passes through here.
func (v *Vault) abs(rel string) (string, error) {
	clean := path.Clean("/" + rel)[1:]
	if clean == "" || !strings.HasSuffix(clean, ".md") || strings.HasPrefix(clean, ".") {
		return "", ErrBadPath
	}
	return filepath.Join(v.Root, filepath.FromSlash(clean)), nil
}

func (v *Vault) Read(rel string) (*Note, error) {
	p, err := v.abs(rel)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	return Parse(rel, data, st.ModTime()), nil
}

func (v *Vault) Write(n *Note) error {
	p, err := v.abs(n.Path)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if n.Title != "" || len(n.Tags) > 0 || len(n.Meta) > 0 {
		m := map[string]any{}
		for k, v := range n.Meta {
			m[k] = v
		}
		if n.Title != "" {
			m["title"] = n.Title
		}
		if len(n.Tags) > 0 {
			m["tags"] = n.Tags
		}
		fm, err := yaml.Marshal(m)
		if err != nil {
			return err
		}
		buf.WriteString("---\n")
		buf.Write(fm)
		buf.WriteString("---\n\n")
	}
	buf.WriteString(n.Body)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	// Write-then-rename so a crash never leaves a half-written note. A unique
	// temp name keeps two simultaneous saves of one note from colliding.
	f, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(buf.Bytes())
	cerr := f.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp)
		return errors.Join(werr, cerr)
	}
	os.Chmod(tmp, 0o644)
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	if n.Title == "" {
		n.Title = titleFrom(n.Path, n.Body)
	}
	n.Links = ExtractLinks(n.Body)
	n.Modified = time.Now()
	return nil
}

func (v *Vault) Delete(rel string) error {
	p, err := v.abs(rel)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

// Walk calls fn for every note in the vault, skipping dot-directories
// (.obsidian, .brain, .git).
func (v *Vault) Walk(fn func(*Note) error) error {
	return filepath.WalkDir(v.Root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != v.Root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".md") {
			return nil
		}
		rel, _ := filepath.Rel(v.Root, p)
		n, err := v.Read(filepath.ToSlash(rel))
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		return fn(n)
	})
}

// Parse splits optional YAML frontmatter from the body. Malformed frontmatter
// is treated as body text rather than an error, so hand-edited files never
// disappear from the brain.
func Parse(rel string, data []byte, mod time.Time) *Note {
	n := &Note{Path: rel, Modified: mod}
	body := string(data)
	if rest, ok := strings.CutPrefix(body, "---\n"); ok {
		if fmText, after, ok := strings.Cut(rest, "\n---"); ok {
			var fm map[string]any
			if yaml.Unmarshal([]byte(fmText), &fm) == nil {
				n.Title, _ = fm["title"].(string)
				n.Tags = toStrings(fm["tags"])
				delete(fm, "title")
				delete(fm, "tags")
				if len(fm) > 0 {
					n.Meta = fm
				}
				body = strings.TrimLeft(after, "\n")
			}
		}
	}
	n.Body = body
	if n.Title == "" {
		n.Title = titleFrom(rel, body)
	}
	n.Links = ExtractLinks(body)
	return n
}

func titleFrom(rel, body string) string {
	for _, line := range strings.Split(body, "\n") {
		if h, ok := strings.CutPrefix(line, "# "); ok {
			return strings.TrimSpace(h)
		}
	}
	return strings.TrimSuffix(path.Base(rel), ".md")
}

// Key is the name other notes use to link here: the lowercased file name
// without extension, matching how Obsidian resolves [[wikilinks]].
func Key(rel string) string {
	return strings.ToLower(strings.TrimSuffix(path.Base(rel), ".md"))
}

// toStrings accepts a YAML list or a single comma-separated string.
func toStrings(v any) []string {
	switch t := v.(type) {
	case []any:
		out := make([]string, 0, len(t))
		for _, x := range t {
			if s := strings.TrimSpace(fmt.Sprint(x)); s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		var out []string
		for _, s := range strings.Split(t, ",") {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// Slug turns a title into a safe file name (keeps spaces, like Obsidian).
func Slug(title string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(title) {
		switch {
		case strings.ContainsRune(`/\:*?"<>|#^[]…`, r):
			b.WriteRune(' ')
		case r < 32:
		default:
			b.WriteRune(r)
		}
	}
	s := strings.Join(strings.Fields(b.String()), " ")
	if len([]rune(s)) > 80 {
		s = string([]rune(s)[:80])
	}
	s = strings.Trim(s, ". ")
	if s == "" {
		s = "untitled"
	}
	return s
}

// Unique returns rel, or rel with " 2", " 3"… appended if the file exists.
func (v *Vault) Unique(rel string) string {
	base := strings.TrimSuffix(rel, ".md")
	cand := rel
	for i := 2; ; i++ {
		p, err := v.abs(cand)
		if err != nil {
			return cand
		}
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return cand
		}
		cand = fmt.Sprintf("%s %d.md", base, i)
	}
}

// Attachments are images and recordings stored next to the notes (under
// attachments/ by convention) and embedded with ![[path]], as in Obsidian.
var attachmentTypes = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".webp": "image/webp",
	".gif": "image/gif", ".heic": "image/heic",
	".m4a": "audio/mp4", ".mp3": "audio/mpeg", ".wav": "audio/wav", ".ogg": "audio/ogg",
	".oga": "audio/ogg", ".opus": "audio/ogg", ".webm": "audio/webm", ".flac": "audio/flac",
	".aac": "audio/aac", ".amr": "audio/amr", ".3gp": "audio/3gpp",
	".pdf": "application/pdf",
}

// AttachmentType returns the MIME type for an attachment file name, or "" if
// that kind of file can't be stored.
func AttachmentType(name string) string {
	return attachmentTypes[strings.ToLower(path.Ext(name))]
}

// ExtFor picks a file extension for a MIME type ("image/jpeg" → ".jpg").
func ExtFor(mime string) string {
	mime, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(mime)), ";")
	switch mime {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "audio/mp4", "audio/m4a", "audio/x-m4a", "audio/mp4a-latm":
		return ".m4a"
	case "audio/mpeg", "audio/mp3":
		return ".mp3"
	case "audio/x-wav", "audio/wave":
		return ".wav"
	}
	for ext, t := range attachmentTypes {
		if t == mime && ext != ".jpeg" && ext != ".oga" && ext != ".opus" {
			return ext
		}
	}
	return ""
}

// absFile is abs for attachments: same escape rules, but an allowlisted
// media extension instead of .md, and no dot-files or dot-directories.
func (v *Vault) absFile(rel string) (string, error) {
	clean := path.Clean("/" + rel)[1:]
	if clean == "" || AttachmentType(clean) == "" {
		return "", ErrBadPath
	}
	for _, seg := range strings.Split(clean, "/") {
		if strings.HasPrefix(seg, ".") {
			return "", ErrBadPath
		}
	}
	return filepath.Join(v.Root, filepath.FromSlash(clean)), nil
}

// AttachmentPath resolves an attachment to its file on disk.
func (v *Vault) AttachmentPath(rel string) (string, error) { return v.absFile(rel) }

// WriteFile stores an attachment atomically.
func (v *Vault) WriteFile(rel string, data []byte) error {
	p, err := v.absFile(rel)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp)
		return errors.Join(werr, cerr)
	}
	os.Chmod(tmp, 0o644)
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// UniqueFile is Unique for attachments: "a.jpg", "a 2.jpg", "a 3.jpg"…
func (v *Vault) UniqueFile(rel string) string {
	ext := path.Ext(rel)
	base := strings.TrimSuffix(rel, ext)
	cand := rel
	for i := 2; ; i++ {
		p, err := v.absFile(cand)
		if err != nil {
			return cand
		}
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return cand
		}
		cand = fmt.Sprintf("%s %d%s", base, i, ext)
	}
}

// ReadFile returns an attachment's bytes.
func (v *Vault) ReadFile(rel string) ([]byte, error) {
	p, err := v.absFile(rel)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}
