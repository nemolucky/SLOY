package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/config"
	storage "github.com/nemolucky/SLOY/backend/pkg/minio"
)

// Use the same Silo image and server command as the development Compose stack.
func startE2ES3(t *testing.T, ctx context.Context) config.S3Config {
	t.Helper()
	const image = "pgsty/silo:RELEASE.2026-12-16T00-00-00Z@sha256:e4c99e238f95c277084ff4ea3d1767cda5cd53739d1405d86f5bb6cfa5022d8f"
	const access, secret = "sloy-e2e", "sloy-e2e-only"
	endpoint := startE2EContainer(t, ctx, "9000", "-e", "MINIO_ROOT_USER="+access, "-e", "MINIO_ROOT_PASSWORD="+secret, image, "server", "/data", "--console-address", ":9001")
	client, err := storage.New(storage.Config{Endpoint: endpoint, AccessKey: access, SecretKey: secret})
	mustE2E(t, err)
	// Wait for a signed S3 operation. The health endpoint can respond while
	// MinIO is still initializing the object layer.
	for {
		probe, cancel := context.WithTimeout(ctx, time.Second)
		_, err = client.ListBuckets(probe)
		cancel()
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}

	return config.S3Config{Endpoint: endpoint, AccessKey: access, SecretKey: secret, Bucket: "sloy-e2e-" + uuid.NewString(), AutoCreateBucket: true, OperationTimeout: 15 * time.Second}
}

func TestS3BucketIntegration(t *testing.T) {
	if os.Getenv("SLOY_E2E_TEST") != "1" {
		t.Skip("set SLOY_E2E_TEST=1 for disposable S3")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cfg := startE2ES3(t, ctx)
	client, err := storage.New(storage.Config{Endpoint: cfg.Endpoint, AccessKey: cfg.AccessKey, SecretKey: cfg.SecretKey})
	mustE2E(t, err)
	t.Run("missing, create, and verify existing", func(t *testing.T) {
		if err := storage.EnsureBucket(ctx, client, cfg.Bucket, false); !errors.Is(err, storage.ErrBucketMissing) {
			t.Fatalf("missing bucket: %v", err)
		}
		mustE2E(t, storage.EnsureBucket(ctx, client, cfg.Bucket, true))
		mustE2E(t, storage.EnsureBucket(ctx, client, cfg.Bucket, true))
		mustE2E(t, storage.EnsureBucket(ctx, client, cfg.Bucket, false))
	})

	t.Run("concurrent creation", func(t *testing.T) {
		bucket := "sloy-race-" + uuid.NewString()
		start := make(chan struct{})
		results := make(chan error, 6)
		for range cap(results) {
			go func() {
				<-start
				c, err := storage.New(storage.Config{Endpoint: cfg.Endpoint, AccessKey: cfg.AccessKey, SecretKey: cfg.SecretKey})
				if err == nil {
					err = storage.EnsureBucket(ctx, c, bucket, true)
				}
				results <- err
			}()
		}
		close(start)
		for range cap(results) {
			mustE2E(t, <-results)
		}
		mustE2E(t, storage.EnsureBucket(ctx, client, bucket, false))
	})

	t.Run("wrong credentials", func(t *testing.T) {
		const wrong = "wrong-e2e-secret"
		c, err := storage.New(storage.Config{Endpoint: cfg.Endpoint, AccessKey: cfg.AccessKey, SecretKey: wrong})
		mustE2E(t, err)
		err = storage.EnsureBucket(ctx, c, cfg.Bucket, true)
		if err == nil || !strings.Contains(err.Error(), "access denied") || strings.Contains(err.Error(), wrong) || strings.Contains(err.Error(), cfg.AccessKey) {
			t.Fatalf("expected sanitized access denial, got %v", err)
		}
	})

	t.Run("unavailable endpoint", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		mustE2E(t, err)
		endpoint := listener.Addr().String()
		mustE2E(t, listener.Close())
		c, err := storage.New(storage.Config{Endpoint: endpoint, AccessKey: cfg.AccessKey, SecretKey: cfg.SecretKey})
		mustE2E(t, err)
		deadline, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if err := storage.EnsureBucket(deadline, c, cfg.Bucket, true); err == nil || errors.Is(err, storage.ErrBucketMissing) {
			t.Fatalf("expected connection failure, got %v", err)
		}
	})

	t.Run("timeout with a delayed S3 response", func(t *testing.T) {
		upstream, err := url.Parse("http://" + cfg.Endpoint)
		mustE2E(t, err)
		proxy := httputil.NewSingleHostReverseProxy(upstream)
		reached := make(chan struct{}, 1)
		proxy.ErrorHandler = func(http.ResponseWriter, *http.Request, error) {}
		proxy.ModifyResponse = func(res *http.Response) error {
			select {
			case reached <- struct{}{}:
			default:
			}
			<-res.Request.Context().Done()
			return res.Request.Context().Err()
		}
		server := httptest.NewServer(proxy)
		defer server.Close()
		c, err := storage.New(storage.Config{Endpoint: strings.TrimPrefix(server.URL, "http://"), AccessKey: cfg.AccessKey, SecretKey: cfg.SecretKey})
		mustE2E(t, err)
		deadline, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		err = storage.EnsureBucket(deadline, c, cfg.Bucket, false)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected deadline, got %v", err)
		}
		select {
		case <-reached:
		default:
			t.Fatal("request did not reach S3")
		}
	})
}
