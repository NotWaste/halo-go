package admin

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/NotWaste/halo-go/internal/store"
)

var statusNames = map[store.PostStatus]string{
	store.StatusPublished: "PUBLISHED", store.StatusDraft: "DRAFT",
	store.StatusRecycle: "RECYCLE", store.StatusIntimate: "INTIMATE",
}

func parseStatus(s string) (store.PostStatus, bool) {
	for k, v := range statusNames {
		if strings.EqualFold(v, s) {
			return k, true
		}
	}
	return 0, false
}

func editorName(t int64) string {
	if t == 1 {
		return "RICHTEXT"
	}
	return "MARKDOWN"
}

// postMinimal is BasePostMinimalDTO.
type postMinimal struct {
	ID              int32  `json:"id"`
	Title           string `json:"title"`
	Status          string `json:"status"`
	Slug            string `json:"slug"`
	EditorType      string `json:"editorType"`
	UpdateTime      any    `json:"updateTime"`
	CreateTime      any    `json:"createTime"`
	EditTime        any    `json:"editTime"`
	MetaKeywords    any    `json:"metaKeywords"`
	MetaDescription any    `json:"metaDescription"`
	FullPath        any    `json:"fullPath"`
}

// postSimple is BasePostSimpleDTO.
type postSimple struct {
	postMinimal
	Summary         string `json:"summary"`
	Thumbnail       string `json:"thumbnail"`
	Visits          int64  `json:"visits"`
	DisallowComment bool   `json:"disallowComment"`
	Password        string `json:"password"`
	Template        string `json:"template"`
	TopPriority     int64  `json:"topPriority"`
	Likes           int64  `json:"likes"`
	WordCount       int64  `json:"wordCount"`
	InProgress      bool   `json:"inProgress"`
	Topped          bool   `json:"topped"`
}

type postListItem struct {
	postSimple
	CommentCount int               `json:"commentCount"`
	Tags         []tagDTO          `json:"tags"`
	Categories   []categoryDTO     `json:"categories"`
	Metas        map[string]string `json:"metas"`
}

type sheetListItem struct {
	postSimple
	CommentCount int `json:"commentCount"`
}

type metaDTO struct {
	ID         int64  `json:"id"`
	PostID     int32  `json:"postId"`
	Key        string `json:"key"`
	Value      string `json:"value"`
	CreateTime any    `json:"createTime"`
}

// basePostDetail is BasePostDetailDTO as returned by the draft-content endpoints.
type basePostDetail struct {
	postSimple
	OriginalContent string `json:"originalContent"`
	Content         string `json:"content"`
	FormatContent   string `json:"formatContent"`
	CommentCount    any    `json:"commentCount"`
}

// sheetDetail is SheetDetailVO; postDetail adds tags and categories (PostDetailVO).
type sheetDetail struct {
	postSimple
	OriginalContent string    `json:"originalContent"`
	Content         string    `json:"content"`
	FormatContent   string    `json:"formatContent"`
	CommentCount    int       `json:"commentCount"`
	MetaIDs         []int64   `json:"metaIds"`
	Metas           []metaDTO `json:"metas"`
}

type postDetail struct {
	sheetDetail
	TagIDs      []int32       `json:"tagIds"`
	Tags        []tagDTO      `json:"tags"`
	CategoryIDs []int32       `json:"categoryIds"`
	Categories  []categoryDTO `json:"categories"`
}

type categoryDTO struct {
	ID          int32  `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description any    `json:"description"`
	Thumbnail   any    `json:"thumbnail"`
	ParentID    int32  `json:"parentId"`
	Password    any    `json:"password"`
	CreateTime  any    `json:"createTime"`
	FullPath    string `json:"fullPath"`
	Priority    int32  `json:"priority"`
	PostCount   *int   `json:"postCount,omitempty"`
}

type categoryTree struct {
	categoryDTO
	Children []*categoryTree `json:"children"`
}

type tagDTO struct {
	ID         int32  `json:"id"`
	Name       string `json:"name"`
	Slug       string `json:"slug"`
	Color      any    `json:"color"`
	Thumbnail  any    `json:"thumbnail"`
	CreateTime any    `json:"createTime"`
	FullPath   string `json:"fullPath"`
	PostCount  *int   `json:"postCount,omitempty"`
}

type attachmentDTO struct {
	ID         int32  `json:"id"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	FileKey    any    `json:"fileKey"`
	ThumbPath  string `json:"thumbPath"`
	MediaType  string `json:"mediaType"`
	Suffix     any    `json:"suffix"`
	Width      int32  `json:"width"`
	Height     int32  `json:"height"`
	Size       int64  `json:"size"`
	Type       string `json:"type"`
	CreateTime any    `json:"createTime"`
}

type menuDTO struct {
	ID       int32  `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Priority int32  `json:"priority"`
	Target   string `json:"target"`
	Icon     string `json:"icon"`
	ParentID int32  `json:"parentId"`
	Team     string `json:"team"`
}

type menuTree struct {
	menuDTO
	Children []*menuTree `json:"children"`
}

type linkDTO struct {
	ID          int32  `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Logo        string `json:"logo"`
	Description string `json:"description"`
	Team        string `json:"team"`
	Priority    int32  `json:"priority"`
}

type userDTO struct {
	ID          int32  `json:"id"`
	Username    string `json:"username"`
	Nickname    string `json:"nickname"`
	Email       any    `json:"email"`
	Avatar      any    `json:"avatar"`
	Description any    `json:"description"`
	MFAType     string `json:"mfaType"`
	CreateTime  any    `json:"createTime"`
	UpdateTime  any    `json:"updateTime"`
}

func (a *API) minimal(p *store.Post) postMinimal {
	full := a.blog.PostPath(p.Slug)
	if p.Type == store.TypeSheet {
		full = a.blog.SheetPath(p.Slug)
	}
	return postMinimal{
		ID: p.ID, Title: p.Title, Status: statusNames[p.Status], Slug: p.Slug,
		EditorType: editorName(p.EditorType.Int64), UpdateTime: ms(p.UpdateTime), CreateTime: ms(p.CreateTime),
		EditTime: ms(p.EditTime), MetaKeywords: nullStr(p.MetaKeywords), MetaDescription: nullStr(p.MetaDescription),
		FullPath: full,
	}
}

// simple builds BasePostSimpleDTO; summary falls back to the published body when generate is set.
func (a *API) simple(p *store.Post, body string, inProgress, generate bool) postSimple {
	sum := p.Summary.String
	if generate {
		sum = a.blog.Summary(sum, body)
	}
	return postSimple{
		postMinimal: a.minimal(p), Summary: sum, Thumbnail: p.Thumbnail.String, Visits: p.Visits.Int64,
		DisallowComment: p.DisallowComment.Bool, Password: p.Password.String, Template: p.Template.String,
		TopPriority: p.TopPriority.Int64, Likes: p.Likes.Int64, WordCount: p.WordCount.Int64,
		InProgress: inProgress, Topped: p.TopPriority.Int64 > 0,
	}
}

func (a *API) category(c *store.Category) categoryDTO {
	return categoryDTO{
		ID: c.ID, Name: c.Name, Slug: c.Slug, Description: nullStr(c.Description), Thumbnail: nullStr(c.Thumbnail),
		ParentID: c.ParentID.Int32, Password: nullStr(c.Password), CreateTime: ms(c.CreateTime),
		FullPath: a.blog.CategoryPath(c.Slug), Priority: c.Priority.Int32,
	}
}

func (a *API) tag(t *store.Tag) tagDTO {
	return tagDTO{
		ID: t.ID, Name: t.Name, Slug: t.Slug, Color: nullStr(t.Color), Thumbnail: nullStr(t.Thumbnail),
		CreateTime: ms(t.CreateTime), FullPath: a.blog.TagPath(t.Slug),
	}
}

var attachmentTypes = []string{"LOCAL", "UPOSS", "QINIUOSS", "SMMS", "ALIOSS", "BAIDUBOS", "TENCENTCOS", "HUAWEIOBS", "MINIO"}

func attachmentTypeName(t int32) string {
	if t >= 0 && int(t) < len(attachmentTypes) {
		return attachmentTypes[t]
	}
	return "LOCAL"
}

// webPath renders a stored local path like legacy: leading slash and URL-escaped file name.
func webPath(p string) string {
	if p == "" || strings.Contains(p, "://") {
		return p
	}
	dir, file := path.Split(strings.TrimPrefix(p, "/"))
	return "/" + dir + uriEncode(file)
}

// uriEncode is Spring UriUtils.encode: everything except RFC 3986 unreserved characters is %-encoded.
func uriEncode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte("-._~", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func (a *API) attachment(x *store.Attachment) attachmentDTO {
	local := x.Type.Int32 == 0
	p, thumb := x.Path, x.ThumbPath.String
	if local {
		base := a.blog.AbsoluteBase() // non-empty when global_absolute_path_enabled
		p, thumb = base+webPath(p), base+webPath(thumb)
	}
	return attachmentDTO{
		ID: x.ID, Name: x.Name, Path: p, FileKey: nullStr(x.FileKey), ThumbPath: thumb, MediaType: x.MediaType,
		Suffix: nullStr(x.Suffix), Width: x.Width.Int32, Height: x.Height.Int32, Size: x.Size,
		Type: attachmentTypeName(x.Type.Int32), CreateTime: ms(x.CreateTime),
	}
}

func menu(m *store.Menu) menuDTO {
	return menuDTO{ID: m.ID, Name: m.Name, URL: m.URL, Priority: m.Priority.Int32, Target: m.Target.String,
		Icon: m.Icon.String, ParentID: m.ParentID.Int32, Team: m.Team.String}
}

func link(l *store.Link) linkDTO {
	return linkDTO{ID: l.ID, Name: l.Name, URL: l.URL, Logo: l.Logo.String, Description: l.Description.String,
		Team: l.Team.String, Priority: l.Priority.Int32}
}

func user(u *store.User) userDTO {
	mfa := "NONE"
	if u.MFAType == 1 {
		mfa = "TFA_TOTP"
	}
	return userDTO{ID: u.ID, Username: u.Username, Nickname: u.Nickname, Email: nullStr(u.Email),
		Avatar: nullStr(u.Avatar), Description: nullStr(u.Description), MFAType: mfa,
		CreateTime: ms(u.CreateTime), UpdateTime: ms(u.UpdateTime)}
}

// categorySubtree returns id and all descendant category ids.
func (a *API) categorySubtree(ctx context.Context, id int32) ([]int32, error) {
	cats, err := a.st.AllCategories(ctx, nil)
	if err != nil {
		return nil, err
	}
	children := map[int32][]int32{}
	for _, c := range cats {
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
