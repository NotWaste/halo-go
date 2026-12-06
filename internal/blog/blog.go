package blog

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/NotWaste/halo-go/internal/store"
	"github.com/NotWaste/halo-go/internal/theme"
)

// Blog assembles front-end pages from the store and a periodically refreshed site snapshot.
type Blog struct {
	st       *store.Store
	site     atomic.Pointer[site]
	cache    ttlCache
	previews previews
	visits   visits
}

// ErrForbidden is returned for invalid or expired preview tokens.
var ErrForbidden = errors.New("forbidden")

var errTooManyPreviews = errors.New("too many preview tokens")

func New(ctx context.Context, st *store.Store) (*Blog, error) {
	b := &Blog{st: st, cache: ttlCache{ttl: time.Minute}}
	s, err := loadSite(ctx, st)
	if err != nil {
		return nil, err
	}
	b.site.Store(s)
	return b, nil
}

// Refresh reloads the site snapshot every interval until ctx ends, keeping the last good one on failure.
func (b *Blog) Refresh(ctx context.Context, every time.Duration, log *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			s, err := loadSite(rctx, b.st)
			cancel()
			if err != nil {
				if ctx.Err() == nil {
					log.Warn("site refresh failed", "err", err)
				}
				continue
			}
			b.site.Store(s)
		}
	}
}

func (b *Blog) Site() *theme.Site { return b.site.Load().view }

// Ping checks database connectivity.
func (b *Blog) Ping(ctx context.Context) error { return b.st.Ping(ctx) }

// Section renders a single-segment page such as /archives or /links.
func (b *Blog) Section(ctx context.Context, prefix, rawPage string) (any, string, error) {
	s := b.site.Load()
	prefix = s.trimSuffix(prefix)
	switch prefix {
	case s.prefixes["archives"]:
		p, err := b.archives(ctx, s, rawPage)
		return p, "archives", err
	case s.prefixes["links"]:
		if rawPage != "" {
			return nil, "", ErrNotFound
		}
		p, err := b.links(ctx, s)
		return p, "links", err
	case s.prefixes["photos"]:
		if _, err := parsePage(s.trimSuffix(rawPage)); err != nil {
			return nil, "", err
		}
		p, err := b.photos(ctx, s)
		return p, "photos", err
	}
	return nil, "", ErrNotFound
}

// Content resolves /{prefix}/{slug}[/page/{n}] to a page and its template.
func (b *Blog) Content(ctx context.Context, prefix, slug, rawPage, token string, auth Authorizer) (any, string, error) {
	s := b.site.Load()
	if rawPage == "" {
		slug = s.trimSuffix(slug)
	}
	if slug == "" {
		return nil, "", ErrNotFound
	}
	switch prefix {
	case s.prefixes["archives"]:
		if rawPage != "" {
			return nil, "", ErrNotFound
		}
		if token != "" {
			return b.preview(ctx, s, store.TypePost, slug, token)
		}
		return b.post(ctx, s, slug, auth)
	case s.prefixes["categories"]:
		return b.category(ctx, s, slug, rawPage, auth)
	case s.prefixes["tags"]:
		p, err := b.tag(ctx, s, slug, rawPage)
		return p, "list", err
	case s.prefixes["sheet"]:
		if rawPage != "" {
			return nil, "", ErrNotFound
		}
		if token != "" {
			return b.preview(ctx, s, store.TypeSheet, slug, token)
		}
		p, err := b.sheet(ctx, s, slug)
		return p, "sheet", err
	}
	return nil, "", ErrNotFound
}

// post returns either a post page or, for password-protected posts, a password page.
func (b *Blog) post(ctx context.Context, s *site, slug string, auth Authorizer) (any, string, error) {
	p, err := b.st.PostBySlug(ctx, slug)
	if store.IsNotFound(err) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	switch p.Status {
	case store.StatusPublished:
	case store.StatusIntimate:
		ok, err := b.postAllowed(ctx, p, auth)
		if err != nil {
			return nil, "", err
		}
		if !ok {
			return &theme.PasswordPage{Site: s.view, EncryptType: "post", Slug: p.Slug}, "password", nil
		}
	default:
		return nil, "", ErrNotFound
	}

	bodies, err := b.st.Contents(ctx, []int32{p.ID})
	if err != nil {
		return nil, "", err
	}
	tagMap, err := b.st.TagsByPost(ctx, []int32{p.ID})
	if err != nil {
		return nil, "", err
	}
	b.visit(ctx, p.ID)
	prev, next, err := b.st.AdjacentPosts(ctx, p, s.sortCol)
	if err != nil {
		return nil, "", err
	}

	body := bodies[p.ID]
	tags := tagMap[p.ID]
	keywords := p.MetaKeywords.String
	if keywords == "" {
		names := make([]string, len(tags))
		for i, t := range tags {
			names[i] = t.Name
		}
		keywords = strings.Join(names, ",")
	}
	description := p.MetaDescription.String
	if description == "" {
		description = plain(excerpt(body, s.summaryLength))
	}

	page := &theme.Page{
		Site:            s.view,
		Title:           p.Title + " - " + s.view.Title,
		MetaKeywords:    keywords,
		MetaDescription: description,
		IsPost:          true,
		Post: &theme.Post{
			Title:      p.Title,
			FullPath:   s.link("archives", p.Slug),
			ShareURL:   s.absolute(s.link("archives", p.Slug)),
			CreateTime: store.TimeOr(p.CreateTime),
			Content:    trustedHTML(body),
			Tags:       s.terms(tags),
		},
		PrevPost: s.adjacent(prev),
		NextPost: s.adjacent(next),
	}
	return page, "post", nil
}

func (s *site) terms(tags []store.Tag) []theme.Term {
	out := make([]theme.Term, len(tags))
	for i, t := range tags {
		out[i] = theme.Term{Name: t.Name, FullPath: s.link("tags", t.Slug)}
	}
	return out
}

func (s *site) adjacent(p *store.Post) *theme.Post {
	if p == nil {
		return nil
	}
	return &theme.Post{Title: p.Title, FullPath: s.link("archives", p.Slug)}
}

// preview renders the latest draft of a post or sheet for a valid admin preview token, whatever its status.
func (b *Blog) preview(ctx context.Context, s *site, typ store.PostType, slug, token string) (any, string, error) {
	if !b.previewExists(token) {
		return nil, "", ErrForbidden
	}
	var p *store.Post
	var err error
	if typ == store.TypeSheet {
		p, err = b.st.SheetBySlug(ctx, slug)
	} else {
		p, err = b.st.PostBySlug(ctx, slug)
	}
	if store.IsNotFound(err) {
		return nil, "", ErrForbidden
	}
	if err != nil {
		return nil, "", err
	}
	if !b.previewAllowed(token, p.ID) {
		return nil, "", ErrForbidden
	}
	html, _, err := b.st.HeadContent(ctx, p.ID)
	if err != nil {
		return nil, "", err
	}
	kind, tpl := "archives", "post"
	if typ == store.TypeSheet {
		kind, tpl = "sheet", "sheet"
	}
	page := s.basePage(p.Title + " - " + s.view.Title)
	page.IsPost = true
	page.MetaDescription = plain(excerpt(html, s.summaryLength))
	page.Post = &theme.Post{Title: p.Title, FullPath: s.link(kind, p.Slug), ShareURL: s.absolute(s.link(kind, p.Slug)), CreateTime: store.TimeOr(p.CreateTime),
		Content: trustedHTML(html)}
	return page, tpl, nil
}
