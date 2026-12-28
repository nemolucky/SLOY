package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/nemolucky/SLOY/backend/internal/modules/images/storage"
	minioinfra "github.com/nemolucky/SLOY/backend/pkg/minio"
)

func TestImagesStorageIntegration(t *testing.T) {
	if os.Getenv("SLOY_E2E_TEST") != "1" {
		t.Skip("set SLOY_E2E_TEST=1 for disposable S3")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cfg := startE2ES3(t, ctx)
	newClient := func(t *testing.T, endpoint, secret string) *minio.Client {
		t.Helper()
		client, err := minio.New(endpoint, &minio.Options{
			Creds: credentials.NewStaticV4(cfg.AccessKey, secret, ""), MaxRetries: 1,
		})
		mustE2E(t, err)
		return client
	}
	newAdapter := func(t *testing.T, client *minio.Client, timeout time.Duration) *storage.S3 {
		t.Helper()
		adapter, err := storage.NewS3(client, cfg.Bucket, timeout)
		mustE2E(t, err)
		return adapter
	}
	client := newClient(t, cfg.Endpoint, cfg.SecretKey)
	mustE2E(t, minioinfra.EnsureBucket(ctx, client, cfg.Bucket, true))
	adapter := newAdapter(t, client, cfg.OperationTimeout)
	wantError := func(t *testing.T, got, want error) {
		t.Helper()
		if !errors.Is(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}

	t.Run("put get stat and idempotent delete", func(t *testing.T) {
		const key = "images/roundtrip"
		payload := bytes.Repeat([]byte{0, 1, 2, 3, 255}, 24*1024)
		want := storage.Metadata{SizeBytes: int64(len(payload)), ContentType: "image/png"}
		// Hide bytes.Reader's extra methods so the adapter receives only io.Reader.
		reader := struct{ io.Reader }{Reader: bytes.NewReader(payload)}
		mustE2E(t, adapter.Put(ctx, key, reader, want.SizeBytes, want.ContentType))
		metadata, err := adapter.Stat(ctx, key)
		mustE2E(t, err)
		if metadata != want {
			t.Fatalf("Stat = %+v, want %+v", metadata, want)
		}

		stream, metadata, err := adapter.Get(ctx, key)
		mustE2E(t, err)
		defer func() { _ = stream.Close() }()
		if metadata != want {
			t.Fatalf("Get metadata = %+v, want %+v", metadata, want)
		}
		var got bytes.Buffer
		_, err = io.Copy(&got, stream)
		mustE2E(t, err)
		if !bytes.Equal(payload, got.Bytes()) {
			t.Fatal("streamed bytes differ")
		}
		mustE2E(t, stream.Close())
		mustE2E(t, stream.Close())
		_, err = stream.Read(make([]byte, 1))
		wantError(t, err, context.Canceled)

		mustE2E(t, adapter.Delete(ctx, key))
		mustE2E(t, adapter.Delete(ctx, key))
		missingStream, _, err := adapter.Get(ctx, key)
		wantError(t, err, storage.ErrObjectNotFound)
		if missingStream != nil {
			_ = missingStream.Close()
			t.Fatal("Get returned a stream for a missing object")
		}
		_, err = adapter.Stat(ctx, key)
		wantError(t, err, storage.ErrObjectNotFound)
	})

	t.Run("invalid arguments", func(t *testing.T) {
		_, err := storage.NewS3(client, cfg.Bucket, 0)
		wantError(t, err, storage.ErrInvalidArgument)
		wantError(t, adapter.Put(ctx, "key", strings.NewReader("data"), -1, "image/jpeg"), storage.ErrInvalidArgument)
		wantError(t, adapter.Delete(ctx, "\n"), storage.ErrInvalidArgument)
	})

	t.Run("credentials, cancellation and connection errors", func(t *testing.T) {
		const key = "images/errors"
		mustE2E(t, adapter.Put(ctx, key, strings.NewReader("data"), 4, "image/jpeg"))
		const wrong = "incorrect-test-credential"
		denied := newAdapter(t, newClient(t, cfg.Endpoint, wrong), cfg.OperationTimeout)
		err := denied.Delete(ctx, key)
		wantError(t, err, storage.ErrAccessDenied)
		var response minio.ErrorResponse
		if !errors.As(err, &response) || strings.Contains(err.Error(), wrong) || strings.Contains(err.Error(), cfg.AccessKey) {
			t.Fatalf("expected a safe error with SDK cause, got %v", err)
		}
		_, err = adapter.Stat(ctx, key)
		mustE2E(t, err)

		canceled, stop := context.WithCancel(ctx)
		stop()
		stream, _, err := adapter.Get(canceled, key)
		wantError(t, err, context.Canceled)
		if stream != nil {
			t.Fatal("canceled Get returned a stream")
		}
		wantError(t, adapter.Put(canceled, key, strings.NewReader("data"), 4, "image/jpeg"), context.Canceled)

		listener, err := net.Listen("tcp", "127.0.0.1:0")
		mustE2E(t, err)
		endpoint := listener.Addr().String()
		mustE2E(t, listener.Close())
		offline := newAdapter(t, newClient(t, endpoint, cfg.SecretKey), 3*time.Second)
		err = offline.Delete(ctx, key)
		wantError(t, err, storage.ErrStorageUnavailable)
		var networkErr net.Error
		if !errors.As(err, &networkErr) {
			t.Fatal("network cause was lost")
		}
	})

	t.Run("stream timeout and close unblock reads", func(t *testing.T) {
		const key = "images/slow-body"
		mustE2E(t, adapter.Put(ctx, key, strings.NewReader("data"), 4, "image/jpeg"))
		upstream, err := url.Parse("http://" + cfg.Endpoint)
		mustE2E(t, err)
		started := make(chan struct{}, 1)
		aborted := make(chan struct{}, 1)
		proxy := httputil.NewSingleHostReverseProxy(upstream)
		proxy.ErrorHandler = func(http.ResponseWriter, *http.Request, error) {}
		proxy.ModifyResponse = func(res *http.Response) error {
			if res.Request.Method != http.MethodGet || res.Request.URL.Path != "/"+cfg.Bucket+"/"+key {
				return nil
			}
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-res.Request.Context().Done():
			case <-ctx.Done():
			}
			select {
			case aborted <- struct{}{}:
			default:
			}
			return context.Canceled
		}
		server := httptest.NewServer(proxy)
		defer server.Close()
		proxiedClient := newClient(t, strings.TrimPrefix(server.URL, "http://"), cfg.SecretKey)
		wait := func(t *testing.T, event <-chan struct{}) {
			t.Helper()
			select {
			case <-event:
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for proxied S3 request")
			}
		}
		for _, tc := range []struct {
			name       string
			timeout    time.Duration
			closeEarly bool
			want       error
		}{
			{"deadline", time.Second, false, context.DeadlineExceeded},
			{"close", 15 * time.Second, true, context.Canceled},
		} {
			t.Run(tc.name, func(t *testing.T) {
				slow := newAdapter(t, proxiedClient, tc.timeout)
				stream, _, err := slow.Get(ctx, key)
				mustE2E(t, err)
				defer func() { _ = stream.Close() }()
				done := make(chan error, 1)
				go func() {
					_, err := stream.Read(make([]byte, 4))
					done <- err
				}()
				wait(t, started)
				if tc.closeEarly {
					mustE2E(t, stream.Close())
				}
				select {
				case err := <-done:
					wantError(t, err, tc.want)
				case <-time.After(5 * time.Second):
					t.Fatal("stream read did not return")
				}
				wait(t, aborted)
			})
		}
	})
}
