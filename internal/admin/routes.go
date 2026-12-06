package admin

import (
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/NotWaste/halo-go/internal/store"
	"github.com/NotWaste/halo-go/web"
)

// adminCSP locks the admin SPA to its own origin: no framing, no foreign scripts, API calls only to self.
// 'unsafe-eval' is required by the bundled halo-admin 1.6 build; inline styles by ant-design-vue.
const adminCSP = "default-src 'self'; script-src 'self' 'unsafe-eval'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob: https:; font-src 'self' data:; connect-src 'self'; frame-src 'self'; " +
	"object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

// Register mounts the admin SPA and its JSON API.
func (a *API) Register(r *gin.Engine) error {
	spa, err := fs.Sub(web.Admin, "admin")
	if err != nil {
		return err
	}
	index, err := fs.ReadFile(spa, "index.html")
	if err != nil {
		return err
	}
	serveIndex := func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Content-Security-Policy", adminCSP)
		c.Data(http.StatusOK, "text/html; charset=utf-8", index)
	}
	asset := func(prefix string) gin.HandlerFunc {
		return func(c *gin.Context) {
			name := prefix + strings.TrimPrefix(c.Param("file"), "/")
			if name == prefix || !fs.ValidPath(name) || prefix == "" && name == "index.html" {
				if prefix == "" {
					serveIndex(c) // /admin/... SPA entry
				} else {
					c.Status(http.StatusNotFound)
				}
				return
			}
			c.Header("Vary", "Accept-Encoding")
			if acceptsGzip(c.GetHeader("Accept-Encoding")) && serveGzip(c, spa, name) {
				return
			}
			serveAsset(c, spa, name)
		}
	}
	for _, m := range []string{http.MethodGet, http.MethodHead} {
		r.Handle(m, "/admin", a.hostGuard, serveIndex)
		r.Handle(m, "/admin/*file", a.hostGuard, asset(""))
		for _, dir := range []string{"js", "css", "images"} {
			r.Handle(m, "/"+dir+"/*file", a.hostGuard, asset(dir+"/"))
		}
	}

	api := r.Group("/api/admin", a.hostGuard, func(c *gin.Context) { c.Header("Cache-Control", "no-store"); c.Next() })
	api.GET("/is_installed", a.handle(func(*gin.Context) (any, error) { return true, nil }))
	api.POST("/login/precheck", a.handle(a.precheck))
	api.POST("/login", a.handle(a.login))
	api.POST("/refresh/:token", a.refresh)

	g := api.Group("", a.requireAuth)
	g.POST("/logout", a.handle(a.logout))
	g.GET("/users/profiles", a.handle(a.profile))
	g.PUT("/users/profiles", a.handle(a.updateProfile))
	g.PUT("/users/profiles/password", a.updatePassword)
	g.GET("/statistics", a.handle(a.statistics(false)))
	g.GET("/statistics/user", a.handle(a.statistics(true)))

	g.GET("/posts", a.handle(a.listPosts))
	g.GET("/posts/latest", a.handle(a.latestPosts))
	g.GET("/posts/status/:status", a.handle(a.listPosts))
	g.GET("/posts/:id", a.handle(a.getPost))
	g.GET("/posts/:id/preview", a.preview(store.TypePost))
	g.POST("/posts", a.handle(a.savePost(store.TypePost, true)))
	g.PUT("/posts/:id", a.handle(a.savePost(store.TypePost, false)))
	g.PUT("/posts/:id/status/:status", a.handle(a.postStatus))
	g.PUT("/posts/:id/status/draft/content", a.handle(a.saveDraft(store.TypePost)))
	g.PUT("/posts/status/:status", a.handle(a.postStatusBatch))
	g.DELETE("/posts/:id", a.handle(a.deletePost(store.TypePost)))
	g.DELETE("/posts", a.handle(a.deletePosts))
	g.GET("/posts/preview/:id", a.preview(store.TypePost))

	g.GET("/sheets", a.handle(a.listSheets))
	g.GET("/sheets/independent", a.handle(a.independentSheets))
	g.GET("/sheets/:id", a.handle(a.getSheet))
	g.GET("/sheets/preview/:id", a.preview(store.TypeSheet))
	g.POST("/sheets", a.handle(a.savePost(store.TypeSheet, true)))
	g.PUT("/sheets/:id", a.handle(a.savePost(store.TypeSheet, false)))
	g.PUT("/sheets/:id/:status", a.handle(a.sheetStatus))
	g.PUT("/sheets/:id/status/draft/content", a.handle(a.saveDraft(store.TypeSheet)))
	g.DELETE("/sheets/:id", a.handle(a.deletePost(store.TypeSheet)))

	g.GET("/categories", a.handle(a.listCategories))
	g.GET("/categories/tree_view", a.handle(a.categoryTree))
	g.GET("/categories/:id", a.handle(a.getCategory))
	g.POST("/categories", a.handle(a.createCategory))
	g.PUT("/categories/batch", a.handle(a.updateCategories))
	g.PUT("/categories/:id", a.handle(a.updateCategory))
	g.DELETE("/categories/:id", a.handle(a.deleteCategory))
	g.GET("/tags", a.handle(a.listTags))
	g.GET("/tags/:id", a.handle(a.getTag))
	g.POST("/tags", a.handle(a.saveTag(true)))
	g.PUT("/tags/:id", a.handle(a.saveTag(false)))
	g.DELETE("/tags/:id", a.handle(a.deleteTag))

	g.GET("/attachments", a.handle(a.listAttachments))
	g.GET("/attachments/media_types", a.handle(a.mediaTypes))
	g.GET("/attachments/types", a.handle(a.attachmentTypeNames))
	g.GET("/attachments/:id", a.handle(a.getAttachment))
	g.POST("/attachments/upload", a.handle(a.upload))
	g.POST("/attachments/uploads", a.handle(a.uploads))
	g.PUT("/attachments/:id", a.handle(a.renameAttachment))
	g.DELETE("/attachments/:id", a.handle(a.deleteAttachment))
	g.DELETE("/attachments", a.handle(a.deleteAttachments))

	g.GET("/menus", a.handle(a.listMenus))
	g.GET("/menus/tree_view", a.handle(a.menuTree))
	g.GET("/menus/team/tree_view", a.handle(a.menuTree))
	g.GET("/menus/teams", a.handle(a.menuTeams))
	g.GET("/menus/:id", a.handle(a.getMenu))
	g.POST("/menus", a.handle(a.createMenu))
	g.POST("/menus/batch", a.handle(a.batchMenus(true)))
	g.PUT("/menus/batch", a.handle(a.batchMenus(false)))
	g.DELETE("/menus/batch", a.handle(a.deleteMenus))
	g.PUT("/menus/:id", a.handle(a.updateMenu))
	g.DELETE("/menus/:id", a.handle(a.deleteMenu))
	g.GET("/links", a.handle(a.listLinks))
	g.GET("/links/teams", a.handle(a.linkTeams))
	g.GET("/links/:id", a.handle(a.getLink))
	g.POST("/links", a.handle(a.createLink))
	g.PUT("/links/batch", a.handle(a.batchLinks))
	g.PUT("/links/:id", a.handle(a.updateLink))
	g.DELETE("/links/:id", a.handle(a.deleteLink))

	g.GET("/options/map_view", a.handle(a.optionsMapView))
	g.POST("/options/map_view/keys", a.handle(a.optionsByKeys))
	g.POST("/options/map_view/saving", a.handle(a.saveOptions))
	g.POST("/options/saving", a.handle(a.saveOptionList))

	g.GET("/themes", a.handle(a.themes))
	g.GET("/themes/activation", a.handle(a.activeTheme))
	g.GET("/themes/activation/configurations", a.handle(a.themeConfigurations))
	g.GET("/themes/activation/settings", a.handle(a.themeSettings))
	g.POST("/themes/activation/settings", a.handle(a.saveThemeSettings))
	g.POST("/themes/:theme/settings", a.handle(a.saveThemeSettings))
	g.GET("/themes/activation/template/custom/post", a.handle(a.noCustomTemplates))
	g.GET("/themes/activation/template/custom/sheet", a.handle(a.noCustomTemplates))
	g.GET("/themes/:theme", a.handle(a.themeByID))
	g.GET("/themes/:theme/configurations", a.handle(a.themeConfigurations))
	g.GET("/themes/:theme/settings", a.handle(a.themeSettings))

	// Features intentionally not provided (comments, journals, photos, logs): read endpoints return empty data.
	for _, p := range []string{"/posts/comments", "/sheets/comments", "/journals/comments", "/logs", "/journals", "/photos",
		"/posts/comments/:id/list_view", "/posts/comments/:id/tree_view", "/sheets/comments/:id/list_view",
		"/sheets/comments/:id/tree_view", "/journals/comments/:id/list_view", "/journals/comments/:id/tree_view"} {
		g.GET(p, a.handle(a.emptyPage))
	}
	for _, p := range []string{"/posts/comments/latest", "/sheets/comments/latest", "/journals/comments/latest",
		"/logs/latest", "/journals/latest", "/photos/latest", "/photos/teams", "/statics"} {
		g.GET(p, a.handle(a.emptyList))
	}
	return nil
}

// NotImplemented answers unknown /api/ paths in the legacy JSON envelope.
func NotImplemented(c *gin.Context) { fail(c, http.StatusNotImplemented, "halo-go 未提供该功能") }

// acceptsGzip parses Accept-Encoding, honouring q=0.
func acceptsGzip(h string) bool {
	for _, part := range strings.Split(h, ",") {
		enc, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if enc = strings.TrimSpace(enc); enc != "gzip" && enc != "*" {
			continue
		}
		q := 1.0
		for _, p := range strings.Split(params, ";") {
			if k, v, ok := strings.Cut(strings.TrimSpace(p), "="); ok && strings.TrimSpace(k) == "q" {
				if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					q = f
				}
			}
		}
		return q > 0
	}
	return false
}

// serveGzip sends the bundled precompressed variant when it exists (HEAD and Range handled by ServeContent).
func serveGzip(c *gin.Context, spa fs.FS, name string) bool {
	f, err := spa.Open(name + ".gz")
	if err != nil {
		return false
	}
	defer f.Close()
	rs, ok := f.(io.ReadSeeker)
	if !ok {
		return false
	}
	ctype := mime.TypeByExtension(path.Ext(name))
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	c.Header("Content-Type", ctype)
	c.Header("Content-Encoding", "gzip")
	c.Header("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(c.Writer, c.Request, name, time.Time{}, rs)
	return true
}

func serveAsset(c *gin.Context, spa fs.FS, name string) {
	f, err := spa.Open(name)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	rs, ok := f.(io.ReadSeeker)
	if err != nil || info.IsDir() || !ok {
		c.Status(http.StatusNotFound)
		return
	}
	// hashed bundle names are immutable
	c.Header("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(c.Writer, c.Request, info.Name(), time.Time{}, rs)
}
