package admin

import (
	"database/sql"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/NotWaste/halo-go/internal/blog"
	"github.com/NotWaste/halo-go/internal/store"
)

// API serves the /api/admin endpoints used by the bundled halo-admin SPA.
type API struct {
	st        *store.Store
	blog      *blog.Blog
	sessions  *sessions
	workDir   string
	adminHost string
	log       *slog.Logger
}

// New builds the admin API; workDir holds the upload/ folder for local attachments.
// A non-empty adminHost restricts the admin SPA and API to that Host header.
func New(st *store.Store, b *blog.Blog, workDir, adminHost string, log *slog.Logger) *API {
	return &API{st: st, blog: b, sessions: newSessions(), workDir: workDir,
		adminHost: strings.ToLower(adminHost), log: log}
}

// hostGuard hides the admin from every Host except the configured admin host.
func (a *API) hostGuard(c *gin.Context) {
	if a.adminHost == "" {
		c.Next()
		return
	}
	host := strings.ToLower(c.Request.Host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host != a.adminHost {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	c.Next()
}

// ClientKey groups IPv6 clients by /64 so rate limits cannot be dodged by rotating addresses.
func ClientKey(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if a.Unmap().Is4() {
		return a.Unmap().String()
	}
	p, _ := a.Prefix(64)
	return p.String()
}

// envelope is legacy BaseResponse.
type envelope struct {
	Status     int    `json:"status"`
	Message    string `json:"message"`
	DevMessage any    `json:"devMessage"`
	Data       any    `json:"data"`
}

func ok(c *gin.Context, data any) {
	c.JSON(http.StatusOK, envelope{Status: http.StatusOK, Message: "OK", Data: data})
}

func fail(c *gin.Context, status int, msg string) {
	c.AbortWithStatusJSON(status, envelope{Status: status, Message: msg})
}

// apiError carries an HTTP status for handler errors.
type apiError struct {
	status int
	msg    string
}

func (e *apiError) Error() string { return e.msg }

// errResponded means the handler already wrote the error response.
var errResponded = errors.New("responded")

func badRequest(msg string) error { return &apiError{http.StatusBadRequest, msg} }
func notFound(msg string) error   { return &apiError{http.StatusNotFound, msg} }

// handle adapts func(c) (data, error) handlers to the envelope protocol.
func (a *API) handle(h func(*gin.Context) (any, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		data, err := h(c)
		if err == nil {
			ok(c, data)
			return
		}
		var ae *apiError
		switch {
		case errors.Is(err, errResponded):
		case errors.As(err, &ae):
			fail(c, ae.status, ae.msg)
		case store.IsNotFound(err):
			fail(c, http.StatusNotFound, "数据不存在")
		default:
			a.log.Error("admin api", "path", c.Request.URL.Path, "err", err)
			fail(c, http.StatusInternalServerError, "服务器内部错误")
		}
	}
}

// page is legacy PageJacksonSerializer output.
type page struct {
	Content     any   `json:"content"`
	Pages       int   `json:"pages"`
	Total       int64 `json:"total"`
	Page        int   `json:"page"`
	RPP         int   `json:"rpp"`
	HasNext     bool  `json:"hasNext"`
	HasPrevious bool  `json:"hasPrevious"`
	IsFirst     bool  `json:"isFirst"`
	IsLast      bool  `json:"isLast"`
	IsEmpty     bool  `json:"isEmpty"`
	HasContent  bool  `json:"hasContent"`
}

func newPage[T any](content []T, total int64, p, size int) page {
	if content == nil {
		content = []T{}
	}
	pages := 0
	if size > 0 {
		pages = int((total + int64(size) - 1) / int64(size))
	}
	return page{
		Content: content, Pages: pages, Total: total, Page: p, RPP: size,
		HasNext: p+1 < pages, HasPrevious: p > 0, IsFirst: p == 0, IsLast: p+1 >= pages,
		IsEmpty: len(content) == 0, HasContent: len(content) > 0,
	}
}

func emptyPage(c *gin.Context) page {
	p, size := paging(c, 10)
	return newPage([]any{}, 0, p, size)
}

// paging reads 0-based page and size query params with bounds.
func paging(c *gin.Context, defSize int) (int, int) {
	p, _ := strconv.Atoi(c.Query("page"))
	size, err := strconv.Atoi(c.Query("size"))
	if err != nil || size <= 0 {
		size = defSize
	}
	return min(max(p, 0), 100_000), min(size, 500)
}

// sorting turns Spring-style sort params ("field,dir", repeatable) into whitelisted ORDER BY clauses.
func sorting(c *gin.Context, table string, def ...string) []string {
	var out []string
	for _, raw := range c.QueryArray("sort") {
		field, dir, _ := strings.Cut(raw, ",")
		col, ok := store.SortColumns[table][strings.TrimSpace(field)]
		if !ok {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(dir), "desc") {
			out = append(out, col+" DESC")
		} else {
			out = append(out, col+" ASC")
		}
	}
	if len(out) == 0 {
		return def
	}
	return out
}

func pathID(c *gin.Context, name string) (int32, error) {
	n, err := strconv.ParseInt(c.Param(name), 10, 32)
	if err != nil || n <= 0 {
		return 0, badRequest("无效的 " + name)
	}
	return int32(n), nil
}

// ms renders a timestamp as epoch milliseconds, or null.
func ms(t sql.NullTime) any {
	if !t.Valid {
		return nil
	}
	return t.Time.UnixMilli()
}

func nullStr(s sql.NullString) any {
	if !s.Valid {
		return nil
	}
	return s.String
}

func nowMS() int64 { return time.Now().UnixMilli() }
