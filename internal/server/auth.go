package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/NotWaste/halo-go/internal/blog"
)

const (
	grantTTL    = 24 * time.Hour
	grantPrefix = "halo_auth_"
)

// grants signs per-resource access cookies: value = expiry "." HMAC(key, kind|id|expiry|secret).
// Binding the current password into the MAC means a password change revokes every grant.
type grants struct {
	key    []byte
	secure bool
}

func (g grants) cookieName(kind blog.Resource, id int32) string {
	return grantPrefix + string(kind[0]) + strconv.Itoa(int(id))
}

func (g grants) mac(kind blog.Resource, id int32, exp int64, secret string) string {
	h := hmac.New(sha256.New, g.key)
	h.Write([]byte(string(kind) + "|" + strconv.Itoa(int(id)) + "|" + strconv.FormatInt(exp, 10) + "|"))
	h.Write([]byte(secret))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

func (g grants) issue(w http.ResponseWriter, gr *blog.Grant, https bool) {
	exp := time.Now().Add(grantTTL).Unix()
	http.SetCookie(w, &http.Cookie{
		Name:     g.cookieName(gr.Kind, gr.ID),
		Value:    strconv.FormatInt(exp, 10) + "." + g.mac(gr.Kind, gr.ID, exp, gr.Secret),
		Path:     "/",
		MaxAge:   int(grantTTL.Seconds()),
		HttpOnly: true,
		Secure:   g.secure || https,
		SameSite: http.SameSiteLaxMode,
	})
}

// requestGrants implements blog.Authorizer for one request.
type requestGrants struct {
	g grants
	r *http.Request
}

func (rg requestGrants) Allowed(kind blog.Resource, id int32, secret string) bool {
	c, err := rg.r.Cookie(rg.g.cookieName(kind, id))
	if err != nil {
		return false
	}
	expStr, sig, ok := strings.Cut(c.Value, ".")
	if !ok {
		return false
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || time.Now().Unix() > exp || exp > time.Now().Add(grantTTL+time.Minute).Unix() {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(rg.g.mac(kind, id, exp, secret)))
}
