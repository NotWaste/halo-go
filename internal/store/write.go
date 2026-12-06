package store

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrSlugExists = errors.New("slug already exists")

// PostWrite is a full post/sheet save, mirroring legacy BasePostServiceImpl.createOrUpdateBy
// plus PostServiceImpl relation and meta replacement.
type PostWrite struct {
	Type PostType
	ID   int32 // 0 creates from New
	New  *Post
	// Merge applies the request onto the locked current row; it returns the draft html and markdown.
	Merge       func(p *Post, headMarkdown string) (html, markdown string, err error)
	TagIDs      []int32
	CategoryIDs []int32
	Metas       []Meta
	Relations   bool // replace tags/categories (posts only)
}

func now() sql.NullTime { return sql.NullTime{Time: time.Now(), Valid: true} }

// postColumns are written explicitly so zero values are persisted (GORM skips them otherwise).
var postColumns = []string{"type", "status", "title", "slug", "summary", "thumbnail", "password", "template",
	"meta_keywords", "meta_description", "disallow_comment", "editor_type", "top_priority", "likes", "visits",
	"word_count", "version", "url", "create_time", "update_time", "edit_time", "original_content", "format_content"}

// lockPost loads a post row FOR UPDATE so concurrent saves of the same post serialize.
func lockPost(tx *gorm.DB, typ PostType, id int32) (*Post, error) {
	var p Post
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND type = ?", id, typ).Take(&p).Error
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// lockOrder dedupes and sorts ids so concurrent batches lock rows in the same order (no deadlocks).
func lockOrder(ids []int32) []int32 {
	out := slices.Clone(ids)
	slices.Sort(out)
	return slices.Compact(out)
}

func isDuplicate(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}

// SavePost creates or updates a post with its content patch, publishing when status is PUBLISHED or INTIMATE.
func (s *Store) SavePost(ctx context.Context, w PostWrite) (*Post, error) {
	var saved *Post
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, headMD := w.New, ""
		if w.ID != 0 {
			var err error
			if p, err = lockPost(tx, w.Type, w.ID); err != nil {
				return err
			}
			if _, headMD, err = headContent(tx, w.ID); err != nil {
				return err
			}
		}
		html, md, err := w.Merge(p, headMD)
		if err != nil {
			return err
		}
		var n int64
		q := tx.Model(&Post{}).Where("slug = ?", p.Slug)
		if p.ID != 0 {
			q = q.Where("id <> ?", p.ID)
		}
		if err := q.Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return ErrSlugExists
		}
		p.UpdateTime = now()
		if p.ID == 0 {
			if !p.CreateTime.Valid {
				p.CreateTime = p.UpdateTime
			}
			if err := tx.Select(postColumns).Create(p).Error; err != nil {
				return err
			}
			if err := saveDraft(tx, p.ID, html, md); err != nil {
				return err
			}
		} else {
			if err := saveDraft(tx, p.ID, html, md); err != nil {
				return err
			}
			if err := tx.Model(p).Select(postColumns).Updates(p).Error; err != nil {
				return err
			}
		}
		if p.Status == StatusPublished || p.Status == StatusIntimate {
			if err := publishContent(tx, p.ID); err != nil {
				return err
			}
		}
		if w.Relations {
			if err := replaceRelations(tx, p.ID, w.TagIDs, w.CategoryIDs); err != nil {
				return err
			}
		}
		metaType := int32(0)
		if p.Type == TypeSheet {
			metaType = 1
		}
		if err := replaceMetas(tx, p.ID, metaType, w.Metas); err != nil {
			return err
		}
		saved = p
		if p.Type == TypePost {
			return refreshStatus(tx, p)
		}
		return nil
	})
	if isDuplicate(err) {
		err = ErrSlugExists
	}
	return saved, err
}

// SaveDraft stores new draft content without touching relations or word count (legacy draft endpoint).
// For posts, edit_time is refreshed when the markdown changed.
func (s *Store) SaveDraft(ctx context.Context, typ PostType, postID int32, html, markdown string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := lockPost(tx, typ, postID); err != nil {
			return err
		}
		if typ == TypePost {
			_, old, err := headContent(tx, postID)
			if err != nil {
				return err
			}
			if old != markdown {
				if err := tx.Model(&Post{}).Where("id = ?", postID).
					Updates(map[string]any{"edit_time": time.Now(), "update_time": time.Now()}).Error; err != nil {
					return err
				}
			}
		}
		return saveDraft(tx, postID, html, markdown)
	})
}

// UpdateStatuses changes posts.status for all ids in one transaction; for posts, PUBLISHED also
// publishes the pending draft and the visibility rule is re-applied (sheets only change the column, like legacy).
func (s *Store) UpdateStatuses(ctx context.Context, typ PostType, ids []int32, status PostStatus) ([]Post, error) {
	ids = lockOrder(ids)
	out := make([]Post, 0, len(ids))
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, id := range ids {
			p, err := lockPost(tx, typ, id)
			if err != nil {
				return err
			}
			if err := setStatus(tx, id, status); err != nil {
				return err
			}
			p.Status = status
			if typ == TypePost {
				if status == StatusPublished {
					if err := publishContent(tx, id); err != nil {
						return err
					}
				}
				if err := refreshStatus(tx, p); err != nil {
					return err
				}
			}
			out = append(out, *p)
		}
		return nil
	})
	return out, err
}

// refreshStatus is legacy PostRefreshStatusListener.postUpdatedListener: a visible post becomes
// INTIMATE when it has a password or a protected category, otherwise PUBLISHED.
func refreshStatus(tx *gorm.DB, p *Post) error {
	if p.Status == StatusRecycle || p.Status == StatusDraft {
		return nil
	}
	protected := p.Password.String != ""
	if !protected {
		var catIDs []int32
		if err := tx.Model(&PostCategory{}).Where("post_id = ?", p.ID).Pluck("category_id", &catIDs).Error; err != nil {
			return err
		}
		for _, id := range catIDs {
			private, err := categoryPrivate(tx, id)
			if err != nil {
				return err
			}
			if private {
				protected = true
				break
			}
		}
	}
	status := StatusPublished
	if protected {
		status = StatusIntimate
	}
	p.Status = status
	return tx.Model(&Post{}).Where("id = ?", p.ID).Updates(map[string]any{"status": status, "update_time": time.Now()}).Error
}

// categoryPrivate reports whether the category or an ancestor has a non-blank password.
func categoryPrivate(tx *gorm.DB, id int32) (bool, error) {
	seen := map[int32]bool{}
	for id != 0 && !seen[id] {
		seen[id] = true
		var c Category
		if err := tx.Where("id = ?", id).Take(&c).Error; err != nil {
			if IsNotFound(err) {
				return false, nil
			}
			return false, err
		}
		if strings.TrimSpace(c.Password.String) != "" {
			return true, nil
		}
		id = c.ParentID.Int32
	}
	return false, nil
}

// DeletePosts removes posts like legacy: relations, metas, comments, contents and the row, in one transaction.
// Patch logs are intentionally left behind, as legacy does.
func (s *Store) DeletePosts(ctx context.Context, typ PostType, ids []int32) error {
	ids = lockOrder(ids)
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, id := range ids {
			if _, err := lockPost(tx, typ, id); err != nil {
				return err
			}
			if err := deletePost(tx, typ, id); err != nil {
				return err
			}
		}
		return nil
	})
}

func deletePost(tx *gorm.DB, typ PostType, postID int32) error {
	{
		metaType, commentType := 0, 0
		if typ == TypeSheet {
			metaType, commentType = 1, 1
		} else {
			if err := tx.Where("post_id = ?", postID).Delete(&PostTag{}).Error; err != nil {
				return err
			}
			if err := tx.Where("post_id = ?", postID).Delete(&PostCategory{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("post_id = ? AND type = ?", postID, metaType).Delete(&Meta{}).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM comments WHERE post_id = ? AND type = ?", postID, commentType).Error; err != nil {
			return err
		}
		if err := tx.Where("post_id = ?", postID).Delete(&Content{}).Error; err != nil {
			return err
		}
		res := tx.Where("id = ? AND type = ?", postID, typ).Delete(&Post{})
		if res.Error == nil && res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return res.Error
	}
}

func latestPatch(tx *gorm.DB, postID int32, statuses ...PostStatus) (*ContentPatchLog, error) {
	var l ContentPatchLog
	q := tx.Where("post_id = ?", postID)
	if len(statuses) > 0 {
		q = q.Where("status IN ?", statuses)
	}
	err := q.Order("version DESC").Order("id DESC").Take(&l).Error
	if IsNotFound(err) {
		return nil, nil
	}
	return &l, err
}

// pendingDraft is ContentPatchLogServiceImpl.findLatestDraftBy: latest DRAFT, else latest RECYCLE.
func pendingDraft(tx *gorm.DB, postID int32) (*ContentPatchLog, error) {
	l, err := latestPatch(tx, postID, StatusDraft)
	if err != nil || l != nil {
		return l, err
	}
	return latestPatch(tx, postID, StatusRecycle)
}

// diffs returns the patch columns for a version: full text for v1, deltas against v1 otherwise.
func diffs(tx *gorm.DB, postID, version int32, html, markdown string) (string, string, error) {
	if version == BaseVersion {
		return html, markdown, nil
	}
	var base ContentPatchLog
	if err := tx.Where("post_id = ? AND version = ?", postID, BaseVersion).Take(&base).Error; err != nil {
		return "", "", err
	}
	c, err := DiffPatch(base.ContentDiff.String, html)
	if err != nil {
		return "", "", err
	}
	o, err := DiffPatch(base.OriginalContentDiff.String, markdown)
	return c, o, err
}

// saveDraft is ContentServiceImpl.createOrUpdateDraftBy.
func saveDraft(tx *gorm.DB, postID int32, html, markdown string) error {
	draft, err := pendingDraft(tx, postID)
	if err != nil {
		return err
	}
	if draft != nil {
		c, o, err := diffs(tx, postID, draft.Version, html, markdown)
		if err != nil {
			return err
		}
		if err := tx.Model(draft).Updates(map[string]any{"content_diff": c, "original_content_diff": o, "update_time": time.Now()}).Error; err != nil {
			return err
		}
	} else {
		latest, err := latestPatch(tx, postID)
		if err != nil {
			return err
		}
		version := int32(BaseVersion)
		if latest != nil && (latest.Status.Int32 == int32(StatusPublished) || latest.Status.Int32 == int32(StatusIntimate)) {
			version = latest.Version + 1
		}
		c, o, err := diffs(tx, postID, version, html, markdown)
		if err != nil {
			return err
		}
		var content Content
		hasContent := true
		if err := tx.Where("post_id = ?", postID).Take(&content).Error; err != nil {
			if !IsNotFound(err) {
				return err
			}
			hasContent = false
		}
		draft = &ContentPatchLog{
			PostID: sql.NullInt32{Int32: postID, Valid: true}, Version: version,
			Status:      sql.NullInt32{Int32: int32(StatusDraft), Valid: true},
			SourceID:    content.PatchLogID.Int32,
			ContentDiff: sql.NullString{String: c, Valid: true}, OriginalContentDiff: sql.NullString{String: o, Valid: true},
			CreateTime: now(), UpdateTime: now(),
		}
		if !hasContent {
			draft.SourceID = 0
		}
		if err := tx.Create(draft).Error; err != nil {
			return err
		}
	}

	head := sql.NullInt32{Int32: draft.ID, Valid: true}
	res := tx.Model(&Content{}).Where("post_id = ?", postID).Updates(map[string]any{"head_patch_log_id": head, "update_time": time.Now()})
	if res.Error != nil || res.RowsAffected > 0 {
		return res.Error
	}
	return tx.Create(&Content{
		PostID: postID, Content: sql.NullString{String: html, Valid: true},
		OriginalContent: sql.NullString{String: markdown, Valid: true},
		Status:          sql.NullInt32{Int32: int32(StatusDraft), Valid: true},
		PatchLogID:      head, HeadPatchLogID: head, CreateTime: now(), UpdateTime: now(),
	}).Error
}

// publishContent is ContentServiceImpl.publishContent.
func publishContent(tx *gorm.DB, postID int32) error {
	draft, err := pendingDraft(tx, postID)
	if err != nil || draft == nil {
		return err
	}
	t := time.Now()
	if err := tx.Model(draft).Updates(map[string]any{"status": StatusPublished, "publish_time": t, "update_time": t}).Error; err != nil {
		return err
	}
	html, md := draft.ContentDiff.String, draft.OriginalContentDiff.String
	if draft.Version != BaseVersion {
		var base ContentPatchLog
		if err := tx.Where("post_id = ? AND version = ?", postID, BaseVersion).Take(&base).Error; err != nil {
			return err
		}
		if html, err = ApplyPatch(html, base.ContentDiff.String); err != nil {
			return err
		}
		if md, err = ApplyPatch(md, base.OriginalContentDiff.String); err != nil {
			return err
		}
	}
	return tx.Model(&Content{}).Where("post_id = ?", postID).Updates(map[string]any{
		"patch_log_id": draft.ID, "status": StatusPublished, "content": html, "original_content": md, "update_time": t,
	}).Error
}

// replaceRelations deletes all tag/category links and recreates them for ids that exist.
func replaceRelations(tx *gorm.DB, postID int32, tagIDs, categoryIDs []int32) error {
	if err := tx.Where("post_id = ?", postID).Delete(&PostTag{}).Error; err != nil {
		return err
	}
	if err := tx.Where("post_id = ?", postID).Delete(&PostCategory{}).Error; err != nil {
		return err
	}
	if len(tagIDs) > 0 {
		var ids []int32
		if err := tx.Model(&Tag{}).Where("id IN ?", tagIDs).Order("id").Pluck("id", &ids).Error; err != nil {
			return err
		}
		for _, id := range ids {
			if err := tx.Create(&PostTag{PostID: postID, TagID: id, CreateTime: now(), UpdateTime: now()}).Error; err != nil {
				return err
			}
		}
	}
	if len(categoryIDs) > 0 {
		var ids []int32
		if err := tx.Model(&Category{}).Where("id IN ?", categoryIDs).Order("id").Pluck("id", &ids).Error; err != nil {
			return err
		}
		for _, id := range ids {
			pc := PostCategory{PostID: sql.NullInt32{Int32: postID, Valid: true},
				CategoryID: sql.NullInt32{Int32: id, Valid: true}, CreateTime: now(), UpdateTime: now()}
			if err := tx.Create(&pc).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// replaceMetas is BaseMetaServiceImpl.createOrUpdateByPostId: drop all, keep entries with key and value.
func replaceMetas(tx *gorm.DB, postID, metaType int32, metas []Meta) error {
	if err := tx.Where("post_id = ? AND type = ?", postID, metaType).Delete(&Meta{}).Error; err != nil {
		return err
	}
	for _, m := range metas {
		if m.Key == "" || m.Value == "" {
			continue
		}
		row := Meta{Type: metaType, PostID: postID, Key: m.Key, Value: m.Value, CreateTime: now(), UpdateTime: now()}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

// AddVisits increments posts.visits atomically, as legacy increaseVisit does.
func (s *Store) AddVisits(ctx context.Context, counts map[int32]int64) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, id := range lockOrder(slices.Collect(maps.Keys(counts))) {
			if err := tx.Model(&Post{}).Where("id = ?", id).
				UpdateColumn("visits", gorm.Expr("COALESCE(visits, 0) + ?", counts[id])).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
