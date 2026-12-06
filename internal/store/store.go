package store

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

// Store is the read access the blog front-end needs.
type Store struct{ db *gorm.DB }

func New(db *gorm.DB) *Store { return &Store{db: db} }

func (s *Store) Ping(ctx context.Context) error {
	sqlDB, err := s.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.PingContext(ctx)
}

func IsNotFound(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }

// Column is a whitelisted sortable posts column; only SortColumn produces one.
type Column string

var sortColumns = map[string]Column{
	"createTime": "create_time",
	"editTime":   "edit_time",
	"visits":     "visits",
	"updateTime": "update_time",
}

// SortColumn maps the legacy post_index_sort option to a column, defaulting to create_time.
func SortColumn(option string) Column {
	if c, ok := sortColumns[option]; ok {
		return c
	}
	return "create_time"
}

func (s *Store) published(ctx context.Context) *gorm.DB {
	return s.db.WithContext(ctx).Model(&Post{}).Where("type = ? AND status = ?", TypePost, StatusPublished)
}

func (s *Store) CountPublished(ctx context.Context) (int64, error) {
	var n int64
	err := s.published(ctx).Count(&n).Error
	return n, err
}

func (s *Store) PostBySlug(ctx context.Context, slug string) (*Post, error) {
	var p Post
	err := s.db.WithContext(ctx).Where("type = ? AND slug = ?", TypePost, slug).Take(&p).Error
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// AdjacentPosts returns the nearest newer (prev) and older (next) published posts by sortCol,
// using strict comparison as legacy does.
func (s *Store) AdjacentPosts(ctx context.Context, cur *Post, sortCol Column) (prev, next *Post, err error) {
	col := string(sortCol)
	val := s.db.WithContext(ctx).Model(&Post{}).Select(col).Where("id = ?", cur.ID)
	find := func(op, dir string) (*Post, error) {
		var p Post
		err := s.published(ctx).Select("id", "title", "slug").
			Where(col+" "+op+" (?)", val).Order(col + " " + dir).Limit(1).Take(&p).Error
		if IsNotFound(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return &p, nil
	}
	if prev, err = find(">", "ASC"); err != nil {
		return nil, nil, err
	}
	next, err = find("<", "DESC")
	return prev, next, err
}

func (s *Store) Contents(ctx context.Context, postIDs []int32) (map[int32]string, error) {
	out := make(map[int32]string, len(postIDs))
	if len(postIDs) == 0 {
		return out, nil
	}
	var rows []Content
	if err := s.db.WithContext(ctx).Select("post_id", "content").Where("post_id IN ?", postIDs).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.PostID] = r.Content.String
	}
	return out, nil
}

// TagsByPost returns tags per post, ordered by tag id as legacy's findAllById does.
func (s *Store) TagsByPost(ctx context.Context, postIDs []int32) (map[int32][]Tag, error) {
	out := make(map[int32][]Tag, len(postIDs))
	if len(postIDs) == 0 {
		return out, nil
	}
	var links []PostTag
	if err := s.db.WithContext(ctx).Select("post_id", "tag_id").Where("post_id IN ?", postIDs).Find(&links).Error; err != nil {
		return nil, err
	}
	if len(links) == 0 {
		return out, nil
	}
	seen := make(map[int32]bool, len(links))
	ids := make([]int32, 0, len(links))
	for _, l := range links {
		if !seen[l.TagID] {
			seen[l.TagID] = true
			ids = append(ids, l.TagID)
		}
	}
	var tags []Tag
	if err := s.db.WithContext(ctx).Where("id IN ?", ids).Order("id").Find(&tags).Error; err != nil {
		return nil, err
	}
	byPost := make(map[int32]map[int32]bool, len(postIDs))
	for _, l := range links {
		if byPost[l.PostID] == nil {
			byPost[l.PostID] = map[int32]bool{}
		}
		byPost[l.PostID][l.TagID] = true
	}
	for _, t := range tags {
		for pid, set := range byPost {
			if set[t.ID] {
				out[pid] = append(out[pid], t)
			}
		}
	}
	return out, nil
}

func (s *Store) CategoriesByPost(ctx context.Context, postID int32) ([]Category, error) {
	var cats []Category
	err := s.db.WithContext(ctx).
		Where("id IN (?)", s.db.Model(&PostCategory{}).Select("category_id").Where("post_id = ?", postID)).
		Order("id").Find(&cats).Error
	return cats, err
}

func (s *Store) Options(ctx context.Context) (map[string]string, error) {
	var rows []Option
	if err := s.db.WithContext(ctx).Select("option_key", "option_value").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.Key] = r.Value
	}
	return out, nil
}

func (s *Store) ThemeSettings(ctx context.Context, themeID string) (map[string]string, error) {
	var rows []ThemeSetting
	if err := s.db.WithContext(ctx).Where("theme_id = ?", themeID).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.Key] = r.Value
	}
	return out, nil
}

// Menus returns the default team's menus ordered by priority ascending.
func (s *Store) Menus(ctx context.Context) ([]Menu, error) {
	var menus []Menu
	err := s.db.WithContext(ctx).Where("COALESCE(team, '') = ''").Order("priority").Order("id").Find(&menus).Error
	return menus, err
}

// Owner returns the blog owner's public profile.
func (s *Store) Owner(ctx context.Context) (*User, error) {
	var u User
	err := s.db.WithContext(ctx).Select("id", "username", "nickname", "avatar", "description", "email").Order("id").Take(&u).Error
	if err != nil {
		return nil, err
	}
	return &u, nil
}
