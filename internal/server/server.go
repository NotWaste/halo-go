package server

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/NotWaste/halo-go/internal/admin"
	"github.com/NotWaste/halo-go/internal/blog"
	"github.com/NotWaste/halo-go/internal/theme"
	"github.com/NotWaste/halo-go/web"
)

const requestTimeout = 10 * time.Second

type Server struct {
	blog        *blog.Blog
	render      *theme.Renderer
	assets      fs.FS
	uploadDir   string
	grants      grants
	authLimit   *limiter
	searchLimit *limiter
	proxyNets   []netip.Prefix
	adminHost   string
	health      healthCache
	admin       *admin.API
	proxies     []string
	log         *slog.Logger
}

type Options struct {
	Admin          *admin.API // nil disables the admin SPA and API
	UploadDir      string
	Secret         []byte // HMAC key for access cookies
	SecureCookies  bool
	TrustedProxies []string
	AdminHost      string // when set, this host serves only the admin
}

func New(b *blog.Blog, r *theme.Renderer, o Options, log *slog.Logger) (*Server, error) {
	assets, err := fs.Sub(web.Themes, "themes/anatole/source")
	if err != nil {
		return nil, err
	}
	if len(o.Secret) < 32 {
		return nil, errors.New("server secret must be at least 32 bytes")
	}
	return &Server{blog: b, render: r, assets: assets, uploadDir: o.UploadDir, admin: o.Admin, proxies: o.TrustedProxies,
		grants: grants{key: o.Secret, secure: o.SecureCookies}, adminHost: strings.ToLower(strings.TrimSpace(o.AdminHost)), authLimit: newLimiter(10, time.Minute), searchLimit: newLimiter(30, time.Minute), proxyNets: parsePrefixes(o.TrustedProxies), log: log}, nil
}

func (s *Server) Handler() (http.Handler, error) {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.MaxMultipartMemory = 8 << 20 // larger uploads spill to temp files
	r.RedirectTrailingSlash = false
	r.RedirectFixedPath = false
	if err := r.SetTrustedProxies(s.proxies); err != nil {
		return nil, err
	}
	r.Use(s.accessLog, securityHeaders, s.hostPolicy, gin.CustomRecovery(func(c *gin.Context, v any) {
		s.log.Error("panic", "path", c.Request.URL.Path, "panic", v)
		c.AbortWithStatus(http.StatusInternalServerError)
	}))

	get := func(path string, h ...gin.HandlerFunc) {
		r.GET(path, h...)
		r.HEAD(path, h...)
	}
	if s.admin != nil {
		if err := s.admin.Register(r); err != nil {
			return nil, err
		}
	}
	get("/healthz", s.healthz)
	get(theme.ThemeBase+"/screenshot.png", func(c *gin.Context) { s.themeFile(c, "screenshot.png") })
	get("/", withTimeout, s.index)
	get("/page/:n", withTimeout, s.index)
	get("/search", s.limitSearch, withTimeout, s.search)
	get("/search/page/:n", s.limitSearch, withTimeout, s.search)
	for _, p := range []string{"/rss", "/rss.xml", "/feed", "/feed.xml"} {
		get(p, withTimeout, s.feed("rss"))
	}
	for _, p := range []string{"/atom", "/atom.xml"} {
		get(p, withTimeout, s.feed("atom"))
	}
	get("/feed/categories/:slug", withTimeout, s.categoryFeed("rss"))
	get("/atom/categories/:slug", withTimeout, s.categoryFeed("atom"))
	get("/sitemap", withTimeout, s.sitemapXML)
	get("/sitemap.xml", withTimeout, s.sitemapXML)
	get("/sitemap.html", withTimeout, s.sitemapHTML)
	get("/robots.txt", func(c *gin.Context) { c.String(http.StatusOK, s.blog.Robots()) })
	get("/favicon.ico", s.favicon)
	r.POST("/content/:type/:slug/authentication", withTimeout, s.authenticate)
	get(theme.ThemeBase+"/source/*file", s.themeAsset)
	get("/upload/*file", s.upload)
	get("/:prefix", withTimeout, s.section)
	get("/:prefix/page/:n", withTimeout, s.section)
	get("/:prefix/:slug", withTimeout, s.content)
	get("/:prefix/:slug/page/:n", withTimeout, s.content)
	r.NoRoute(s.notFound)
	return r, nil
}

// securityHeaders applies baseline browser protections to every response.
func securityHeaders(c *gin.Context) {
	h := c.Writer.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
	c.Next()
}

// hostPolicy keeps the admin host free of public pages so blog scripts never share an origin with the
// admin token. (Go takes the host of absolute-form request lines as Host, as RFC 9112 requires.)
func (s *Server) hostPolicy(c *gin.Context) {
	r := c.Request
	if s.adminHost == "" {
		c.Next()
		return
	}
	host := strings.ToLower(r.Host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host == s.adminHost && !adminPath(r.URL.Path) {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	c.Next()
}

func adminPath(p string) bool {
	if p == "/admin" || p == "/healthz" || p == "/favicon.ico" {
		return true
	}
	// uploads are needed for attachment previews and are served with a sandbox CSP
	for _, prefix := range []string{"/admin/", "/api/admin/", "/js/", "/css/", "/images/", "/upload/"} {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

// withTimeout bounds DB pool waits and queries for dynamic pages.
func withTimeout(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), requestTimeout)
	defer cancel()
	c.Request = c.Request.WithContext(ctx)
	c.Next()
}

// healthCache rate-limits real DB pings: results are reused for a few seconds.
type healthCache struct {
	mu  sync.Mutex
	at  time.Time
	err error
}

func (h *healthCache) check(ctx context.Context, ping func(context.Context) error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if time.Since(h.at) < 5*time.Second {
		return h.err
	}
	pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	h.err, h.at = ping(pctx), time.Now()
	return h.err
}

// healthz reports whether the database is reachable; no details are exposed.
func (s *Server) healthz(c *gin.Context) {
	if err := s.health.check(c.Request.Context(), s.blog.Ping); err != nil {
		c.String(http.StatusServiceUnavailable, "unavailable")
		return
	}
	c.String(http.StatusOK, "ok")
}

func (s *Server) index(c *gin.Context) {
	page, err := s.blog.Index(c.Request.Context(), c.Param("n"))
	if err != nil {
		s.fail(c, err)
		return
	}
	s.html(c, http.StatusOK, "index", page)
}

func (s *Server) section(c *gin.Context) {
	data, tpl, err := s.blog.Section(c.Request.Context(), c.Param("prefix"), c.Param("n"))
	if err != nil {
		s.fail(c, err)
		return
	}
	s.html(c, http.StatusOK, tpl, data)
}

func (s *Server) content(c *gin.Context) {
	auth := requestGrants{g: s.grants, r: c.Request}
	token := c.Query("token")
	ctx := c.Request.Context()
	if c.Request.Method != http.MethodGet || token != "" {
		ctx = blog.WithoutVisit(ctx)
	}
	data, tpl, err := s.blog.Content(ctx, c.Param("prefix"), c.Param("slug"), c.Param("n"), token, auth)
	if err != nil {
		s.fail(c, err)
		return
	}
	if tpl == "password" || token != "" || hasProtectedGrant(c.Request) {
		c.Header("Cache-Control", "private, no-store")
	}
	if token != "" {
		c.Header("Referrer-Policy", "no-referrer")
	}
	s.html(c, http.StatusOK, tpl, data)
}

// limitSearch caps full-text LIKE scans per client so a few requests cannot exhaust the DB pool.
func (s *Server) limitSearch(c *gin.Context) {
	if !s.searchLimit.allow(admin.ClientKey(c.ClientIP())) {
		c.AbortWithStatus(http.StatusTooManyRequests)
		return
	}
	c.Next()
}

func (s *Server) search(c *gin.Context) {
	keyword, ok := c.GetQuery("keyword")
	if !ok {
		c.String(http.StatusBadRequest, "Bad Request")
		return
	}
	page, err := s.blog.Search(c.Request.Context(), keyword, c.Param("n"))
	if err != nil {
		s.fail(c, err)
		return
	}
	s.html(c, http.StatusOK, "list", page)
}

func (s *Server) feed(kind string) gin.HandlerFunc {
	return func(c *gin.Context) {
		body, modified, err := s.blog.Feed(c.Request.Context(), kind, strings.TrimSuffix(c.Param("slug"), ".xml"))
		if err != nil {
			s.fail(c, err)
			return
		}
		c.Header("Last-Modified", modified.UTC().Format(http.TimeFormat))
		c.Data(http.StatusOK, "application/xml; charset=utf-8", body)
	}
}

func (s *Server) categoryFeed(kind string) gin.HandlerFunc {
	h := s.feed(kind)
	return func(c *gin.Context) {
		if strings.TrimSuffix(c.Param("slug"), ".xml") == "" {
			s.notFound(c)
			return
		}
		h(c)
	}
}

func (s *Server) sitemapXML(c *gin.Context) {
	body, err := s.blog.SitemapXML(c.Request.Context())
	if err != nil {
		s.fail(c, err)
		return
	}
	c.Data(http.StatusOK, "application/xml; charset=utf-8", body)
}

func (s *Server) sitemapHTML(c *gin.Context) {
	page, err := s.blog.SitemapHTML(c.Request.Context())
	if err != nil {
		s.fail(c, err)
		return
	}
	s.html(c, http.StatusOK, "sitemap-html", page)
}

func (s *Server) favicon(c *gin.Context) {
	if u := s.blog.Favicon(); u != "" {
		c.Redirect(http.StatusFound, u)
		return
	}
	c.Status(http.StatusOK)
}

// authenticate verifies a protected post/category password and issues a signed access cookie.
func (s *Server) authenticate(c *gin.Context) {
	if !sameOrigin(c.Request, s.trustedPeer(c)) {
		c.String(http.StatusForbidden, "Forbidden")
		return
	}
	if !s.authLimit.allow(admin.ClientKey(c.ClientIP())) {
		c.String(http.StatusTooManyRequests, "Too Many Requests")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
	password, ok := c.GetPostForm("password")
	if !ok {
		c.String(http.StatusBadRequest, "Bad Request")
		return
	}
	grant, retry, err := s.blog.Authenticate(c.Request.Context(), c.Param("type"), c.Param("slug"), password)
	if err != nil {
		s.fail(c, err)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	if retry != nil {
		s.html(c, http.StatusOK, "password", retry)
		return
	}
	if grant.Secret != "" {
		s.grants.issue(c.Writer, grant, requestScheme(c.Request, s.trustedPeer(c)) == "https")
	}
	c.Redirect(http.StatusFound, grant.Redirect)
}

// trustedPeer reports whether the direct peer is a configured reverse proxy (IP or CIDR).
func (s *Server) trustedPeer(c *gin.Context) bool {
	ip, err := netip.ParseAddr(c.RemoteIP())
	if err != nil {
		return false
	}
	for _, p := range s.proxyNets {
		if p.Contains(ip.Unmap()) {
			return true
		}
	}
	return false
}

func parsePrefixes(list []string) []netip.Prefix {
	var out []netip.Prefix
	for _, s := range list {
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
		} else if a, err := netip.ParseAddr(s); err == nil {
			out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
		}
	}
	return out
}

// sameOrigin rejects cross-site form posts when the browser tells us the origin.
func sameOrigin(r *http.Request, trusted bool) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		site := r.Header.Get("Sec-Fetch-Site")
		return site == "" || site == "same-origin"
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host != r.Host {
		return false
	}
	return u.Scheme == requestScheme(r, trusted)
}

// requestScheme believes X-Forwarded-Proto only from a trusted proxy.
func requestScheme(r *http.Request, trusted bool) string {
	if r.TLS != nil || trusted && r.Header.Get("X-Forwarded-Proto") == "https" {
		return "https"
	}
	return "http"
}

func hasProtectedGrant(r *http.Request) bool {
	for _, c := range r.Cookies() {
		if strings.HasPrefix(c.Name, grantPrefix) {
			return true
		}
	}
	return false
}

func (s *Server) themeAsset(c *gin.Context) {
	name := strings.TrimPrefix(c.Param("file"), "/")
	if !servable(name) {
		s.notFound(c)
		return
	}
	f, err := s.assets.Open(name)
	if err != nil {
		s.notFound(c)
		return
	}
	defer f.Close()
	s.serveFile(c, f, time.Time{})
}

// upload serves files under the work dir's upload folder; os.Root blocks traversal and symlink escapes.
func (s *Server) upload(c *gin.Context) {
	name := strings.TrimPrefix(c.Param("file"), "/")
	if !servable(name) {
		s.notFound(c)
		return
	}
	root, err := os.OpenRoot(s.uploadDir)
	if err != nil {
		s.notFound(c)
		return
	}
	defer root.Close()
	f, err := root.Open(name)
	if err != nil {
		s.notFound(c)
		return
	}
	defer f.Close()
	// Uploaded HTML/SVG must not run scripts on the blog origin.
	c.Header("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; sandbox")
	c.Header("X-Content-Type-Options", "nosniff")
	s.serveFile(c, f, time.Time{})
}

func (s *Server) serveFile(c *gin.Context, f fs.File, mod time.Time) {
	info, err := f.Stat()
	rs, ok := f.(io.ReadSeeker)
	if err != nil || !info.Mode().IsRegular() || !ok {
		s.notFound(c)
		return
	}
	if mod.IsZero() {
		mod = info.ModTime()
	}
	c.Header("Cache-Control", "public, max-age=604800")
	http.ServeContent(c.Writer, c.Request, info.Name(), mod, rs)
}

func servable(p string) bool {
	return p != "" && !strings.ContainsRune(p, '\\') && fs.ValidPath(p)
}

func (s *Server) html(c *gin.Context, status int, tpl string, data any) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Status(status)
	if c.Request.Method == http.MethodHead {
		return
	}
	if err := s.render.Render(c.Writer, tpl, data); err != nil {
		if c.Writer.Written() {
			s.log.Warn("response write", "template", tpl, "err", err)
			return
		}
		s.log.Error("render", "template", tpl, "err", err)
		c.String(http.StatusInternalServerError, "Internal Server Error")
	}
}

func (s *Server) themeFile(c *gin.Context, name string) {
	f, err := web.Themes.Open("themes/anatole/" + name)
	if err != nil {
		s.notFound(c)
		return
	}
	defer f.Close()
	s.serveFile(c, f, time.Time{})
}

func (s *Server) notFound(c *gin.Context) {
	if strings.HasPrefix(c.Request.URL.Path, "/api/") {
		admin.NotImplemented(c)
		return
	}
	s.html(c, http.StatusNotFound, "404", s.blog.Site())
}

func (s *Server) fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, blog.ErrNotFound):
		s.notFound(c)
	case errors.Is(err, blog.ErrForbidden):
		c.String(http.StatusForbidden, "Forbidden")
	case errors.Is(err, context.Canceled):
		c.AbortWithStatus(499)
	default:
		s.log.Error("request failed", "path", c.Request.URL.Path, "err", err)
		c.String(http.StatusInternalServerError, "Internal Server Error")
	}
}

func (s *Server) accessLog(c *gin.Context) {
	start := time.Now()
	path := c.Request.URL.Path
	if strings.HasPrefix(path, "/api/admin/refresh/") {
		path = "/api/admin/refresh/[redacted]"
	}
	c.Next()
	s.log.Info("http", "method", c.Request.Method, "path", path,
		"status", c.Writer.Status(), "dur", time.Since(start).Round(time.Microsecond))
}
