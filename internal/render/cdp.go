package render

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/coder/websocket"
)

type cdpRequest struct {
	ID        int64  `json:"id"`
	SessionID string `json:"sessionId,omitempty"`
	Method    string `json:"method"`
	Params    any    `json:"params,omitempty"`
}

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *cdpError) Error() string {
	return fmt.Sprintf("CDP error %d: %s", e.Code, e.Message)
}

type cdpMessage struct {
	ID        int64           `json:"id,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *cdpError       `json:"error,omitempty"`
}

type cdpEvent struct {
	SessionID string
	Method    string
	Params    json.RawMessage
}

type cdpResponse struct {
	Result json.RawMessage
	Err    error
}

type cdpClient struct {
	conn      *websocket.Conn
	nextID    atomic.Int64
	writeMu   sync.Mutex
	mu        sync.Mutex
	pending   map[int64]chan cdpResponse
	handlers  []func(cdpEvent)
	events    chan cdpEvent
	closed    chan struct{}
	closeOnce sync.Once
	closeErr  error
}

func dialCDP(ctx context.Context, wsURL string) (*cdpClient, error) {
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(32 * 1024 * 1024)
	c := &cdpClient{
		conn:    conn,
		pending: make(map[int64]chan cdpResponse),
		events:  make(chan cdpEvent, 512),
		closed:  make(chan struct{}),
	}
	go c.eventLoop()
	go c.readLoop()
	return c, nil
}

func (c *cdpClient) OnEvent(fn func(cdpEvent)) {
	c.mu.Lock()
	c.handlers = append(c.handlers, fn)
	c.mu.Unlock()
}

func (c *cdpClient) Call(ctx context.Context, sessionID string, method string, params any, out any) error {
	id := c.nextID.Add(1)
	ch := make(chan cdpResponse, 1)

	c.mu.Lock()
	select {
	case <-c.closed:
		err := c.closeErr
		c.mu.Unlock()
		if err != nil {
			return err
		}
		return errors.New("CDP connection closed")
	default:
		c.pending[id] = ch
	}
	c.mu.Unlock()

	payload, err := json.Marshal(cdpRequest{
		ID:        id,
		SessionID: sessionID,
		Method:    method,
		Params:    params,
	})
	if err != nil {
		c.removePending(id)
		return err
	}

	c.writeMu.Lock()
	writeErr := c.conn.Write(ctx, websocket.MessageText, payload)
	c.writeMu.Unlock()
	if writeErr != nil {
		c.removePending(id)
		return writeErr
	}

	select {
	case resp := <-ch:
		if resp.Err != nil {
			return resp.Err
		}
		if out != nil && len(resp.Result) > 0 {
			if err := json.Unmarshal(resp.Result, out); err != nil {
				return fmt.Errorf("decode %s result: %w", method, err)
			}
		}
		return nil
	case <-ctx.Done():
		c.removePending(id)
		return ctx.Err()
	case <-c.closed:
		c.removePending(id)
		c.mu.Lock()
		err := c.closeErr
		c.mu.Unlock()
		if err != nil {
			return err
		}
		return errors.New("CDP connection closed")
	}
}

func (c *cdpClient) removePending(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *cdpClient) readLoop() {
	for {
		_, data, err := c.conn.Read(context.Background())
		if err != nil {
			c.shutdown(err)
			return
		}
		var msg cdpMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		if msg.ID != 0 {
			c.mu.Lock()
			ch, ok := c.pending[msg.ID]
			if ok {
				delete(c.pending, msg.ID)
			}
			c.mu.Unlock()
			if ok {
				if msg.Error != nil {
					ch <- cdpResponse{Err: msg.Error}
				} else {
					ch <- cdpResponse{Result: msg.Result}
				}
			}
			continue
		}
		if msg.Method != "" {
			ev := cdpEvent{SessionID: msg.SessionID, Method: msg.Method, Params: msg.Params}
			select {
			case c.events <- ev:
			case <-c.closed:
				return
			}
		}
	}
}

func (c *cdpClient) eventLoop() {
	for {
		select {
		case ev := <-c.events:
			c.mu.Lock()
			handlers := append([]func(cdpEvent){}, c.handlers...)
			c.mu.Unlock()
			for _, h := range handlers {
				h(ev)
			}
		case <-c.closed:
			return
		}
	}
}

func (c *cdpClient) shutdown(err error) {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closeErr = err
		pending := c.pending
		c.pending = map[int64]chan cdpResponse{}
		c.mu.Unlock()
		close(c.closed)
		for _, ch := range pending {
			ch <- cdpResponse{Err: err}
		}
		_ = c.conn.Close(websocket.StatusNormalClosure, "")
	})
}

func (c *cdpClient) Close() error {
	c.shutdown(errors.New("CDP client closed"))
	return nil
}
