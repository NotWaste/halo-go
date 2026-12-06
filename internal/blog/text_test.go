package blog

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/NotWaste/halo-go/internal/store"
)

func TestTruncateUTF16(t *testing.T) {
	cases := []struct {
		in   string
		n    int
		want string
	}{
		{"hello", 10, "hello"},
		{"hello", 3, "hel"},
		{"中文摘要", 2, "中文"},
		{"a😀b", 3, "a😀"},
		{"a😀b", 2, "a�"},
		{"x", 0, ""},
	}
	for _, c := range cases {
		if got := truncateUTF16(c.in, c.n); got != c.want {
			t.Errorf("truncateUTF16(%q,%d)=%q want %q", c.in, c.n, got, c.want)
		}
	}
}

func TestExcerpt(t *testing.T) {
	html := "<h2 id=\"a\">标题</h2>\n<p>第一段\t<strong>加粗</strong></p>\r\n<br/><img src=\"x.png\" />尾"
	if got := excerpt(html, 150); got != "标题第一段加粗尾" {
		t.Fatalf("excerpt = %q", got)
	}
	if got := excerpt(strings.Repeat("字", 200), 150); len([]rune(got)) != 150 {
		t.Fatalf("excerpt length = %d", len([]rune(got)))
	}
	if got := excerpt("   ", 150); got != "" {
		t.Fatalf("blank excerpt = %q", got)
	}
}

func TestSummaryPrefersExplicit(t *testing.T) {
	if got := summary("自定义", "<p>正文</p>", 150); got != "自定义" {
		t.Fatalf("summary = %q", got)
	}
	if got := summary(" ", "<p>正文</p>", 150); got != "正文" {
		t.Fatalf("summary fallback = %q", got)
	}
}

func TestCategoryTreeOrder(t *testing.T) {
	mk := func(id, parent int32) store.Category {
		return store.Category{ID: id, ParentID: sql.NullInt32{Int32: parent, Valid: true}}
	}
	// input is priority order: child 3 (of 1) has higher priority than root 2
	got := categoryTreeOrder([]store.Category{mk(3, 1), mk(1, 0), mk(2, 0), mk(4, 99)})
	var ids []int32
	for _, c := range got {
		ids = append(ids, c.ID)
	}
	if fmt.Sprint(ids) != "[1 2 4 3]" {
		t.Fatalf("order = %v", ids)
	}
}

func TestEscapeXML(t *testing.T) {
	if got := xmlText("a\x00b\x0bc\td"); got != "abc\td" {
		t.Fatalf("xmlText = %q", got)
	}
}
