package testutil

import (
	"bytes"
	"context"
	"io"
	"net"
	"sync/atomic"

	"github.com/redis/go-redis/v9"
)

// RedisReplyDrop discards the first successful response for the selected Redis
// script command on a real TCP connection, after the observer has run.
type RedisReplyDrop struct {
	mutation string
	sha      atomic.Int32
	eval     atomic.Int32
	dropped  atomic.Bool
	observed chan error
	after    func() error
}

func (h *RedisReplyDrop) DialHook(next redis.DialHook) redis.DialHook {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := next(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return &dropConn{Conn: conn, hook: h}, nil
	}
}

func (*RedisReplyDrop) ProcessHook(next redis.ProcessHook) redis.ProcessHook { return next }
func (*RedisReplyDrop) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}

type dropConn struct {
	net.Conn
	hook    *RedisReplyDrop
	pending bool
	lost    bool
}

func (c *dropConn) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("\r\n$7\r\nevalsha\r\n")) {
		c.hook.sha.Add(1)
		c.pending = c.hook.mutation == "evalsha"
	}
	if bytes.Contains(p, []byte("\r\n$4\r\neval\r\n")) {
		c.hook.eval.Add(1)
		c.pending = c.hook.mutation == "eval"
	}
	return c.Conn.Write(p)
}

func (c *dropConn) Read(p []byte) (int, error) {
	if c.lost {
		return 0, io.EOF
	}
	n, err := c.Conn.Read(p)
	if c.pending && n > 0 {
		c.pending = false
		if p[0] == '*' && c.hook.dropped.CompareAndSwap(false, true) {
			c.hook.observed <- c.hook.after()
			c.lost = true
			return 0, io.EOF
		}
	}
	return n, err
}

func NewRedisReplyDrop(command string, after func() error) *RedisReplyDrop {
	return &RedisReplyDrop{mutation: command, after: after, observed: make(chan error, 1)}
}
func (h *RedisReplyDrop) Attempts() (int32, int32) { return h.sha.Load(), h.eval.Load() }
func (h *RedisReplyDrop) Observed() <-chan error   { return h.observed }
