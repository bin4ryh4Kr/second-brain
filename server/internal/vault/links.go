package vault

import (
	"path"
	"regexp"
	"strings"
)

// (!?) captures the embed marker so ![[image.png]] can be skipped.
var wikilinkRE = regexp.MustCompile(`(!?)\[\[([^\]\n]+)\]\]`)

// ExtractLinks returns the targets of every [[wikilink]] in body, normalized
// so they can be compared with Key(path) to build the backlink graph.
//
//	[[Note Name]]            plain link
//	[[Note Name|shown text]] alias — target is before the |
//	[[Note Name#Heading]]    section link — target is before the #
//	[[folder/Note Name]]     path link — only the base name is kept
//	![[image.png]]           embed — not a note link
//
// "See [[Deep Work|this book]] and [[ideas/Zettel#Why]]" → ["deep work", "zettel"].
func ExtractLinks(body string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, m := range wikilinkRE.FindAllStringSubmatch(stripCode(body), -1) {
		if m[1] == "!" {
			continue
		}
		target, _, _ := strings.Cut(m[2], "|")
		target, _, _ = strings.Cut(target, "#")
		key := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(path.Base(strings.TrimSpace(target)), ".md")))
		if key == "" || key == "." || key == "/" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	return out
}

// stripCode blanks out fenced code blocks so example links inside them
// don't become graph edges.
func stripCode(body string) string {
	if !strings.Contains(body, "```") {
		return body
	}
	var b strings.Builder
	inFence := false
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
			continue
		}
		if !inFence {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	return b.String()
}
