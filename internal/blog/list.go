package blog

import (
	"context"
	"net/url"
	"strings"

	"github.com/NotWaste/halo-go/internal/store"
	"github.com/NotWaste/halo-go/internal/theme"
)

const maxKeyword = 100

// listing describes one paginated post list.
type listing struct {
	filter store.PostFilter
	order  store.Order
	size   int
	pages  func(int) string
}

// list loads a page of posts with summaries and tags, filling page.Posts and pagination links.
func (b *Blog) list(ctx context.Context, s *site, l listing, rawPage string, page *theme.Page) error {
	index, err := parsePage(s.trimSuffix(rawPage))
	if err != nil {
		return err
	}
	posts, total, err := b.st.PagePosts(ctx, l.filter, l.order, index, l.size)
	if err != nil {
		return err
	}
	pg, err := newPager(index, l.size, total, l.pages)
	if err != nil {
		return err
	}
	page.PrevPage, page.NextPage = pg.Prev, pg.Next
	page.Posts, err = b.entries(ctx, s, posts)
	return err
}

// entries converts posts to list entries, batch-loading tags and bodies needed for summaries.
func (b *Blog) entries(ctx context.Context, s *site, posts []store.Post) ([]theme.Post, error) {
	if len(posts) == 0 {
		return nil, nil
	}
	ids := make([]int32, len(posts))
	var needBody []int32
	for i, p := range posts {
		ids[i] = p.ID
		if strings.TrimSpace(p.Summary.String) == "" {
			needBody = append(needBody, p.ID)
		}
	}
	tags, err := b.st.TagsByPost(ctx, ids)
	if err != nil {
		return nil, err
	}
	bodies, err := b.st.Contents(ctx, needBody)
	if err != nil {
		return nil, err
	}
	out := make([]theme.Post, len(posts))
	for i, p := range posts {
		out[i] = theme.Post{
			Title:      p.Title,
			FullPath:   s.link("archives", p.Slug),
			CreateTime: store.TimeOr(p.CreateTime),
			Summary:    plain(summary(p.Summary.String, bodies[p.ID], s.summaryLength)),
			Tags:       s.terms(tags[p.ID]),
		}
	}
	return out, nil
}

func (s *site) basePage(title string) *theme.Page {
	return &theme.Page{
		Site:            s.view,
		Title:           title,
		MetaKeywords:    s.view.SEOKeywords,
		MetaDescription: s.view.SEODescription,
	}
}

func (b *Blog) Index(ctx context.Context, rawPage string) (*theme.Page, error) {
	s := b.site.Load()
	page := s.basePage(s.view.Title)
	err := b.list(ctx, s, listing{
		filter: store.PostFilter{Status: store.StatusPublished},
		order:  store.OrderIndex(s.sortCol),
		size:   s.pageSize,
		pages:  s.pager("", ""),
	}, rawPage, page)
	return page, err
}

func (b *Blog) archives(ctx context.Context, s *site, rawPage string) (*theme.Page, error) {
	page := s.basePage("归档 - " + s.view.Title)
	index, err := parsePage(s.trimSuffix(rawPage))
	if err != nil {
		return nil, err
	}
	f := store.PostFilter{Status: store.StatusPublished}
	posts, total, err := b.st.PagePosts(ctx, f, store.OrderNewest, index, s.archivesPageSize)
	if err != nil {
		return nil, err
	}
	pg, err := newPager(index, s.archivesPageSize, total, s.pager("/"+s.prefixes["archives"], ""))
	if err != nil {
		return nil, err
	}
	page.PrevPage, page.NextPage = pg.Prev, pg.Next
	for _, p := range posts { // already create_time DESC, so years come out descending
		t := store.TimeOr(p.CreateTime)
		if n := len(page.Archives); n == 0 || page.Archives[n-1].Year != t.Year() {
			page.Archives = append(page.Archives, theme.ArchiveYear{Year: t.Year()})
		}
		y := &page.Archives[len(page.Archives)-1]
		y.Posts = append(y.Posts, theme.Post{Title: p.Title, FullPath: s.link("archives", p.Slug), CreateTime: t})
	}
	return page, nil
}

func (b *Blog) category(ctx context.Context, s *site, slug, rawPage string, auth Authorizer) (any, string, error) {
	c, err := b.st.CategoryBySlug(ctx, slug)
	if store.IsNotFound(err) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	status := store.StatusPublished
	if secret, err := b.categorySecret(ctx, c); err != nil {
		return nil, "", err
	} else if secret != "" {
		if !auth.Allowed(ResourceCategory, c.ID, secret) {
			return &theme.PasswordPage{Site: s.view, EncryptType: "category", Slug: c.Slug}, "password", nil
		}
		status = store.StatusIntimate
	}
	page := s.basePage("分类：" + c.Name + " - " + s.view.Title)
	if d := c.Description.String; d != "" {
		page.MetaDescription = d
	}
	err = b.list(ctx, s, listing{
		filter: store.PostFilter{Status: status, CategoryID: c.ID},
		order:  store.OrderPinnedNewest,
		size:   s.archivesPageSize,
		pages:  s.pager("/"+s.prefixes["categories"]+"/"+c.Slug, ""),
	}, rawPage, page)
	return page, "list", err
}

func (b *Blog) tag(ctx context.Context, s *site, slug, rawPage string) (*theme.Page, error) {
	t, err := b.st.TagBySlug(ctx, slug)
	if store.IsNotFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	page := s.basePage("标签：" + t.Name + " - " + s.view.Title)
	err = b.list(ctx, s, listing{
		filter: store.PostFilter{Status: store.StatusPublished, TagID: t.ID},
		order:  store.OrderNewest,
		size:   s.archivesPageSize,
		pages:  s.pager("/"+s.prefixes["tags"]+"/"+t.Slug, ""),
	}, rawPage, page)
	return page, err
}

// Search matches title or markdown source; legacy strips surrounding whitespace.
func (b *Blog) Search(ctx context.Context, keyword, rawPage string) (*theme.Page, error) {
	s := b.site.Load()
	keyword = strings.TrimSpace(keyword)
	if r := []rune(keyword); len(r) > maxKeyword {
		keyword = string(r[:maxKeyword])
	}
	page := s.basePage("搜索结果：" + keyword + " - " + s.view.Title)
	page.IsSearch = true
	err := b.list(ctx, s, listing{
		filter: store.PostFilter{Status: store.StatusPublished, Keyword: keyword},
		order:  store.OrderNewest,
		size:   s.pageSize,
		pages:  s.pager("/search", "?keyword="+url.QueryEscape(keyword)),
	}, rawPage, page)
	return page, err
}

func (b *Blog) sheet(ctx context.Context, s *site, slug string) (*theme.Page, error) {
	p, err := b.st.SheetBySlug(ctx, slug)
	if store.IsNotFound(err) || err == nil && p.Status != store.StatusPublished {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	b.visit(ctx, p.ID)
	bodies, err := b.st.Contents(ctx, []int32{p.ID})
	if err != nil {
		return nil, err
	}
	body := bodies[p.ID]
	page := s.basePage(p.Title + " - " + s.view.Title)
	page.IsPost = true
	if k := p.MetaKeywords.String; k != "" {
		page.MetaKeywords = k
	}
	page.MetaDescription = p.MetaDescription.String
	if page.MetaDescription == "" {
		page.MetaDescription = plain(excerpt(body, s.summaryLength))
	}
	page.Post = &theme.Post{
		Title:      p.Title,
		FullPath:   s.link("sheet", p.Slug),
		ShareURL:   s.absolute(s.link("sheet", p.Slug)),
		CreateTime: store.TimeOr(p.CreateTime),
		Content:    trustedHTML(body),
	}
	return page, nil
}

func (b *Blog) links(ctx context.Context, s *site) (*theme.Page, error) {
	links, err := b.st.Links(ctx)
	if err != nil {
		return nil, err
	}
	page := s.basePage("友情链接 - " + s.view.Title)
	for _, l := range links {
		page.Links = append(page.Links, theme.Link{Name: l.Name, URL: l.URL, Description: l.Description.String})
	}
	return page, nil
}

func (b *Blog) photos(ctx context.Context, s *site) (*theme.PhotosPage, error) {
	photos, err := b.st.Photos(ctx)
	if err != nil {
		return nil, err
	}
	page := &theme.PhotosPage{Site: s.view}
	for _, p := range photos {
		ph := theme.Photo{Name: p.Name, URL: p.URL, Thumbnail: p.Thumbnail.String, Description: p.Description.String}
		if p.TakeTime.Valid {
			ph.TakeTime = p.TakeTime.Time.Format("2006-01-02 15:04:05")
		}
		page.Photos = append(page.Photos, ph)
	}
	return page, nil
}
