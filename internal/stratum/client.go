package stratum

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

type Client struct {
	conn net.Conn

	writeMu sync.Mutex
	mu      sync.Mutex
	pending map[uint64]chan response

	nextID atomic.Uint64

	notifications chan Message
	done          chan struct{}
	closeOnce     sync.Once
}

func Dial(ctx context.Context, address string) (*Client, error) {
	dialer := net.Dialer{}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("stratum dial: %w", err)
	}

	c := &Client{
		conn:          conn,
		pending:       make(map[uint64]chan response),
		notifications: make(chan Message, 128),
		done:          make(chan struct{}),
	}

	go c.readLoop()
	return c, nil
}

func (c *Client) Notifications() <-chan Message {
	return c.notifications
}

func (c *Client) Done() <-chan struct{} {
	return c.done
}

func (c *Client) Close() error {
	var err error
	c.closeOnce.Do(func() {
		close(c.done)
		err = c.conn.Close()

		c.mu.Lock()
		c.pending = make(map[uint64]chan response)
		c.mu.Unlock()
	})
	return err
}

func (c *Client) readLoop() {
	defer c.Close()

	reader := bufio.NewReader(c.conn)

	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			return
		}

		line = []byte(strings.TrimSpace(string(line)))
		if len(line) == 0 {
			continue
		}

		var msg Message
		if err := json.Unmarshal(line, &msg); err != nil {
			continue
		}

		if msg.Method != "" {
			select {
			case c.notifications <- msg:
			case <-c.done:
				return
			}
			continue
		}

		id, err := strconv.ParseUint(string(msg.ID), 10, 64)
		if err != nil {
			continue
		}

		c.mu.Lock()
		ch := c.pending[id]
		delete(c.pending, id)
		c.mu.Unlock()

		if ch != nil {
			ch <- response{
				ID:     msg.ID,
				Result: msg.Result,
				Error:  msg.Error,
			}
		}
	}
}

func (c *Client) Request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	resultCh := make(chan response, 1)

	c.mu.Lock()
	select {
	case <-c.done:
		c.mu.Unlock()
		return nil, ErrDisconnected
	default:
	}
	c.pending[id] = resultCh
	c.mu.Unlock()

	payload, err := json.Marshal(request{
		ID:     id,
		Method: method,
		Params: params,
	})
	if err != nil {
		c.removePending(id)
		return nil, err
	}

	payload = append(payload, '\n')

	c.writeMu.Lock()
	_, err = c.conn.Write(payload)
	c.writeMu.Unlock()

	if err != nil {
		c.removePending(id)
		return nil, fmt.Errorf("stratum write: %w", err)
	}

	select {
	case result := <-resultCh:
		if result.Error != nil {
			return nil, result.Error
		}
		return result.Result, nil

	case <-ctx.Done():
		c.removePending(id)
		return nil, ctx.Err()

	case <-c.done:
		c.removePending(id)
		return nil, ErrDisconnected
	}
}

func (c *Client) removePending(id uint64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *Client) Subscribe(ctx context.Context) (SubscribeResult, error) {
	raw, err := c.Request(ctx, "mining.subscribe", []any{
		"legacycore-miner/2.1.1",
	})
	if err != nil {
		return SubscribeResult{}, err
	}

	var parts []json.RawMessage
	if err := json.Unmarshal(raw, &parts); err != nil {
		return SubscribeResult{}, fmt.Errorf("invalid subscribe response: %w", err)
	}
	if len(parts) < 3 {
		return SubscribeResult{}, fmt.Errorf("subscribe response has %d fields, expected 3", len(parts))
	}

	var result SubscribeResult
	if err := json.Unmarshal(parts[1], &result.ExtraNonce1); err != nil {
		return SubscribeResult{}, fmt.Errorf("invalid extranonce1: %w", err)
	}
	if err := json.Unmarshal(parts[2], &result.ExtraNonce2Size); err != nil {
		return SubscribeResult{}, fmt.Errorf("invalid extranonce2 size: %w", err)
	}
	if result.ExtraNonce2Size <= 0 || result.ExtraNonce2Size > 16 {
		return SubscribeResult{}, fmt.Errorf("unsupported extranonce2 size: %d", result.ExtraNonce2Size)
	}

	return result, nil
}

func (c *Client) Authorize(ctx context.Context, worker, password string) error {
	raw, err := c.Request(ctx, "mining.authorize", []string{worker, password})
	if err != nil {
		return err
	}

	var ok bool
	if err := json.Unmarshal(raw, &ok); err != nil {
		return fmt.Errorf("invalid authorize response: %w", err)
	}
	if !ok {
		return fmt.Errorf("stratum authorization rejected")
	}
	return nil
}

func (c *Client) Submit(
	ctx context.Context,
	worker string,
	jobID string,
	extraNonce2 string,
	ntime string,
	nonce string,
) (bool, error) {
	raw, err := c.Request(ctx, "mining.submit", []string{
		worker,
		jobID,
		extraNonce2,
		ntime,
		nonce,
	})
	if err != nil {
		return false, err
	}

	var accepted bool
	if err := json.Unmarshal(raw, &accepted); err != nil {
		return false, fmt.Errorf("invalid submit response: %w", err)
	}
	return accepted, nil
}
