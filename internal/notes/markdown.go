package notes

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Markdown is rows as a document: a heading for each video, linked, then
// its notes in the order of the video, each after a link to its time, with
// what was said there quoted. link is a video's page at sec into it.
func Markdown(rows []Note, link func(v Video, sec float64) string) string {
	var order []Video
	groups := map[Video][]Note{}
	for _, n := range rows {
		if _, ok := groups[n.Target]; !ok {
			order = append(order, n.Target)
		}
		groups[n.Target] = append(groups[n.Target], n)
	}
	var b strings.Builder
	for i, v := range order {
		notes := groups[v]
		slices.SortStableFunc(notes, func(a, b Note) int {
			return cmp.Or(cmp.Compare(at(a), at(b)), a.CreatedAt.Compare(b.CreatedAt))
		})
		title, author := "", ""
		for _, n := range notes {
			title, author = cmp.Or(title, n.VideoTitle), cmp.Or(author, n.VideoAuthor)
		}
		if title = cmp.Or(title, string(v.Source)+":"+v.ID); v.Part > 1 {
			title += fmt.Sprintf(" · P%d", v.Part)
		}
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "## [%s](%s)\n", inline(title), link(v, 0))
		if author != "" {
			fmt.Fprintf(&b, "\n%s\n", inline(author))
		}
		for _, n := range notes {
			b.WriteString("\n- ")
			if n.At != nil {
				when := clock(*n.At)
				if n.AtEnd != nil {
					when += "–" + clock(*n.AtEnd)
				}
				fmt.Fprintf(&b, "[%s](%s) ", when, link(v, *n.At))
			}
			b.WriteString(indent(n.Text, "  "))
			for _, tag := range n.Tags {
				b.WriteString(" #" + strings.Join(strings.Fields(tag), "-"))
			}
			b.WriteString("\n")
			if q := strings.TrimSpace(n.Quote); q != "" {
				b.WriteString("\n  > " + indent(q, "  > ") + "\n")
			}
		}
	}
	return b.String()
}

func at(n Note) float64 {
	if n.At == nil {
		return -1
	}
	return *n.At
}

func clock(sec float64) string {
	n := int(max(0, sec))
	if n >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}

// indent keeps the lines of s after the first inside a list item or quote.
func indent(s, prefix string) string {
	return strings.ReplaceAll(strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")), "\n", "\n"+prefix)
}

// inline is s on a line, its brackets not a link's.
func inline(s string) string {
	return strings.NewReplacer("[", `\[`, "]", `\]`).Replace(strings.Join(strings.Fields(s), " "))
}
