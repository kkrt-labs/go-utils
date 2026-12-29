// Package accesslog enriches the main HTTP entrypoint's access log.
package accesslog

import (
	"context"
	"net/http"
	"sync"

	"github.com/MadAppGang/httplog"
	httplogzap "github.com/MadAppGang/httplog/zap"
	"github.com/gorilla/mux"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

const unmatchedPath = "unmatched"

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

// RouteTemplate runs inside mux, where the matched route is available.
// The outer logger also covers requests rejected before routing.
func RouteTemplate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e := fromContext(r.Context())
		if route := mux.CurrentRoute(r); e != nil && route != nil {
			if path, err := route.GetPathTemplate(); err == nil && path != "" {
				e.mu.Lock()
				e.path = path
				e.mu.Unlock()
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Middleware emits one entry after each request. Register RouteTemplate on
// the mux router to capture path patterns without exposing URL parameters.
func Middleware(logger *zap.Logger) func(http.Handler) http.Handler {
	record := httplog.LoggerWithConfig(httplog.LoggerConfig{
		Formatter: func(params httplog.LogFormatterParams) string {
			e := fromContext(params.Request.Context())
			// httplog supplies the raw path and query. Replace both before formatting.
			params.Path = unmatchedPath
			// net/http implicitly sends 200 when a handler returns without writing.
			if params.StatusCode == 0 {
				params.StatusCode = http.StatusOK
			}
			l := logger
			if e != nil {
				e.mu.Lock()
				params.Path = e.path
				fields := e.fields
				e.mu.Unlock()
				l = l.With(fields...)
			}
			return httplogzap.ZapLogger(l, zapcore.InfoLevel, "HTTP request")(params)
		},
	})
	return func(next http.Handler) http.Handler {
		logged := record(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), contextKey{}, &entry{path: unmatchedPath})
			logged.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
