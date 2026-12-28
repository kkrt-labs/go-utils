package jsonrpcws

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/nmvalera/go-utils/jsonrpc"
	"github.com/stretchr/testify/require"
)

func connectedPeer(t *testing.T) (*Peer, *websocket.Conn) {
	t.Helper()
	const auth = "Bearer fixture"
	conns := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != auth {
			http.Error(w, "missing header", http.StatusUnauthorized)
			return
		}
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err == nil {
			conns <- conn
		}
	}))
	t.Cleanup(server.Close)
	cfg := new(Config).SetDefault()
	cfg.Client.Dialer.Header = http.Header{"Authorization": {auth}}
	p, err := NewPeer("ws"+strings.TrimPrefix(server.URL, "http"), cfg)
	require.NoError(t, err)
	require.NoError(t, p.Start(t.Context()))
	conn := <-conns
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(3*time.Second)))
	t.Cleanup(func() {
		_ = conn.Close()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = p.Stop(ctx)
	})
	return p, conn
}

func readText(t *testing.T, conn *websocket.Conn, want string) {
	t.Helper()
	kind, b, err := conn.ReadMessage()
	require.NoError(t, err)
	require.Equal(t, websocket.TextMessage, kind)
	require.JSONEq(t, want, string(b))
}

func TestPeerBidirectional(t *testing.T) {
	p, conn := connectedPeer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	var result string
	go func() { done <- p.Call(ctx, &jsonrpc.Request{ID: 1, Method: "start"}, &result) }()
	readText(t, conn, `{"id":1,"method":"start"}`)
	err := p.Call(ctx, &jsonrpc.Request{ID: 1, Method: "duplicate", Params: "private fixture"}, nil)
	require.ErrorContains(t, err, "duplicate request ID")
	require.NotContains(t, err.Error(), "private fixture")
	for _, raw := range []string{`{"method":"progress","params":{"n":1}}`, `{"id":1,"method":"ask"}`} {
		require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(raw)))
	}
	receive := func() *jsonrpc.RequestMsg {
		select {
		case msg := <-p.Requests():
			return msg
		case <-ctx.Done():
			t.Fatal("missing inbound message")
			return nil
		}
	}
	event := receive()
	require.Nil(t, event.ID)
	require.Equal(t, "progress", event.Method)
	require.JSONEq(t, `{"n":1}`, string(event.Params))
	req := receive()
	require.Equal(t, "ask", req.Method)
	require.NoError(t, p.Reply(ctx, req, true, nil))
	readText(t, conn, `{"id":1,"result":true}`)
	require.NoError(t, conn.WriteJSON(json.RawMessage(`{"id":1,"result":"ok"}`)))
	require.NoError(t, <-done)
	require.Equal(t, "ok", result)
	require.NoError(t, p.Notify(ctx, &jsonrpc.Request{Method: "ready"}))
	readText(t, conn, `{"method":"ready"}`)
	require.Error(t, p.Reply(ctx, event, nil, nil))
}

func TestPeerErrorAndNull(t *testing.T) {
	p, conn := connectedPeer(t)
	req := &jsonrpc.RequestMsg{Version: "2.0", ID: "abc", Method: "ask"}
	require.NoError(t, p.Reply(t.Context(), req, nil, &jsonrpc.ErrorMsg{Code: -32601, Message: "unknown"}))
	readText(t, conn, `{"jsonrpc":"2.0","id":"abc","error":{"code":-32601,"message":"unknown"}}`)
	require.NoError(t, p.Reply(t.Context(), req, nil, nil))
	readText(t, conn, `{"jsonrpc":"2.0","id":"abc","result":null}`)
}
