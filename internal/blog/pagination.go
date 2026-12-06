package blog

import (
	"errors"
	"strconv"
)

var ErrNotFound = errors.New("not found")

// maxPage bounds page numbers so offsets never overflow.
const maxPage = 1_000_000

type pager struct {
	Index int // 0-based
	Size  int
	Prev  string
	Next  string
}

// parsePage accepts "" (first page) or a non-negative integer; /page/0 and /page/1 are the first page, as in legacy.
func parsePage(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > maxPage || raw[0] == '+' {
		return 0, ErrNotFound
	}
	if n <= 1 {
		return 0, nil
	}
	return n - 1, nil
}

// newPager builds navigation links via pagePath (1-based); a page past the end is not found unless the site is empty.
func newPager(index, size int, total int64, pagePath func(int) string) (pager, error) {
	pages := int((total + int64(size) - 1) / int64(size))
	if index > 0 && index >= pages {
		return pager{}, ErrNotFound
	}
	p := pager{Index: index, Size: size}
	if index > 0 {
		p.Prev = pagePath(index)
	}
	if index+1 < pages {
		p.Next = pagePath(index + 2)
	}
	return p, nil
}
