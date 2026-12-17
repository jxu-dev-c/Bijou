package yt

import (
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	vttTagRe     = regexp.MustCompile(`<[^>]+>`)
	vttSpaceRe   = regexp.MustCompile(`[ \t]+`)
	vttTimeArrow = "-->"
)

// parseWebVTT parses a WebVTT (or SRT-like) subtitle document into sorted cues.
func parseWebVTT(raw string) []SubtitleCue {
	raw = strings.TrimPrefix(raw, "\uFEFF")
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")

	lines := strings.Split(raw, "\n")
	var cues []SubtitleCue
	i := 0
	for i < len(lines) {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "WEBVTT") {
			i++
			continue
		}
		if strings.HasPrefix(line, "NOTE") || strings.HasPrefix(line, "STYLE") || strings.HasPrefix(line, "REGION") {
			i++
			for i < len(lines) && strings.TrimSpace(lines[i]) != "" {
				i++
			}
			continue
		}
		// Optional cue identifier line before timestamp line.
		if !strings.Contains(line, vttTimeArrow) {
			if i+1 < len(lines) && strings.Contains(lines[i+1], vttTimeArrow) {
				i++
				line = strings.TrimSpace(lines[i])
			} else {
				i++
				continue
			}
		}
		start, end, ok := parseVTTTimeRange(line)
		i++
		if !ok {
			continue
		}
		var textLines []string
		for i < len(lines) {
			tl := strings.TrimSpace(lines[i])
			if tl == "" {
				break
			}
			cleaned := cleanVTTText(tl)
			if cleaned != "" {
				textLines = append(textLines, cleaned)
			}
			i++
		}
		if len(textLines) == 0 || end <= start {
			continue
		}
		cues = append(cues, SubtitleCue{
			Start: start,
			End:   end,
			Text:  strings.Join(textLines, "\n"),
		})
	}
	sort.SliceStable(cues, func(a, b int) bool {
		if cues[a].Start != cues[b].Start {
			return cues[a].Start < cues[b].Start
		}
		return cues[a].End < cues[b].End
	})
	return cues
}

func parseVTTTimeRange(line string) (time.Duration, time.Duration, bool) {
	idx := strings.Index(line, vttTimeArrow)
	if idx < 0 {
		return 0, 0, false
	}
	left := strings.TrimSpace(line[:idx])
	right := strings.TrimSpace(line[idx+len(vttTimeArrow):])
	// Strip cue settings after the end timestamp (e.g. "align:center position:50%").
	if sp := strings.IndexAny(right, " \t"); sp > 0 {
		right = right[:sp]
	}
	start, ok1 := parseVTTTimestamp(left)
	end, ok2 := parseVTTTimestamp(right)
	return start, end, ok1 && ok2
}

func parseVTTTimestamp(s string) (time.Duration, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	parts := strings.Split(s, ":")
	if len(parts) != 2 && len(parts) != 3 {
		return 0, false
	}
	var hours, mins int
	var secPart string
	var err error
	if len(parts) == 3 {
		if hours, err = strconv.Atoi(parts[0]); err != nil || hours < 0 {
			return 0, false
		}
		if mins, err = strconv.Atoi(parts[1]); err != nil || mins < 0 {
			return 0, false
		}
		secPart = parts[2]
	} else {
		if mins, err = strconv.Atoi(parts[0]); err != nil || mins < 0 {
			return 0, false
		}
		secPart = parts[1]
	}
	secStr, msStr, hasMS := strings.Cut(secPart, ".")
	secs, err := strconv.Atoi(secStr)
	if err != nil || secs < 0 {
		return 0, false
	}
	ms := 0
	if hasMS && msStr != "" {
		if len(msStr) > 3 {
			msStr = msStr[:3]
		}
		for len(msStr) < 3 {
			msStr += "0"
		}
		if ms, err = strconv.Atoi(msStr); err != nil || ms < 0 {
			return 0, false
		}
	}
	return time.Duration(hours)*time.Hour +
		time.Duration(mins)*time.Minute +
		time.Duration(secs)*time.Second +
		time.Duration(ms)*time.Millisecond, true
}

func cleanVTTText(s string) string {
	s = vttTagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\u00A0", " ")
	s = vttSpaceRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}
