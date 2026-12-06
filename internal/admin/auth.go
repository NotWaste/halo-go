package admin

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"github.com/NotWaste/halo-go/internal/store"
)

const tokenHeader = "Admin-Authorization"

// dummyHash equalizes timing for unknown users.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("halo-go-dummy"), bcrypt.DefaultCost)

type loginParam struct {
	Username string  `json:"username"`
	Password string  `json:"password"`
	Authcode *string `json:"authcode"`
}

const (
	loginWindow     = 15 * time.Minute
	loginMaxFails   = 5  // per account
	loginMaxIP      = 20 // per client address (all clients share one address behind a reverse proxy)
	loginMaxAccount = 60 // all clients together, per 15 minutes
	maxGuardKeys    = 10000
)

// loginGuard reserves an attempt before the expensive check, so concurrent requests cannot exceed the limit.
// Successful logins release their reservation.
type loginGuard struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

var (
	guard   = &loginGuard{hits: map[string][]time.Time{}}
	bcrypt1 = make(chan struct{}, 1) // one bcrypt at a time on a 2-core box
)

func (g *loginGuard) recent(key string, now time.Time) []time.Time {
	cut := now.Add(-loginWindow)
	kept := g.hits[key][:0]
	for _, t := range g.hits[key] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(g.hits, key)
		return nil
	}
	g.hits[key] = kept
	return kept
}

// reserve records an attempt for both keys unless either is over its limit.
func (g *loginGuard) reserve(account, ip string) bool {
	now := time.Now()
	g.mu.Lock()
	defer g.mu.Unlock()
	acct := "u:" + ip + "|" + account // per client: anonymous clients cannot lock the owner out everywhere
	global := "a:" + account          // looser account-wide cap against distributed guessing
	if len(g.recent(acct, now)) >= loginMaxFails || len(g.recent("ip:"+ip, now)) >= loginMaxIP ||
		len(g.recent(global, now)) >= loginMaxAccount {
		return false
	}
	if len(g.hits) >= maxGuardKeys {
		for k := range g.hits {
			g.recent(k, now)
		}
		if len(g.hits) >= maxGuardKeys {
			return false
		}
	}
	g.hits[acct] = append(g.hits[acct], now)
	g.hits[global] = append(g.hits[global], now)
	g.hits["ip:"+ip] = append(g.hits["ip:"+ip], now)
	return true
}

// release forgets an account's attempts and this request's IP reservation after a successful login.
func (g *loginGuard) release(account, ip string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.hits, "u:"+ip+"|"+account)
	if h := g.hits["a:"+account]; len(h) > 0 {
		g.hits["a:"+account] = h[:len(h)-1]
	}
	if h := g.hits["ip:"+ip]; len(h) > 0 {
		g.hits["ip:"+ip] = h[:len(h)-1]
	}
}

func userDisabled(u *store.User) bool {
	return u.ExpireTime.Valid && u.ExpireTime.Time.After(time.Now())
}

// authenticate checks credentials as legacy AdminServiceImpl does (username or email, bcrypt).
func (a *API) authenticate(c *gin.Context) (*store.User, error) {
	var p loginParam
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
	if err := c.ShouldBindJSON(&p); err != nil || p.Username == "" || p.Password == "" {
		return nil, badRequest("用户名或者密码不能为空")
	}
	account := strings.ToLower(strings.TrimSpace(p.Username))
	if !guard.reserve(account, ClientKey(c.ClientIP())) {
		return nil, &apiError{http.StatusTooManyRequests, "登录失败次数过多，请稍后再试"}
	}
	u, err := a.st.UserByLogin(c.Request.Context(), p.Username)
	if err != nil && !store.IsNotFound(err) {
		return nil, err
	}
	hash := dummyHash
	if u != nil {
		hash = []byte(u.Password)
	}
	select {
	case bcrypt1 <- struct{}{}:
	case <-c.Request.Context().Done():
		return nil, c.Request.Context().Err()
	}
	mismatch := bcrypt.CompareHashAndPassword(hash, []byte(p.Password)) != nil
	<-bcrypt1
	if mismatch || u == nil {
		return nil, badRequest("用户名或者密码不正确")
	}
	if userDisabled(u) { // only revealed to someone who knows the password
		return nil, &apiError{http.StatusForbidden, "账号已被停用，请稍后再试"}
	}
	if u.MFAType != 0 {
		// MFA is not implemented; refusing is safer than skipping the second factor.
		return nil, &apiError{http.StatusForbidden, "该账号启用了两步验证，halo-go 暂不支持"}
	}
	guard.release(account, ClientKey(c.ClientIP()))
	return u, nil
}

func (a *API) precheck(c *gin.Context) (any, error) {
	if _, err := a.authenticate(c); err != nil {
		return nil, err
	}
	return gin.H{"needMFACode": false}, nil
}

func (a *API) login(c *gin.Context) (any, error) {
	u, err := a.authenticate(c)
	if err != nil {
		return nil, err
	}
	return a.sessions.issue(u.ID)
}

func (a *API) refresh(c *gin.Context) {
	token := c.Param("token")
	allowed := false
	if uid, ok := a.sessions.refreshOwner(token); ok {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		u, err := a.st.UserByID(ctx, uid)
		cancel()
		if err != nil && !store.IsNotFound(err) {
			// keep the refresh token: a database hiccup must not log the admin out
			fail(c, http.StatusServiceUnavailable, "服务暂时不可用，请稍后重试")
			return
		}
		allowed = err == nil && !userDisabled(u)
	}
	pair, rotated, err := a.sessions.rotate(token, allowed)
	if err != nil {
		fail(c, http.StatusInternalServerError, "服务器内部错误")
		return
	}
	if !rotated {
		// data carries the refresh token so the SPA clears its stored credentials (legacy behaviour).
		c.AbortWithStatusJSON(http.StatusBadRequest, envelope{Status: http.StatusBadRequest, Message: "登录状态已失效，请重新登录", Data: token})
		return
	}
	ok(c, pair)
}

func (a *API) logout(c *gin.Context) (any, error) {
	a.sessions.revokeUser(currentUser(c))
	return nil, nil
}

// requireAuth rejects requests without a valid access token; the SPA refreshes on status 401.
func (a *API) requireAuth(c *gin.Context) {
	uid, ok := a.sessions.user(c.GetHeader(tokenHeader))
	if !ok {
		fail(c, http.StatusUnauthorized, "未登录，请登录后访问")
		return
	}
	c.Set("uid", uid)
	c.Header("Cache-Control", "no-store")
	timeout := 30 * time.Second
	if strings.HasPrefix(c.FullPath(), "/api/admin/attachments/upload") {
		timeout = 15 * time.Minute // slow links and image decoding
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
	defer cancel()
	c.Request = c.Request.WithContext(ctx)
	c.Next()
}

func currentUser(c *gin.Context) int32 { return c.GetInt32("uid") }
