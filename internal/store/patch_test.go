package store

import "testing"

func TestApplyPatchLegacyFormat(t *testing.T) {
	base := "a\nb\nc\nd"
	// shape copied from a real legacy content_patch_logs row
	patch := `[{"source":{"position":0,"lines":[],"changePosition":null},"target":{"position":0,"lines":["x"],"changePosition":null},"type":"INSERT"},` +
		`{"source":{"position":2,"lines":["c"],"changePosition":null},"target":{"position":3,"lines":["C1","C2"],"changePosition":null},"type":"CHANGE"},` +
		`{"source":{"position":3,"lines":["d"],"changePosition":null},"target":{"position":5,"lines":[],"changePosition":null},"type":"DELETE"}]`
	got, err := ApplyPatch(patch, base)
	if err != nil {
		t.Fatal(err)
	}
	if want := "x\na\nb\nC1\nC2"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if got, _ := ApplyPatch("[]", base); got != base {
		t.Fatalf("empty patch changed text: %q", got)
	}
	if _, err := ApplyPatch(`[{"source":{"position":0,"lines":["zzz"]},"target":{"position":0,"lines":[]},"type":"DELETE"}]`, base); err == nil {
		t.Fatal("mismatched patch accepted")
	}
	if got, _ := ApplyPatch(`[{"source":{"position":0,"lines":[]},"target":{"position":0,"lines":["new"]},"type":"INSERT"}]`, "  "); got != "new" {
		t.Fatalf("blank base: %q", got)
	}
}

func TestDiffPatchRoundTrip(t *testing.T) {
	cases := [][2]string{
		{"a\nb\nc", "a\nB\nc\nd"},
		{"", "new\ntext"},
		{"old\ntext", ""},
		{"same", "same"},
		{"x\nx\nx\ny", "x\ny\nx\nx"},
		{"中文\r\n第二行\n", "中文\r\n第二行改\n\n😀"},
		{"line\n", "line\n\n"},
	}
	for _, c := range cases {
		p, err := DiffPatch(c[0], c[1])
		if err != nil {
			t.Fatal(err)
		}
		got, err := ApplyPatch(p, c[0])
		if err != nil {
			t.Fatalf("%q -> %q: %v (%s)", c[0], c[1], err, p)
		}
		want := c[1]
		if len(breakLines(want)) == 0 {
			want = ""
		}
		if got != want {
			t.Errorf("%q -> %q: got %q via %s", c[0], c[1], got, p)
		}
	}
	if p, _ := DiffPatch("a", "a"); p != "[]" {
		t.Errorf("identical text patch = %s", p)
	}
}

func TestJavaBlankAndOrder(t *testing.T) {
	if javaBlank(" ") || !javaBlank(" \t\r\n　") || !javaBlank("\x1c") {
		t.Fatal("javaBlank differs from Character.isWhitespace")
	}
	// two deltas at the same source position: java-diff-utils applies the later one first
	p := `[{"source":{"position":1,"lines":[]},"target":{"position":1,"lines":["A"]},"type":"INSERT"},` +
		`{"source":{"position":1,"lines":[]},"target":{"position":2,"lines":["B"]},"type":"INSERT"}]`
	if got, _ := ApplyPatch(p, "x\ny"); got != "x\nA\nB\ny" {
		t.Fatalf("same-position order: %q", got)
	}
}
