package server

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/NotWaste/halo-go/internal/blog"
)

func grantRequest(t *testing.T, g grants, gr *blog.Grant) *http.Request {
	t.Helper()
	rec := httptest.NewRecorder()
	g.issue(rec, gr, false)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, c := range rec.Result().Cookies() {
		req.AddCookie(c)
	}
	return req
}

func TestGrants(t *testing.T) {
	g := grants{key: []byte("0123456789abcdef0123456789abcdef")}
	req := grantRequest(t, g, &blog.Grant{Kind: blog.ResourcePost, ID: 23, Secret: "pw"})
	rg := requestGrants{g: g, r: req}

	if !rg.Allowed(blog.ResourcePost, 23, "pw") {
		t.Fatal("valid grant rejected")
	}
	if rg.Allowed(blog.ResourcePost, 23, "changed") {
		t.Error("grant survived a password change")
	}
	if rg.Allowed(blog.ResourcePost, 24, "pw") || rg.Allowed(blog.ResourceCategory, 23, "pw") {
		t.Error("grant leaked to another resource")
	}
	other := requestGrants{g: grants{key: []byte("ffffffffffffffffffffffffffffffff")}, r: req}
	if other.Allowed(blog.ResourcePost, 23, "pw") {
		t.Error("grant accepted under a different key")
	}
}

func TestGrantExpiry(t *testing.T) {
	g := grants{key: []byte("0123456789abcdef0123456789abcdef")}
	for name, exp := range map[string]int64{
		"expired":    time.Now().Add(-time.Minute).Unix(),
		"far future": time.Now().Add(48 * time.Hour).Unix(),
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{
			Name:  g.cookieName(blog.ResourcePost, 1),
			Value: strconv.FormatInt(exp, 10) + "." + g.mac(blog.ResourcePost, 1, exp, "pw"),
		})
		if (requestGrants{g: g, r: req}).Allowed(blog.ResourcePost, 1, "pw") {
			t.Errorf("%s grant accepted", name)
		}
	}
}

func TestSameOrigin(t *testing.T) {
	cases := []struct {
		origin, site string
		want         bool
	}{
		{"", "", true},
		{"", "cross-site", false},
		{"", "same-site", false},
		{"null", "", false},
		{"http://blog.local", "", true},
		{"https://blog.local", "", false},
		{"https://evil.example", "", false},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodPost, "http://blog.local/content/post/x/authentication", nil)
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if c.site != "" {
			r.Header.Set("Sec-Fetch-Site", c.site)
		}
		if got := sameOrigin(r, false); got != c.want {
			t.Errorf("origin=%q site=%q: got %v", c.origin, c.site, got)
		}
	}
}

func TestLimiter(t *testing.T) {
	l := newLimiter(3, time.Hour)
	for i := 0; i < 3; i++ {
		if !l.allow("a") {
			t.Fatalf("attempt %d denied", i+1)
		}
	}
	if l.allow("a") {
		t.Error("4th attempt allowed")
	}
	if !l.allow("b") {
		t.Error("other client blocked")
	}
}
