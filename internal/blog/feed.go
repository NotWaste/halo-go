package blog

import (
	"context"
	"encoding/xml"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/NotWaste/halo-go/internal/store"
	"github.com/NotWaste/halo-go/internal/theme"
)

const generator = "halo-go"

var (
	controlChars = regexp.MustCompile(`[\x00-\x1F\x7F]`)
	xmlIllegal   = regexp.MustCompile("[\x00-\x08\x0B\x0C\x0E-\x1F\uFFFE\uFFFF]")
)

// xmlText drops characters XML 1.0 cannot carry, which would make the whole document fail to encode.
func xmlText(s string) string { return xmlIllegal.ReplaceAllString(s, "") }

type cdata struct {
	Text string `xml:",cdata"`
}

type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title         string    `xml:"title"`
	Link          string    `xml:"link"`
	Description   string    `xml:"description,omitempty"`
	Generator     string    `xml:"generator"`
	LastBuildDate string    `xml:"lastBuildDate"`
	Items         []rssItem `xml:"item"`
}

type rssItem struct {
	Title       cdata  `xml:"title"`
	Link        string `xml:"link"`
	Description cdata  `xml:"description"`
	PubDate     string `xml:"pubDate"`
}

type atomFeed struct {
	XMLName   xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	Title     atomText    `xml:"title"`
	Subtitle  *atomText   `xml:"subtitle,omitempty"`
	Updated   string      `xml:"updated"`
	ID        string      `xml:"id"`
	Links     []atomLink  `xml:"link"`
	Rights    string      `xml:"rights"`
	Generator atomGen     `xml:"generator"`
	Entries   []atomEntry `xml:"entry"`
}

type atomText struct {
	Type string `xml:"type,attr"`
	Text string `xml:",chardata"`
}

type atomLink struct {
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
	Href string `xml:"href,attr"`
}

type atomGen struct {
	URI     string `xml:"uri,attr"`
	Version string `xml:"version,attr"`
	Text    string `xml:",chardata"`
}

type atomEntry struct {
	Title     cdata      `xml:"title"`
	Link      atomLink   `xml:"link"`
	ID        string     `xml:"id"`
	Published string     `xml:"published"`
	Updated   string     `xml:"updated"`
	Author    atomAuthor `xml:"author"`
	Content   atomHTML   `xml:"content"`
}

type atomAuthor struct {
	Name string `xml:"name"`
	URI  string `xml:"uri"`
}

type atomHTML struct {
	Type string `xml:"type,attr"`
	Text string `xml:",cdata"`
}

type sitemapURLSet struct {
	XMLName xml.Name     `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
	URLs    []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod"`
}

const rssDate = "Mon, 02 Jan 2006 15:04:05 MST"

// isoLocal matches legacy ?iso_local output, which carries no fractional seconds.
func isoLocal(t time.Time) string { return t.Format(time.RFC3339) }

// feedPost is the cleaned per-item data shared by RSS and Atom.
type feedPost struct {
	post store.Post
	link string
	body string
}

type feedOutput struct {
	body     []byte
	modified time.Time
}

// Feed renders "rss" or "atom" for the whole blog or one category (categorySlug != ""), cached briefly.
func (b *Blog) Feed(ctx context.Context, kind, categorySlug string) ([]byte, time.Time, error) {
	v, err := b.cache.get("feed:"+kind+":"+categorySlug, func() (any, error) {
		body, mod, err := b.feed(ctx, kind, categorySlug)
		return feedOutput{body, mod}, err
	})
	if err != nil {
		return nil, time.Time{}, err
	}
	out := v.(feedOutput)
	return out.body, out.modified, nil
}

func (b *Blog) feed(ctx context.Context, kind, categorySlug string) ([]byte, time.Time, error) {
	s := b.site.Load()
	title, link, desc := s.view.Title, s.blogURL, s.view.User.Description
	var catID int32
	if categorySlug != "" {
		c, err := b.st.CategoryBySlug(ctx, categorySlug)
		if store.IsNotFound(err) {
			return nil, time.Time{}, ErrNotFound
		}
		if err != nil {
			return nil, time.Time{}, err
		}
		catID = c.ID
		title = "分类：" + c.Name + " - " + s.view.Title
		link = s.link("categories", c.Slug)
		desc = c.Description.String
	}
	posts, err := b.st.LatestPosts(ctx, catID, s.rssPageSize)
	if err != nil {
		return nil, time.Time{}, err
	}
	items, err := b.feedPosts(ctx, s, posts)
	if err != nil {
		return nil, time.Time{}, err
	}
	modified := store.LastEdit(posts)

	var doc any
	if kind == "atom" {
		f := atomFeed{
			Title:     atomText{Type: "text", Text: xmlText(title)},
			Updated:   isoLocal(modified),
			ID:        link,
			Rights:    "Copyright © " + strconv.Itoa(time.Now().Year()) + ", " + s.view.Title,
			Generator: atomGen{URI: "https://halo.run/", Version: generator, Text: "Halo"},
		}
		if desc != "" {
			f.Subtitle = &atomText{Type: "text", Text: xmlText(desc)}
		}
		self := s.view.AtomURL
		if categorySlug != "" {
			self = s.blogURL + "/feed/categories/" + categorySlug + ".xml" // legacy self link, kept as-is
		}
		f.Links = []atomLink{
			{Rel: "alternate", Type: "text/html", Href: link},
			{Rel: "self", Type: "application/atom+xml", Href: self},
		}
		for _, it := range items {
			created := store.TimeOr(it.post.CreateTime)
			f.Entries = append(f.Entries, atomEntry{
				Title:     cdata{xmlText(it.post.Title)},
				Link:      atomLink{Rel: "alternate", Type: "text/html", Href: it.link},
				ID:        "tag:" + s.blogURL + "," + created.Format("2006-01-02") + ":" + it.post.Slug,
				Published: isoLocal(created),
				Updated:   isoLocal(store.TimeOr(it.post.EditTime)),
				Author:    atomAuthor{Name: xmlText(s.view.User.Nickname), URI: s.blogURL},
				Content:   atomHTML{Type: "html", Text: it.body},
			})
		}
		doc = f
	} else {
		ch := rssChannel{Title: xmlText(title), Link: link, Description: xmlText(desc), Generator: generator,
			LastBuildDate: modified.Format(rssDate)}
		for _, it := range items {
			ch.Items = append(ch.Items, rssItem{
				Title:       cdata{xmlText(it.post.Title)},
				Link:        it.link,
				Description: cdata{it.body},
				PubDate:     store.TimeOr(it.post.CreateTime).Format(rssDate),
			})
		}
		doc = rssFeed{Version: "2.0", Channel: ch}
	}
	out, err := marshalXML(doc)
	return out, modified, err
}

func (b *Blog) feedPosts(ctx context.Context, s *site, posts []store.Post) ([]feedPost, error) {
	ids := make([]int32, len(posts))
	for i, p := range posts {
		ids[i] = p.ID
	}
	bodies, err := b.st.Contents(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]feedPost, len(posts))
	for i, p := range posts {
		body := bodies[p.ID]
		if !s.rssFull {
			body = summary(p.Summary.String, body, s.summaryLength)
		}
		out[i] = feedPost{post: p, link: s.absolute(s.link("archives", p.Slug)), body: controlChars.ReplaceAllString(body, "")}
	}
	return out, nil
}

func (b *Blog) sitemapData(ctx context.Context) (*theme.SitemapPage, error) {
	v, err := b.cache.get("sitemap", func() (any, error) { return b.loadSitemap(ctx) })
	if err != nil {
		return nil, err
	}
	return v.(*theme.SitemapPage), nil
}

func (b *Blog) loadSitemap(ctx context.Context) (*theme.SitemapPage, error) {
	s := b.site.Load()
	posts, err := b.st.PostLinks(ctx)
	if err != nil {
		return nil, err
	}
	cats, err := b.st.Categories(ctx)
	if err != nil {
		return nil, err
	}
	tags, err := b.st.Tags(ctx)
	if err != nil {
		return nil, err
	}
	page := &theme.SitemapPage{Site: s.view, Birthday: s.birthday}
	for _, p := range posts {
		page.Posts = append(page.Posts, theme.SitemapEntry{Title: p.Title, URL: s.absolute(s.link("archives", p.Slug)), Date: store.TimeOr(p.CreateTime)})
	}
	for _, c := range categoryTreeOrder(cats) {
		page.Categories = append(page.Categories, theme.SitemapEntry{Title: c.Name, URL: s.absolute(s.link("categories", c.Slug)), Date: store.TimeOr(c.CreateTime)})
	}
	for _, t := range tags {
		page.Tags = append(page.Tags, theme.SitemapEntry{Title: t.Name, URL: s.absolute(s.link("tags", t.Slug)), Date: store.TimeOr(t.CreateTime)})
	}
	return page, nil
}

func (b *Blog) SitemapHTML(ctx context.Context) (*theme.SitemapPage, error) {
	return b.sitemapData(ctx)
}

func (b *Blog) SitemapXML(ctx context.Context) ([]byte, error) {
	page, err := b.sitemapData(ctx)
	if err != nil {
		return nil, err
	}
	set := sitemapURLSet{URLs: []sitemapURL{{Loc: page.URL, LastMod: isoLocal(page.Birthday)}}}
	for _, group := range [][]theme.SitemapEntry{page.Posts, page.Categories, page.Tags} {
		for _, e := range group {
			set.URLs = append(set.URLs, sitemapURL{Loc: xmlText(e.URL), LastMod: isoLocal(e.Date)})
		}
	}
	return marshalXML(set)
}

// Robots mirrors legacy robots.ftl.
func (b *Blog) Robots() string {
	s := b.site.Load()
	if s.view.SpiderDisabled {
		return "User-agent: *\nDisallow: /\n"
	}
	return "User-agent: *\nSitemap: " + s.blogURL + "/sitemap.xml\nSitemap: " + s.blogURL + "/sitemap.html\n"
}

// Favicon returns the configured favicon URL normalized like legacy HaloUtils.normalizeUrl, empty if none.
func (b *Blog) Favicon() string {
	u := strings.TrimSpace(b.site.Load().view.Favicon)
	if u == "" || strings.HasPrefix(u, "/") || strings.Contains(u, "://") {
		return u
	}
	return "http://" + u
}

func marshalXML(v any) ([]byte, error) {
	out, err := xml.MarshalIndent(v, "", "    ")
	if err != nil {
		return nil, err
	}
	return append([]byte(`<?xml version="1.0" encoding="utf-8"?>`+"\n"), out...), nil
}

// categoryTreeOrder lists categories breadth-first from the roots, siblings by priority, like legacy's tree walk.
func categoryTreeOrder(cats []store.Category) []store.Category {
	children := map[int32][]store.Category{}
	known := map[int32]bool{}
	for _, c := range cats {
		known[c.ID] = true
	}
	for _, c := range cats { // already sorted by priority, id
		parent := c.ParentID.Int32
		if !known[parent] {
			parent = 0
		}
		children[parent] = append(children[parent], c)
	}
	out := make([]store.Category, 0, len(cats))
	queue := children[0]
	for len(queue) > 0 && len(out) < len(cats) {
		c := queue[0]
		queue = queue[1:]
		out = append(out, c)
		if c.ID != 0 {
			queue = append(queue, children[c.ID]...)
		}
	}
	return out
}
