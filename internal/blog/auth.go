package blog

import (
	"context"
	"crypto/subtle"
	"html/template"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/NotWaste/halo-go/internal/store"
	"github.com/NotWaste/halo-go/internal/theme"
)

type Resource string

const (
	ResourcePost     Resource = "post"
	ResourceCategory Resource = "category"
)

// Authorizer reports whether the visitor holds a grant for a protected resource.
// The secret is the password currently protecting it, so a password change revokes old grants.
type Authorizer interface {
	Allowed(kind Resource, id int32, secret string) bool
}

// Grant is a successful password check, to be persisted by the HTTP layer.
type Grant struct {
	Kind     Resource
	ID       int32
	Secret   string
	Redirect string
}

func trustedHTML(s string) template.HTML { return template.HTML(s) }

// categorySecret returns the password of the category or its nearest protected ancestor.
func (b *Blog) categorySecret(ctx context.Context, c *store.Category) (string, error) {
	seen := map[int32]bool{}
	for c != nil && !seen[c.ID] {
		if strings.TrimSpace(c.Password.String) != "" {
			return c.Password.String, nil
		}
		seen[c.ID] = true
		if !c.ParentID.Valid || c.ParentID.Int32 == 0 {
			return "", nil
		}
		parent, err := b.st.CategoryByID(ctx, c.ParentID.Int32)
		if store.IsNotFound(err) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		c = parent
	}
	return "", nil
}

// protectedCategories returns the post's categories that are password protected, with their secrets.
func (b *Blog) protectedCategories(ctx context.Context, postID int32) (map[int32]string, error) {
	cats, err := b.st.CategoriesByPost(ctx, postID)
	if err != nil {
		return nil, err
	}
	out := map[int32]string{}
	for i := range cats {
		secret, err := b.categorySecret(ctx, &cats[i])
		if err != nil {
			return nil, err
		}
		if secret != "" {
			out[cats[i].ID] = secret
		}
	}
	return out, nil
}

// postSecret is the post's own password, or else all protected categories' passwords,
// so changing any of them revokes grants issued for the post.
func postSecret(p *store.Post, cats map[int32]string) string {
	if strings.TrimSpace(p.Password.String) != "" {
		return p.Password.String
	}
	var b strings.Builder
	for _, id := range slices.Sorted(maps.Keys(cats)) {
		b.WriteString(strconv.Itoa(int(id)) + ":" + strconv.Itoa(len(cats[id])) + ":" + cats[id] + ";")
	}
	return b.String()
}

func (b *Blog) postAllowed(ctx context.Context, p *store.Post, auth Authorizer) (bool, error) {
	cats, err := b.protectedCategories(ctx, p.ID)
	if err != nil {
		return false, err
	}
	if secret := postSecret(p, cats); secret == "" || auth.Allowed(ResourcePost, p.ID, secret) {
		return true, nil
	}
	// A post with its own password is only unlocked by that password, never by a category grant
	// (legacy Halo let category grants bypass it).
	if strings.TrimSpace(p.Password.String) != "" {
		return false, nil
	}
	for id, secret := range cats {
		if auth.Allowed(ResourceCategory, id, secret) {
			return true, nil
		}
	}
	return false, nil
}

// Authenticate checks a submitted password. It returns a grant on success, or the password page to re-render.
func (b *Blog) Authenticate(ctx context.Context, kind, slug, password string) (*Grant, *theme.PasswordPage, error) {
	s := b.site.Load()
	retry := &theme.PasswordPage{Site: s.view, EncryptType: kind, Slug: slug, Error: "密码不正确"}
	switch Resource(kind) {
	case ResourcePost:
		p, err := b.st.PostBySlug(ctx, slug)
		if store.IsNotFound(err) || err == nil && p.Status != store.StatusIntimate {
			return nil, nil, ErrNotFound
		}
		if err != nil {
			return nil, nil, err
		}
		cats, err := b.protectedCategories(ctx, p.ID)
		if err != nil {
			return nil, nil, err
		}
		candidates := []string{p.Password.String}
		if strings.TrimSpace(p.Password.String) == "" {
			candidates = candidates[:0]
			for _, id := range slices.Sorted(maps.Keys(cats)) {
				candidates = append(candidates, cats[id])
			}
		}
		secret := postSecret(p, cats)
		if secret == "" {
			return &Grant{Kind: ResourcePost, ID: p.ID, Redirect: s.link("archives", url.PathEscape(p.Slug))}, nil, nil
		}
		for _, c := range candidates {
			if equal(c, password) {
				return &Grant{Kind: ResourcePost, ID: p.ID, Secret: secret, Redirect: s.link("archives", url.PathEscape(p.Slug))}, nil, nil
			}
		}
		return nil, retry, nil
	case ResourceCategory:
		c, err := b.st.CategoryBySlug(ctx, slug)
		if store.IsNotFound(err) {
			return nil, nil, ErrNotFound
		}
		if err != nil {
			return nil, nil, err
		}
		secret, err := b.categorySecret(ctx, c)
		if err != nil {
			return nil, nil, err
		}
		redirect := s.link("categories", url.PathEscape(c.Slug))
		if secret == "" {
			return &Grant{Kind: ResourceCategory, ID: c.ID, Redirect: redirect}, nil, nil
		}
		if equal(secret, password) {
			return &Grant{Kind: ResourceCategory, ID: c.ID, Secret: secret, Redirect: redirect}, nil, nil
		}
		return nil, retry, nil
	}
	return nil, nil, ErrNotFound
}

func equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
