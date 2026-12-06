package blog

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

const previewTTL = 10 * time.Minute

// previews are short-lived admin preview tokens bound to one post, like legacy's cached preview token.
type previews struct {
	mu sync.Mutex
	m  map[string]previewGrant
}

type previewGrant struct {
	postID  int32
	expires time.Time
}

// IssuePreview returns a token that lets the front end render the latest draft of postID.
func (b *Blog) IssuePreview(postID int32) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(buf)
	now := time.Now()
	b.previews.mu.Lock()
	defer b.previews.mu.Unlock()
	if b.previews.m == nil {
		b.previews.m = map[string]previewGrant{}
	}
	for k, v := range b.previews.m {
		if now.After(v.expires) {
			delete(b.previews.m, k)
		}
	}
	if len(b.previews.m) >= 1000 {
		return "", errTooManyPreviews
	}
	b.previews.m[tok] = previewGrant{postID: postID, expires: now.Add(previewTTL)}
	return tok, nil
}

func (b *Blog) previewExists(token string) bool {
	b.previews.mu.Lock()
	defer b.previews.mu.Unlock()
	g, ok := b.previews.m[token]
	return ok && time.Now().Before(g.expires)
}

func (b *Blog) previewAllowed(token string, postID int32) bool {
	b.previews.mu.Lock()
	defer b.previews.mu.Unlock()
	g, ok := b.previews.m[token]
	return ok && g.postID == postID && time.Now().Before(g.expires)
}
