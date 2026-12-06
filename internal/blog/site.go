package blog

import (
	"context"
	"fmt"
	"html/template"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/NotWaste/halo-go/internal/store"
	"github.com/NotWaste/halo-go/internal/theme"
)

const themeID = "caicai_anatole"

// reservedPrefix are first path segments owned by fixed routes.
var reservedPrefix = map[string]bool{
	"": true, "page": true, "themes": true, "healthz": true, "upload": true, "search": true, "feed": true, "rss": true,
	"atom": true, "sitemap": true, "content": true, "admin": true, "api": true,
	"js": true, "css": true, "images": true,
}

var emailAddr = regexp.MustCompile(`^[^\s@<>"'()]+@[^\s@<>"'()]+$`)

var cssColor = regexp.MustCompile(`^(#[0-9a-fA-F]{3,8}|[a-zA-Z]+|rgba?\([0-9.,\s%]+\))$`)

// site is an immutable snapshot of blog-wide options, theme settings, owner and menus.
type site struct {
	view             *theme.Site
	pageSize         int
	archivesPageSize int
	rssPageSize      int
	rssFull          bool
	summaryLength    int
	sortCol          store.Column
	permalinkType    string
	prefixes         map[string]string // archives, tags, categories, sheet, links, photos
	pathSuffix       string
	baseURL          string // non-empty only when absolute paths are enabled
	blogURL          string
	birthday         time.Time
}

func loadSite(ctx context.Context, st *store.Store) (*site, error) {
	opts, err := st.Options(ctx)
	if err != nil {
		return nil, err
	}
	settings, err := st.ThemeSettings(ctx, themeID)
	if err != nil {
		return nil, err
	}
	owner, err := st.Owner(ctx)
	if err != nil && !store.IsNotFound(err) {
		return nil, err
	}
	menus, err := st.Menus(ctx)
	if err != nil {
		return nil, err
	}

	opt := func(key, def string) string {
		if v, ok := opts[key]; ok && v != "" {
			return v
		}
		return def
	}
	blogURL := strings.TrimSuffix(opt("blog_url", "http://127.0.0.1:8091"), "/")

	s := &site{
		pageSize:         atoiClamp(opts["post_index_page_size"], 10, 1, 100),
		archivesPageSize: atoiClamp(opts["post_archives_page_size"], 10, 1, 100),
		rssPageSize:      atoiClamp(opts["rss_page_size"], 20, 1, 100),
		rssFull:          opt("rss_content_type", "full") == "full",
		summaryLength:    atoiClamp(opts["post_summary_length"], 150, 0, 10000),
		sortCol:          store.SortColumn(opts["post_index_sort"]),
		permalinkType:    opt("post_permalink_type", "DEFAULT"),
		prefixes: map[string]string{
			"archives":   opt("archives_prefix", "archives"),
			"tags":       opt("tags_prefix", "tags"),
			"categories": opt("categories_prefix", "categories"),
			"sheet":      opt("sheet_prefix", "s"),
			"links":      opt("links_prefix", "links"),
			"photos":     opt("photos_prefix", "photos"),
		},
		pathSuffix: opts["path_suffix"],
		blogURL:    blogURL,
	}
	if ms, err := strconv.ParseInt(opts["birthday"], 10, 64); err == nil {
		s.birthday = time.UnixMilli(ms)
	}
	if t := opt("sheet_permalink_type", "SECONDARY"); t != "SECONDARY" {
		return nil, fmt.Errorf("unsupported sheet_permalink_type %q (only SECONDARY)", t)
	}
	if isTrue(opts["global_absolute_path_enabled"]) {
		s.baseURL = blogURL
	}
	if s.permalinkType != "DEFAULT" {
		return nil, fmt.Errorf("unsupported post_permalink_type %q (only DEFAULT)", s.permalinkType)
	}
	seen := map[string]string{}
	for kind, prefix := range s.prefixes {
		if strings.Contains(prefix, "/") || reservedPrefix[prefix] || seen[prefix] != "" {
			return nil, fmt.Errorf("unsupported %s_prefix %q", kind, prefix)
		}
		seen[prefix] = kind
	}

	v := &theme.Site{
		Title:          opts["blog_title"],
		URL:            blogURL,
		Logo:           opts["blog_logo"],
		Favicon:        opts["blog_favicon"],
		ThemeBase:      s.baseURL + theme.ThemeBase,
		AtomURL:        blogURL + "/atom.xml",
		SEOKeywords:    opts["seo_keywords"],
		SEODescription: opts["seo_description"],
		SpiderDisabled: isTrue(opts["seo_spider_disabled"]),
		CustomHead:     template.HTML(opts["blog_custom_head"]),
		ContentHead:    template.HTML(opts["blog_custom_content_head"]),
		Statistics:     template.HTML(opts["blog_statistics_code"]),
		FooterInfo:     template.HTML(opts["blog_footer_info"]),
		Settings:       anatoleSettings(settings),
	}
	if owner != nil {
		v.User = theme.User{Nickname: owner.Nickname, Avatar: owner.Avatar.String, Description: owner.Description.String}
	}
	for _, m := range menus {
		v.Menus = append(v.Menus, theme.Menu{Name: m.Name, URL: m.URL, Target: m.Target.String})
	}
	s.view = v
	return s, nil
}

// anatoleSettings applies settings.yaml defaults, then stored values.
func anatoleSettings(raw map[string]string) theme.Settings {
	boolOr := func(key string, def bool) bool {
		if v, ok := raw[key]; ok {
			return isTrue(v)
		}
		return def
	}
	color := func(key, def string) string {
		if v := strings.TrimSpace(raw[key]); cssColor.MatchString(v) {
			return v
		}
		return def
	}
	s := theme.Settings{
		PostTitleUpper: boolOr("post_title_uppper", true),
		BlogTitleUpper: boolOr("blog_title_uppper", true),
		AvatarCircle:   boolOr("avatar_circle", true),
		Hitokoto:       boolOr("hitokoto", false),
		RSS:            boolOr("rss", true),
		Icon:           raw["icon"],
		GoogleColor:    color("google_color", "#fff"),
		Scrollbar:      template.CSS(color("scrollbar", "#3798e8")),
		CodePretty:     raw["code_pretty"],
		Custom:         ownerCSS(raw["custom"]),
	}
	social := []struct{ key, icon, prefix string }{
		{"twitter", "twitter", "https://twitter.com/"},
		{"facebook", "facebook", "https://www.facebook.com/"},
		{"instagram", "instagram", "https://www.instagram.com/"},
		{"dribbble", "dribbble", "https://dribbble.com/"},
		{"weibo", "weibo", "https://weibo.com/"},
		{"qq", "qq", "tencent://message/?uin="},
		{"telegram", "telegram", "https://t.me/"},
		{"email", "envelope", "mailto:"},
		{"github", "github", "https://github.com/"},
	}
	for _, it := range social {
		v := strings.TrimSpace(raw[it.key])
		if v == "" {
			continue
		}
		var link string
		switch it.key {
		case "qq":
			link = it.prefix + url.QueryEscape(v) + "&Site=&Menu=yes"
		case "email":
			if !emailAddr.MatchString(v) {
				continue
			}
			link = it.prefix + v
		default:
			link = it.prefix + url.PathEscape(v)
		}
		s.Social = append(s.Social, theme.Social{Icon: it.icon, URL: template.URL(link)})
	}
	return s
}

func (s *site) link(kind, slug string) string {
	return s.baseURL + "/" + s.prefixes[kind] + "/" + slug + s.pathSuffix
}

// pager returns a page-link builder for a list rooted at base ("" is the home page);
// page 1 is the bare base, others are base/page/N, followed by the suffix and an optional query.
func (s *site) pager(base, query string) func(int) string {
	return func(n int) string {
		switch {
		case n > 1:
			return s.baseURL + base + "/page/" + strconv.Itoa(n) + s.pathSuffix + query
		case base == "":
			return s.baseURL + "/"
		default:
			return s.baseURL + base + s.pathSuffix + query
		}
	}
}

// absolute makes a site path absolute for feeds and sitemaps.
func (s *site) absolute(path string) string {
	if s.baseURL != "" {
		return path
	}
	return s.blogURL + path
}

// trimSuffix removes the configured path suffix, as legacy's suffix pattern matching did.
func (s *site) trimSuffix(seg string) string {
	if s.pathSuffix != "" {
		return strings.TrimSuffix(seg, s.pathSuffix)
	}
	return seg
}

func isTrue(v string) bool { return strings.EqualFold(strings.TrimSpace(v), "true") }

func atoiClamp(v string, def, lo, hi int) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return min(max(n, lo), hi)
}

// ownerCSS trusts admin-authored CSS like legacy did, but refuses anything that could close the <style> element.
func ownerCSS(v string) template.CSS {
	if strings.ContainsAny(v, "<>") {
		return ""
	}
	return template.CSS(v)
}

// Paths exposes front-end permalinks for the admin API.
func (b *Blog) PostPath(slug string) string     { return b.site.Load().link("archives", slug) }
func (b *Blog) SheetPath(slug string) string    { return b.site.Load().link("sheet", slug) }
func (b *Blog) CategoryPath(slug string) string { return b.site.Load().link("categories", slug) }
func (b *Blog) TagPath(slug string) string      { return b.site.Load().link("tags", slug) }
func (b *Blog) BlogURL() string                 { return b.site.Load().blogURL }

// AbsoluteBase is blog_url when absolute paths are enabled, else empty.
func (b *Blog) AbsoluteBase() string { return b.site.Load().baseURL }

// SectionPath is a single-segment front-end page such as /links.
func (b *Blog) SectionPath(kind string) string {
	s := b.site.Load()
	return s.baseURL + "/" + s.prefixes[kind] + s.pathSuffix
}

// Summary returns the stored summary or one generated from html, like legacy assemblers.
func (b *Blog) Summary(explicit, html string) string {
	return summary(explicit, html, b.site.Load().summaryLength)
}

// Reload refreshes the site snapshot and drops cached feeds, after admin writes.
func (b *Blog) Reload(ctx context.Context) error {
	s, err := loadSite(ctx, b.st)
	if err != nil {
		return err
	}
	b.site.Store(s)
	b.cache.clear()
	return nil
}
