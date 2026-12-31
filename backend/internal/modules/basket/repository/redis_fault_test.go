package repository_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/repository"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
	client "github.com/nemolucky/SLOY/backend/pkg/redis"
	"github.com/redis/go-redis/v9"
)

// dropHook instruments a real TCP connection and discards the first successful
// script response after the other client has observed and cleared the write.
type dropHook struct {
	mutation string
	sha      atomic.Int32
	eval     atomic.Int32
	dropped  atomic.Bool
	observed error
	after    func() error
}

func (h *dropHook) DialHook(next redis.DialHook) redis.DialHook {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := next(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return &dropConn{Conn: conn, hook: h}, nil
	}
}

func (*dropHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook { return next }
func (*dropHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}

type dropConn struct {
	net.Conn
	hook    *dropHook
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
			c.hook.observed = c.hook.after()
			c.lost = true
			return 0, io.EOF
		}
	}
	return n, err
}

func TestRedisLostReplyEmptyABA(t *testing.T) {
	read, observer := redisFixture(t)
	ctx := t.Context()
	for _, command := range []string{"evalsha", "eval"} {
		t.Run(command, func(t *testing.T) {
			expectError(t, read.ScriptFlush(ctx).Err(), nil)
			account, product, candidate := uuid.New(), uuid.New(), uuid.New()
			if command == "evalsha" {
				_, err := observer.Get(ctx, account) // EVAL_RO loads the same script.
				expectError(t, err, nil)
			}
			write := client.NewMutationClient(client.Config{Addr: read.Options().Addr})
			t.Cleanup(func() { _ = write.Close() })
			hook := &dropHook{mutation: command, after: func() error {
				basket, err := observer.Get(ctx, account)
				if err != nil || basket.Revision == nil || *basket.Revision != candidate || basket.TotalQuantity() != 1 {
					return fmt.Errorf("observe write before drop: %+v, %v", basket, err)
				}
				_, err = observer.Clear(ctx, account, &candidate)
				return err
			}}
			write.AddHook(hook)
			repo := newRepository(t, read, write, 3*time.Second)
			_, err := repo.Add(ctx, account, nil, candidate, product, 1)
			expectError(t, err, repository.ErrMutationUnknown)
			expectError(t, err, io.EOF)
			if !hook.dropped.Load() || hook.observed != nil {
				t.Fatalf("successful response not dropped after clear: dropped=%v err=%v", hook.dropped.Load(), hook.observed)
			}
			wantEval := int32(0)
			if command == "eval" {
				wantEval = 1
			}
			if hook.sha.Load() != 1 || hook.eval.Load() != wantEval {
				t.Fatalf("script requests after lost response: EVALSHA=%d EVAL=%d", hook.sha.Load(), hook.eval.Load())
			}
			expectStored(t, read, keyFor(t, account), nil, nil)
		})
	}
}

func TestRedisColdCacheAndNetwork(t *testing.T) {
	read, repo := redisFixture(t)
	ctx := t.Context()
	account, product := uuid.New(), uuid.New()
	for i := 1; i <= 2; i++ {
		expectError(t, read.ScriptFlush(ctx).Err(), nil)
		basket, err := repo.Get(ctx, account)
		expectError(t, err, nil)
		expectError(t, read.ScriptFlush(ctx).Err(), nil)
		revision := uuid.New()
		result, err := repo.Add(ctx, account, basket.Revision, revision, product, 1)
		expectMutation(t, result, err, true, &revision, i)
		expectStored(t, read, keyFor(t, account), &revision, map[uuid.UUID]int{product: i})
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err := repo.Add(canceled, uuid.New(), nil, uuid.New(), product, 1)
	expectError(t, err, context.Canceled)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	expectError(t, err, nil)
	address := listener.Addr().String()
	expectError(t, listener.Close(), nil)
	unavailable := client.NewMutationClient(client.Config{Addr: address})
	t.Cleanup(func() { _ = unavailable.Close() })
	outage := newRepository(t, read, unavailable, time.Second)
	_, err = outage.Add(ctx, account, nil, uuid.New(), product, 1)
	expectError(t, err, repository.ErrRedisUnavailable)

	write := client.NewMutationClient(client.Config{Addr: read.Options().Addr})
	t.Cleanup(func() { _ = write.Close() })
	expectError(t, write.Ping(ctx).Err(), nil)
	bounded := newRepository(t, read, write, 30*time.Millisecond)
	expectError(t, read.Do(ctx, "CLIENT", "PAUSE", 150, "ALL").Err(), nil)
	_, err = bounded.Add(ctx, uuid.New(), nil, uuid.New(), product, 1)
	expectError(t, err, repository.ErrMutationUnknown)
	var timeout net.Error
	isTimeout := errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout())
	if !isTimeout {
		t.Fatalf("timeout cause not preserved: %v", err)
	}
	expectError(t, read.Ping(ctx).Err(), nil)
	_, err = repo.Get(ctx, account)
	expectError(t, err, nil)
}

func TestRedisResourceMeasurements(t *testing.T) {
	read, repo := redisFixture(t)
	ctx := t.Context()
	info, err := read.Info(ctx, "server").Result()
	expectError(t, err, nil)
	for line := range strings.SplitSeq(info, "\r\n") {
		if strings.HasPrefix(line, "redis_version:") {
			t.Log(line)
		}
	}
	expectError(t, read.ConfigSet(ctx, "slowlog-log-slower-than", "0").Err(), nil)
	expectError(t, read.ConfigSet(ctx, "slowlog-max-len", "4096").Err(), nil)
	account := uuid.New()
	key := keyFor(t, account)
	var revision *uuid.UUID
	for i := 1; i <= 50; i++ {
		next, product := uuid.New(), uuid.New()
		_, err := repo.Add(ctx, account, revision, next, product, 99)
		expectError(t, err, nil)
		revision = &next
		if i != 1 && i != 10 && i != 50 {
			continue
		}
		memory, err := read.MemoryUsage(ctx, key).Result()
		expectError(t, err, nil)
		fields, err := read.HGetAll(ctx, key).Result()
		expectError(t, err, nil)
		payload := 0
		for name, value := range fields {
			payload += len(name) + len(value)
		}
		expectError(t, read.Do(ctx, "SLOWLOG", "RESET").Err(), nil)
		for sample := range 100 {
			_, err := repo.Get(ctx, account)
			expectError(t, err, nil)
			next := uuid.New()
			_, err = repo.SetQuantity(ctx, account, revision, next, product, 98+sample%2)
			expectError(t, err, nil)
			revision = &next
		}
		entries, err := read.SlowLogGet(ctx, 4096).Result()
		expectError(t, err, nil)
		var readTime, writeTime time.Duration
		var reads, writes int
		for _, entry := range entries {
			if len(entry.Args) != 14 || entry.Args[3] != key {
				continue
			}
			switch entry.Args[0] {
			case "evalsha_ro":
				readTime += entry.Duration
				reads++
			case "evalsha":
				writeTime += entry.Duration
				writes++
			}
		}
		if reads != 100 || writes != 100 {
			t.Fatalf("slowlog samples: %d reads, %d writes", reads, writes)
		}
		t.Logf("%d products: MEMORY USAGE=%d B, raw payload=%d B, Redis SLOWLOG mean Get=%s Set=%s (100 samples each)",
			i, memory, payload, readTime/100, writeTime/100)
	}
}

func TestRedisRecoveryAfterRestart(t *testing.T) {
	if os.Getenv("SLOY_REDIS_TEST") != "1" {
		t.Skip("set SLOY_REDIS_TEST=1 for disposable Redis 7")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	read, restart := testutil.DisposableRedisWithRestart(t, ctx)
	write := client.NewMutationClient(client.Config{Addr: read.Options().Addr})
	t.Cleanup(func() { _ = write.Close() })
	repo := newRepository(t, read, write, time.Second)
	account, product, revision := uuid.New(), uuid.New(), uuid.New()
	_, err := repo.Add(ctx, account, nil, revision, product, 1)
	expectError(t, err, nil)
	restart(ctx)
	empty, err := repo.Get(ctx, account)
	expectError(t, err, nil)
	if empty.Revision != nil {
		t.Fatal("restarted disposable Redis retained a key with persistence disabled")
	}

	// An idle pooled socket may have died during restart. Failures from
	// that socket are not grounds for replaying the original Add.
	basket := empty
	next := uuid.New()
	result, err := repo.Add(ctx, account, basket.Revision, next, product, 1)
	if errors.Is(err, repository.ErrMutationUnknown) {
		basket, err = repo.Get(ctx, account)
		expectError(t, err, nil)
		if basket.Revision != nil && *basket.Revision == next {
			return
		}
		next = uuid.New()
		result, err = repo.Add(ctx, account, basket.Revision, next, product, 1)
	}
	expectMutation(t, result, err, true, &next, basket.TotalQuantity()+1)
}
