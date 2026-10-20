package mail

import (
	"regexp"
	"sort"
	"strings"

	"github.com/secondbrain/server/internal/web"
)

func sortUIDs(u []uint32)         { sort.Slice(u, func(i, j int) bool { return u[i] < u[j] }) }
func sortMessages(m []Message)    { sort.Slice(m, func(i, j int) bool { return m[i].UID < m[j].UID }) }
func htmlText(html string) string { return web.StripHTML(html) }

var (
	reWrote   = regexp.MustCompile(`(?m)^(On .{5,200}wrote:|-----Original Message-----|From: .+\nSent: .+)\s*$`)
	reSigDash = regexp.MustCompile(`(?m)^-- ?$`)
)

// StripQuoted removes the quoted thread below a reply ("On … wrote:" and
// "> " lines) and a "-- " signature, so a note holds only the new message.
func StripQuoted(text string) string {
	if loc := reWrote.FindStringIndex(text); loc != nil && loc[0] > 0 {
		text = text[:loc[0]]
	}
	if loc := reSigDash.FindStringIndex(text); loc != nil && loc[0] > 0 {
		text = text[:loc[0]]
	}
	var keep []string
	for _, l := range strings.Split(text, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), ">") {
			keep = append(keep, l)
		}
	}
	return strings.TrimSpace(strings.Join(keep, "\n"))
}
