package blog

import (
	"strconv"
	"testing"
)

func TestParsePage(t *testing.T) {
	ok := map[string]int{"": 0, "0": 0, "1": 0, "2": 1, "10": 9}
	for in, want := range ok {
		got, err := parsePage(in)
		if err != nil || got != want {
			t.Errorf("parsePage(%q)=%d,%v want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"-1", "abc", "+2", "2a", "99999999999999999999"} {
		if _, err := parsePage(in); err == nil {
			t.Errorf("parsePage(%q) want error", in)
		}
	}
}

func TestNewPager(t *testing.T) {
	cases := []struct {
		index      int
		total      int64
		prev, next string
		notFound   bool
	}{
		{0, 0, "", "", false},
		{0, 5, "", "", false},
		{0, 11, "", "/page/2", false},
		{1, 11, "/", "", false},
		{1, 25, "/", "/page/3", false},
		{2, 25, "/page/2", "", false},
		{2, 11, "", "", true},
		{1, 0, "", "", true},
	}
	for _, c := range cases {
		p, err := newPager(c.index, 10, c.total, testPagePath)
		if c.notFound {
			if err != ErrNotFound {
				t.Errorf("index %d total %d: want not found", c.index, c.total)
			}
			continue
		}
		if err != nil || p.Prev != c.prev || p.Next != c.next {
			t.Errorf("index %d total %d: got %+v %v", c.index, c.total, p, err)
		}
	}
}

func testPagePath(n int) string {
	if n <= 1 {
		return "/"
	}
	return "/page/" + strconv.Itoa(n)
}
