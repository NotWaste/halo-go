package store

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrExists = errors.New("already exists")

// categorySubtree returns the category and all descendants.
func categorySubtree(tx *gorm.DB, id int32) ([]int32, error) {
	var all []Category
	if err := tx.Select("id", "parent_id").Find(&all).Error; err != nil {
		return nil, err
	}
	children := map[int32][]int32{}
	for _, c := range all {
		children[c.ParentID.Int32] = append(children[c.ParentID.Int32], c.ID)
	}
	out, queue, seen := []int32{}, []int32{id}, map[int32]bool{}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if seen[cur] {
			continue
		}
		seen[cur] = true
		out = append(out, cur)
		queue = append(queue, children[cur]...)
	}
	return out, nil
}

// postsInCategories locks the affected posts so status refreshes act on current rows.
func postsInCategories(tx *gorm.DB, ids []int32) ([]Post, error) {
	var posts []Post
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("type = ? AND id IN (?)", TypePost,
		tx.Model(&PostCategory{}).Select("post_id").Where("category_id IN ?", ids)).Order("id").Find(&posts).Error
	return posts, err
}

// refreshCategoryPosts is legacy PostRefreshStatusListener.categoryUpdatedListener.
func refreshCategoryPosts(tx *gorm.DB, posts []Post, nowPrivate, beforePrivate, deleted bool) error {
	for i := range posts {
		p := &posts[i]
		switch {
		case !deleted && nowPrivate:
			if p.Status == StatusPublished {
				if err := setStatus(tx, p.ID, StatusIntimate); err != nil {
					return err
				}
			}
		case beforePrivate && p.Status == StatusIntimate && strings.TrimSpace(p.Password.String) == "":
			var catIDs []int32
			if err := tx.Model(&PostCategory{}).Where("post_id = ?", p.ID).Pluck("category_id", &catIDs).Error; err != nil {
				return err
			}
			encrypted := false
			for _, id := range catIDs {
				priv, err := categoryPrivate(tx, id)
				if err != nil {
					return err
				}
				if priv {
					encrypted = true
					break
				}
			}
			if !encrypted {
				if err := setStatus(tx, p.ID, StatusPublished); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func setStatus(tx *gorm.DB, postID int32, st PostStatus) error {
	return tx.Model(&Post{}).Where("id = ?", postID).Updates(map[string]any{"status": st, "update_time": time.Now()}).Error
}

var (
	categoryCreateColumns = []string{"name", "slug", "slug_name", "description", "thumbnail", "password", "parent_id", "priority", "create_time", "update_time"}
	// slug_name is a deprecated legacy column; updates leave it untouched like CategoryParam.update.
	categoryUpdateColumns = []string{"name", "slug", "description", "thumbnail", "password", "parent_id", "priority", "update_time"}
)

// SaveCategories creates or updates categories in one transaction, refreshing post statuses on privacy changes.
func (s *Store) SaveCategories(ctx context.Context, cs ...*Category) error {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, c := range cs {
			if err := saveCategory(tx, c); err != nil {
				return err
			}
		}
		return nil
	})
	if isDuplicate(err) {
		return ErrSlugExists
	}
	return err
}

func saveCategory(tx *gorm.DB, c *Category) error {
	var n int64
	if c.ID == 0 {
		if err := tx.Model(&Category{}).Where("name = ?", c.Name).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return ErrExists
		}
	}
	q := tx.Model(&Category{}).Where("slug = ?", c.Slug)
	if c.ID != 0 {
		q = q.Where("id <> ?", c.ID)
	}
	if err := q.Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return ErrSlugExists
	}
	if parent := c.ParentID.Int32; parent != 0 {
		if err := tx.Model(&Category{}).Where("id = ?", parent).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return gorm.ErrRecordNotFound
		}
		if c.ID != 0 {
			sub, err := categorySubtree(tx, c.ID)
			if err != nil {
				return err
			}
			if slices.Contains(sub, parent) {
				return ErrCategoryCycle
			}
		}
	}
	c.UpdateTime = now()
	if c.ID == 0 {
		c.CreateTime = c.UpdateTime
		return tx.Select(categoryCreateColumns).Create(c).Error
	}
	beforePrivate, err := categoryPrivate(tx, c.ID)
	if err != nil {
		return err
	}
	if err := tx.Model(c).Select(categoryUpdateColumns).Updates(c).Error; err != nil {
		return err
	}
	nowPrivate, err := categoryPrivate(tx, c.ID)
	if err != nil {
		return err
	}
	if !nowPrivate && !beforePrivate {
		return nil
	}
	ids, err := categorySubtree(tx, c.ID)
	if err != nil {
		return err
	}
	posts, err := postsInCategories(tx, ids)
	if err != nil {
		return err
	}
	return refreshCategoryPosts(tx, posts, nowPrivate, beforePrivate, false)
}

var ErrCategoryCycle = errors.New("category parent would create a cycle")

// DeleteCategory moves children to the root, removes links, deletes the row and refreshes post statuses.
func (s *Store) DeleteCategory(ctx context.Context, id int32) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		beforePrivate, err := categoryPrivate(tx, id)
		if err != nil {
			return err
		}
		ids, err := categorySubtree(tx, id)
		if err != nil {
			return err
		}
		posts, err := postsInCategories(tx, ids)
		if err != nil {
			return err
		}
		if err := tx.Model(&Category{}).Where("parent_id = ?", id).
			Updates(map[string]any{"parent_id": 0, "update_time": time.Now()}).Error; err != nil {
			return err
		}
		res := tx.Where("id = ?", id).Delete(&Category{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		if err := tx.Where("category_id = ?", id).Delete(&PostCategory{}).Error; err != nil {
			return err
		}
		if !beforePrivate {
			return nil
		}
		return refreshCategoryPosts(tx, posts, false, true, true)
	})
}

var tagColumns = []string{"name", "slug", "slug_name", "color", "thumbnail", "create_time", "update_time"}

// SaveTag creates or updates a tag. slug_name is NOT NULL in the live schema, so it mirrors slug.
func (s *Store) SaveTag(ctx context.Context, t *Tag) error {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var n int64
		if t.ID == 0 {
			if err := tx.Model(&Tag{}).Where("name = ? OR slug = ?", t.Name, t.Slug).Count(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				return ErrExists
			}
		} else if err := tx.Model(&Tag{}).Where("slug = ? AND id <> ?", t.Slug, t.ID).Count(&n).Error; err != nil {
			return err
		} else if n > 0 {
			return ErrSlugExists
		}
		t.SlugName = t.Slug
		t.UpdateTime = now()
		if t.ID == 0 {
			t.CreateTime = t.UpdateTime
			return tx.Select(tagColumns).Create(t).Error
		}
		return tx.Model(t).Select(tagColumns).Updates(t).Error
	})
	if isDuplicate(err) {
		return ErrSlugExists
	}
	return err
}

func (s *Store) DeleteTag(ctx context.Context, id int32) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tag_id = ?", id).Delete(&PostTag{}).Error; err != nil {
			return err
		}
		res := tx.Where("id = ?", id).Delete(&Tag{})
		if res.Error == nil && res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return res.Error
	})
}

var menuColumns = []string{"name", "url", "target", "icon", "team", "parent_id", "priority", "create_time", "update_time"}

// SaveMenus creates or updates menus in one transaction.
func (s *Store) SaveMenus(ctx context.Context, ms ...*Menu) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, m := range ms {
			m.UpdateTime = now()
			var err error
			if m.ID == 0 {
				m.CreateTime = m.UpdateTime
				err = tx.Select(menuColumns).Create(m).Error
			} else {
				err = tx.Model(m).Select(menuColumns).Updates(m).Error
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteMenu re-parents direct children to the root, as legacy MenuServiceImpl.removeById does.
func (s *Store) DeleteMenu(ctx context.Context, id int32, reparent bool) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if reparent {
			if err := tx.Model(&Menu{}).Where("parent_id = ?", id).
				Updates(map[string]any{"parent_id": 0, "update_time": time.Now()}).Error; err != nil {
				return err
			}
		}
		res := tx.Where("id = ?", id).Delete(&Menu{})
		if res.Error == nil && res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return res.Error
	})
}

var linkColumns = []string{"name", "url", "logo", "description", "team", "priority", "create_time", "update_time"}

// SaveLinks creates or updates links in one transaction, rejecting duplicate names or URLs.
func (s *Store) SaveLinks(ctx context.Context, ls ...*Link) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, l := range ls {
			if err := saveLink(tx, l); err != nil {
				return err
			}
		}
		return nil
	})
}

func saveLink(tx *gorm.DB, l *Link) error {
	{
		for _, col := range []struct{ name, val string }{{"name", l.Name}, {"url", l.URL}} {
			var n int64
			q := tx.Model(&Link{}).Where(col.name+" = ?", col.val)
			if l.ID != 0 {
				q = q.Where("id <> ?", l.ID)
			}
			if err := q.Count(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				return &DuplicateError{Value: col.val}
			}
		}
		l.UpdateTime = now()
		if l.ID == 0 {
			l.CreateTime = l.UpdateTime
			return tx.Select(linkColumns).Create(l).Error
		}
		return tx.Model(l).Select(linkColumns).Updates(l).Error
	}
}

// DuplicateError reports which unique value collided.
type DuplicateError struct{ Value string }

func (e *DuplicateError) Error() string { return e.Value + " already exists" }

func (s *Store) DeleteLink(ctx context.Context, id int32) error {
	res := s.db.WithContext(ctx).Where("id = ?", id).Delete(&Link{})
	if res.Error == nil && res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return res.Error
}

// SaveOptions upserts the given options, writing only new or changed values (legacy OptionServiceImpl.save).
func (s *Store) SaveOptions(ctx context.Context, values map[string]string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, k := range slices.Sorted(maps.Keys(values)) {
			v := values[k]
			var o Option
			err := tx.Where("option_key = ?", k).Take(&o).Error
			switch {
			case IsNotFound(err):
				o = Option{Key: k, Value: v, Type: sql.NullInt32{Int32: 0, Valid: true}, CreateTime: now(), UpdateTime: now()}
				if err := tx.Create(&o).Error; err != nil {
					return err
				}
			case err != nil:
				return err
			case o.Value != v:
				if err := tx.Model(&o).Updates(map[string]any{"option_value": v, "update_time": time.Now()}).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// SaveThemeSettings upserts settings; blank values delete the setting (legacy ThemeSettingServiceImpl.save).
func (s *Store) SaveThemeSettings(ctx context.Context, themeID string, values map[string]string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, k := range slices.Sorted(maps.Keys(values)) {
			v := values[k]
			if strings.TrimSpace(v) == "" {
				if err := tx.Where("theme_id = ? AND setting_key = ?", themeID, k).Delete(&ThemeSetting{}).Error; err != nil {
					return err
				}
				continue
			}
			var ts ThemeSetting
			err := tx.Where("theme_id = ? AND setting_key = ?", themeID, k).Take(&ts).Error
			switch {
			case IsNotFound(err):
				ts = ThemeSetting{ThemeID: themeID, Key: k, Value: v, CreateTime: now(), UpdateTime: now()}
				if err := tx.Create(&ts).Error; err != nil {
					return err
				}
			case err != nil:
				return err
			case ts.Value != v:
				if err := tx.Model(&ts).Updates(map[string]any{"setting_value": v, "update_time": time.Now()}).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (s *Store) UpdateProfile(ctx context.Context, u *User) error {
	u.UpdateTime = now()
	return s.db.WithContext(ctx).Model(u).
		Select("username", "nickname", "email", "avatar", "description", "update_time").Updates(u).Error
}

// SetPassword stores a bcrypt hash and clears MFA, as legacy UserServiceImpl.setPassword does.
func (s *Store) SetPassword(ctx context.Context, userID int32, hash string) error {
	return s.db.WithContext(ctx).Model(&User{}).Where("id = ?", userID).Updates(map[string]any{
		"password": hash, "mfa_type": 0, "mfa_key": nil, "update_time": time.Now(),
	}).Error
}
