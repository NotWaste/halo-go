package admin

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/NotWaste/halo-go/internal/store"
)

func (a *API) listCategories(c *gin.Context) (any, error) {
	ctx := c.Request.Context()
	cats, err := a.st.AllCategories(ctx, sorting(c, "categories", "priority ASC"))
	if err != nil {
		return nil, err
	}
	out := make([]categoryDTO, len(cats))
	for i := range cats {
		out[i] = a.category(&cats[i])
	}
	if c.Query("more") == "true" {
		counts, err := a.categoryPostCounts(ctx, cats)
		if err != nil {
			return nil, err
		}
		for i := range out {
			n := counts[out[i].ID]
			out[i].PostCount = &n
		}
	}
	return out, nil
}

// categoryPostCounts counts distinct published posts in each category's subtree, like legacy.
func (a *API) categoryPostCounts(ctx context.Context, cats []store.Category) (map[int32]int, error) {
	direct, err := a.st.PublishedCounts(ctx, false)
	if err != nil {
		return nil, err
	}
	children := map[int32][]int32{}
	for _, c := range cats {
		children[c.ParentID.Int32] = append(children[c.ParentID.Int32], c.ID)
	}
	out := map[int32]int{}
	for _, c := range cats {
		posts := map[int32]bool{}
		queue, seen := []int32{c.ID}, map[int32]bool{}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			if seen[cur] {
				continue
			}
			seen[cur] = true
			for _, p := range direct[cur] {
				posts[p] = true
			}
			queue = append(queue, children[cur]...)
		}
		out[c.ID] = len(posts)
	}
	return out, nil
}

func (a *API) categoryTree(c *gin.Context) (any, error) {
	cats, err := a.st.AllCategories(c.Request.Context(), sorting(c, "categories", "priority ASC"))
	if err != nil {
		return nil, err
	}
	nodes := map[int32]*categoryTree{}
	for i := range cats {
		nodes[cats[i].ID] = &categoryTree{categoryDTO: a.category(&cats[i]), Children: []*categoryTree{}}
	}
	roots := []*categoryTree{}
	for i := range cats {
		n := nodes[cats[i].ID]
		if parent, ok := nodes[n.ParentID]; ok && n.ParentID != n.ID {
			parent.Children = append(parent.Children, n)
		} else {
			roots = append(roots, n)
		}
	}
	return roots, nil
}

func (a *API) getCategory(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	cat, err := a.st.CategoryByID(c.Request.Context(), id)
	if err != nil {
		return nil, err
	}
	return a.category(cat), nil
}

func (a *API) listTags(c *gin.Context) (any, error) {
	ctx := c.Request.Context()
	tags, err := a.st.AllTags(ctx, sorting(c, "tags", "create_time DESC"))
	if err != nil {
		return nil, err
	}
	out := make([]tagDTO, len(tags))
	for i := range tags {
		out[i] = a.tag(&tags[i])
	}
	if c.Query("more") == "true" {
		counts, err := a.st.PublishedCounts(ctx, true)
		if err != nil {
			return nil, err
		}
		for i := range out {
			n := len(counts[out[i].ID])
			out[i].PostCount = &n
		}
	}
	return out, nil
}

func (a *API) getTag(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	t, err := a.st.TagByID(c.Request.Context(), id)
	if err != nil {
		return nil, err
	}
	return a.tag(t), nil
}

func (a *API) listAttachments(c *gin.Context) (any, error) {
	pg, size := paging(c, 10)
	var typ *int32
	if raw := c.Query("attachmentType"); raw != "" {
		i := slices.Index(attachmentTypes, strings.ToUpper(raw))
		if i < 0 {
			return nil, badRequest("无效的附件类型")
		}
		t := int32(i)
		typ = &t
	}
	rows, total, err := a.st.Attachments(c.Request.Context(), c.Query("keyword"), c.Query("mediaType"), typ, pg, size,
		sorting(c, "attachments", "create_time DESC"))
	if err != nil {
		return nil, err
	}
	out := make([]attachmentDTO, len(rows))
	for i := range rows {
		out[i] = a.attachment(&rows[i])
	}
	return newPage(out, total, pg, size), nil
}

func (a *API) getAttachment(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	x, err := a.st.AttachmentByID(c.Request.Context(), id)
	if err != nil {
		return nil, err
	}
	return a.attachment(x), nil
}

func (a *API) mediaTypes(c *gin.Context) (any, error) {
	return a.st.Distinct(c.Request.Context(), &store.Attachment{}, "media_type")
}

func (a *API) attachmentTypeNames(c *gin.Context) (any, error) {
	types, err := a.st.AttachmentTypes(c.Request.Context())
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, t := range types {
		out = append(out, attachmentTypeName(t))
	}
	return out, nil
}

func (a *API) listMenus(c *gin.Context) (any, error) {
	menus, err := a.st.AllMenus(c.Request.Context(), sorting(c, "menus", "team DESC", "priority ASC"))
	if err != nil {
		return nil, err
	}
	out := make([]menuDTO, len(menus))
	for i := range menus {
		out[i] = menu(&menus[i])
	}
	return out, nil
}

func (a *API) menuTree(c *gin.Context) (any, error) {
	team, filter := c.GetQuery("team")
	menus, err := a.st.AllMenus(c.Request.Context(), sorting(c, "menus", "team DESC", "priority ASC"))
	if err != nil {
		return nil, err
	}
	nodes := map[int32]*menuTree{}
	var order []int32
	for i := range menus {
		if filter && menus[i].Team.String != team {
			continue
		}
		nodes[menus[i].ID] = &menuTree{menuDTO: menu(&menus[i]), Children: []*menuTree{}}
		order = append(order, menus[i].ID)
	}
	roots := []*menuTree{}
	for _, id := range order {
		n := nodes[id]
		if parent, ok := nodes[n.ParentID]; ok && n.ParentID != n.ID {
			parent.Children = append(parent.Children, n)
		} else {
			roots = append(roots, n)
		}
	}
	return roots, nil
}

func (a *API) menuTeams(c *gin.Context) (any, error) {
	return a.st.Distinct(c.Request.Context(), &store.Menu{}, "team")
}

func (a *API) getMenu(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	m, err := a.st.MenuByID(c.Request.Context(), id)
	if err != nil {
		return nil, err
	}
	return menu(m), nil
}

func (a *API) listLinks(c *gin.Context) (any, error) {
	links, err := a.st.AllLinks(c.Request.Context(), sorting(c, "links", "team DESC", "priority ASC"))
	if err != nil {
		return nil, err
	}
	out := make([]linkDTO, len(links))
	for i := range links {
		out[i] = link(&links[i])
	}
	return out, nil
}

func (a *API) linkTeams(c *gin.Context) (any, error) {
	return a.st.Distinct(c.Request.Context(), &store.Link{}, "team")
}

func (a *API) getLink(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	l, err := a.st.LinkByID(c.Request.Context(), id)
	if err != nil {
		return nil, err
	}
	return link(l), nil
}

func (a *API) profile(c *gin.Context) (any, error) {
	u, err := a.st.UserByID(c.Request.Context(), currentUser(c))
	if err != nil {
		return nil, err
	}
	return user(u), nil
}

func (a *API) statistics(withUser bool) func(*gin.Context) (any, error) {
	return func(c *gin.Context) (any, error) {
		ctx := c.Request.Context()
		st, err := a.st.Stats(ctx)
		if err != nil {
			return nil, err
		}
		opts, err := a.st.Options(ctx)
		if err != nil {
			return nil, err
		}
		birthday, _ := strconv.ParseInt(opts["birthday"], 10, 64)
		days := int64(0)
		if birthday > 0 {
			days = (nowMS() - birthday) / 86_400_000
		}
		out := gin.H{
			"postCount": st.Posts, "commentCount": st.Comments, "categoryCount": st.Categories, "tagCount": st.Tags,
			"journalCount": st.Journals, "birthday": birthday, "establishDays": days, "linkCount": st.Links,
			"visitCount": st.Visits, "likeCount": st.Likes,
		}
		if withUser {
			u, err := a.st.UserByID(ctx, currentUser(c))
			if err != nil {
				return nil, err
			}
			out["user"] = user(u)
		}
		return out, nil
	}
}
