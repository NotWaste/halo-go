package admin

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"github.com/NotWaste/halo-go/internal/store"
)

func bind(c *gin.Context, dst any) error {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	if err := c.ShouldBindJSON(dst); err != nil {
		return badRequest("参数格式错误")
	}
	return nil
}

func nonNull(dst *sql.NullString, v *string) {
	if v != nil {
		*dst = sql.NullString{String: *v, Valid: true}
	}
}

func runes(s string) int { return len([]rune(s)) }

// ---- categories

type categoryParam struct {
	ID          int32   `json:"id"`
	Name        string  `json:"name"`
	Slug        string  `json:"slug"`
	Description *string `json:"description"`
	Thumbnail   *string `json:"thumbnail"`
	Password    *string `json:"password"`
	ParentID    *int32  `json:"parentId"`
	Priority    *int32  `json:"priority"`
}

func (p *categoryParam) validate() error {
	switch {
	case strings.TrimSpace(p.Name) == "":
		return badRequest("分类名称不能为空")
	case runes(p.Name) > 255 || runes(p.Slug) > 255:
		return badRequest("分类名称或别名过长")
	case p.Description != nil && runes(*p.Description) > 100:
		return badRequest("分类描述的字符长度不能超过 100")
	case p.Password != nil && *p.Password != strings.TrimSpace(*p.Password):
		return badRequest("密码开头和结尾不能包含空字符串")
	case p.Priority != nil && *p.Priority < 0:
		return badRequest("排序编号不能低于 0")
	}
	return nil
}

// apply mirrors CategoryParam.convertTo/update with non-null property copying and entity defaults.
func (p *categoryParam) apply(c *store.Category, create bool) {
	slug := p.Slug
	if strings.TrimSpace(slug) == "" {
		slug = p.Name
	}
	c.Name, c.Slug = p.Name, slugify(slug)
	if p.Thumbnail == nil {
		empty := ""
		p.Thumbnail = &empty
	}
	nonNull(&c.Description, p.Description)
	nonNull(&c.Thumbnail, p.Thumbnail)
	nonNull(&c.Password, p.Password)
	parent := int32(0)
	if p.ParentID != nil {
		parent = *p.ParentID
	}
	c.ParentID = sql.NullInt32{Int32: max(parent, 0), Valid: true}
	if p.Priority != nil {
		c.Priority = sql.NullInt32{Int32: *p.Priority, Valid: true}
	}
	if create {
		if !c.Description.Valid {
			c.Description = sql.NullString{Valid: true}
		}
		if !c.Priority.Valid {
			c.Priority = sql.NullInt32{Valid: true}
		}
		if s := strings.TrimSpace(c.Password.String); s != "" {
			c.Password.String = s
		}
	}
}

func (a *API) createCategory(c *gin.Context) (any, error) {
	var p categoryParam
	if err := bind(c, &p); err != nil {
		return nil, err
	}
	cat := &store.Category{}
	if err := p.validate(); err != nil {
		return nil, err
	}
	p.apply(cat, true)
	if err := a.st.SaveCategories(c.Request.Context(), cat); err != nil {
		return nil, termError(err, "该分类已存在", "分类别名已存在")
	}
	a.changed(c)
	return a.category(cat), nil
}

func (a *API) updateCategory(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	var p categoryParam
	if err := bind(c, &p); err != nil {
		return nil, err
	}
	cat, err := a.updateOneCategory(c, id, &p)
	if err != nil {
		return nil, err
	}
	a.changed(c)
	return a.category(cat), nil
}

func (a *API) updateOneCategory(c *gin.Context, id int32, p *categoryParam) (*store.Category, error) {
	cats, err := a.prepareCategories(c, []int32{id}, []categoryParam{*p})
	if err != nil {
		return nil, err
	}
	if err := a.st.SaveCategories(c.Request.Context(), cats...); err != nil {
		return nil, termError(err, "该分类已存在", "分类别名已存在")
	}
	return cats[0], nil
}

// prepareCategories loads and merges the categories to update; nothing is written.
func (a *API) prepareCategories(c *gin.Context, ids []int32, ps []categoryParam) ([]*store.Category, error) {
	out := make([]*store.Category, len(ps))
	for i := range ps {
		if err := ps[i].validate(); err != nil {
			return nil, err
		}
		cat, err := a.st.CategoryByID(c.Request.Context(), ids[i])
		if err != nil {
			return nil, err
		}
		ps[i].apply(cat, false)
		out[i] = cat
	}
	return out, nil
}

func (a *API) updateCategories(c *gin.Context) (any, error) {
	var ps []categoryParam
	if err := bind(c, &ps); err != nil {
		return nil, err
	}
	ids := make([]int32, len(ps))
	for i := range ps {
		if ps[i].ID == 0 {
			return nil, badRequest("分类 id 不能为空")
		}
		ids[i] = ps[i].ID
	}
	cats, err := a.prepareCategories(c, ids, ps)
	if err != nil {
		return nil, err
	}
	if err := a.st.SaveCategories(c.Request.Context(), cats...); err != nil {
		return nil, termError(err, "该分类已存在", "分类别名已存在")
	}
	out := make([]categoryDTO, len(cats))
	for i, cat := range cats {
		out[i] = a.category(cat)
	}
	a.changed(c)
	return out, nil
}

func (a *API) deleteCategory(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	if err := a.st.DeleteCategory(c.Request.Context(), id); err != nil {
		return nil, err
	}
	a.changed(c)
	return nil, nil
}

func termError(err error, exists, slugExists string) error {
	switch {
	case errors.Is(err, store.ErrExists):
		return badRequest(exists)
	case errors.Is(err, store.ErrSlugExists):
		return badRequest(slugExists)
	case errors.Is(err, store.ErrCategoryCycle):
		return badRequest("上级分类不能是自身或其子分类")
	case store.IsNotFound(err):
		return notFound("上级分类不存在")
	}
	return err
}

// ---- tags

type tagParam struct {
	Name      string  `json:"name"`
	Slug      string  `json:"slug"`
	Color     string  `json:"color"`
	Thumbnail *string `json:"thumbnail"`
}

const defaultTagColor = "#cfd3d7"

func (a *API) saveTag(create bool) func(*gin.Context) (any, error) {
	return func(c *gin.Context) (any, error) {
		var p tagParam
		if err := bind(c, &p); err != nil {
			return nil, err
		}
		if strings.TrimSpace(p.Name) == "" {
			return nil, badRequest("标签名称不能为空")
		}
		if runes(p.Name) > 255 || runes(p.Slug) > 255 || runes(p.Color) > 24 {
			return nil, badRequest("标签字段过长")
		}
		t := &store.Tag{}
		if !create {
			id, err := pathID(c, "id")
			if err != nil {
				return nil, err
			}
			if t, err = a.st.TagByID(c.Request.Context(), id); err != nil {
				return nil, err
			}
		}
		slug := p.Slug
		if strings.TrimSpace(slug) == "" {
			slug = p.Name
		}
		t.Name, t.Slug = p.Name, slugify(slug)
		if strings.TrimSpace(p.Color) == "" {
			p.Color = defaultTagColor
		}
		t.Color = sql.NullString{String: p.Color, Valid: true}
		if p.Thumbnail == nil {
			empty := ""
			p.Thumbnail = &empty
		}
		nonNull(&t.Thumbnail, p.Thumbnail)
		if err := a.st.SaveTag(c.Request.Context(), t); err != nil {
			return nil, termError(err, "该标签已存在", "标签别名已存在")
		}
		a.changed(c)
		return a.tag(t), nil
	}
}

func (a *API) deleteTag(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	t, err := a.st.TagByID(c.Request.Context(), id)
	if err != nil {
		return nil, err
	}
	if err := a.st.DeleteTag(c.Request.Context(), id); err != nil {
		return nil, err
	}
	a.changed(c)
	return a.tag(t), nil
}

// ---- menus

type menuParam struct {
	ID       int32   `json:"id"`
	Name     string  `json:"name"`
	URL      string  `json:"url"`
	Priority *int32  `json:"priority"`
	Target   *string `json:"target"`
	Icon     *string `json:"icon"`
	ParentID *int32  `json:"parentId"`
	Team     *string `json:"team"`
}

func (p *menuParam) apply(m *store.Menu, create bool) error {
	switch {
	case strings.TrimSpace(p.Name) == "":
		return badRequest("菜单名称不能为空")
	case strings.TrimSpace(p.URL) == "":
		return badRequest("菜单地址不能为空")
	case runes(p.Name) > 50 || runes(p.URL) > 1023:
		return badRequest("菜单字段过长")
	case p.Priority != nil && *p.Priority < 0:
		return badRequest("排序编号不能低于 0")
	}
	m.Name, m.URL = p.Name, p.URL
	nonNull(&m.Target, p.Target)
	nonNull(&m.Icon, p.Icon)
	nonNull(&m.Team, p.Team)
	if p.Priority != nil {
		m.Priority = sql.NullInt32{Int32: *p.Priority, Valid: true}
	}
	if p.ParentID != nil {
		m.ParentID = sql.NullInt32{Int32: *p.ParentID, Valid: true}
	}
	if create { // Menu.prePersist defaults
		def := func(v *sql.NullString, d string) {
			if !v.Valid {
				*v = sql.NullString{String: d, Valid: true}
			}
		}
		def(&m.Target, "_self")
		def(&m.Icon, "")
		def(&m.Team, "")
		if !m.Priority.Valid {
			m.Priority = sql.NullInt32{Valid: true}
		}
		if !m.ParentID.Valid {
			m.ParentID = sql.NullInt32{Valid: true}
		}
	}
	return nil
}

func (a *API) saveMenus(c *gin.Context, ps []menuParam, create bool) ([]menuDTO, error) {
	ms := make([]*store.Menu, len(ps))
	for i := range ps {
		m := &store.Menu{}
		if !create {
			var err error
			if m, err = a.st.MenuByID(c.Request.Context(), ps[i].ID); err != nil {
				return nil, err
			}
		}
		if err := ps[i].apply(m, create); err != nil {
			return nil, err
		}
		ms[i] = m
	}
	if err := a.st.SaveMenus(c.Request.Context(), ms...); err != nil {
		return nil, err
	}
	out := make([]menuDTO, len(ms))
	for i, m := range ms {
		out[i] = menu(m)
	}
	a.changed(c)
	return out, nil
}

func (a *API) createMenu(c *gin.Context) (any, error) {
	var p menuParam
	if err := bind(c, &p); err != nil {
		return nil, err
	}
	out, err := a.saveMenus(c, []menuParam{p}, true)
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

func (a *API) updateMenu(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	var p menuParam
	if err := bind(c, &p); err != nil {
		return nil, err
	}
	p.ID = id
	out, err := a.saveMenus(c, []menuParam{p}, false)
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

func (a *API) batchMenus(create bool) func(*gin.Context) (any, error) {
	return func(c *gin.Context) (any, error) {
		var ps []menuParam
		if err := bind(c, &ps); err != nil {
			return nil, err
		}
		return a.saveMenus(c, ps, create)
	}
}

func (a *API) deleteMenu(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	m, err := a.st.MenuByID(c.Request.Context(), id)
	if err != nil {
		return nil, err
	}
	if err := a.st.DeleteMenu(c.Request.Context(), id, true); err != nil {
		return nil, err
	}
	a.changed(c)
	return menu(m), nil
}

func (a *API) deleteMenus(c *gin.Context) (any, error) {
	var ids []int32
	if err := bind(c, &ids); err != nil {
		return nil, err
	}
	out := []menuDTO{}
	for _, id := range ids {
		m, err := a.st.MenuByID(c.Request.Context(), id)
		if err != nil {
			continue
		}
		if err := a.st.DeleteMenu(c.Request.Context(), id, false); err != nil {
			return nil, err
		}
		out = append(out, menu(m))
	}
	a.changed(c)
	return out, nil
}

// ---- links

type linkParam struct {
	ID          int32   `json:"id"`
	Name        string  `json:"name"`
	URL         string  `json:"url"`
	Logo        *string `json:"logo"`
	Description *string `json:"description"`
	Team        *string `json:"team"`
	Priority    *int32  `json:"priority"`
}

func (p *linkParam) apply(l *store.Link, create bool) error {
	switch {
	case strings.TrimSpace(p.Name) == "":
		return badRequest("友情链接名称不能为空")
	case strings.TrimSpace(p.URL) == "":
		return badRequest("友情链接地址不能为空")
	case !strings.HasPrefix(p.URL, "http://") && !strings.HasPrefix(p.URL, "https://"):
		return badRequest("友情链接地址格式不正确")
	case p.Priority != nil && *p.Priority < 0:
		return badRequest("排序编号不能低于 0")
	}
	l.Name, l.URL = p.Name, p.URL
	nonNull(&l.Logo, p.Logo)
	nonNull(&l.Description, p.Description)
	nonNull(&l.Team, p.Team)
	if p.Priority != nil {
		l.Priority = sql.NullInt32{Int32: *p.Priority, Valid: true}
	}
	if create {
		for _, v := range []*sql.NullString{&l.Logo, &l.Description, &l.Team} {
			if !v.Valid {
				*v = sql.NullString{Valid: true}
			}
		}
		if !l.Priority.Valid {
			l.Priority = sql.NullInt32{Valid: true}
		}
	}
	return nil
}

func (a *API) saveLinks(c *gin.Context, ps []linkParam, create bool) ([]linkDTO, error) {
	ls := make([]*store.Link, len(ps))
	for i := range ps {
		l := &store.Link{}
		if !create {
			var err error
			if l, err = a.st.LinkByID(c.Request.Context(), ps[i].ID); err != nil {
				return nil, err
			}
		}
		if err := ps[i].apply(l, create); err != nil {
			return nil, err
		}
		ls[i] = l
	}
	if err := a.st.SaveLinks(c.Request.Context(), ls...); err != nil {
		var dup *store.DuplicateError
		if errors.As(err, &dup) {
			c.AbortWithStatusJSON(http.StatusBadRequest, envelope{Status: http.StatusBadRequest,
				Message: "友情链接 " + dup.Value + " 已存在", Data: dup.Value})
			return nil, errResponded
		}
		return nil, err
	}
	out := make([]linkDTO, len(ls))
	for i, l := range ls {
		out[i] = link(l)
	}
	a.changed(c)
	return out, nil
}

func (a *API) createLink(c *gin.Context) (any, error) {
	var p linkParam
	if err := bind(c, &p); err != nil {
		return nil, err
	}
	out, err := a.saveLinks(c, []linkParam{p}, true)
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

func (a *API) updateLink(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	var p linkParam
	if err := bind(c, &p); err != nil {
		return nil, err
	}
	p.ID = id
	out, err := a.saveLinks(c, []linkParam{p}, false)
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

func (a *API) batchLinks(c *gin.Context) (any, error) {
	var ps []linkParam
	if err := bind(c, &ps); err != nil {
		return nil, err
	}
	return a.saveLinks(c, ps, false)
}

func (a *API) deleteLink(c *gin.Context) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	if err := a.st.DeleteLink(c.Request.Context(), id); err != nil {
		return nil, err
	}
	a.changed(c)
	return nil, nil
}

// ---- options, theme settings

// stringMap decodes a JSON object, rendering values like Java's value.toString().
func stringMap(c *gin.Context) (map[string]string, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	dec := json.NewDecoder(c.Request.Body)
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return nil, badRequest("参数格式错误")
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		switch x := v.(type) {
		case nil:
			return nil, badRequest("参数 " + k + " 不能为 null")
		case string:
			out[k] = x
		case bool:
			out[k] = strconv.FormatBool(x)
		case json.Number:
			out[k] = x.String()
		default:
			b, _ := json.Marshal(x)
			out[k] = string(bytes.TrimSpace(b))
		}
	}
	return out, nil
}

func (a *API) saveOptions(c *gin.Context) (any, error) {
	values, err := stringMap(c)
	if err != nil {
		return nil, err
	}
	if t, ok := values["theme"]; ok && t != themeID {
		return nil, badRequest("halo-go 只支持默认主题 " + themeID)
	}
	if err := a.st.SaveOptions(c.Request.Context(), values); err != nil {
		return nil, err
	}
	a.changed(c)
	return nil, nil
}

// saveOptionList is POST /options/saving: a JSON array of {key, value} (legacy OptionParam list).
func (a *API) saveOptionList(c *gin.Context) (any, error) {
	var ps []struct {
		Key   string  `json:"key"`
		Value *string `json:"value"`
	}
	if err := bind(c, &ps); err != nil {
		return nil, err
	}
	values := map[string]string{}
	for _, p := range ps {
		if strings.TrimSpace(p.Key) == "" || p.Value == nil {
			return nil, badRequest("参数 key 和 value 不能为空")
		}
		values[p.Key] = *p.Value
	}
	if t, ok := values["theme"]; ok && t != themeID {
		return nil, badRequest("halo-go 只支持默认主题 " + themeID)
	}
	if err := a.st.SaveOptions(c.Request.Context(), values); err != nil {
		return nil, err
	}
	a.changed(c)
	return nil, nil
}

func (a *API) saveThemeSettings(c *gin.Context) (any, error) {
	if t := c.Param("theme"); t != "" && t != themeID {
		return nil, notFound("主题不存在")
	}
	values, err := stringMap(c)
	if err != nil {
		return nil, err
	}
	if err := a.st.SaveThemeSettings(c.Request.Context(), themeID, values); err != nil {
		return nil, err
	}
	a.changed(c)
	return nil, nil
}

// ---- profile

type profileParam struct {
	Username    string  `json:"username"`
	Nickname    string  `json:"nickname"`
	Email       string  `json:"email"`
	Avatar      *string `json:"avatar"`
	Description *string `json:"description"`
}

func (a *API) updateProfile(c *gin.Context) (any, error) {
	var p profileParam
	if err := bind(c, &p); err != nil {
		return nil, err
	}
	switch {
	case strings.TrimSpace(p.Username) == "" || runes(p.Username) > 50:
		return nil, badRequest("用户名不能为空且不超过 50 个字符")
	case strings.TrimSpace(p.Nickname) == "" || runes(p.Nickname) > 255:
		return nil, badRequest("用户昵称不能为空")
	case strings.TrimSpace(p.Email) == "" || runes(p.Email) > 127:
		return nil, badRequest("电子邮件地址不能为空")
	}
	if _, err := mail.ParseAddress(p.Email); err != nil {
		return nil, badRequest("电子邮件地址的格式不正确")
	}
	u, err := a.st.UserByID(c.Request.Context(), currentUser(c))
	if err != nil {
		return nil, err
	}
	u.Username, u.Nickname = p.Username, p.Nickname
	u.Email = sql.NullString{String: p.Email, Valid: true}
	nonNull(&u.Avatar, p.Avatar)
	nonNull(&u.Description, p.Description)
	if err := a.st.UpdateProfile(c.Request.Context(), u); err != nil {
		return nil, err
	}
	a.changed(c)
	return user(u), nil
}

type passwordParam struct {
	OldPassword string `json:"oldPassword"`
	NewPassword string `json:"newPassword"`
}

func (a *API) updatePassword(c *gin.Context) {
	var p passwordParam
	if err := bind(c, &p); err != nil || p.OldPassword == "" || p.NewPassword == "" {
		fail(c, http.StatusBadRequest, "密码不能为空")
		return
	}
	if p.OldPassword == p.NewPassword {
		fail(c, http.StatusBadRequest, "新密码和旧密码不能相同")
		return
	}
	if runes(p.NewPassword) < 8 {
		fail(c, http.StatusBadRequest, "密码至少 8 个字符")
		return
	}
	if runes(p.NewPassword) > 100 {
		fail(c, http.StatusBadRequest, "密码的字符长度不能超过 100")
		return
	}
	if len(p.NewPassword) > 72 { // bcrypt limit; legacy jBCrypt silently truncated
		fail(c, http.StatusBadRequest, "密码过长：最多 72 字节")
		return
	}
	u, err := a.st.UserByID(c.Request.Context(), currentUser(c))
	if err != nil {
		fail(c, http.StatusInternalServerError, "服务器内部错误")
		return
	}
	bcrypt1 <- struct{}{}
	mismatch := bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(p.OldPassword)) != nil
	var hash []byte
	if !mismatch {
		hash, err = bcrypt.GenerateFromPassword([]byte(p.NewPassword), bcrypt.DefaultCost)
	}
	<-bcrypt1
	if mismatch {
		fail(c, http.StatusBadRequest, "旧密码错误") // legacy echoed the submitted password; we do not
		return
	}
	if err == nil {
		err = a.st.SetPassword(c.Request.Context(), u.ID, string(hash))
	}
	if err != nil {
		fail(c, http.StatusInternalServerError, "服务器内部错误")
		return
	}
	a.sessions.revokeUser(u.ID) // stolen tokens must not outlive a password change
	c.JSON(http.StatusOK, envelope{Status: http.StatusOK, Message: "密码修改成功"})
}
