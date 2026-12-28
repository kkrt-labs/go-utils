package jsonrpcws

import (
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/gorilla/websocket"
	"github.com/nmvalera/go-utils/jsonrpc"
	ws "github.com/nmvalera/go-utils/websocket"
)

// Peer exchanges JSON-RPC text frames in both directions. An empty version
// omits the jsonrpc field. Start a Requests consumer before making calls.
type Peer struct{ *Client }

// NewPeer creates a peer. Call Start before sending messages.
func NewPeer(addr string, cfg *Config) (*Peer, error) {
	socket, err := ws.NewClient(addr, cfg.Client, decodeFrame)
	if err != nil {
		return nil, err
	}
	c := NewFromClient(socket)
	c.requests = make(chan *jsonrpc.RequestMsg)
	return &Peer{c}, nil
}

func decodeFrame(r io.Reader) (any, error) {
	var frame struct {
		jsonrpc.RequestMsg
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	dec := json.NewDecoder(r)
	dec.UseNumber()
	if err := dec.Decode(&frame); err != nil {
		return nil, err
	}
	if frame.Method != "" {
		return &frame.RequestMsg, nil
	}
	return &jsonrpc.ResponseMsg{ID: frame.ID, Version: frame.Version, Result: frame.Result, Error: frame.Error}, nil
}

// Requests delivers server requests and notifications (nil ID) in order.
// Drain continuously, as blocking here also delays responses. Stop closes it.
func (p *Peer) Requests() <-chan *jsonrpc.RequestMsg { return p.requests }

// Notify sends a notification without expecting a response.
func (p *Peer) Notify(ctx context.Context, r *jsonrpc.Request) error {
	if r == nil || r.ID != nil {
		return errors.New("expected notification without ID")
	}
	return p.sendRequest(ctx, r)
}

func (c *Client) sendRequest(ctx context.Context, r *jsonrpc.Request) error {
	return c.sendText(ctx, struct {
		Version string `json:"jsonrpc,omitempty"`
		Method  string `json:"method"`
		ID      any    `json:"id,omitempty"`
		Params  any    `json:"params,omitempty"`
	}{r.Version, r.Method, r.ID, r.Params})
}

// Reply sends either a result (including null) or an error to a server request.
func (p *Peer) Reply(ctx context.Context, r *jsonrpc.RequestMsg, result any, rpcErr *jsonrpc.ErrorMsg) error {
	if r == nil || r.ID == nil {
		return errors.New("cannot reply to notification")
	}
	if rpcErr != nil && result != nil {
		return errors.New("cannot send both result and error")
	}
	response := struct {
		Version string            `json:"jsonrpc,omitempty"`
		ID      any               `json:"id"`
		Result  *any              `json:"result,omitempty"`
		Error   *jsonrpc.ErrorMsg `json:"error,omitempty"`
	}{Version: r.Version, ID: r.ID, Error: rpcErr}
	if rpcErr == nil {
		response.Result = &result
	}
	return p.sendText(ctx, response)
}

func (c *Client) sendText(ctx context.Context, v any) error {
	return c.client.SendMessage(ctx, websocket.TextMessage, func(w io.Writer) error { return json.NewEncoder(w).Encode(v) })
}
