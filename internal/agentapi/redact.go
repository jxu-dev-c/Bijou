package agentapi

import (
	"regexp"
	"strings"
)

var reURL = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>]+`)

// PublicURL is a URL without its user and password, or its query and
// fragment, which may hold a token too. It is cut as text, so one that does
// not parse gives nothing away either.
func PublicURL(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "#")
	s, _, _ = strings.Cut(s, "?")
	scheme := ""
	if i := strings.Index(s, "://"); i >= 0 {
		scheme, s = s[:i+3], s[i+3:]
	}
	if i := strings.LastIndex(s, "@"); i >= 0 {
		s = s[i+1:]
	}
	return scheme + s
}

// PublicText is text with each URL in it as PublicURL gives it: an error
// from the network names the whole address it asked, signature and all.
func PublicText(s string) string {
	return reURL.ReplaceAllStringFunc(s, PublicURL)
}
