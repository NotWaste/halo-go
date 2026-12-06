package blog

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// visits buffers post/sheet view counts and flushes them periodically, like legacy's visit event queue.
type visits struct {
	mu sync.Mutex
	m  map[int32]int64
}

const maxVisitKeys = 10000

type noVisitKey struct{}

// WithoutVisit marks a request (e.g. HEAD) that must not count as a page view.
func WithoutVisit(ctx context.Context) context.Context {
	return context.WithValue(ctx, noVisitKey{}, true)
}

func (b *Blog) visit(ctx context.Context, id int32) {
	if ctx.Value(noVisitKey{}) == nil {
		b.visits.add(id)
	}
}

func (v *visits) add(id int32) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.m == nil {
		v.m = map[int32]int64{}
	}
	if len(v.m) < maxVisitKeys || v.m[id] > 0 {
		v.m[id]++
	}
}

// restore puts back counts whose flush failed (the update runs in one transaction, so nothing was applied).
func (v *visits) restore(m map[int32]int64) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.m == nil {
		v.m = map[int32]int64{}
	}
	for id, n := range m {
		if _, ok := v.m[id]; ok || len(v.m) < maxVisitKeys {
			v.m[id] += n
		}
	}
}

func (v *visits) take() map[int32]int64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	m := v.m
	v.m = nil
	return m
}

// CountVisits flushes buffered view counts every interval and once more when ctx ends.
func (b *Blog) CountVisits(ctx context.Context, every time.Duration, log *slog.Logger) {
	flush := func() {
		pending := b.visits.take()
		if len(pending) == 0 {
			return
		}
		fctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := b.st.AddVisits(fctx, pending); err != nil {
			b.visits.restore(pending)
			log.Warn("flush visits; will retry", "err", err, "posts", len(pending))
		}
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			flush()
			return
		case <-t.C:
			flush()
		}
	}
}
