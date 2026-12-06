package store

import (
	"context"
	"strings"

	"gorm.io/gorm"
)

// AdminPostQuery selects posts or sheets for the admin list.
type AdminPostQuery struct {
	Type        PostType
	Statuses    []PostStatus // empty = any
	Keyword     string
	CategoryIDs []int32 // category subtree
	Page, Size  int
	Order       []string // whitelisted ORDER BY clauses
}

// SortColumns maps admin "sort=field,dir" fields to columns, per table.
var SortColumns = map[string]map[string]string{
	"posts": {"createTime": "create_time", "updateTime": "update_time", "editTime": "edit_time",
		"topPriority": "top_priority", "visits": "visits", "likes": "likes", "title": "title", "id": "id"},
	"categories":  {"createTime": "create_time", "priority": "priority", "name": "name", "slug": "slug", "id": "id"},
	"tags":        {"createTime": "create_time", "name": "name", "slug": "slug", "id": "id"},
	"attachments": {"createTime": "create_time", "name": "name", "size": "size", "id": "id"},
	"menus":       {"team": "team", "priority": "priority", "name": "name", "id": "id"},
	"links":       {"team": "team", "priority": "priority", "name": "name", "id": "id"},
}

func (s *Store) AdminPosts(ctx context.Context, q AdminPostQuery) ([]Post, int64, error) {
	db := s.db.WithContext(ctx).Model(&Post{}).Where("type = ?", q.Type)
	if len(q.Statuses) > 0 {
		db = db.Where("status IN ?", q.Statuses)
	}
	if k := strings.TrimSpace(q.Keyword); k != "" {
		like := "%" + escapeLike(k) + "%"
		db = db.Where("(title LIKE ? ESCAPE '!' OR id IN (?))", like,
			s.db.Model(&Content{}).Select("post_id").Where("original_content LIKE ? ESCAPE '!'", like))
	}
	if len(q.CategoryIDs) > 0 {
		db = db.Where("id IN (?)", s.db.Model(&PostCategory{}).Select("post_id").Where("category_id IN ?", q.CategoryIDs))
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	for _, o := range q.Order {
		db = db.Order(o)
	}
	var posts []Post
	err := db.Offset(q.Page * q.Size).Limit(q.Size).Find(&posts).Error
	return posts, total, err
}

func (s *Store) PostByID(ctx context.Context, typ PostType, id int32) (*Post, error) {
	var p Post
	if err := s.db.WithContext(ctx).Where("type = ? AND id = ?", typ, id).Take(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) RecentPosts(ctx context.Context, limit int) ([]Post, error) {
	var posts []Post
	err := s.db.WithContext(ctx).Where("type = ?", TypePost).Order("create_time DESC").Limit(limit).Find(&posts).Error
	return posts, err
}

// InProgress reports which posts have an unpublished draft or recycled patch.
func (s *Store) InProgress(ctx context.Context, ids []int32) (map[int32]bool, error) {
	out := map[int32]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []int32
	err := s.db.WithContext(ctx).Model(&ContentPatchLog{}).Distinct("post_id").
		Where("post_id IN ? AND status IN ?", ids, []PostStatus{StatusDraft, StatusRecycle}).Pluck("post_id", &rows).Error
	for _, id := range rows {
		out[id] = true
	}
	return out, err
}

// HeadContent returns the latest (possibly draft) html and markdown of a post via contents.head_patch_log_id.
func (s *Store) HeadContent(ctx context.Context, postID int32) (html, markdown string, err error) {
	return headContent(s.db.WithContext(ctx), postID)
}

func headContent(db *gorm.DB, postID int32) (html, markdown string, err error) {
	var c Content
	if err := db.Where("post_id = ?", postID).Take(&c).Error; err != nil {
		if IsNotFound(err) {
			return "", "", nil
		}
		return "", "", err
	}
	if !c.HeadPatchLogID.Valid {
		return c.Content.String, c.OriginalContent.String, nil
	}
	return patchedContent(db, postID, c.HeadPatchLogID.Int32)
}

func patchedContent(db *gorm.DB, postID, logID int32) (string, string, error) {
	var log ContentPatchLog
	if err := db.Where("id = ?", logID).Take(&log).Error; err != nil {
		return "", "", err
	}
	if log.Version == BaseVersion {
		return log.ContentDiff.String, log.OriginalContentDiff.String, nil
	}
	var base ContentPatchLog
	if err := db.Where("post_id = ? AND version = ?", postID, BaseVersion).Take(&base).Error; err != nil {
		return "", "", err
	}
	html, err := ApplyPatch(log.ContentDiff.String, base.ContentDiff.String)
	if err != nil {
		return "", "", err
	}
	md, err := ApplyPatch(log.OriginalContentDiff.String, base.OriginalContentDiff.String)
	return html, md, err
}

func (s *Store) PostCategoryIDs(ctx context.Context, postIDs []int32) (map[int32][]int32, error) {
	out := map[int32][]int32{}
	if len(postIDs) == 0 {
		return out, nil
	}
	var rows []PostCategory
	err := s.db.WithContext(ctx).Where("post_id IN ?", postIDs).Order("id").Find(&rows).Error
	for _, r := range rows {
		out[r.PostID.Int32] = append(out[r.PostID.Int32], r.CategoryID.Int32)
	}
	return out, err
}

func (s *Store) MetasByPost(ctx context.Context, typ int32, postIDs []int32) (map[int32][]Meta, error) {
	out := map[int32][]Meta{}
	if len(postIDs) == 0 {
		return out, nil
	}
	var rows []Meta
	err := s.db.WithContext(ctx).Where("type = ? AND post_id IN ?", typ, postIDs).Order("id").Find(&rows).Error
	for _, r := range rows {
		out[r.PostID] = append(out[r.PostID], r)
	}
	return out, err
}

// PublishedCounts counts published posts per category (direct links) or per tag.
func (s *Store) PublishedCounts(ctx context.Context, byTag bool) (map[int32][]int32, error) {
	var rows []struct{ TermID, PostID int32 }
	q := s.db.WithContext(ctx)
	if byTag {
		q = q.Table("post_tags pt").Select("pt.tag_id AS term_id, pt.post_id").Joins("JOIN posts p ON p.id = pt.post_id")
	} else {
		q = q.Table("post_categories pt").Select("pt.category_id AS term_id, pt.post_id").Joins("JOIN posts p ON p.id = pt.post_id")
	}
	err := q.Where("p.type = ? AND p.status = ?", TypePost, StatusPublished).Scan(&rows).Error
	out := map[int32][]int32{}
	for _, r := range rows {
		out[r.TermID] = append(out[r.TermID], r.PostID)
	}
	return out, err
}

func (s *Store) Attachments(ctx context.Context, keyword, mediaType string, attachmentType *int32, page, size int, order []string) ([]Attachment, int64, error) {
	db := s.db.WithContext(ctx).Model(&Attachment{})
	if k := strings.TrimSpace(keyword); k != "" {
		db = db.Where("name LIKE ? ESCAPE '!'", "%"+escapeLike(k)+"%")
	}
	if mediaType != "" {
		db = db.Where("media_type = ?", mediaType)
	}
	if attachmentType != nil {
		db = db.Where("type = ?", *attachmentType)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	for _, o := range order {
		db = db.Order(o)
	}
	var rows []Attachment
	err := db.Offset(page * size).Limit(size).Find(&rows).Error
	return rows, total, err
}

func (s *Store) AttachmentByID(ctx context.Context, id int32) (*Attachment, error) {
	var a Attachment
	if err := s.db.WithContext(ctx).Where("id = ?", id).Take(&a).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) Distinct(ctx context.Context, model any, column string) ([]string, error) {
	out := []string{}
	err := s.db.WithContext(ctx).Model(model).Distinct(column).Where(column+" IS NOT NULL").Pluck(column, &out).Error
	return out, err
}

func (s *Store) AttachmentTypes(ctx context.Context) ([]int32, error) {
	var out []int32
	err := s.db.WithContext(ctx).Model(&Attachment{}).Distinct("type").Where("type IS NOT NULL").Pluck("type", &out).Error
	return out, err
}

func (s *Store) AllMenus(ctx context.Context, order []string) ([]Menu, error) {
	var menus []Menu
	db := s.db.WithContext(ctx)
	for _, o := range order {
		db = db.Order(o)
	}
	err := db.Find(&menus).Error
	return menus, err
}

func (s *Store) AllLinks(ctx context.Context, order []string) ([]Link, error) {
	var links []Link
	db := s.db.WithContext(ctx)
	for _, o := range order {
		db = db.Order(o)
	}
	err := db.Find(&links).Error
	return links, err
}

func (s *Store) AllCategories(ctx context.Context, order []string) ([]Category, error) {
	var cs []Category
	db := s.db.WithContext(ctx)
	for _, o := range order {
		db = db.Order(o)
	}
	err := db.Find(&cs).Error
	return cs, err
}

func (s *Store) AllTags(ctx context.Context, order []string) ([]Tag, error) {
	var ts []Tag
	db := s.db.WithContext(ctx)
	for _, o := range order {
		db = db.Order(o)
	}
	err := db.Find(&ts).Error
	return ts, err
}

func (s *Store) TagByID(ctx context.Context, id int32) (*Tag, error) {
	var t Tag
	if err := s.db.WithContext(ctx).Where("id = ?", id).Take(&t).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

// UserByLogin looks up by email when the login contains '@', otherwise by username (legacy AdminServiceImpl).
func (s *Store) UserByLogin(ctx context.Context, login string) (*User, error) {
	var u User
	col := "username"
	if strings.Contains(login, "@") {
		col = "email"
	}
	err := s.db.WithContext(ctx).Where(col+" = ?", login).Order("id").Take(&u).Error
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) UserByID(ctx context.Context, id int32) (*User, error) {
	var u User
	if err := s.db.WithContext(ctx).Where("id = ?", id).Take(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

// Stats holds dashboard counters computed like legacy StatisticServiceImpl.
type Stats struct {
	Posts, Comments, Categories, Tags, Journals, Links, Visits, Likes int64
}

func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	db := s.db.WithContext(ctx)
	steps := []func() error{
		func() error {
			return db.Model(&Post{}).Where("type = ? AND status = ?", TypePost, StatusPublished).Count(&st.Posts).Error
		},
		func() error { return db.Table("comments").Where("status = 0").Count(&st.Comments).Error },
		func() error { return db.Model(&Category{}).Count(&st.Categories).Error },
		func() error { return db.Model(&Tag{}).Count(&st.Tags).Error },
		func() error { return db.Table("journals").Count(&st.Journals).Error },
		func() error { return db.Model(&Link{}).Count(&st.Links).Error },
		func() error {
			return db.Model(&Post{}).Select("COALESCE(SUM(visits),0)").Scan(&st.Visits).Error
		},
		func() error {
			return db.Model(&Post{}).Select("COALESCE(SUM(likes),0)").Scan(&st.Likes).Error
		},
	}
	for _, f := range steps {
		if err := f(); err != nil {
			return st, err
		}
	}
	return st, nil
}

func (s *Store) MenuByID(ctx context.Context, id int32) (*Menu, error) {
	var m Menu
	if err := s.db.WithContext(ctx).Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *Store) LinkByID(ctx context.Context, id int32) (*Link, error) {
	var l Link
	if err := s.db.WithContext(ctx).Where("id = ?", id).Take(&l).Error; err != nil {
		return nil, err
	}
	return &l, nil
}

func (s *Store) LocalKeyExists(ctx context.Context, key string) (bool, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&Attachment{}).Where("file_key = ? AND type = 0", key).Count(&n).Error
	return n > 0, err
}

func (s *Store) CreateAttachment(ctx context.Context, a *Attachment) error {
	a.CreateTime, a.UpdateTime = now(), now()
	return s.db.WithContext(ctx).Create(a).Error
}

func (s *Store) RenameAttachment(ctx context.Context, id int32, name string) error {
	res := s.db.WithContext(ctx).Model(&Attachment{}).Where("id = ?", id).
		Updates(map[string]any{"name": name, "update_time": now()})
	if res.Error == nil && res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return res.Error
}

func (s *Store) DeleteAttachment(ctx context.Context, id int32) error {
	res := s.db.WithContext(ctx).Where("id = ?", id).Delete(&Attachment{})
	if res.Error == nil && res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return res.Error
}
