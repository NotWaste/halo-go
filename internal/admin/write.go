package admin

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/NotWaste/halo-go/internal/store"
)

// optString distinguishes an absent JSON field (nil) from an empty string, for legacy non-null property copying.
type optString = *string

// postParam is legacy PostParam / SheetParam. Fields with Java defaults are pre-filled before decoding.
type postParam struct {
	Title           optString   `json:"title"`
	Status          string      `json:"status"`
	Slug            optString   `json:"slug"`
	Password        optString   `json:"password"`
	EditorType      optString   `json:"editorType"`
	Content         optString   `json:"content"`
	OriginalContent optString   `json:"originalContent"`
	Summary         optString   `json:"summary"`
	Thumbnail       optString   `json:"thumbnail"`
	DisallowComment bool        `json:"disallowComment"`
	Template        optString   `json:"template"`
	TopPriority     int64       `json:"topPriority"`
	CreateTime      *int64      `json:"createTime"`
	MetaKeywords    optString   `json:"metaKeywords"`
	MetaDescription optString   `json:"metaDescription"`
	KeepRaw         bool        `json:"keepRaw"`
	TagIDs          []int32     `json:"tagIds"`
	CategoryIDs     []int32     `json:"categoryIds"`
	Metas           []metaParam `json:"metas"`
}

type metaParam struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func bindPostParam(c *gin.Context, isPost bool) (*postParam, store.PostStatus, error) {
	p := postParam{Status: "DRAFT"}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 10<<20)
	if err := c.ShouldBindJSON(&p); err != nil {
		return nil, 0, badRequest("参数格式错误")
	}
	title := ""
	if p.Title != nil {
		title = strings.TrimSpace(*p.Title)
	}
	if title == "" {
		return nil, 0, badRequest("标题不能为空")
	}
	if isPost && len([]rune(*p.Title)) > 100 {
		return nil, 0, badRequest("文章标题的字符长度不能超过 100")
	}
	if p.TopPriority < 0 {
		return nil, 0, badRequest("排序字段值不能小于 0")
	}
	if p.Password != nil && *p.Password != strings.TrimSpace(*p.Password) {
		return nil, 0, badRequest("密码开头和结尾不能包含空字符串")
	}
	st, ok := parseStatus(p.Status)
	if !ok {
		return nil, 0, badRequest("无效的状态")
	}
	return &p, st, nil
}

func set(dst *sql.NullString, v optString) {
	if v != nil {
		*dst = sql.NullString{String: *v, Valid: true}
	}
}

func deref(v optString) string {
	if v == nil {
		return ""
	}
	return *v
}

// apply copies the param onto a post like legacy convertTo/update + populateContent.
// It returns the html and markdown to store as the new draft.
func (p *postParam) apply(post *store.Post, st store.PostStatus, oldMarkdown string) (string, string) {
	slug := deref(p.Slug)
	if strings.TrimSpace(slug) == "" {
		slug = deref(p.Title)
	}
	post.Slug = slugify(slug)
	editor := int64(0)
	if p.EditorType != nil && strings.EqualFold(*p.EditorType, "RICHTEXT") {
		editor = 1
	}
	post.EditorType = sql.NullInt64{Int64: editor, Valid: true}
	if p.Thumbnail == nil {
		empty := ""
		p.Thumbnail = &empty
	}

	md := deref(p.OriginalContent)
	html := decideContent(editor, p.KeepRaw, deref(p.Content), md)
	if post.ID == 0 || deref(p.Title) != post.Title || md != oldMarkdown {
		post.EditTime = sql.NullTime{Time: time.Now(), Valid: true}
	}

	post.Title = deref(p.Title)
	post.Status = st
	set(&post.Password, p.Password)
	set(&post.Summary, p.Summary)
	set(&post.Thumbnail, p.Thumbnail)
	set(&post.Template, p.Template)
	set(&post.MetaKeywords, p.MetaKeywords)
	set(&post.MetaDescription, p.MetaDescription)
	post.DisallowComment = sql.NullBool{Bool: p.DisallowComment, Valid: true}
	post.TopPriority = sql.NullInt64{Int64: p.TopPriority, Valid: true}
	if p.CreateTime != nil {
		post.CreateTime = sql.NullTime{Time: time.UnixMilli(*p.CreateTime), Valid: true}
	}
	post.WordCount = sql.NullInt64{Int64: wordCount(html), Valid: true}
	return html, md
}

// newPost applies BasePost.prePersist defaults.
func newPost(typ store.PostType) *store.Post {
	empty := sql.NullString{String: "", Valid: true}
	zero := sql.NullInt64{Int64: 0, Valid: true}
	return &store.Post{Type: typ, Summary: empty, Thumbnail: empty, Password: empty, Template: empty,
		Visits: zero, Likes: zero, TopPriority: zero, Version: sql.NullInt64{Int64: 1, Valid: true},
		DisallowComment: sql.NullBool{Valid: true}}
}

func (a *API) savePost(typ store.PostType, create bool) func(*gin.Context) (any, error) {
	return func(c *gin.Context) (any, error) {
		ctx := c.Request.Context()
		param, st, err := bindPostParam(c, typ == store.TypePost)
		if err != nil {
			return nil, err
		}
		w := store.PostWrite{Type: typ, New: newPost(typ), Relations: typ == store.TypePost,
			TagIDs: param.TagIDs, CategoryIDs: param.CategoryIDs,
			Merge: func(p *store.Post, headMD string) (string, string, error) {
				html, md := param.apply(p, st, headMD)
				return html, md, nil
			}}
		if !create {
			if w.ID, err = pathID(c, "id"); err != nil {
				return nil, err
			}
		}
		for _, m := range param.Metas {
			w.Metas = append(w.Metas, store.Meta{Key: m.Key, Value: m.Value})
		}
		post, err := a.st.SavePost(ctx, w)
		if err != nil {
			if errors.Is(err, store.ErrSlugExists) {
				kind := "文章"
				if typ == store.TypeSheet {
					kind = "页面"
				}
				return nil, badRequest(kind + "别名 " + slugify(firstNonBlank(deref(param.Slug), deref(param.Title))) + " 已存在")
			}
			return nil, err
		}
		a.changed(c)
		return a.postDetail(ctx, typ, post.ID)
	}
}

func firstNonBlank(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

type contentParam struct {
	Content         string `json:"content"`
	OriginalContent string `json:"originalContent"`
	KeepRaw         bool   `json:"keepRaw"`
}

func (a *API) saveDraft(typ store.PostType) func(*gin.Context) (any, error) {
	return func(c *gin.Context) (any, error) {
		ctx := c.Request.Context()
		id, err := pathID(c, "id")
		if err != nil {
			return nil, err
		}
		var p contentParam
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 10<<20)
		if err := c.ShouldBindJSON(&p); err != nil {
			return nil, badRequest("参数格式错误")
		}
		post, err := a.st.PostByID(ctx, typ, id)
		if err != nil {
			return nil, err
		}
		html := decideContent(post.EditorType.Int64, p.KeepRaw, p.Content, p.OriginalContent)
		if err := a.st.SaveDraft(ctx, typ, id, html, p.OriginalContent); err != nil {
			return nil, err
		}
		if post, err = a.st.PostByID(ctx, typ, id); err != nil {
			return nil, err
		}
		html, md, err := a.st.HeadContent(ctx, id)
		if err != nil {
			return nil, err
		}
		progress, err := a.st.InProgress(ctx, []int32{id})
		if err != nil {
			return nil, err
		}
		s := a.simple(post, html, progress[id], true)
		s.FullPath = nil // legacy convertToDetail leaves fullPath and commentCount unset
		return basePostDetail{postSimple: s, OriginalContent: md, Content: html, FormatContent: html}, nil
	}
}

const maxBatch = 500

func bindIDs(c *gin.Context) ([]int32, error) {
	var ids []int32
	if err := bind(c, &ids); err != nil {
		return nil, err
	}
	if len(ids) > maxBatch {
		return nil, badRequest("一次最多处理 500 条")
	}
	return ids, nil
}

func (a *API) postStatus(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	st, ok := parseStatus(c.Param("status"))
	if !ok {
		return nil, badRequest("无效的状态")
	}
	posts, err := a.st.UpdateStatuses(c.Request.Context(), store.TypePost, []int32{id}, st)
	if err != nil {
		return nil, err
	}
	a.changed(c)
	m := a.minimal(&posts[0])
	m.FullPath = nil // legacy BasePostMinimalDTO.convertFrom has no fullPath
	return m, nil
}

// entityItems approximate the Post entity JSON legacy returns from batch endpoints.
func (a *API) entityItems(posts []store.Post) []postSimple {
	out := make([]postSimple, len(posts))
	for i := range posts {
		out[i] = a.simple(&posts[i], "", false, false)
		out[i].FullPath = nil
	}
	return out
}

func (a *API) postStatusBatch(c *gin.Context) (any, error) {
	st, ok := parseStatus(c.Param("status"))
	if !ok {
		return nil, badRequest("无效的状态")
	}
	ids, err := bindIDs(c)
	if err != nil {
		return nil, err
	}
	posts, err := a.st.UpdateStatuses(c.Request.Context(), store.TypePost, ids, st)
	if err != nil {
		return nil, err
	}
	a.changed(c)
	return a.entityItems(posts), nil
}

// sheetStatus mirrors legacy: only posts.status changes, content is not published.
func (a *API) sheetStatus(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	st, ok := parseStatus(c.Param("status"))
	if !ok {
		return nil, badRequest("无效的状态")
	}
	if _, err := a.st.UpdateStatuses(c.Request.Context(), store.TypeSheet, []int32{id}, st); err != nil {
		return nil, err
	}
	a.changed(c)
	return nil, nil
}

func (a *API) deletePost(typ store.PostType) func(*gin.Context) (any, error) {
	return func(c *gin.Context) (any, error) {
		id, err := pathID(c, "id")
		if err != nil {
			return nil, err
		}
		ctx := c.Request.Context()
		var detail any
		if typ == store.TypeSheet {
			if detail, err = a.postDetail(ctx, typ, id); err != nil {
				return nil, err
			}
		}
		if err := a.st.DeletePosts(ctx, typ, []int32{id}); err != nil {
			return nil, err
		}
		a.changed(c)
		return detail, nil
	}
}

func (a *API) deletePosts(c *gin.Context) (any, error) {
	ids, err := bindIDs(c)
	if err != nil {
		return nil, err
	}
	ctx := c.Request.Context()
	var posts []store.Post
	for _, id := range ids {
		if p, err := a.st.PostByID(ctx, store.TypePost, id); err == nil {
			posts = append(posts, *p)
		}
	}
	keep := make([]int32, len(posts))
	for i := range posts {
		keep[i] = posts[i].ID
	}
	if err := a.st.DeletePosts(ctx, store.TypePost, keep); err != nil {
		return nil, err
	}
	a.changed(c)
	return a.entityItems(posts), nil
}

// changed refreshes front-end caches after a successful write.
func (a *API) changed(c *gin.Context) {
	if err := a.blog.Reload(c.Request.Context()); err != nil {
		a.log.Warn("reload after admin write", "err", err)
	}
}
