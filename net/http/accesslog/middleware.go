// Package accesslog enriches the main HTTP entrypoint's access log.
package accesslog

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/felixge/httpsnoop"
	"github.com/gorilla/mux"
	"go.uber.org/zap"
)

const unmatchedPath = "unmatched"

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
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			e := &entry{path: unmatchedPath}
			ctx := context.WithValue(r.Context(), contextKey{}, e)
			metrics := httpsnoop.CaptureMetrics(next, w, r.WithContext(ctx))

			e.mu.Lock()
			path, fields := e.path, e.fields
			e.mu.Unlock()

			logger.With(fields...).Info("HTTP request",
				zap.String("RouterName", ""),
				zap.Time("TimeStamp", time.Now()),
				zap.Int("StatusCode", metrics.Code),
				zap.Duration("Latency", metrics.Duration),
				zap.String("ClientIP", clientIP(r)),
				zap.String("Method", r.Method),
				zap.String("Path", path),
				zap.Int64("BodySize", metrics.Written),
			)
		})
	}
}

// Preserve the previous logger's address precedence. Forwarded addresses
// are unverified and must never be used for authorization.
func clientIP(r *http.Request) string {
	for _, header := range []string{"X-Forwarded-For", "X-Real-IP"} {
		first, _, _ := strings.Cut(r.Header.Get(header), ",")
		ip := strings.Trim(strings.TrimSpace(first), "[]")
		if net.ParseIP(ip) != nil {
			return ip
		}
	}
	host, _, _ := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	return net.ParseIP(host).String()
}
