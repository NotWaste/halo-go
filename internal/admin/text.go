package admin

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

var (
	htmlTag     = regexp.MustCompile(`(<[^<]*?>)|(<[\s]*?/[^<]*?>)|(<[^<]*?/[\s]*?>)`)
	wordSplit   = regexp.MustCompile(`[\p{P}\p{S}\p{Z}\s\x0B]+`)
	slugKeep    = regexp.MustCompile(`[^(a-zA-Z0-9\x{4e00}-\x{9fa5}.\-)]`)
	slugDrop    = regexp.MustCompile(`[?\\/:|<>*\[\]()$%{}@~.]`)
	slugSpaces  = regexp.MustCompile(`\s`)
	latin1Range = func(r rune) bool { return r <= 0xff }
)

// slugify mirrors legacy SlugUtils.slug; an empty result becomes the current epoch millis.
func slugify(s string) string {
	s = slugSpaces.ReplaceAllString(slugDrop.ReplaceAllString(slugKeep.ReplaceAllString(s, ""), ""), "")
	s = strings.ToLower(s)
	if s == "" {
		return strconv.FormatInt(time.Now().UnixMilli(), 10)
	}
	return s
}

// wordCount mirrors legacy BasePostServiceImpl.htmlFormatWordCount, including Java UTF-16 and split semantics.
func wordCount(html string) int64 {
	clean := htmlTag.ReplaceAllString(html, "")
	var wide int64
	var other strings.Builder
	for _, r := range clean {
		if latin1Range(r) {
			other.WriteRune(r)
			continue
		}
		n := utf16.RuneLen(r)
		wide += int64(n)
		other.WriteString(strings.Repeat(" ", n))
	}
	parts := javaSplit(wordSplit, other.String())
	n := len(parts)
	if n > 0 && parts[0] == "" {
		n--
	}
	if len(parts) > 1 && parts[len(parts)-1] == "" {
		n--
	}
	return wide + int64(n)
}

// javaSplit behaves like Java String.split(regex): trailing empty strings are removed,
// and an input with no match returns the input itself.
func javaSplit(re *regexp.Regexp, s string) []string {
	if s == "" {
		return []string{""}
	}
	parts := re.Split(s, -1)
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}
