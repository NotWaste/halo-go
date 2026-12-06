package admin

import "testing"

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"E2E 测试文章":     "e2e测试文章",
		"Hello World!": "helloworld",
		"a-b_c.d(e)":   "a-bcde",
		"Ünïcode ✓ ok": "ncodeok",
	} {
		if got := slugify(in); got != want {
			t.Errorf("slugify(%q)=%q want %q", in, got, want)
		}
	}
	if got := slugify("!!!"); len(got) < 13 {
		t.Errorf("empty slug fallback = %q", got)
	}
}

func TestWordCount(t *testing.T) {
	for in, want := range map[string]int64{
		// legacy stored 10 for this exact html (post 44 created through the legacy admin)
		"<h1 id=\"hello\" tabindex=\"-1\">Hello</h1>\n<p>这是<strong>正文</strong> &amp; <b>x</b></p>\n<pre><code class=\"language-go\">fmt.Println(1)\n</code></pre>\n</b>": 10,
		"":              0,
		"<p>todo</p>\n": 1,
		"一二三":           3,
		"a, b; c.":      3,
		"   ":           0,
	} {
		if got := wordCount(in); got != want {
			t.Errorf("wordCount(%q)=%d want %d", in, got, want)
		}
	}
}
