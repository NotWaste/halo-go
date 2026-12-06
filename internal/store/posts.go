package store

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"
)

// PostFilter selects normal posts (type 0) for list pages.
type PostFilter struct {
	Status     PostStatus
	CategoryID int32
	TagID      int32
	Keyword    string // matched against title and original markdown, like legacy search
}

// Order is a fixed ORDER BY built only from whitelisted columns.
type Order struct{ clauses []string }

// OrderIndex is the home page order: pinned first, then the configured column, then id.
func OrderIndex(col Column) Order {
	return Order{[]string{"top_priority DESC", string(col) + " DESC", "id DESC"}}
}

var (
	OrderNewest       = Order{[]string{"create_time DESC"}}
	OrderPinnedNewest = Order{[]string{"top_priority DESC", "create_time DESC"}}
)

func (s *Store) filtered(ctx context.Context, f PostFilter) *gorm.DB {
	q := s.db.WithContext(ctx).Model(&Post{}).Where("type = ? AND status = ?", TypePost, f.Status)
	if f.CategoryID != 0 {
		q = q.Where("id IN (?)", s.db.Model(&PostCategory{}).Select("post_id").Where("category_id = ?", f.CategoryID))
	}
	if f.TagID != 0 {
		q = q.Where("id IN (?)", s.db.Model(&PostTag{}).Select("post_id").Where("tag_id = ?", f.TagID))
	}
	if f.Keyword != "" {
		like := "%" + escapeLike(f.Keyword) + "%"
		q = q.Where("(title LIKE ? ESCAPE '!' OR id IN (?))", like,
			s.db.Model(&Content{}).Select("post_id").Where("original_content LIKE ? ESCAPE '!'", like))
	}
	return q
}

// PagePosts returns one 0-based page and the total count.
func (s *Store) PagePosts(ctx context.Context, f PostFilter, o Order, page, size int) ([]Post, int64, error) {
	var total int64
	if err := s.filtered(ctx, f).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if total == 0 || int64(page*size) >= total {
		return nil, total, nil
	}
	q := s.filtered(ctx, f)
	for _, c := range o.clauses {
		q = q.Order(c)
	}
	var posts []Post
	err := q.Offset(page * size).Limit(size).Find(&posts).Error
	return posts, total, err
}

// LatestPosts returns up to limit published posts by create_time DESC (0 = no limit).
func (s *Store) LatestPosts(ctx context.Context, categoryID int32, limit int) ([]Post, error) {
	q := s.filtered(ctx, PostFilter{Status: StatusPublished, CategoryID: categoryID}).Order("create_time DESC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var posts []Post
	err := q.Find(&posts).Error
	return posts, err
}

func (s *Store) SheetBySlug(ctx context.Context, slug string) (*Post, error) {
	var p Post
	if err := s.db.WithContext(ctx).Where("type = ? AND slug = ?", TypeSheet, slug).Take(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) CategoryBySlug(ctx context.Context, slug string) (*Category, error) {
	var c Category
	if err := s.db.WithContext(ctx).Where("slug = ?", slug).Take(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *Store) TagBySlug(ctx context.Context, slug string) (*Tag, error) {
	var t Tag
	if err := s.db.WithContext(ctx).Where("slug = ?", slug).Take(&t).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) Categories(ctx context.Context) ([]Category, error) {
	var cs []Category
	err := s.db.WithContext(ctx).Order("priority").Order("id").Find(&cs).Error
	return cs, err
}

func (s *Store) Tags(ctx context.Context) ([]Tag, error) {
	var ts []Tag
	err := s.db.WithContext(ctx).Order("create_time DESC").Order("id DESC").Find(&ts).Error
	return ts, err
}

func (s *Store) Links(ctx context.Context) ([]Link, error) {
	var ls []Link
	err := s.db.WithContext(ctx).Order("id").Find(&ls).Error
	return ls, err
}

func (s *Store) Photos(ctx context.Context) ([]Photo, error) {
	var ps []Photo
	err := s.db.WithContext(ctx).Order("id").Find(&ps).Error
	return ps, err
}

// LastEdit returns the newest edit_time among posts, falling back to now.
func LastEdit(posts []Post) time.Time {
	var t time.Time
	for _, p := range posts {
		if p.EditTime.Valid && p.EditTime.Time.After(t) {
			t = p.EditTime.Time
		}
	}
	if t.IsZero() {
		return time.Now()
	}
	return t
}

var likeEscaper = strings.NewReplacer(`!`, `!!`, `%`, `!%`, `_`, `!_`)

func escapeLike(s string) string { return likeEscaper.Replace(s) }

func (s *Store) CategoryByID(ctx context.Context, id int32) (*Category, error) {
	var c Category
	if err := s.db.WithContext(ctx).Where("id = ?", id).Take(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

// maxSitemapURLs is the sitemap protocol's per-file limit.
const maxSitemapURLs = 50000

// PostLinks returns the minimal fields of published posts for sitemaps, newest first.
func (s *Store) PostLinks(ctx context.Context) ([]Post, error) {
	var posts []Post
	err := s.filtered(ctx, PostFilter{Status: StatusPublished}).
		Select("id", "title", "slug", "create_time").
		Order("create_time DESC").Limit(maxSitemapURLs).Find(&posts).Error
	return posts, err
}
