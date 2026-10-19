package vault

import (
	"reflect"
	"testing"
	"time"
)

func TestExtractLinks(t *testing.T) {
	body := "See [[Deep Work|this book]] and [[ideas/Zettel#Why]], again [[deep work]].\n" +
		"![[diagram.png]]\n```\n[[Not A Link]]\n```\n[[Notes.md]]"
	got := ExtractLinks(body)
	want := []string{"deep work", "zettel", "notes"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestParseFrontmatter(t *testing.T) {
	n := Parse("a/b.md", []byte("---\ntitle: Hello\ntags: [x, y]\n---\n\nBody [[Link]]"), time.Now())
	if n.Title != "Hello" || len(n.Tags) != 2 || n.Body != "Body [[Link]]" || n.Links[0] != "link" {
		t.Fatalf("bad parse: %+v", n)
	}
	n = Parse("c.md", []byte("# Heading\ntext"), time.Now())
	if n.Title != "Heading" {
		t.Fatalf("title fallback: %q", n.Title)
	}
}

func TestPathSafety(t *testing.T) {
	v := &Vault{Root: t.TempDir()}
	for _, p := range []string{"../x.md", "x.txt", ".brain/x.md", ""} {
		if _, err := v.Read(p); err != ErrBadPath && p != "../x.md" {
			t.Errorf("%q: want ErrBadPath, got %v", p, err)
		}
	}
	// "../x.md" is cleaned to "x.md" inside the root, never outside it.
	if got, _ := v.abs("../../etc/passwd.md"); got != v.Root+"/etc/passwd.md" {
		t.Errorf("traversal escaped root: %s", got)
	}
}
