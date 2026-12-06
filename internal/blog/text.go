package blog

import (
	"html"
	"regexp"
	"strings"
	"unicode/utf16"
)

var (
	htmlTags     = regexp.MustCompile(`(<[^<]*?>)|(<[\s]*?/[^<]*?>)|(<[^<]*?/[\s]*?>)`)
	lineBreakers = strings.NewReplacer("\t", "", "\r", "", "\n", "")
)

// truncateUTF16 cuts s to n UTF-16 code units, matching Java's String.substring.
// A surrogate pair split at the boundary decodes to U+FFFD.
func truncateUTF16(s string, n int) string {
	if n <= 0 {
		return ""
	}
	units := utf16.Encode([]rune(s))
	if len(units) <= n {
		return s
	}
	return string(utf16.Decode(units[:n]))
}

// excerpt strips HTML tags and line breaks from rendered content, then truncates it.
func excerpt(body string, n int) string {
	if strings.TrimSpace(body) == "" {
		return ""
	}
	return truncateUTF16(lineBreakers.Replace(htmlTags.ReplaceAllString(body, "")), n)
}

// plain turns legacy raw-HTML text (which FreeMarker printed unescaped) into text for html/template,
// so entities like &gt; render the same after re-escaping.
func plain(s string) string { return html.UnescapeString(s) }

func summary(explicit, body string, n int) string {
	if strings.TrimSpace(explicit) != "" {
		return explicit
	}
	return excerpt(body, n)
}
