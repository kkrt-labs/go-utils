package accesslog_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nmvalera/go-utils/net/http/accesslog"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestStreamingResponse(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	handler := accesslog.Middleware(zap.New(core))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, exists := w.(http.Hijacker)
		require.False(t, exists)
		w.WriteHeader(http.StatusAccepted)
		_, err := io.WriteString(w, "private")
		require.NoError(t, err)
		require.NoError(t, http.NewResponseController(w).Flush())
		_, err = w.Write([]byte("-body"))
		require.NoError(t, err)
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/private?token=private", http.NoBody)
	handler.ServeHTTP(rec, req)
	require.True(t, rec.Flushed)
	require.Equal(t, "private-body", rec.Body.String())
	entries := logs.All()
	require.Len(t, entries, 1)
	fields := entries[0].ContextMap()
	require.Equal(t, int64(http.StatusAccepted), fields["StatusCode"])
	require.Equal(t, int64(rec.Body.Len()), fields["BodySize"])
	require.Equal(t, "", fields["RouterName"])
	require.Contains(t, fields, "TimeStamp")
	require.NotContains(t, fmt.Sprint(fields), "private")
}

func TestClientIP(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	handler := accesslog.Middleware(zap.New(core))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for _, tc := range []struct{ forwarded, real, want string }{
		{"192.0.2.1, 192.0.2.2", "192.0.2.3", "192.0.2.1"},
		{"invalid", "[2001:db8::1]", "2001:db8::1"},
		{"", "not-an-address", "2001:db8::2"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
		req.RemoteAddr = "[2001:db8::2]:443"
		req.Header.Set("X-Forwarded-For", tc.forwarded)
		req.Header.Set("X-Real-IP", tc.real)
		handler.ServeHTTP(httptest.NewRecorder(), req)
		entries := logs.TakeAll()
		require.Len(t, entries, 1)
		require.Equal(t, tc.want, entries[0].ContextMap()["ClientIP"])
	}
}
