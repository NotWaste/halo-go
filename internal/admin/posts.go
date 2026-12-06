package admin

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/NotWaste/halo-go/internal/store"
)

func (a *API) listPosts(c *gin.Context) (any, error) {
	ctx := c.Request.Context()
	pg, size := paging(c, 10)
	q := store.AdminPostQuery{Type: store.TypePost, Keyword: c.Query("keyword"), Page: pg, Size: size,
		Order: sorting(c, "posts", "top_priority DESC", "create_time DESC")}
	for _, raw := range append(c.QueryArray("statuses"), c.QueryArray("status")...) {
		if st, ok := parseStatus(raw); ok {
			q.Statuses = append(q.Statuses, st)
		}
	}
	if raw := c.Param("status"); raw != "" {
		st, ok := parseStatus(raw)
		if !ok {
			return nil, badRequest("无效的状态")
		}
		q.Statuses = []store.PostStatus{st}
	}
	if raw := c.Query("categoryId"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 32)
		if err != nil {
			return nil, badRequest("无效的分类")
		}
		if q.CategoryIDs, err = a.categorySubtree(ctx, int32(id)); err != nil {
			return nil, err
		}
	}
	posts, total, err := a.st.AdminPosts(ctx, q)
	if err != nil {
		return nil, err
	}
	more := c.Query("more") != "false"
	if c.Param("status") != "" {
		more = c.Query("more") == "true"
	}
	items, err := a.postItems(ctx, posts, more)
	if err != nil {
		return nil, err
	}
	return newPage(items, total, pg, size), nil
}

// postItems converts posts to PostListVO (more) or BasePostSimpleDTO.
func (a *API) postItems(ctx context.Context, posts []store.Post, more bool) ([]any, error) {
	ids := make([]int32, len(posts))
	var needBody []int32
	for i, p := range posts {
		ids[i] = p.ID
		if p.Summary.String == "" {
			needBody = append(needBody, p.ID)
		}
	}
	bodies, err := a.st.Contents(ctx, needBody)
	if err != nil {
		return nil, err
	}
	progress, err := a.st.InProgress(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]any, len(posts))
	if !more {
		for i := range posts {
			s := a.simple(&posts[i], bodies[posts[i].ID], progress[posts[i].ID], true)
			s.FullPath = nil // legacy convertToSimple leaves fullPath unset
			out[i] = s
		}
		return out, nil
	}
	tags, err := a.st.TagsByPost(ctx, ids)
	if err != nil {
		return nil, err
	}
	catIDs, err := a.st.PostCategoryIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	cats, err := a.categoryMap(ctx)
	if err != nil {
		return nil, err
	}
	metas, err := a.st.MetasByPost(ctx, 0, ids)
	if err != nil {
		return nil, err
	}
	for i := range posts {
		p := &posts[i]
		item := postListItem{postSimple: a.simple(p, bodies[p.ID], progress[p.ID], true),
			Tags: []tagDTO{}, Categories: []categoryDTO{}, Metas: map[string]string{}}
		for j := range tags[p.ID] {
			item.Tags = append(item.Tags, a.tag(&tags[p.ID][j]))
		}
		for _, cid := range catIDs[p.ID] {
			if c, ok := cats[cid]; ok {
				item.Categories = append(item.Categories, a.category(c))
			}
		}
		for _, m := range metas[p.ID] {
			item.Metas[m.Key] = m.Value
		}
		out[i] = item
	}
	return out, nil
}

func (a *API) categoryMap(ctx context.Context) (map[int32]*store.Category, error) {
	all, err := a.st.AllCategories(ctx, nil)
	if err != nil {
		return nil, err
	}
	m := make(map[int32]*store.Category, len(all))
	for i := range all {
		m[all[i].ID] = &all[i]
	}
	return m, nil
}

func (a *API) latestPosts(c *gin.Context) (any, error) {
	top, err := strconv.Atoi(c.DefaultQuery("top", "10"))
	if err != nil || top <= 0 {
		return nil, badRequest("top 必须为正数")
	}
	posts, err := a.st.RecentPosts(c.Request.Context(), min(top, 100))
	if err != nil {
		return nil, err
	}
	out := make([]postMinimal, len(posts))
	for i := range posts {
		out[i] = a.minimal(&posts[i])
	}
	return out, nil
}

func (a *API) getPost(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	return a.postDetail(c.Request.Context(), store.TypePost, id)
}

func (a *API) getSheet(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	return a.postDetail(c.Request.Context(), store.TypeSheet, id)
}

// postDetail returns PostDetailVO / SheetDetailVO with the head (latest draft) content.
func (a *API) postDetail(ctx context.Context, typ store.PostType, id int32) (any, error) {
	p, err := a.st.PostByID(ctx, typ, id)
	if err != nil {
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
	metaType := int32(0)
	if typ == store.TypeSheet {
		metaType = 1
	}
	metas, err := a.st.MetasByPost(ctx, metaType, []int32{id})
	if err != nil {
		return nil, err
	}
	sd := sheetDetail{postSimple: a.simple(p, html, progress[id], true),
		OriginalContent: md, Content: html, FormatContent: html, MetaIDs: []int64{}, Metas: []metaDTO{}}
	for _, m := range metas[id] {
		sd.MetaIDs = append(sd.MetaIDs, m.ID)
		sd.Metas = append(sd.Metas, metaDTO{ID: m.ID, PostID: m.PostID, Key: m.Key, Value: m.Value, CreateTime: ms(m.CreateTime)})
	}
	if typ == store.TypeSheet {
		return sd, nil
	}
	pd := postDetail{sheetDetail: sd, TagIDs: []int32{}, Tags: []tagDTO{}, CategoryIDs: []int32{}, Categories: []categoryDTO{}}
	tags, err := a.st.TagsByPost(ctx, []int32{id})
	if err != nil {
		return nil, err
	}
	for i := range tags[id] {
		pd.TagIDs = append(pd.TagIDs, tags[id][i].ID)
		pd.Tags = append(pd.Tags, a.tag(&tags[id][i]))
	}
	cats, err := a.st.CategoriesByPost(ctx, id)
	if err != nil {
		return nil, err
	}
	for i := range cats {
		pd.CategoryIDs = append(pd.CategoryIDs, cats[i].ID)
		pd.Categories = append(pd.Categories, a.category(&cats[i]))
	}
	return pd, nil
}

func (a *API) listSheets(c *gin.Context) (any, error) {
	ctx := c.Request.Context()
	pg, size := paging(c, 10)
	sheets, total, err := a.st.AdminPosts(ctx, store.AdminPostQuery{Type: store.TypeSheet, Page: pg, Size: size,
		Order: sorting(c, "posts", "create_time DESC")})
	if err != nil {
		return nil, err
	}
	ids := make([]int32, len(sheets))
	for i := range sheets {
		ids[i] = sheets[i].ID
	}
	progress, err := a.st.InProgress(ctx, ids)
	if err != nil {
		return nil, err
	}
	items := make([]sheetListItem, len(sheets))
	for i := range sheets {
		items[i] = sheetListItem{postSimple: a.simple(&sheets[i], "", progress[sheets[i].ID], false)}
	}
	return newPage(items, total, pg, size), nil
}

// independentSheets are the fixed built-in page entries of legacy SheetServiceImpl (not posts rows).
func (a *API) independentSheets(c *gin.Context) (any, error) {
	return []gin.H{
		{"id": 1, "title": "友情链接", "fullPath": a.blog.SectionPath("links"), "routeName": "LinkList", "available": true},
		{"id": 2, "title": "图库页面", "fullPath": a.blog.SectionPath("photos"), "routeName": "PhotoList", "available": true},
		{"id": 3, "title": "日志页面", "fullPath": "/journals", "routeName": "JournalList", "available": false},
	}, nil
}

// preview returns the public URL; draft preview tokens are not supported yet.
func (a *API) preview(typ store.PostType) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := pathID(c, "id")
		if err != nil {
			fail(c, 400, err.Error())
			return
		}
		p, err := a.st.PostByID(c.Request.Context(), typ, id)
		if err != nil {
			fail(c, 404, "数据不存在")
			return
		}
		slug := url.QueryEscape(p.Slug) // legacy URLEncoder
		full := a.blog.PostPath(slug)
		if typ == store.TypeSheet {
			full = a.blog.SheetPath(slug)
		}
		tok, err := a.blog.IssuePreview(p.ID)
		if err != nil {
			fail(c, 500, "服务器内部错误")
			return
		}
		if !strings.HasPrefix(full, "http://") && !strings.HasPrefix(full, "https://") {
			full = a.blog.BlogURL() + full
		}
		c.String(200, full+"?token="+tok)
	}
}
