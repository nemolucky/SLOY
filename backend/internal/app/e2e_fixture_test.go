package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/minio/minio-go/v7"
	"github.com/nemolucky/SLOY/backend/internal/config"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/token"
	basket "github.com/nemolucky/SLOY/backend/internal/modules/basket/usecase"
	imagesrepo "github.com/nemolucky/SLOY/backend/internal/modules/images/repository"
	imageshttp "github.com/nemolucky/SLOY/backend/internal/modules/images/transport/http"
	images "github.com/nemolucky/SLOY/backend/internal/modules/images/usecase"
	users "github.com/nemolucky/SLOY/backend/internal/modules/users/usecase"
	"github.com/nemolucky/SLOY/backend/internal/shared"
	cookies "github.com/nemolucky/SLOY/backend/internal/transport/http/cookies"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpdto"
	"github.com/pressly/goose/v3"
	"github.com/redis/go-redis/v9"
)

type mailCapture struct {
	mu      sync.Mutex
	entries []struct {
		To   string `json:"to"`
		Body string `json:"body"`
	}
}

func (m *mailCapture) Write(p []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var entry struct {
		To   string `json:"to"`
		Body string `json:"body"`
	}
	if err := json.Unmarshal(p, &entry); err != nil {
		return 0, err
	}
	m.entries = append(m.entries, entry)
	return len(p), nil
}

func (m *mailCapture) snapshot() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.entries)
}

func (m *mailCapture) code(t *testing.T, before int, email string) string {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.entries) != before+1 || m.entries[before].To != email {
		t.Fatal("expected one OTP email for the requested recipient")
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(m.entries[before].Body)
	if code == "" {
		t.Fatal("email did not contain a six-digit OTP")
	}
	return code
}

type e2eResponse struct {
	status  int
	header  http.Header
	body    json.RawMessage
	cookies []*http.Cookie
}

type e2eAPI struct {
	basket       *basket.UseCase
	basketWrite  *redis.Client
	profiles     *users.UseCase
	authenticate func(context.Context, domain.Secret) (*domain.Principal, error)
	imageRouter  func(imageshttp.UseCase) http.Handler
	objectClient *minio.Client
	objectBucket string
	s3Timeout    time.Duration
	imageRepo    *imagesrepo.Postgres
	images       *images.UseCase
	ctx          context.Context
	server       *httptest.Server
	pool         *pgxpool.Pool
	redis        *redis.Client
	jwt          *token.Manager
	mail         *mailCapture
	otpKey       []byte
}

func mustE2E(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (e *e2eAPI) client(t *testing.T, jar bool) *http.Client {
	t.Helper()
	c := e.server.Client()
	copy := *c
	copy.Timeout = 10 * time.Second
	if jar {
		var err error
		copy.Jar, err = cookiejar.New(nil)
		mustE2E(t, err)
	}
	return &copy
}

type e2eRequest struct {
	headers http.Header
	body    any
	raw     []byte
	csrf    string
	origin  string
	cookies []*http.Cookie
}

func (e *e2eAPI) request(t *testing.T, c *http.Client, method, path string, input e2eRequest) e2eResponse {
	t.Helper()
	out, err := e.send(c, method, path, input)
	mustE2E(t, err)
	return out
}

func (e *e2eAPI) send(c *http.Client, method, path string, input e2eRequest) (e2eResponse, error) {
	raw := input.raw
	if input.body != nil {
		var err error
		raw, err = json.Marshal(input.body)
		if err != nil {
			return e2eResponse{}, err
		}
	}
	req, err := http.NewRequestWithContext(e.ctx, method, e.server.URL+"/api/v1"+path, bytes.NewReader(raw))
	if err != nil {
		return e2eResponse{}, err
	}
	if raw != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if input.origin != "" {
		req.Header.Set("Origin", input.origin)
	}
	if input.csrf != "" {
		req.Header.Set("X-CSRF-Token", input.csrf)
	}
	for key, values := range input.headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	for _, token := range input.cookies {
		req.AddCookie(token)
	}
	res, err := c.Do(req)
	if err != nil {
		return e2eResponse{}, err
	}
	defer func() {
		_ = res.Body.Close()
	}()
	out := e2eResponse{status: res.StatusCode, header: res.Header, cookies: res.Cookies()}
	if out.status != http.StatusNoContent {
		if err := json.NewDecoder(res.Body).Decode(&out.body); err != nil {
			return out, err
		}
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		return out, fmt.Errorf("%s %s: missing no-store", method, path)
	}
	return out, nil
}

func expectHTTP(t *testing.T, got e2eResponse, status int, code string) {
	t.Helper()
	if got.status != status {
		t.Fatalf("HTTP %d, want %d", got.status, status)
	}
	if code != "" {
		var body struct {
			Code    string
			Message string
		}
		mustE2E(t, json.Unmarshal(got.body, &body))
		if body.Code != code || body.Message == "" {
			t.Fatalf("error code %s, want %s", body.Code, code)
		}
	}
}

func (e *e2eAPI) clearCooldown(t *testing.T, email string) {
	t.Helper()
	hash := hmac.New(sha256.New, e.otpKey)
	_, _ = hash.Write([]byte("auth:otp-rate-email\x00" + email))
	mustE2E(t, e.redis.Del(e.ctx, "auth:cooldown:"+hex.EncodeToString(hash.Sum(nil))).Err())
}

func (e *e2eAPI) challenge(t *testing.T, c *http.Client, path, email string, csrf string) (uuid.UUID, string) {
	t.Helper()
	before := e.mail.snapshot()
	var body any
	status := 202
	if path != "/accounts/me/delete" {
		body = httpdto.EmailRequest{Email: email}
	}
	if path == "/auth/register" || path == "/auth/login" {
		status = 200
	}
	res := e.request(t, c, "POST", path, e2eRequest{body: body, csrf: csrf, origin: allowedOrigin})
	expectHTTP(t, res, status, "")
	var payload httpdto.ChallengeResponse
	mustE2E(t, json.Unmarshal(res.body, &payload))
	if payload.ChallengeID == uuid.Nil || payload.ExpiresIn != 300 || payload.ResendAfter != 60 || len(res.cookies) != 0 {
		t.Fatal("invalid challenge response")
	}
	return payload.ChallengeID, e.mail.code(t, before, email)
}

type e2eSession struct {
	account         httpdto.AccountResponse
	csrf            string
	access, refresh *http.Cookie
	id              uuid.UUID
}

func (e *e2eAPI) verify(t *testing.T, c *http.Client, id uuid.UUID, code string) e2eSession {
	t.Helper()
	res := e.request(t, c, "POST", "/auth/verify", e2eRequest{body: httpdto.OTPVerificationRequest{ChallengeID: id, Code: code}, origin: allowedOrigin})
	expectHTTP(t, res, 200, "")
	var body httpdto.VerifyResponse
	mustE2E(t, json.Unmarshal(res.body, &body))
	var raw map[string]json.RawMessage
	mustE2E(t, json.Unmarshal(res.body, &raw))
	if len(raw) != 2 || body.Account.ID == uuid.Nil || body.CSRFToken == "" || len(res.cookies) != 2 {
		t.Fatal("verify did not return account, CSRF and only two JWT cookies")
	}
	access, refresh := res.cookies[0], res.cookies[1]
	if access.Name != cookies.AccessCookieName || refresh.Name != cookies.RefreshCookieName || !access.HttpOnly || !refresh.HttpOnly || !access.Secure || !refresh.Secure ||
		access.Domain != "" || refresh.Domain != "" || access.Path != "/api/v1" || refresh.Path != "/api/v1/auth" {
		t.Fatal("incorrect JWT cookie attributes")
	}
	ac, err := e.jwt.ValidateAccessToken(domain.Secret(access.Value), time.Now())
	mustE2E(t, err)
	rc, err := e.jwt.ValidateRefreshToken(domain.Secret(refresh.Value), time.Now())
	mustE2E(t, err)
	if ac.AccountID != body.Account.ID || rc.AccountID != body.Account.ID || ac.SessionID != rc.SessionID ||
		strings.Contains(string(res.body), access.Value) || strings.Contains(string(res.body), refresh.Value) {
		t.Fatal("JWT claims or JSON response did not match the session")
	}
	return e2eSession{account: body.Account, csrf: body.CSRFToken, access: access, refresh: refresh, id: ac.SessionID}
}

func (e *e2eAPI) me(t *testing.T, c *http.Client, want uuid.UUID) {
	t.Helper()
	res := e.request(t, c, "GET", "/accounts/me", e2eRequest{})
	expectHTTP(t, res, 200, "")
	var account httpdto.AccountResponse
	mustE2E(t, json.Unmarshal(res.body, &account))
	if account.ID != want {
		t.Fatal("wrong account from Me")
	}
}

func startE2EContainer(t *testing.T, ctx context.Context, port string, args ...string) string {
	t.Helper()
	run := append([]string{"run", "--detach", "--rm", "--publish", "127.0.0.1::" + port}, args...)
	output, err := exec.CommandContext(ctx, "docker", run...).CombinedOutput()
	if err != nil {
		t.Fatalf("start disposable container on port %s: %v: %s", port, err, output)
	}
	id := strings.TrimSpace(string(output))
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(cleanup, "docker", "rm", "-f", id).CombinedOutput(); err != nil {
			t.Errorf("remove disposable container: %v: %s", err, out)
		}
	})
	address, err := exec.CommandContext(ctx, "docker", "port", id, port+"/tcp").Output()
	mustE2E(t, err)
	return strings.TrimSpace(string(address))
}

func migrateE2EPostgres(t *testing.T, ctx context.Context, dsn string) {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	mustE2E(t, err)
	defer func() {
		_ = db.Close()
	}()
	for db.PingContext(ctx) != nil {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
	mustE2E(t, goose.SetDialect("postgres"))
	mustE2E(t, goose.UpContext(ctx, db, "../../migrations"))
}

func e2eConfig(dsn, redisAddr string, s3 config.S3Config) config.Config {
	secret := func(b byte) string { return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32)) }
	cfg := config.Config{
		StartupTimeout: 30 * time.Second,
		Postgres:       config.PostgresConfig{DSN: dsn, MaxConns: 20, ConnMaxLifetime: time.Minute, ConnMaxIdleTime: time.Minute},
		Redis:          config.RedisConfig{Addr: redisAddr},
		Environment:    config.EnvironmentTest, Mail: config.MailConfig{Provider: "log"},
		Accounts: config.AccountsConfig{DeletionGracePeriod: 168 * time.Hour},
		Auth: config.AuthConfig{SessionMaxPerAccount: 10, SessionRevokeBatchSize: 100, AccessSecret: secret(1), RefreshSecret: secret(2), OTPSecret: secret(3),
			AccessTTL: 15 * time.Minute, RefreshTTL: 720 * time.Hour, OTPTTL: 5 * time.Minute, OTPLength: 6, OTPMaxAttempts: 5,
			OTPResendInterval: time.Minute, OTPMaxSendsPerHour: 5,
			OTPGlobalMax: 300, OTPGlobalWindow: time.Hour, OTPIPMax: 200, OTPIPWindow: time.Hour,
			VerifyGlobalMax: 3000, VerifyGlobalWindow: 15 * time.Minute, VerifyIPMax: 200, VerifyIPWindow: 15 * time.Minute,
			VerifyEmailMax: 15, VerifyEmailWindow: 15 * time.Minute,
			JWTIssuer: "e2e", JWTAudience: "e2e-api", CookieSameSite: "lax", AllowedOrigins: []string{allowedOrigin}}}
	cfg.S3 = s3
	cfg.Images = config.ImagesConfig{MaxSizeBytes: 4096, MaxOutputSizeBytes: 4096, MaxWidth: 16, MaxHeight: 16, MaxPixels: 256, JPEGQuality: 85, MaxConcurrentProcessing: 2}
	cfg.Auth.CookieSecure = true
	cfg.Server.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	return cfg
}

func startE2EDependencies(t *testing.T, ctx context.Context) (config.Config, *shared.Shared) {
	t.Helper()
	pg := startE2EContainer(t, ctx, "5432", "-e", "POSTGRES_USER=e2e", "-e", "POSTGRES_PASSWORD=e2e-only", "-e", "POSTGRES_DB=e2e", "postgres:18-alpine")
	addr := startE2EContainer(t, ctx, "6379", "redis:7-alpine")
	dsn := "postgres://e2e:e2e-only@" + pg + "/e2e?sslmode=disable"
	migrateE2EPostgres(t, ctx, dsn)
	cfg := e2eConfig(dsn, addr, startE2ES3(t, ctx))
	deps, err := shared.New(ctx, cfg)
	mustE2E(t, err)
	t.Cleanup(func() { _ = deps.Close() })
	for deps.Redis.Ping(ctx).Err() != nil {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
	return cfg, deps
}

func newE2EAPI(t *testing.T) (*e2eAPI, *accounts.Anonymizer) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	t.Cleanup(cancel)
	cfg, deps := startE2EDependencies(t, ctx)
	capture := &mailCapture{}
	log := slog.Default()
	provider, err := newMailProvider(&cfg, slog.New(slog.NewJSONHandler(capture, nil)))
	mustE2E(t, err)
	app, err := assembleApplication(cfg, deps, provider, log)
	mustE2E(t, err)
	jwt, err := token.NewManager(cfg.Auth.AccessSecret, cfg.Auth.RefreshSecret, cfg.Auth.JWTIssuer, cfg.Auth.JWTAudience, cfg.Auth.AccessTTL, cfg.Auth.RefreshTTL)
	mustE2E(t, err)
	server := httptest.NewTLSServer(app.router(app.images))
	t.Cleanup(server.Close)
	return &e2eAPI{
		basket: app.basket, basketWrite: deps.BasketMutations, profiles: app.profiles, authenticate: app.auth.Authenticate,
		imageRouter: app.router, imageRepo: app.imageRepo, images: app.images,
		objectClient: deps.Minio, objectBucket: cfg.S3.Bucket, s3Timeout: cfg.S3.OperationTimeout,
		ctx: ctx, server: server, pool: deps.Postgres, redis: deps.Redis,
		jwt: jwt, mail: capture, otpKey: bytes.Repeat([]byte{3}, 32),
	}, app.anonymizer
}
