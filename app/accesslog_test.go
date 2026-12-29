package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/nmvalera/go-utils/net/http/accesslog"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestMainAccessLog(t *testing.T) {
	const userPath = "/users/{id}"
	const unmatched = "unmatched"
	a := newTestApp(t)
	core, logs := observer.New(zap.InfoLevel)
	a.logger = zap.New(core)
	a.mainRouter.HandleFunc(userPath, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("deny") != "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		accesslog.AddFields(r.Context(), zap.String("principal_id", "local"))
		accesslog.AddFields(r.Context(), zap.String("organization_id", "org"))
		w.WriteHeader(http.StatusNoContent)
	}).Methods(http.MethodGet)
	handler := a.instrumentMiddleware().Then(a.mainRouter)
	accesslog.AddFields(context.Background(), zap.String("outside", "ignored"))
	for _, tc := range []struct {
		method, url, path string
		status            int
	}{
		{"GET", "/users/private-value?code=private-code&state=private-state", userPath, 204},
		{"GET", "/users/private-value?deny=true", userPath, 403},
		{"POST", "/users/private-value", unmatched, 405},
		{"GET", "/private-path?token=private-token", unmatched, 404},
	} {
		req := httptest.NewRequest(tc.method, tc.url, http.NoBody)
		req.Header.Set("Authorization", "Bearer private-auth")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		require.Equal(t, tc.status, rec.Code)
		entries := logs.TakeAll()
		require.Len(t, entries, 1)
		require.Equal(t, "HTTP request", entries[0].Message)
		fields := entries[0].ContextMap()
		require.NotContains(t, fmt.Sprint(fields), "private")
		require.Equal(t, tc.path, fields["Path"])
		require.Equal(t, int64(tc.status), fields["StatusCode"])
		require.Equal(t, tc.method, fields["Method"])
		require.Contains(t, fields, "Latency")
		require.Contains(t, fields, "BodySize")
		if tc.status == http.StatusNoContent {
			require.Equal(t, "local", fields["principal_id"])
			require.Equal(t, "org", fields["organization_id"])
		} else {
			require.NotContains(t, fields, "principal_id")
			require.NotContains(t, fields, "organization_id")
		}
	}
}

func TestConcurrentAccessFields(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	handler := accesslog.Middleware(zap.New(core))(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Add(1)
			go func() { defer wg.Done(); accesslog.AddFields(r.Context(), zap.Int(fmt.Sprintf("field_%d", i), i)) }()
		}
		wg.Wait()
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/private", http.NoBody))
	entries := logs.All()
	require.Len(t, entries, 1)
	fields := entries[0].ContextMap()
	require.Equal(t, int64(http.StatusOK), fields["StatusCode"])
	for i := range 8 {
		require.Equal(t, int64(i), fields[fmt.Sprintf("field_%d", i)])
	}
}
