package store

import (
	"database/sql"
	"time"
)

type PostType int64

const (
	TypePost  PostType = 0
	TypeSheet PostType = 1
)

type PostStatus int64

const (
	StatusPublished PostStatus = 0
	StatusDraft     PostStatus = 1
	StatusRecycle   PostStatus = 2
	StatusIntimate  PostStatus = 3
)

type Post struct {
	ID              int32          `gorm:"column:id;primaryKey"`
	Type            PostType       `gorm:"column:type"`
	Status          PostStatus     `gorm:"column:status"`
	Title           string         `gorm:"column:title"`
	Slug            string         `gorm:"column:slug"`
	Summary         sql.NullString `gorm:"column:summary"`
	Thumbnail       sql.NullString `gorm:"column:thumbnail"`
	Password        sql.NullString `gorm:"column:password"`
	Template        sql.NullString `gorm:"column:template"`
	MetaKeywords    sql.NullString `gorm:"column:meta_keywords"`
	MetaDescription sql.NullString `gorm:"column:meta_description"`
	DisallowComment sql.NullBool   `gorm:"column:disallow_comment"`
	EditorType      sql.NullInt64  `gorm:"column:editor_type"`
	TopPriority     sql.NullInt64  `gorm:"column:top_priority"`
	Likes           sql.NullInt64  `gorm:"column:likes"`
	Visits          sql.NullInt64  `gorm:"column:visits"`
	WordCount       sql.NullInt64  `gorm:"column:word_count"`
	Version         sql.NullInt64  `gorm:"column:version"`
	URL             sql.NullString `gorm:"column:url"`
	CreateTime      sql.NullTime   `gorm:"column:create_time"`
	UpdateTime      sql.NullTime   `gorm:"column:update_time"`
	EditTime        sql.NullTime   `gorm:"column:edit_time"`
	// Deprecated legacy columns: never read, always written empty like BasePost.preUpdate.
	OriginalContent string `gorm:"column:original_content;->:false;<-"`
	FormatContent   string `gorm:"column:format_content;->:false;<-"`
}

func (Post) TableName() string { return "posts" }

type Content struct {
	PostID          int32          `gorm:"column:post_id;primaryKey;autoIncrement:false"`
	Content         sql.NullString `gorm:"column:content"`
	OriginalContent sql.NullString `gorm:"column:original_content"`
	Status          sql.NullInt32  `gorm:"column:status"`
	PatchLogID      sql.NullInt32  `gorm:"column:patch_log_id"`
	HeadPatchLogID  sql.NullInt32  `gorm:"column:head_patch_log_id"`
	CreateTime      sql.NullTime   `gorm:"column:create_time"`
	UpdateTime      sql.NullTime   `gorm:"column:update_time"`
}

func (Content) TableName() string { return "contents" }

type Category struct {
	ID          int32          `gorm:"column:id;primaryKey"`
	Name        string         `gorm:"column:name"`
	Slug        string         `gorm:"column:slug"`
	SlugName    sql.NullString `gorm:"column:slug_name"`
	Description sql.NullString `gorm:"column:description"`
	Thumbnail   sql.NullString `gorm:"column:thumbnail"`
	Password    sql.NullString `gorm:"column:password"`
	ParentID    sql.NullInt32  `gorm:"column:parent_id"`
	Priority    sql.NullInt32  `gorm:"column:priority"`
	CreateTime  sql.NullTime   `gorm:"column:create_time"`
	UpdateTime  sql.NullTime   `gorm:"column:update_time"`
}

func (Category) TableName() string { return "categories" }

type Tag struct {
	ID         int32          `gorm:"column:id;primaryKey"`
	Name       string         `gorm:"column:name"`
	Slug       string         `gorm:"column:slug"`
	SlugName   string         `gorm:"column:slug_name"`
	Color      sql.NullString `gorm:"column:color"`
	Thumbnail  sql.NullString `gorm:"column:thumbnail"`
	CreateTime sql.NullTime   `gorm:"column:create_time"`
	UpdateTime sql.NullTime   `gorm:"column:update_time"`
}

func (Tag) TableName() string { return "tags" }

type PostCategory struct {
	ID         int32         `gorm:"column:id;primaryKey"`
	PostID     sql.NullInt32 `gorm:"column:post_id"`
	CategoryID sql.NullInt32 `gorm:"column:category_id"`
	CreateTime sql.NullTime  `gorm:"column:create_time"`
	UpdateTime sql.NullTime  `gorm:"column:update_time"`
}

func (PostCategory) TableName() string { return "post_categories" }

type PostTag struct {
	ID         int32        `gorm:"column:id;primaryKey"`
	PostID     int32        `gorm:"column:post_id"`
	TagID      int32        `gorm:"column:tag_id"`
	CreateTime sql.NullTime `gorm:"column:create_time"`
	UpdateTime sql.NullTime `gorm:"column:update_time"`
}

func (PostTag) TableName() string { return "post_tags" }

type Meta struct {
	ID         int64        `gorm:"column:id;primaryKey"`
	Type       int32        `gorm:"column:type"`
	PostID     int32        `gorm:"column:post_id"`
	Key        string       `gorm:"column:meta_key"`
	Value      string       `gorm:"column:meta_value"`
	CreateTime sql.NullTime `gorm:"column:create_time"`
	UpdateTime sql.NullTime `gorm:"column:update_time"`
}

func (Meta) TableName() string { return "metas" }

type Option struct {
	ID         int32         `gorm:"column:id;primaryKey"`
	Key        string        `gorm:"column:option_key"`
	Value      string        `gorm:"column:option_value"`
	Type       sql.NullInt32 `gorm:"column:type"`
	CreateTime sql.NullTime  `gorm:"column:create_time"`
	UpdateTime sql.NullTime  `gorm:"column:update_time"`
}

func (Option) TableName() string { return "options" }

type ThemeSetting struct {
	ID         int32        `gorm:"column:id;primaryKey"`
	ThemeID    string       `gorm:"column:theme_id"`
	Key        string       `gorm:"column:setting_key"`
	Value      string       `gorm:"column:setting_value"`
	CreateTime sql.NullTime `gorm:"column:create_time"`
	UpdateTime sql.NullTime `gorm:"column:update_time"`
}

func (ThemeSetting) TableName() string { return "theme_settings" }

type Menu struct {
	ID         int32          `gorm:"column:id;primaryKey"`
	Name       string         `gorm:"column:name"`
	URL        string         `gorm:"column:url"`
	Target     sql.NullString `gorm:"column:target"`
	Icon       sql.NullString `gorm:"column:icon"`
	Team       sql.NullString `gorm:"column:team"`
	ParentID   sql.NullInt32  `gorm:"column:parent_id"`
	Priority   sql.NullInt32  `gorm:"column:priority"`
	CreateTime sql.NullTime   `gorm:"column:create_time"`
	UpdateTime sql.NullTime   `gorm:"column:update_time"`
}

func (Menu) TableName() string { return "menus" }

type User struct {
	ID          int32          `gorm:"column:id;primaryKey"`
	Username    string         `gorm:"column:username"`
	Nickname    string         `gorm:"column:nickname"`
	Password    string         `gorm:"column:password"`
	Email       sql.NullString `gorm:"column:email"`
	Avatar      sql.NullString `gorm:"column:avatar"`
	Description sql.NullString `gorm:"column:description"`
	MFAType     int32          `gorm:"column:mfa_type"`
	MFAKey      sql.NullString `gorm:"column:mfa_key"`
	ExpireTime  sql.NullTime   `gorm:"column:expire_time"`
	CreateTime  sql.NullTime   `gorm:"column:create_time"`
	UpdateTime  sql.NullTime   `gorm:"column:update_time"`
}

func (User) TableName() string { return "users" }

// TimeOr returns t's value or the zero time.
func TimeOr(t sql.NullTime) time.Time {
	if t.Valid {
		return t.Time
	}
	return time.Time{}
}

type Link struct {
	ID          int32          `gorm:"column:id;primaryKey"`
	Name        string         `gorm:"column:name"`
	URL         string         `gorm:"column:url"`
	Logo        sql.NullString `gorm:"column:logo"`
	Description sql.NullString `gorm:"column:description"`
	Team        sql.NullString `gorm:"column:team"`
	Priority    sql.NullInt32  `gorm:"column:priority"`
	CreateTime  sql.NullTime   `gorm:"column:create_time"`
	UpdateTime  sql.NullTime   `gorm:"column:update_time"`
}

func (Link) TableName() string { return "links" }

type Photo struct {
	ID          int32          `gorm:"column:id;primaryKey"`
	Name        string         `gorm:"column:name"`
	URL         string         `gorm:"column:url"`
	Thumbnail   sql.NullString `gorm:"column:thumbnail"`
	Description sql.NullString `gorm:"column:description"`
	Location    sql.NullString `gorm:"column:location"`
	Team        sql.NullString `gorm:"column:team"`
	Likes       int64          `gorm:"column:likes"`
	TakeTime    sql.NullTime   `gorm:"column:take_time"`
	CreateTime  sql.NullTime   `gorm:"column:create_time"`
	UpdateTime  sql.NullTime   `gorm:"column:update_time"`
}

func (Photo) TableName() string { return "photos" }

type Attachment struct {
	ID         int32          `gorm:"column:id;primaryKey"`
	Name       string         `gorm:"column:name"`
	Path       string         `gorm:"column:path"`
	FileKey    sql.NullString `gorm:"column:file_key"`
	ThumbPath  sql.NullString `gorm:"column:thumb_path"`
	MediaType  string         `gorm:"column:media_type"`
	Suffix     sql.NullString `gorm:"column:suffix"`
	Width      sql.NullInt32  `gorm:"column:width"`
	Height     sql.NullInt32  `gorm:"column:height"`
	Size       int64          `gorm:"column:size"`
	Type       sql.NullInt32  `gorm:"column:type"`
	CreateTime sql.NullTime   `gorm:"column:create_time"`
	UpdateTime sql.NullTime   `gorm:"column:update_time"`
}

func (Attachment) TableName() string { return "attachments" }
