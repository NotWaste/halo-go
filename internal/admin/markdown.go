package admin

import (
	"bytes"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
)

// md renders markdown when a client asks the server to (keepRaw=false). The bundled SPA always renders
// client-side, so this only serves direct API callers; output is close to, not identical with, legacy flexmark.
var md = goldmark.New(
	goldmark.WithExtensions(extension.GFM, extension.Footnote),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	goldmark.WithRendererOptions(html.WithUnsafe()),
)

func renderMarkdown(src string) string {
	var buf bytes.Buffer
	if err := md.Convert([]byte(src), &buf); err != nil {
		return ""
	}
	return buf.String()
}

// decideContent is legacy BasePostParam/PostContentParam: markdown without keepRaw is rendered
// server-side, rich text stores the original, otherwise the client-rendered html is kept.
func decideContent(editorType int64, keepRaw bool, content, original string) string {
	switch {
	case editorType == 0 && !keepRaw:
		return renderMarkdown(original)
	case editorType == 1:
		return original
	}
	return content
}
