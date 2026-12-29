package accesslog

import (
	"context"
	"sync"

	"go.uber.org/zap"
)

type contextKey struct{}

type entry struct {
	mu     sync.Mutex
	path   string
	fields []zap.Field
}

func fromContext(ctx context.Context) *entry {
	e, _ := ctx.Value(contextKey{}).(*entry)
	return e
}

// AddFields adds trusted fields to this request's completion log. It does
// nothing outside Middleware. Never pass credentials or raw request data.
func AddFields(ctx context.Context, fields ...zap.Field) {
	if e := fromContext(ctx); e != nil {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.fields = append(e.fields, fields...)
	}
}
