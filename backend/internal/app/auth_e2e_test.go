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
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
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
	accountsdomain "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	accountsrepo "github.com/nemolucky/SLOY/backend/internal/modules/accounts/repository"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/token"
	imagesdomain "github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	imagesrepo "github.com/nemolucky/SLOY/backend/internal/modules/images/repository"
	imageshttp "github.com/nemolucky/SLOY/backend/internal/modules/images/transport/http"
	images "github.com/nemolucky/SLOY/backend/internal/modules/images/usecase"
	usersrepo "github.com/nemolucky/SLOY/backend/internal/modules/users/repository"
	usershttp "github.com/nemolucky/SLOY/backend/internal/modules/users/transport/http"
	users "github.com/nemolucky/SLOY/backend/internal/modules/users/usecase"
	"github.com/nemolucky/SLOY/backend/internal/shared"
	cookies "github.com/nemolucky/SLOY/backend/internal/transport/http/cookies"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpdto"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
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
	profiles     *users.UseCase
	authenticate func(context.Context, domain.Secret) (*domain.Principal, error)
	imageRouter  func(*images.UseCase) http.Handler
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

func (e *e2eAPI) request(t *testing.T, c *http.Client, method, path string, body any, csrf, origin string, tokens ...*http.Cookie) e2eResponse {
	t.Helper()
	out, err := e.send(c, method, path, body, csrf, origin, tokens...)
	mustE2E(t, err)
	return out
}

func (e *e2eAPI) send(c *http.Client, method, path string, body any, csrf, origin string, tokens ...*http.Cookie) (e2eResponse, error) {
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			return e2eResponse{}, err
		}
	}
	return e.sendJSON(c, method, path, raw, csrf, origin, tokens...)
}

func (e *e2eAPI) sendJSON(c *http.Client, method, path string, raw []byte, csrf, origin string, tokens ...*http.Cookie) (e2eResponse, error) {
	req, err := http.NewRequestWithContext(e.ctx, method, e.server.URL+"/api/v1"+path, bytes.NewReader(raw))
	if err != nil {
		return e2eResponse{}, err
	}
	if raw != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	for _, token := range tokens {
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
	res := e.request(t, c, "POST", path, body, csrf, allowedOrigin)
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
	res := e.request(t, c, "POST", "/auth/verify", httpdto.OTPVerificationRequest{ChallengeID: id, Code: code}, "", allowedOrigin)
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
	res := e.request(t, c, "GET", "/accounts/me", nil, "", "")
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

func newE2EAPI(t *testing.T) (*e2eAPI, *accounts.Anonymizer) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	t.Cleanup(cancel)
	pg := startE2EContainer(t, ctx, "5432", "-e", "POSTGRES_USER=e2e", "-e", "POSTGRES_PASSWORD=e2e-only", "-e", "POSTGRES_DB=e2e", "postgres:18-alpine")
	addr := startE2EContainer(t, ctx, "6379", "redis:7-alpine")
	dsn := "postgres://e2e:e2e-only@" + pg + "/e2e?sslmode=disable"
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
	s3 := startE2ES3(t, ctx)
	deps, err := shared.New(ctx, config.Config{
		StartupTimeout: 30 * time.Second,
		Postgres:       config.PostgresConfig{DSN: dsn, MaxConns: 20, ConnMaxLifetime: time.Minute, ConnMaxIdleTime: time.Minute},
		Redis:          config.RedisConfig{Addr: addr},
		S3:             s3,
	})
	mustE2E(t, err)
	t.Cleanup(func() { _ = deps.Close() })
	pool, client := deps.Postgres, deps.Redis
	for client.Ping(ctx).Err() != nil {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}

	e := &e2eAPI{objectClient: deps.Minio, objectBucket: s3.Bucket, s3Timeout: s3.OperationTimeout, ctx: ctx, pool: pool, redis: client, mail: &mailCapture{}, otpKey: bytes.Repeat([]byte{3}, 32)}
	secret := func(b byte) string { return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32)) }
	cfg := config.Config{Environment: config.EnvironmentTest, Mail: config.MailConfig{Provider: "log"},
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
	e.images, e.imageRepo, err = newImages(cfg, deps)
	mustE2E(t, err)
	cfg.Auth.CookieSecure = true
	provider, err := newMailProvider(&cfg, slog.New(slog.NewJSONHandler(e.mail, nil)))
	mustE2E(t, err)
	accountService := accounts.New(accountsrepo.NewPostgres(pool))
	profiles := users.New(usersrepo.NewPostgres(pool), accountService, postgres.NewTxManager(pool))
	auth, err := newAuth(cfg.Auth, cfg.Accounts, deps, provider, accountService, profiles)
	mustE2E(t, err)
	e.profiles, e.authenticate = profiles, auth.usecase.Authenticate
	e.imageRouter = func(service *images.UseCase) http.Handler {
		return newRouter(func(ctx context.Context) error { return deps.Ready(ctx, s3.Bucket) }, auth, newAccountsHandler(accountService, auth), usershttp.NewHandler(profiles),
			imageshttp.NewHandler(service, slog.Default()), []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")})
	}
	e.server = httptest.NewTLSServer(e.imageRouter(e.images))
	t.Cleanup(e.server.Close)
	e.jwt, err = token.NewManager(cfg.Auth.AccessSecret, cfg.Auth.RefreshSecret, cfg.Auth.JWTIssuer, cfg.Auth.JWTAudience, cfg.Auth.AccessTTL, cfg.Auth.RefreshTTL)
	mustE2E(t, err)
	return e, accountService.NewAnonymizer(postgres.NewRootTxManager(pool), profiles, auth.usecase, cfg.Accounts.DeletionGracePeriod)
}

func TestAuthAccountsE2E(t *testing.T) {
	if os.Getenv("SLOY_E2E_TEST") != "1" {
		t.Skip("set SLOY_E2E_TEST=1 for disposable PostgreSQL and Redis and the TLS HTTP router")
	}
	e, anonymizer := newE2EAPI(t)

	t.Run("readiness recovers after S3 bucket returns", func(t *testing.T) {
		assertHealth(t, e, "ready", http.StatusOK)
		redisProbe := redis.NewClient(e.redis.Options())
		isolated := &shared.Shared{Postgres: e.pool, Redis: redisProbe, Minio: e.objectClient}
		mustE2E(t, isolated.Ready(e.ctx, e.objectBucket))
		mustE2E(t, redisProbe.Close())
		if err := isolated.Ready(e.ctx, e.objectBucket); err == nil {
			t.Fatal("ready with unavailable Redis")
		}
		restored := redis.NewClient(e.redis.Options())
		defer func() { _ = restored.Close() }()
		isolated.Redis = restored
		mustE2E(t, isolated.Ready(e.ctx, e.objectBucket))
		mustE2E(t, e.objectClient.RemoveBucket(e.ctx, e.objectBucket))
		assertHealth(t, e, "ready", http.StatusServiceUnavailable)
		assertHealth(t, e, "live", http.StatusOK)
		mustE2E(t, e.objectClient.MakeBucket(e.ctx, e.objectBucket, minio.MakeBucketOptions{}))
		assertHealth(t, e, "ready", http.StatusOK)
	})

	t.Run("proxy preserves independent issuance and verification IP budgets", func(t *testing.T) {
		const limitedIP = "198.51.100.10"
		const otherIP = "198.51.100.11"
		client := e.client(t, false)
		for _, tc := range []struct {
			path, key, body string
			otherStatus     int
		}{
			{"/auth/login", "auth:rate:ip:", `{"email":"proxy-budget@example.test"}`, 200},
			{"/auth/verify", "auth:verify:ip:", fmt.Sprintf(`{"challenge_id":%q,"code":"012345"}`, uuid.New()), 400},
		} {
			mustE2E(t, e.redis.Set(e.ctx, tc.key+limitedIP, 200, time.Minute).Err())
			for _, reqCase := range []struct {
				forwarded string
				status    int
			}{
				{limitedIP, 429},
				{"203.0.113.1, " + limitedIP, 429},
				{"invalid, 203.0.113.2, " + limitedIP, 429},
				{otherIP, tc.otherStatus},
			} {
				req, err := http.NewRequestWithContext(e.ctx, http.MethodPost, e.server.URL+"/api/v1"+tc.path, strings.NewReader(tc.body))
				mustE2E(t, err)
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Origin", allowedOrigin)
				req.Header.Set("X-Forwarded-For", reqCase.forwarded)
				res, err := client.Do(req)
				mustE2E(t, err)
				mustE2E(t, res.Body.Close())
				if res.StatusCode != reqCase.status || (reqCase.status == 429 && res.Header.Get("Retry-After") == "") {
					t.Fatalf("%s: got %d, want %d with Retry-After on 429", tc.path, res.StatusCode, reqCase.status)
				}
			}
			count, err := e.redis.Get(e.ctx, tc.key+otherIP).Int()
			mustE2E(t, err)
			if count != 1 {
				t.Fatalf("%s: other client counter = %d, want 1", tc.path, count)
			}
		}
	})

	t.Run("register, verify once and read account", func(t *testing.T) {
		const email = "register@example.test"
		c := e.client(t, true)
		id, code := e.challenge(t, c, "/auth/register", email, "")
		var count int
		mustE2E(t, e.pool.QueryRow(e.ctx, "SELECT count(*) FROM auth.accounts WHERE email=$1", email).Scan(&count))
		if count != 0 {
			t.Fatal("registration created an account before Verify")
		}
		session := e.verify(t, c, id, code)
		e.me(t, c, session.account.ID)
		var first, last *string
		mustE2E(t, e.pool.QueryRow(e.ctx, "SELECT first_name,last_name FROM users.users WHERE id=$1", session.account.ID).Scan(&first, &last))
		if first != nil || last != nil {
			t.Fatal("profile names should be nullable")
		}
		owner, err := e.redis.HGet(e.ctx, "auth:session:"+session.id.String(), "account_id").Result()
		mustE2E(t, err)
		if owner != session.account.ID.String() {
			t.Fatal("session belongs to a different account")
		}
		replay := e.request(t, c, "POST", "/auth/verify", httpdto.OTPVerificationRequest{ChallengeID: id, Code: code}, "", allowedOrigin)
		expectHTTP(t, replay, 400, "invalid_otp")
	})

	t.Run("neutral Login, attempts, expiry, cooldown and shared limits", func(t *testing.T) {
		client := e.client(t, true)
		const email = "login@example.test"
		id, code := e.challenge(t, client, "/auth/register", email, "")
		active := e.verify(t, client, id, code)
		_, err := e.pool.Exec(e.ctx, `INSERT INTO auth.accounts (email,status,deleted_at,anonymized_at)
			VALUES ('blocked@example.test','blocked',NULL,NULL),
			('deleted@example.test','active',now(),NULL),
			(NULL,'active',now()-interval '8 days',now())`)
		mustE2E(t, err)
		for _, email := range []string{"unknown@example.test", "blocked@example.test", "deleted@example.test", "former-anonymized@example.test"} {
			before := e.mail.snapshot()
			res := e.request(t, client, "POST", "/auth/login", httpdto.EmailRequest{Email: email}, "", allowedOrigin)
			expectHTTP(t, res, 200, "")
			var neutral httpdto.ChallengeResponse
			mustE2E(t, json.Unmarshal(res.body, &neutral))
			if neutral.ChallengeID == uuid.Nil || neutral.ExpiresIn != 300 || neutral.ResendAfter != 60 || e.mail.snapshot() != before {
				t.Fatal("ineligible Login was not neutral")
			}
			expectHTTP(t, e.request(t, client, "POST", "/auth/verify", httpdto.OTPVerificationRequest{ChallengeID: neutral.ChallengeID, Code: "000000"}, "", allowedOrigin), 400, "invalid_otp")
		}
		e.clearCooldown(t, email)
		id, code = e.challenge(t, client, "/auth/login", email, "")
		cooldown := e.request(t, client, "POST", "/accounts/restore", httpdto.EmailRequest{Email: email}, "", allowedOrigin)
		expectHTTP(t, cooldown, 429, "rate_limited")
		if cooldown.header.Get("Retry-After") == "" {
			t.Fatal("missing Retry-After")
		}
		wrong := "000000"
		if code == wrong {
			wrong = "111111"
		}
		for range 5 {
			expectHTTP(t, e.request(t, client, "POST", "/auth/verify", httpdto.OTPVerificationRequest{ChallengeID: id, Code: wrong}, "", allowedOrigin), 400, "invalid_otp")
		}
		expectHTTP(t, e.request(t, client, "POST", "/auth/verify", httpdto.OTPVerificationRequest{ChallengeID: id, Code: code}, "", allowedOrigin), 400, "invalid_otp")
		e.clearCooldown(t, email)
		id, code = e.challenge(t, client, "/auth/login", email, "")
		mustE2E(t, e.redis.HSet(e.ctx, "auth:otp:"+id.String(), "expires_at", time.Now().Add(-time.Second).UnixMilli()).Err())
		expectHTTP(t, e.request(t, client, "POST", "/auth/verify", httpdto.OTPVerificationRequest{ChallengeID: id, Code: code}, "", allowedOrigin), 400, "invalid_otp")
		e.clearCooldown(t, email)
		id, code = e.challenge(t, client, "/auth/login", email, "")
		logged := e.verify(t, client, id, code)
		if logged.account.ID != active.account.ID {
			t.Fatal("Login changed account ID")
		}
		e.clearCooldown(t, email)
		e.challenge(t, client, "/auth/login", email, "")
		e.clearCooldown(t, email)
		expectHTTP(t, e.request(t, client, "POST", "/accounts/restore", httpdto.EmailRequest{Email: email}, "", allowedOrigin), 429, "rate_limited")
	})

	t.Run("two devices, expired access, refresh, replay and logout", func(t *testing.T) {
		const email = "devices@example.test"
		first, second, raw := e.client(t, true), e.client(t, true), e.client(t, false)
		id, code := e.challenge(t, first, "/auth/register", email, "")
		a := e.verify(t, first, id, code)
		e.clearCooldown(t, email)
		id, code = e.challenge(t, second, "/auth/login", email, "")
		b := e.verify(t, second, id, code)
		if a.id == b.id || a.csrf == b.csrf || a.refresh.Value == b.refresh.Value {
			t.Fatal("devices share session credentials")
		}
		e.me(t, first, a.account.ID)
		expired, err := e.jwt.IssueTokenPair(a.account.ID, a.id, a.account.Role, time.Now().Add(-16*time.Minute))
		mustE2E(t, err)
		expiredAccess := &http.Cookie{Name: cookies.AccessCookieName, Value: string(expired.AccessToken)}
		for _, tc := range []struct{ csrf, origin, code string }{
			{"", allowedOrigin, "csrf_invalid"},
			{"wrong-csrf", allowedOrigin, "csrf_invalid"},
			{b.csrf, allowedOrigin, "csrf_invalid"},
			{a.csrf, "", "origin_not_allowed"},
			{a.csrf, "https://other.example.test", "origin_not_allowed"},
			{a.csrf, allowedOrigin + ".other.test", "origin_not_allowed"},
			{a.csrf, allowedOrigin + ":9443", "origin_not_allowed"},
		} {
			expectHTTP(t, e.request(t, raw, "POST", "/auth/refresh", nil, tc.csrf, tc.origin, a.refresh), 403, tc.code)
		}
		old, err := e.jwt.ValidateRefreshToken(domain.Secret(a.refresh.Value), time.Now())
		mustE2E(t, err)
		originalExpiry, err := e.redis.PExpireTime(e.ctx, "auth:session:"+a.id.String()).Result()
		mustE2E(t, err)
		for _, tokens := range [][]*http.Cookie{{a.refresh}, {expiredAccess, a.refresh}} {
			res := e.request(t, raw, "GET", "/auth/csrf", nil, "", "", tokens...)
			expectHTTP(t, res, 200, "")
			var csrf httpdto.CSRFResponse
			mustE2E(t, json.Unmarshal(res.body, &csrf))
			if csrf.CSRFToken != a.csrf {
				t.Fatal("CSRF changed")
			}
		}
		sameExpiry, err := e.redis.PExpireTime(e.ctx, "auth:session:"+a.id.String()).Result()
		mustE2E(t, err)
		if sameExpiry != originalExpiry {
			t.Fatal("rejected requests modified the session lifetime")
		}
		timer := time.NewTimer(max(0, time.Until(old.IssuedAt.Add(time.Second))))
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-e.ctx.Done():
			t.Fatal(e.ctx.Err())
		}
		refreshed := e.request(t, raw, "POST", "/auth/refresh", nil, a.csrf, allowedOrigin, expiredAccess, a.refresh)
		expectHTTP(t, refreshed, 204, "")
		if len(refreshed.cookies) != 2 || refreshed.cookies[1].Value == a.refresh.Value {
			t.Fatal("refresh did not rotate")
		}
		newClaims, err := e.jwt.ValidateRefreshToken(domain.Secret(refreshed.cookies[1].Value), time.Now())
		mustE2E(t, err)
		if newClaims.SessionID != a.id || !newClaims.ExpiresAt.After(old.ExpiresAt) {
			t.Fatal("refresh did not preserve session or extend JWT lifetime")
		}
		extended, err := e.redis.PExpireTime(e.ctx, "auth:session:"+a.id.String()).Result()
		mustE2E(t, err)
		if extended <= originalExpiry {
			t.Fatal("refresh did not extend Redis TTL")
		}
		expectHTTP(t, e.request(t, raw, "GET", "/accounts/me", nil, "", "", refreshed.cookies[0]), 200, "")
		expectHTTP(t, e.request(t, raw, "GET", "/auth/csrf", nil, "", "", a.refresh), 401, "unauthorized")
		csrfRes := e.request(t, raw, "GET", "/auth/csrf", nil, "", "", refreshed.cookies[1])
		expectHTTP(t, csrfRes, 200, "")
		var csrf httpdto.CSRFResponse
		mustE2E(t, json.Unmarshal(csrfRes.body, &csrf))
		if csrf.CSRFToken != a.csrf {
			t.Fatal("rotation changed CSRF")
		}
		loggedOut := e.request(t, raw, "POST", "/auth/logout", nil, a.csrf, allowedOrigin, expiredAccess, refreshed.cookies[1])
		expectHTTP(t, loggedOut, 204, "")
		u, _ := url.Parse(e.server.URL + "/api/v1/auth/")
		first.Jar.SetCookies(u, loggedOut.cookies)
		if len(first.Jar.Cookies(u)) != 0 {
			t.Fatal("logout did not remove both cookies")
		}
		expectHTTP(t, e.request(t, raw, "GET", "/accounts/me", nil, "", "", refreshed.cookies[0]), 401, "unauthorized")
		e.me(t, second, b.account.ID)

		replayed := e.request(t, raw, "POST", "/auth/refresh", nil, b.csrf, allowedOrigin, b.refresh)
		expectHTTP(t, replayed, 204, "")
		rejected := e.request(t, raw, "POST", "/auth/refresh", nil, b.csrf, allowedOrigin, b.refresh)
		expectHTTP(t, rejected, 401, "unauthorized")
		if len(rejected.cookies) != 0 {
			t.Fatal("stale refresh response tried to overwrite browser cookies")
		}
		expectHTTP(t, e.request(t, raw, "GET", "/accounts/me", nil, "", "", replayed.cookies[0]), 401, "unauthorized")
	})

	t.Run("delete, restore and anonymize", func(t *testing.T) {
		const email = "lifecycle@example.test"
		first, second, raw := e.client(t, true), e.client(t, true), e.client(t, false)
		id, code := e.challenge(t, first, "/auth/register", email, "")
		a := e.verify(t, first, id, code)
		principal, err := e.authenticate(e.ctx, domain.Secret(a.access.Value))
		mustE2E(t, err)
		// Both writes retain the principal authenticated before deletion.
		afterDelete := queueProfileWrite(t, e, principal)
		afterRestoreWrite := queueProfileWrite(t, e, principal)

		var historicalInput bytes.Buffer
		mustE2E(t, png.Encode(&historicalInput, image.NewGray(image.Rect(0, 0, 1, 1))))
		historical, err := e.images.Upload(e.ctx, a.account.ID, imagesdomain.VisibilityPrivate, &historicalInput)
		mustE2E(t, err)
		_, err = e.pool.Exec(e.ctx, `WITH product AS (
   INSERT INTO catalog.products(title,price,unit) VALUES ('Historical image',1,'piece') RETURNING id
  ) INSERT INTO catalog.product_images(product_id,image_id) SELECT id,$1 FROM product`, historical.ID)
		mustE2E(t, err)
		_, err = e.pool.Exec(e.ctx, `WITH new_order AS (
   INSERT INTO orders.orders(user_id,order_number,type,recipient_name,recipient_phone,description,idempotency_key,request_hash)
   VALUES ($1,'e2e-image-history','custom','Name','Phone','Description',uuidv7(),'hash') RETURNING id
  ), new_chat AS (
   INSERT INTO chat.chats(order_id) SELECT id FROM new_order RETURNING id
  ), message AS (
   INSERT INTO chat.messages(chat_id,sender_id,content,client_message_id)
   SELECT id,$1,'Attachment',uuidv7() FROM new_chat RETURNING id
  )
  INSERT INTO chat.message_attachments(message_id,image_id) SELECT id,$2 FROM message`, a.account.ID, historical.ID)
		mustE2E(t, err)
		checkHistory := func() {
			t.Helper()
			row, err := e.imageRepo.GetByID(e.ctx, historical.ID)
			mustE2E(t, err)
			if row.Status != imagesdomain.StatusReady || row.UploadedBy != a.account.ID {
				t.Fatal("historical attachment changed")
			}
			var refs int
			mustE2E(t, e.pool.QueryRow(e.ctx, `SELECT
    (SELECT count(*) FROM catalog.product_images WHERE image_id=$1)+
    (SELECT count(*) FROM chat.message_attachments WHERE image_id=$1)`, historical.ID).Scan(&refs))
			if refs != 2 {
				t.Fatal("historical references disappeared")
			}
			_, err = e.objectClient.StatObject(e.ctx, e.objectBucket, historical.ObjectKey, minio.StatObjectOptions{})
			mustE2E(t, err)
		}

		savedProfile := e.request(t, first, "PATCH", "/users/me", map[string]string{"first_name": "Lifecycle", "phone": "+79991234567"}, a.csrf, allowedOrigin)
		expectHTTP(t, savedProfile, 200, "")
		e.clearCooldown(t, email)
		id, code = e.challenge(t, second, "/auth/login", email, "")
		b := e.verify(t, second, id, code)
		// Retain a login challenge issued before deletion.
		e.clearCooldown(t, email)
		loginID, loginCode := e.challenge(t, raw, "/auth/login", email, "")
		e.clearCooldown(t, email)
		deleteID, deleteCode := e.challenge(t, first, "/accounts/me/delete", email, a.csrf)
		fields, err := e.redis.HMGet(e.ctx, "auth:otp:"+deleteID.String(), "account_id", "session_id").Result()
		mustE2E(t, err)
		if len(fields) != 2 || fields[0] != a.account.ID.String() || fields[1] != a.id.String() {
			t.Fatal("delete OTP lacks account/session binding")
		}
		budgetKey := "auth:verify:ip:127.0.0.1"
		mustE2E(t, e.redis.Set(e.ctx, budgetKey, 200, time.Minute).Err())
		check := httpdto.OTPVerificationRequest{ChallengeID: deleteID, Code: deleteCode}
		known := e.request(t, raw, "POST", "/auth/verify", check, "", allowedOrigin)
		unknown := e.request(t, raw, "POST", "/auth/verify", httpdto.OTPVerificationRequest{ChallengeID: uuid.New(), Code: deleteCode}, "", allowedOrigin)
		protected := e.request(t, first, "DELETE", "/accounts/me", check, a.csrf, allowedOrigin)
		for _, res := range []e2eResponse{known, unknown, protected} {
			expectHTTP(t, res, 429, "rate_limit_exceeded")
			if res.header.Get("Retry-After") == "" {
				t.Fatal("verification limit had no Retry-After")
			}
		}
		if string(known.body) != string(unknown.body) {
			t.Fatal("public verification rate response differs for an unknown challenge")
		}
		mustE2E(t, e.redis.Del(e.ctx, budgetKey).Err())

		otherPurpose := httpdto.OTPVerificationRequest{ChallengeID: loginID, Code: loginCode}
		expectHTTP(t, e.request(t, first, "DELETE", "/accounts/me", otherPurpose, a.csrf, allowedOrigin), 400, "invalid_otp")
		del := httpdto.OTPVerificationRequest{ChallengeID: deleteID, Code: deleteCode}
		expectHTTP(t, e.request(t, second, "DELETE", "/accounts/me", del, b.csrf, allowedOrigin), 400, "invalid_otp")
		type concurrentPatchResult struct {
			response e2eResponse
			err      error
		}
		patchDone := make(chan concurrentPatchResult, 1)
		go func() {
			response, patchErr := e.send(first, "PATCH", "/users/me", map[string]string{"first_name": "Lifecycle"}, a.csrf, allowedOrigin)
			patchDone <- concurrentPatchResult{response, patchErr}
		}()
		expectHTTP(t, e.request(t, first, "DELETE", "/accounts/me", del, a.csrf, allowedOrigin), 204, "")
		if err := afterDelete(); !errors.Is(err, accountsdomain.ErrAccountDeleted) {
			t.Fatalf("stale write after delete: %v", err)
		}
		checkHistory()
		racedPatch := <-patchDone
		mustE2E(t, racedPatch.err)
		if racedPatch.response.status == 200 {
			savedProfile = racedPatch.response
		} else {
			expectHTTP(t, racedPatch.response, 401, "unauthorized")
		}
		expectHTTP(t, e.request(t, raw, "GET", "/users/me", nil, "", "", a.access), 401, "unauthorized")
		expectHTTP(t, e.request(t, raw, "PATCH", "/users/me", map[string]string{"first_name": "Rejected"}, a.csrf, allowedOrigin, a.access), 401, "unauthorized")
		var name *string
		mustE2E(t, e.pool.QueryRow(e.ctx, "SELECT first_name FROM users.users WHERE id=$1", a.account.ID).Scan(&name))
		if name == nil || *name != "Lifecycle" {
			t.Fatal("soft delete changed profile")
		}
		var epoch int64
		var deletedAt time.Time
		var keptEmail string
		mustE2E(t, e.pool.QueryRow(e.ctx, "SELECT auth_version,deleted_at,email FROM auth.accounts WHERE id=$1", a.account.ID).Scan(&epoch, &deletedAt, &keptEmail))
		if epoch != 2 || keptEmail != email {
			t.Fatal("soft delete did not preserve identity or increment version")
		}
		for _, s := range []e2eSession{a, b} {
			expectHTTP(t, e.request(t, raw, "GET", "/accounts/me", nil, "", "", s.access), 401, "unauthorized")
			_, err := e.redis.HGet(e.ctx, "auth:session:"+s.id.String(), "account_id").Result()
			if err != redis.Nil {
				t.Fatalf("session survived soft delete: %v", err)
			}
		}
		expectHTTP(t, e.request(t, raw, "DELETE", "/accounts/me", del, a.csrf, allowedOrigin, a.access), 401, "unauthorized")
		var again time.Time
		mustE2E(t, e.pool.QueryRow(e.ctx, "SELECT deleted_at FROM auth.accounts WHERE id=$1", a.account.ID).Scan(&again))
		if !again.Equal(deletedAt) {
			t.Fatal("repeated delete modified deleted_at")
		}
		u, _ := url.Parse(e.server.URL + "/api/v1/auth/")
		if len(first.Jar.Cookies(u)) != 0 {
			t.Fatal("ConfirmDelete did not clear both cookies")
		}
		var profileCount int
		mustE2E(t, e.pool.QueryRow(e.ctx, "SELECT count(*) FROM users.users WHERE id=$1", a.account.ID).Scan(&profileCount))
		if profileCount != 1 {
			t.Fatal("soft delete removed profile")
		}
		e.clearCooldown(t, email)
		before := e.mail.snapshot()
		expectHTTP(t, e.request(t, raw, "POST", "/auth/register", httpdto.EmailRequest{Email: email}, "", allowedOrigin), 200, "")
		if e.mail.snapshot() != before {
			t.Fatal("reserved email received a new registration OTP")
		}

		// Advance only this account's test rate-limit window.
		mac := hmac.New(sha256.New, e.otpKey)
		_, _ = mac.Write([]byte("auth:otp-rate-email\x00" + email))
		mustE2E(t, e.redis.Del(e.ctx, "auth:rate:email:"+hex.EncodeToString(mac.Sum(nil))).Err())
		e.clearCooldown(t, email)
		id, code = e.challenge(t, first, "/accounts/restore", email, "")
		restored := e.verify(t, first, id, code)
		if restored.account.ID != a.account.ID || restored.id == a.id || restored.id == b.id {
			t.Fatal("restore changed account ID or reused a session")
		}
		e.me(t, first, a.account.ID)
		var cleared *time.Time
		checkProfile := func(want int) {
			t.Helper()
			mustE2E(t, e.pool.QueryRow(e.ctx, "SELECT count(*) FROM users.users WHERE id=$1", a.account.ID).Scan(&profileCount))
			if profileCount != want {
				t.Fatalf("profile count %d, want %d", profileCount, want)
			}
		}
		mustE2E(t, e.pool.QueryRow(e.ctx, "SELECT auth_version,deleted_at FROM auth.accounts WHERE id=$1", a.account.ID).Scan(&epoch, &cleared))
		if epoch != 3 || cleared != nil {
			t.Fatal("restore did not reset deletion or increment version")
		}
		checkProfile(1)
		if err := afterRestoreWrite(); !errors.Is(err, accountsdomain.ErrAccountStateConflict) {
			t.Fatalf("stale write after restore: %v", err)
		}
		checkHistory()
		afterRestore := e.request(t, first, "GET", "/users/me", nil, "", "")
		expectHTTP(t, afterRestore, 200, "")
		if !bytes.Equal(afterRestore.body, savedProfile.body) {
			t.Fatal("restore changed profile")
		}
		expectHTTP(t, e.request(t, raw, "GET", "/accounts/me", nil, "", "", a.access), 401, "unauthorized")
		expectHTTP(t, e.request(t, raw, "POST", "/auth/verify", otherPurpose, "", allowedOrigin), 400, "invalid_otp")

		// Age a deleted account through the fixture rather than waiting seven days.
		_, err = e.pool.Exec(e.ctx, "UPDATE auth.accounts SET deleted_at=now()-interval '8 days', auth_version=auth_version+1 WHERE id=$1", a.account.ID)
		mustE2E(t, err)
		// Race the repository-backed use case as if an update had already passed HTTP authentication.
		updateDone := make(chan error, 1)
		start := make(chan struct{})
		go func() {
			<-start
			value := "In flight"
			_, updateErr := e.profiles.UpdateProfile(e.ctx, a.account.ID, 3, users.ProfileUpdate{
				FirstName: users.FieldUpdate{Set: true, Value: &value},
			})
			updateDone <- updateErr
		}()
		close(start)
		changed, err := anonymizer.AnonymizeAccount(e.ctx, a.account.ID, time.Now().UTC())
		updateErr := <-updateDone
		if !errors.Is(updateErr, accountsdomain.ErrAccountDeleted) && !errors.Is(updateErr, accountsdomain.ErrAccountAnonymized) {
			t.Fatal(updateErr)
		}
		mustE2E(t, err)
		if !changed {
			t.Fatal("eligible account did not anonymize")
		}
		var removedEmail *string
		var anonymizedAt time.Time
		mustE2E(t, e.pool.QueryRow(e.ctx, "SELECT email,anonymized_at FROM auth.accounts WHERE id=$1", a.account.ID).Scan(&removedEmail, &anonymizedAt))
		if removedEmail != nil || anonymizedAt.IsZero() {
			t.Fatal("anonymization did not clear email")
		}
		checkProfile(0)
		checkHistory()
		value := "Cannot recreate"
		_, err = e.profiles.UpdateProfile(e.ctx, a.account.ID, 3, users.ProfileUpdate{FirstName: users.FieldUpdate{Set: true, Value: &value}})
		if !errors.Is(err, accountsdomain.ErrAccountAnonymized) {
			t.Fatalf("update after anonymization: %v", err)
		}
		expectHTTP(t, e.request(t, raw, "GET", "/users/me", nil, "", "", restored.access), 401, "unauthorized")
		e.clearCooldown(t, email)
		before = e.mail.snapshot()
		expectHTTP(t, e.request(t, raw, "POST", "/accounts/restore", httpdto.EmailRequest{Email: email}, "", allowedOrigin), 202, "")
		if e.mail.snapshot() != before {
			t.Fatal("anonymized email received restore OTP")
		}
		e.clearCooldown(t, email)
		newBrowser := e.client(t, true)
		id, code = e.challenge(t, newBrowser, "/auth/register", email, "")
		replacement := e.verify(t, newBrowser, id, code)
		checkHistory()
		expectEmptyUsersProfile(t, e.request(t, newBrowser, "GET", "/users/me?account_id="+a.account.ID.String(), nil, "", ""), replacement.account.ID)
		expectHTTP(t, e.request(t, raw, "PATCH", "/users/me", map[string]string{"first_name": "Old session"}, restored.csrf, allowedOrigin, restored.access), 401, "unauthorized")
		if replacement.account.ID == a.account.ID {
			t.Fatal("registration reused old UUID")
		}
	})

	t.Run("restore confirmation rechecks grace period", func(t *testing.T) {
		const email = "restore-window@example.test"
		c := e.client(t, false)
		id, code := e.challenge(t, c, "/auth/register", email, "")
		s := e.verify(t, c, id, code)
		_, err := e.pool.Exec(e.ctx, "UPDATE auth.accounts SET deleted_at=now()-interval '6 days', auth_version=2 WHERE id=$1", s.account.ID)
		mustE2E(t, err)
		e.clearCooldown(t, email)
		id, code = e.challenge(t, c, "/accounts/restore", email, "")
		_, err = e.pool.Exec(e.ctx, "UPDATE auth.accounts SET deleted_at=now()-interval '7 days' WHERE id=$1", s.account.ID)
		mustE2E(t, err)
		expectHTTP(t, e.request(t, c, "POST", "/auth/verify", httpdto.OTPVerificationRequest{ChallengeID: id, Code: code}, "", allowedOrigin), 409, "account_state_conflict")
		e.clearCooldown(t, email)
		before := e.mail.snapshot()
		expectHTTP(t, e.request(t, c, "POST", "/accounts/restore", httpdto.EmailRequest{Email: email}, "", allowedOrigin), 202, "")
		if e.mail.snapshot() != before {
			t.Fatal("out-of-window account received OTP")
		}
		var version int
		mustE2E(t, e.pool.QueryRow(e.ctx, "SELECT auth_version FROM auth.accounts WHERE id=$1 AND deleted_at IS NOT NULL", s.account.ID).Scan(&version))
		if version != 2 {
			t.Fatal("expired restore modified the account")
		}
	})

	t.Run("concurrent Register, Verify and Refresh over HTTP", func(t *testing.T) {
		const email = "concurrent-http@example.test"
		c := e.client(t, false)
		parallel := func(path string, body any, csrf string, tokens ...*http.Cookie) (e2eResponse, e2eResponse) {
			t.Helper()
			type result struct {
				response e2eResponse
				err      error
			}
			done := make(chan result, 2)
			start := make(chan struct{})
			for range 2 {
				go func() {
					<-start
					res, err := e.send(c, "POST", path, body, csrf, allowedOrigin, tokens...)
					done <- result{res, err}
				}()
			}
			close(start)
			first, second := <-done, <-done
			mustE2E(t, first.err)
			mustE2E(t, second.err)
			if first.response.status > second.response.status {
				return second.response, first.response
			}
			return first.response, second.response
		}
		before := e.mail.snapshot()
		ok, limited := parallel("/auth/register", httpdto.EmailRequest{Email: email}, "")
		expectHTTP(t, ok, 200, "")
		expectHTTP(t, limited, 429, "rate_limited")
		var challenge httpdto.ChallengeResponse
		mustE2E(t, json.Unmarshal(ok.body, &challenge))
		code := e.mail.code(t, before, email)
		ok, replayed := parallel("/auth/verify", httpdto.OTPVerificationRequest{ChallengeID: challenge.ChallengeID, Code: code}, "")
		expectHTTP(t, ok, 200, "")
		expectHTTP(t, replayed, 400, "invalid_otp")
		var verified httpdto.VerifyResponse
		mustE2E(t, json.Unmarshal(ok.body, &verified))
		var count int
		mustE2E(t, e.pool.QueryRow(e.ctx, "SELECT count(*) FROM auth.accounts WHERE email=$1", email).Scan(&count))
		sessions, err := e.redis.ZCard(e.ctx, "auth:account_sessions:"+verified.Account.ID.String()).Result()
		mustE2E(t, err)
		if count != 1 || sessions != 1 || len(ok.cookies) != 2 {
			t.Fatal("concurrent Verify produced extra accounts or sessions")
		}
		rotated, rejected := parallel("/auth/refresh", nil, verified.CSRFToken, ok.cookies[1])
		expectHTTP(t, rotated, 204, "")
		expectHTTP(t, rejected, 401, "unauthorized")
		if len(rotated.cookies) != 2 || len(rejected.cookies) != 0 {
			t.Fatal("refresh race returned unexpected cookies")
		}
		expectHTTP(t, e.request(t, c, "GET", "/accounts/me", nil, "", "", rotated.cookies[0]), 401, "unauthorized")
		sessions, err = e.redis.ZCard(e.ctx, "auth:account_sessions:"+verified.Account.ID.String()).Result()
		mustE2E(t, err)
		if sessions != 0 {
			t.Fatal("refresh replay left a session in the account index")
		}
	})

	t.Run("Users profiles", func(t *testing.T) { testUsersProfiles(t, e) })

	t.Run("Images use case", func(t *testing.T) { testImagesUseCase(t, e) })

	t.Run("reject dependency failures at the HTTP boundary", func(t *testing.T) {
		c := e.client(t, false)
		e.pool.Close()
		assertHealth(t, e, "ready", http.StatusServiceUnavailable)
		assertHealth(t, e, "live", http.StatusOK)
		expectHTTP(t, e.request(t, c, http.MethodGet, "/images/"+uuid.NewString(), nil, "", ""), 503, "service_unavailable")
		expectHTTP(t, e.request(t, c, "POST", "/auth/register", httpdto.EmailRequest{Email: "pg-down@example.test"}, "", allowedOrigin), 503, "service_unavailable")
		mustE2E(t, e.redis.Close())
		expectHTTP(t, e.request(t, c, "POST", "/auth/register", httpdto.EmailRequest{Email: "redis-down@example.test"}, "", allowedOrigin), 503, "service_unavailable")
		expectHTTP(t, e.request(t, c, "POST", "/auth/verify", httpdto.OTPVerificationRequest{ChallengeID: uuid.New(), Code: "012345"}, "", allowedOrigin), 503, "service_unavailable")
	})
}

func assertHealth(t *testing.T, e *e2eAPI, path string, status int) {
	t.Helper()
	res, err := e.client(t, false).Get(e.server.URL + "/health/" + path)
	mustE2E(t, err)
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != status {
		t.Fatalf("health %s: got %d, want %d", path, res.StatusCode, status)
	}
	if status == http.StatusServiceUnavailable {
		body, err := io.ReadAll(res.Body)
		mustE2E(t, err)
		if string(body) != "dependency unavailable\n" {
			t.Fatalf("unexpected health error: %q", body)
		}
	}
}

func queueProfileWrite(t *testing.T, e *e2eAPI, principal *domain.Principal) func() error {
	start, done := make(chan struct{}), make(chan error, 1)
	go func() {
		select {
		case <-t.Context().Done():
			done <- t.Context().Err()
		case <-start:
			value := "Stale write"
			_, err := e.profiles.UpdateProfile(t.Context(), principal.AccountID, principal.AuthVersion, users.ProfileUpdate{
				FirstName: users.FieldUpdate{Set: true, Value: &value},
			})
			done <- err
		}
	}()
	return func() error { close(start); return <-done }
}
