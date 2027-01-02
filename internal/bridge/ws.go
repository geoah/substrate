package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

const (
	wsPingInterval = 20 * time.Second
	wsPongWait     = 45 * time.Second
	wsWriteWait    = 15 * time.Second
	wsMaxMessage   = 4 << 20
)

// WSConn adapts a server-accepted WebSocket into a multiplexed JSON RPC Conn.
type WSConn struct {
	ws      *websocket.Conn
	writeMu sync.Mutex

	mu      sync.Mutex
	pending map[string]chan Response
	closed  bool
	done    chan struct{}
	once    sync.Once
	seq     atomic.Int64
}

// NewWSConn wraps an upgraded WebSocket connection and starts its reader and
// keepalive loops. Close terminates both loops and fails all in-flight calls.
func NewWSConn(ws *websocket.Conn) *WSConn {
	ws.SetReadLimit(wsMaxMessage)
	c := &WSConn{
		ws:      ws,
		pending: map[string]chan Response{},
		done:    make(chan struct{}),
	}
	_ = ws.SetReadDeadline(time.Now().Add(wsPongWait))
	ws.SetPongHandler(func(string) error {
		return ws.SetReadDeadline(time.Now().Add(wsPongWait))
	})
	go c.readLoop()
	go c.pingLoop()
	return c
}

func (c *WSConn) Done() <-chan struct{} { return c.done }

func (c *WSConn) Close() error {
	var err error
	c.once.Do(func() {
		c.mu.Lock()
		c.closed = true
		pending := c.pending
		c.pending = map[string]chan Response{}
		c.mu.Unlock()
		for _, ch := range pending {
			close(ch)
		}
		close(c.done)
		err = c.ws.Close()
	})
	return err
}

func (c *WSConn) Call(ctx context.Context, op string, payload, out any) error {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("bridge encode %s: %w", op, err)
		}
		raw = b
	}
	id := fmt.Sprintf("req-%d", c.seq.Add(1))
	ch := make(chan Response, 1)

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errors.New("bridge connection closed")
	}
	c.pending[id] = ch
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	req := Request{ID: id, Op: op, Payload: raw}
	if err := c.writeJSON(req); err != nil {
		_ = c.Close()
		return fmt.Errorf("bridge send %s: %w", op, err)
	}

	select {
	case resp, ok := <-ch:
		if !ok {
			return errors.New("bridge connection closed")
		}
		if !resp.OK {
			if resp.Error != nil {
				return resp.Error
			}
			return fmt.Errorf("bridge %s failed", op)
		}
		if out != nil && len(resp.Result) > 0 {
			if err := json.Unmarshal(resp.Result, out); err != nil {
				return fmt.Errorf("bridge decode %s result: %w", op, err)
			}
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return errors.New("bridge connection closed")
	}
}

func (c *WSConn) writeJSON(v any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.ws.SetWriteDeadline(time.Now().Add(wsWriteWait))
	return c.ws.WriteJSON(v)
}

func (c *WSConn) readLoop() {
	defer func() { _ = c.Close() }()
	for {
		var resp Response
		if err := c.ws.ReadJSON(&resp); err != nil {
			return
		}
		if resp.ID == "" {
			continue
		}
		c.mu.Lock()
		ch := c.pending[resp.ID]
		delete(c.pending, resp.ID)
		c.mu.Unlock()
		if ch != nil {
			ch <- resp
			close(ch)
		}
	}
}

func (c *WSConn) pingLoop() {
	ticker := time.NewTicker(wsPingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			c.writeMu.Lock()
			err := c.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(wsWriteWait))
			c.writeMu.Unlock()
			if err != nil {
				_ = c.Close()
				return
			}
		case <-c.done:
			return
		}
	}
}
