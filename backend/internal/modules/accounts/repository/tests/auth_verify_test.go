package repository_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	accountdomain "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	accountsrepo "github.com/nemolucky/SLOY/backend/internal/modules/accounts/repository"
	accountshttp "github.com/nemolucky/SLOY/backend/internal/modules/accounts/transport/http"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/worker"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/otp"
	authredis "github.com/nemolucky/SLOY/backend/internal/modules/auth/repository/redis"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/token"
	authhttp "github.com/nemolucky/SLOY/backend/internal/modules/auth/transport/http"
	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	usersrepo "github.com/nemolucky/SLOY/backend/internal/modules/users/repository"
	users "github.com/nemolucky/SLOY/backend/internal/modules/users/usecase"
	httpcookies "github.com/nemolucky/SLOY/backend/internal/transport/http/cookies"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpdto"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
	"github.com/redis/go-redis/v9"
)

type suppressOTPLog struct{}

func (suppressOTPLog) SendOTP(context.Context, string, domain.OTPPurpose, string) error { return nil }

type afterCommit struct {
	auth.TransactionManager
	closeRedis func() error
}

func (a afterCommit) WithTx(ctx context.Context, fn func(context.Context) error) error {
	if err := a.TransactionManager.WithTx(ctx, fn); err != nil {
		return err
	}
	return a.closeRedis()
}

type deleteRaceSessions struct {
	auth.SessionsRepository
	beforeCreate func()
	afterRotate  func()
}

func (s deleteRaceSessions) Create(ctx context.Context, session domain.Session) error {
	if s.beforeCreate != nil {
		s.beforeCreate()
	}
	return s.SessionsRepository.Create(ctx, session)
}

func (s deleteRaceSessions) Rotate(ctx context.Context, rotation auth.SessionRotation) error {
	err := s.SessionsRepository.Rotate(ctx, rotation)
	if err == nil && s.afterRotate != nil {
		s.afterRotate()
	}
	return err
}

type closedRevocation struct {
	auth.SessionsRepository
	closed *authredis.RedisSessions
}

func (s closedRevocation) RevokeAll(ctx context.Context, id uuid.UUID, throughVersion int64) error {
	return s.closed.RevokeAll(ctx, id, throughVersion)
}

type restoreRaceSessions struct {
	auth.SessionsRepository
	late        domain.Session
	afterCreate func()
}

func (s restoreRaceSessions) RevokeAll(ctx context.Context, id uuid.UUID, throughVersion int64) error {
	if err := s.SessionsRepository.RevokeAll(ctx, id, throughVersion); err != nil {
		return err
	}
	if err := s.SessionsRepository.Create(ctx, s.late); err != nil {
		return err
	}
	s.afterCreate()
	return nil
}

type synchronizedAnonymization struct {
	*accounts.Anonymizer
	listed  *sync.WaitGroup
	results chan anonymizationResult
}

type anonymizationResult struct {
	changed bool
	err     error
}

func (s synchronizedAnonymization) ListPending(ctx context.Context, now time.Time, limit int, after *accounts.AnonymizationCandidate) ([]accounts.AnonymizationCandidate, error) {
	out, err := s.Anonymizer.ListPending(ctx, now, limit, after)
	s.listed.Done()
	s.listed.Wait()
	return out, err
}

func (s synchronizedAnonymization) AnonymizeAccount(ctx context.Context, id uuid.UUID, now time.Time) (bool, error) {
	changed, err := s.Anonymizer.AnonymizeAccount(ctx, id, now)
	s.results <- anonymizationResult{changed, err}
	return changed, err
}

func TestAuthVerifyIntegration(t *testing.T) {
	if os.Getenv("SLOY_MIGRATION_TEST") != "1" || os.Getenv("SLOY_REDIS_TEST") != "1" {
		t.Skip("set SLOY_MIGRATION_TEST=1 and SLOY_REDIS_TEST=1 for disposable PostgreSQL and Redis")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	pool := disposablePostgres(t, ctx)
	client := verifyRedis(t, ctx)
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cookies, err := httpcookies.New(false, "lax")
	must(t, err)
	accountsService := accounts.New(accountsrepo.NewPostgres(pool))
	verifyIP := netip.MustParseAddr("192.0.2.100")
	otpRepo, err := authredis.NewRedisOTP(client, bytes.Repeat([]byte{4}, 32), auth.VerificationRateLimits{
		GlobalMax: 1000, GlobalWindow: time.Minute, IPMax: 1000, IPWindow: time.Minute, EmailMax: 100, EmailWindow: time.Minute,
	})
	must(t, err)
	sessions := authredis.NewRedisSessions(client)
	secret := func(b byte) string { return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32)) }
	hasher, err := otp.NewHasher(secret(1))
	must(t, err)
	manager, err := token.NewManager(secret(2), secret(3), "fixture", "fixture-api", 15*time.Minute, 720*time.Hour)
	must(t, err)
	limiter, err := authredis.NewRedisOTPRateLimiter(client, bytes.Repeat([]byte{4}, 32))
	must(t, err)
	tx := postgres.NewTxManager(pool)
	newWithSessions := func(profiles auth.ProfileCreator, trans auth.TransactionManager, sessionRepo auth.SessionsRepository) *auth.UseCase {
		return auth.New(accountsService, limiter, otpRepo, suppressOTPLog{}, func(int) (string, error) { return "012345", nil }, hasher.Hash,
			auth.RegisterConfig{OTPLength: 6, OTPTTL: 5 * time.Minute, Limits: auth.OTPRateLimits{Cooldown: time.Minute, EmailPerHour: 5, GlobalMax: 300, GlobalWindow: time.Hour, IPMax: 50, IPWindow: time.Minute}},
			auth.Verification{Accounts: accountsService, Deletion: accountsService, Restoration: accountsService, DeletionGracePeriod: 7 * 24 * time.Hour, Profiles: profiles, Transactions: trans, Tokens: manager, Sessions: sessionRepo, MaxAttempts: 5})
	}
	newUseCase := func(profiles auth.ProfileCreator, trans auth.TransactionManager) *auth.UseCase {
		return newWithSessions(profiles, trans, sessions)
	}
	seedChallenge := func(t *testing.T, email string, purpose domain.OTPPurpose) auth.VerifyInput {
		t.Helper()
		id := uuid.New()
		now := time.Now()
		must(t, otpRepo.Create(ctx, domain.OTPChallenge{ID: id, Email: email, Purpose: purpose, CodeHash: hasher.Hash(id, "012345"),
			CreatedAt: now, ExpiresAt: now.Add(time.Minute)}, time.Minute))
		return auth.VerifyInput{IP: verifyIP, ChallengeID: id, Code: "012345"}
	}
	profiles := users.NewProfiles(usersrepo.NewPostgres(pool))
	r := newUseCase(profiles, tx)
	accountsHandler := accountshttp.NewHandler(accountsService, r, cookies)
	t.Run("register then login", func(t *testing.T) {
		input := auth.RegisterInput{Email: "verify@example.test", IP: netip.MustParseAddr("192.0.2.1")}
		challenge, err := r.Register(ctx, input)
		must(t, err)
		registered, err := r.Verify(ctx, auth.VerifyInput{IP: verifyIP, ChallengeID: challenge.ChallengeID, Code: "012345"})
		must(t, err)
		var firstName, lastName *string
		must(t, pool.QueryRow(ctx, "SELECT first_name, last_name FROM users.users WHERE id=$1", registered.Account.ID).Scan(&firstName, &lastName))
		if firstName != nil || lastName != nil {
			t.Fatal("expected NULL profile names")
		}
		for _, query := range []string{
			"UPDATE users.users SET first_name = ' ' WHERE id=$1",
			"UPDATE users.users SET last_name = '' WHERE id=$1",
		} {
			_, err := pool.Exec(ctx, query, registered.Account.ID)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
				t.Fatalf("expected nonblank constraint: %v", err)
			}
		}
		// Test setup advances only this account's cooldown on the isolated Redis.
		mac := hmac.New(sha256.New, bytes.Repeat([]byte{4}, 32))
		_, _ = mac.Write([]byte("auth:otp-rate-email\x00" + input.Email))
		must(t, client.Del(ctx, "auth:cooldown:"+hex.EncodeToString(mac.Sum(nil))).Err())
		challenge, loginErr := r.Login(ctx, input)
		must(t, loginErr)
		logged, loginErr := r.Verify(ctx, auth.VerifyInput{IP: verifyIP, ChallengeID: challenge.ChallengeID, Code: "012345"})
		must(t, loginErr)
		if logged.Account.ID != registered.Account.ID {
			t.Fatal("login changed account")
		}
		registeredClaims, err := manager.ValidateRefreshToken(registered.RefreshToken, time.Now())
		must(t, err)
		loggedClaims, err := manager.ValidateRefreshToken(logged.RefreshToken, time.Now())
		must(t, err)
		_, err = sessions.GetByID(ctx, registeredClaims.SessionID)
		must(t, err)

		// JWT NumericDate has second precision. Wait for the next issued-at value.
		timer := time.NewTimer(time.Until(loggedClaims.IssuedAt.Add(time.Second)))
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		refreshInput := auth.RefreshInput{RefreshToken: logged.RefreshToken, CSRFToken: logged.CSRFToken}
		rotated, err := r.Refresh(ctx, refreshInput)
		must(t, err)
		currentClaims, err := manager.ValidateRefreshToken(rotated.RefreshToken, time.Now())
		must(t, err)
		stored, err := sessions.GetByID(ctx, loggedClaims.SessionID)
		must(t, err)
		if currentClaims.SessionID != loggedClaims.SessionID || !currentClaims.ExpiresAt.After(loggedClaims.ExpiresAt) ||
			!stored.ExpiresAt.Equal(currentClaims.ExpiresAt) || !stored.LastRefreshedAt.Equal(currentClaims.IssuedAt) ||
			!stored.CreatedAt.Equal(loggedClaims.IssuedAt) || stored.CSRFToken != logged.CSRFToken {
			t.Fatal("sliding expiration or session fields differ")
		}
		_, err = r.Refresh(ctx, auth.RefreshInput{RefreshToken: rotated.RefreshToken, CSRFToken: logged.CSRFToken})
		must(t, err)
		pair, err := r.Refresh(ctx, refreshInput)
		if pair != nil || !errors.Is(err, domain.ErrRefreshTokenReused) {
			t.Fatalf("expected reuse, got %v", err)
		}
		_, err = sessions.GetByID(ctx, loggedClaims.SessionID)
		if !errors.Is(err, domain.ErrSessionNotFound) {
			t.Fatalf("reused session survived: %v", err)
		}
		_, err = sessions.GetByID(ctx, registeredClaims.SessionID)
		must(t, err)
		start, results := make(chan struct{}), make(chan error, 2)
		for range 2 {
			go func() {
				<-start
				_, err := r.Refresh(ctx, auth.RefreshInput{RefreshToken: registered.RefreshToken, CSRFToken: registered.CSRFToken})
				results <- err
			}()
		}
		close(start)
		first, second := <-results, <-results
		if first != nil {
			first, second = second, first
		}
		if first != nil || !errors.Is(second, domain.ErrRefreshTokenReused) {
			t.Fatalf("unexpected concurrent refresh results: %v, %v", first, second)
		}
		_, err = sessions.GetByID(ctx, registeredClaims.SessionID)
		if !errors.Is(err, domain.ErrSessionNotFound) {
			t.Fatalf("concurrently replayed session survived: %v", err)
		}

	})
	t.Run("rollback on Users repository error", func(t *testing.T) {
		_, err := pool.Exec(ctx, "ALTER TABLE users.users ADD CONSTRAINT fixture_require_name CHECK (first_name IS NOT NULL) NOT VALID")
		must(t, err)
		defer func() {
			_, err := pool.Exec(ctx, "ALTER TABLE users.users DROP CONSTRAINT fixture_require_name")
			must(t, err)
		}()
		const email = "rollback@example.test"
		output, err := r.Verify(ctx, seedChallenge(t, email, domain.OTPPurposeRegister))
		var pgErr *pgconn.PgError
		if output != nil || !errors.As(err, &pgErr) || pgErr.ConstraintName != "fixture_require_name" {
			t.Fatalf("expected profile insert failure: %v", err)
		}
		exists, err := accountsService.EmailExists(ctx, email)
		must(t, err)
		if exists {
			t.Fatal("account persisted without profile")
		}
	})
	t.Run("concurrent verification", func(t *testing.T) {
		for _, same := range []bool{true, false} {
			email := "same-challenge@example.test"
			expected := domain.ErrInvalidOTP
			if !same {
				email = "same-email@example.test"
				expected = accountdomain.ErrAccountAlreadyExists
			}
			a := seedChallenge(t, email, domain.OTPPurposeRegister)
			b := a
			if !same {
				b = seedChallenge(t, email, domain.OTPPurposeRegister)
			}
			start, results := make(chan struct{}), make(chan error, 2)
			for _, input := range []auth.VerifyInput{a, b} {
				go func() { <-start; _, err := r.Verify(ctx, input); results <- err }()
			}
			close(start)
			first, second := <-results, <-results
			if first != nil {
				first, second = second, first
			}
			if first != nil || !errors.Is(second, expected) {
				t.Fatalf("unexpected errors: %v, %v", first, second)
			}
		}
	})
	t.Run("account blocked between verify and refresh", func(t *testing.T) {
		output, err := r.Verify(ctx, seedChallenge(t, "blocked-refresh@example.test", domain.OTPPurposeRegister))
		must(t, err)
		claims, err := manager.ValidateRefreshToken(output.RefreshToken, time.Now())
		must(t, err)
		_, err = pool.Exec(ctx, "UPDATE auth.accounts SET status='blocked' WHERE id=$1", output.Account.ID)
		must(t, err)
		pair, err := r.Refresh(ctx, auth.RefreshInput{RefreshToken: output.RefreshToken, CSRFToken: output.CSRFToken})
		if pair != nil || !errors.Is(err, auth.ErrAccountUnavailable) {
			t.Fatalf("expected unavailable account: %v", err)
		}
		_, err = sessions.GetByID(ctx, claims.SessionID)
		if !errors.Is(err, domain.ErrSessionNotFound) {
			t.Fatalf("blocked account's session survived: %v", err)
		}
	})
	t.Run("register and login logout", func(t *testing.T) {
		input := auth.RegisterInput{Email: "logout@example.test", IP: netip.MustParseAddr("192.0.2.2")}
		registration, err := r.Register(ctx, input)
		must(t, err)
		registered, err := r.Verify(ctx, auth.VerifyInput{IP: verifyIP, ChallengeID: registration.ChallengeID, Code: "012345"})
		must(t, err)
		mac := hmac.New(sha256.New, bytes.Repeat([]byte{4}, 32))
		_, _ = mac.Write([]byte("auth:otp-rate-email\x00" + input.Email))
		must(t, client.Del(ctx, "auth:cooldown:"+hex.EncodeToString(mac.Sum(nil))).Err())
		challenge, err := r.Login(ctx, input)
		must(t, err)
		logged, err := r.Verify(ctx, auth.VerifyInput{IP: verifyIP, ChallengeID: challenge.ChallengeID, Code: "012345"})
		must(t, err)
		loggedClaims, err := manager.ValidateRefreshToken(logged.RefreshToken, time.Now())
		must(t, err)
		me := middleware.Authenticate(r, cookies)(middleware.RequireRole(accountdomain.RoleCustomer, accountdomain.RoleAdmin)(http.HandlerFunc(accountsHandler.Me)))
		getMe := func(access domain.Secret) *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/accounts/me", nil).WithContext(ctx)
			req.AddCookie(&http.Cookie{Name: httpcookies.AccessCookieName, Value: string(access)})
			res := httptest.NewRecorder()
			me.ServeHTTP(res, req)
			return res
		}
		res := getMe(logged.AccessToken)
		if res.Code != http.StatusOK || res.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("Accounts Me after login: HTTP %d", res.Code)
		}
		var response httpdto.AccountResponse
		must(t, json.Unmarshal(res.Body.Bytes(), &response))
		if response.ID != logged.Account.ID || response.Email != input.Email {
			t.Fatal("Accounts Me returned the wrong account")
		}
		regInput := auth.LogoutInput{RefreshToken: registered.RefreshToken, CSRFToken: registered.CSRFToken}
		must(t, r.Logout(ctx, regInput))
		must(t, r.Logout(ctx, regInput))
		if res := getMe(registered.AccessToken); res.Code != http.StatusUnauthorized {
			t.Fatalf("Accounts Me after logout: HTTP %d", res.Code)
		}
		_, err = sessions.GetByID(ctx, loggedClaims.SessionID)
		must(t, err)
		pair, err := r.Refresh(ctx, auth.RefreshInput(regInput))
		if pair != nil || !errors.Is(err, domain.ErrSessionNotFound) {
			t.Fatalf("logged out token refreshed: %v", err)
		}

		loginInput := auth.LogoutInput{RefreshToken: logged.RefreshToken, CSRFToken: logged.CSRFToken}
		current, err := r.Refresh(ctx, auth.RefreshInput(loginInput))
		must(t, err)
		if err := r.Logout(ctx, loginInput); !errors.Is(err, domain.ErrRefreshTokenMismatch) {
			t.Fatalf("stale logout: %v", err)
		}
		_, err = sessions.GetByID(ctx, loggedClaims.SessionID)
		must(t, err)
		// Logout stays available even if the account was blocked after login.
		_, err = pool.Exec(ctx, "UPDATE auth.accounts SET status='blocked' WHERE id=$1", logged.Account.ID)
		must(t, err)
		must(t, r.Logout(ctx, auth.LogoutInput{RefreshToken: current.RefreshToken, CSRFToken: logged.CSRFToken}))
		_, err = sessions.GetByID(ctx, loggedClaims.SessionID)
		if !errors.Is(err, domain.ErrSessionNotFound) {
			t.Fatalf("login session survived: %v", err)
		}
		_, err = pool.Exec(ctx, "UPDATE auth.accounts SET status='active' WHERE id=$1", logged.Account.ID)
		must(t, err)
		if res := getMe(current.AccessToken); res.Code != http.StatusUnauthorized {
			t.Fatalf("Accounts Me after login session logout: HTTP %d", res.Code)
		}
	})
	t.Run("concurrent logout and refresh", func(t *testing.T) {
		output, err := r.Verify(ctx, seedChallenge(t, "logout-race@example.test", domain.OTPPurposeRegister))
		must(t, err)
		claims, err := manager.ValidateRefreshToken(output.RefreshToken, time.Now())
		must(t, err)
		input := auth.LogoutInput{RefreshToken: output.RefreshToken, CSRFToken: output.CSRFToken}
		start := make(chan struct{})
		logout, refresh := make(chan error, 1), make(chan error, 1)
		go func() { <-start; logout <- r.Logout(ctx, input) }()
		go func() { <-start; _, err := r.Refresh(ctx, auth.RefreshInput(input)); refresh <- err }()
		close(start)
		logoutErr, refreshErr := <-logout, <-refresh
		stored, err := sessions.GetByID(ctx, claims.SessionID)
		if logoutErr == nil {
			if !errors.Is(refreshErr, domain.ErrSessionNotFound) || !errors.Is(err, domain.ErrSessionNotFound) {
				t.Fatalf("logout won but refresh or session survived: %v, %v", refreshErr, err)
			}
		} else {
			if !errors.Is(logoutErr, domain.ErrRefreshTokenMismatch) || refreshErr != nil || err != nil ||
				stored.RefreshTokenHash == token.HashRefreshToken(output.RefreshToken) {
				t.Fatalf("refresh won but session did not rotate: %v, %v, %v", logoutErr, refreshErr, err)
			}
		}
	})
	t.Run("authenticate current account and session state", func(t *testing.T) {
		for _, scenario := range []string{"role changed", "blocked", "soft deleted", "revoke all", "logout", "refresh reuse"} {
			t.Run(scenario, func(t *testing.T) {
				email := strings.ReplaceAll(scenario, " ", "-") + "-auth@example.test"
				output, err := r.Verify(ctx, seedChallenge(t, email, domain.OTPPurposeRegister))
				must(t, err)
				principal, err := r.Authenticate(ctx, output.AccessToken)
				must(t, err)
				if principal.AccountID != output.Account.ID || principal.Role != accountdomain.RoleCustomer {
					t.Fatal("incorrect principal after Verify")
				}
				raw := output.AccessToken
				var want error
				switch scenario {
				case "role changed":
					_, err = pool.Exec(ctx, "UPDATE auth.accounts SET role='admin' WHERE id=$1", principal.AccountID)
					must(t, err)
					current, err := r.Authenticate(ctx, raw)
					must(t, err)
					if current.Role != accountdomain.RoleAdmin {
						t.Fatal("stale role from JWT")
					}
					return
				case "blocked":
					_, err = pool.Exec(ctx, "UPDATE auth.accounts SET status='blocked' WHERE id=$1", principal.AccountID)
					must(t, err)
					want = accountdomain.ErrAccountBlocked
				case "soft deleted":
					_, err = accountsrepo.NewPostgres(pool).SoftDelete(ctx, principal.AccountID, time.Now(), 1)
					must(t, err)
					want = auth.ErrAccountUnavailable
				case "revoke all":
					must(t, sessions.RevokeAll(ctx, principal.AccountID, 1))
					want = domain.ErrSessionNotFound
				case "logout":
					must(t, r.Logout(ctx, auth.LogoutInput{RefreshToken: output.RefreshToken, CSRFToken: output.CSRFToken}))
					want = domain.ErrSessionNotFound
				case "refresh reuse":
					input := auth.RefreshInput{RefreshToken: output.RefreshToken, CSRFToken: output.CSRFToken}
					pair, err := r.Refresh(ctx, input)
					must(t, err)
					current, err := r.Authenticate(ctx, pair.AccessToken)
					must(t, err)
					if current.SessionID != principal.SessionID {
						t.Fatal("refresh changed session ID")
					}
					_, err = r.Refresh(ctx, input)
					if !errors.Is(err, domain.ErrRefreshTokenReused) {
						t.Fatalf("expected refresh reuse: %v", err)
					}
					raw = pair.AccessToken
					want = domain.ErrSessionNotFound
				}
				_, err = manager.ValidateAccessToken(raw, time.Now())
				must(t, err)
				got, err := r.Authenticate(ctx, raw)
				if got != nil || !errors.Is(err, want) {
					t.Fatalf("expected %v, got %v", want, err)
				}
			})
		}
	})
	t.Run("delete OTP shares login limits and cannot be verified as login", func(t *testing.T) {
		const email = "delete-otp@example.test"
		output, err := r.Verify(ctx, seedChallenge(t, email, domain.OTPPurposeRegister))
		must(t, err)
		claims, err := manager.ValidateRefreshToken(output.RefreshToken, time.Now())
		must(t, err)
		ip := netip.MustParseAddr("192.0.2.42")
		input := auth.RequestDeleteInput{AccountID: claims.AccountID, SessionID: claims.SessionID, IP: ip}
		issue := func() *auth.RegisterOutput {
			t.Helper()
			challenge, err := r.RequestDelete(ctx, input)
			must(t, err)
			return challenge
		}
		var inputChallengeID uuid.UUID
		const origin = "https://app.example.test"
		handler := middleware.RequireOrigin([]string{origin})(middleware.Authenticate(r, cookies)(middleware.RequireCSRF(r)(http.HandlerFunc(accountsHandler.RequestDelete))))
		for _, attempt := range []struct {
			origin, csrf bool
			want         int
		}{{false, true, 403}, {true, false, 403}, {true, true, 202}} {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/accounts/me/delete", nil).WithContext(ctx)
			req.RemoteAddr = "192.0.2.42:1234"
			req.AddCookie(&http.Cookie{Name: httpcookies.AccessCookieName, Value: string(output.AccessToken)})
			if attempt.origin {
				req.Header.Set("Origin", origin)
			}
			if attempt.csrf {
				req.Header.Set(middleware.CSRFHeader, string(output.CSRFToken))
			}
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			if res.Code != attempt.want {
				t.Fatalf("delete OTP HTTP %d, want %d", res.Code, attempt.want)
			}
			if attempt.want == http.StatusAccepted {
				var challenge httpdto.ChallengeResponse
				must(t, json.Unmarshal(res.Body.Bytes(), &challenge))
				if challenge.ChallengeID == uuid.Nil || challenge.ExpiresIn != 300 || challenge.ResendAfter != 60 {
					t.Fatal("invalid HTTP challenge")
				}
				inputChallengeID = challenge.ChallengeID
			}
		}
		stored, err := otpRepo.GetByID(ctx, inputChallengeID)
		must(t, err)
		if stored.Purpose != domain.OTPPurposeDelete || stored.Email != email ||
			stored.AccountID == nil || *stored.AccountID != input.AccountID ||
			stored.SessionID == nil || *stored.SessionID != input.SessionID {
			t.Fatal("incorrect delete OTP binding")
		}
		if _, err := r.Verify(ctx, auth.VerifyInput{IP: verifyIP, ChallengeID: inputChallengeID, Code: "012345"}); !errors.Is(err, domain.ErrInvalidOTP) {
			t.Fatalf("public Verify must reject delete OTP: %v", err)
		}
		_, err = otpRepo.GetByID(ctx, inputChallengeID)
		must(t, err)
		assertLoginLimited := func() {
			t.Helper()
			if _, err := r.Login(ctx, auth.LoginInput{Email: email, IP: ip}); !errors.Is(err, domain.ErrRateLimitExceeded) {
				t.Fatalf("expected shared OTP rate limit: %v", err)
			}
		}
		assertLoginLimited()
		mac := hmac.New(sha256.New, bytes.Repeat([]byte{4}, 32))
		_, _ = mac.Write([]byte("auth:otp-rate-email\x00" + email))
		cooldown := "auth:cooldown:" + hex.EncodeToString(mac.Sum(nil))
		for range 4 {
			must(t, client.Del(ctx, cooldown).Err())
			issue()
		}
		must(t, client.Del(ctx, cooldown).Err())
		assertLoginLimited()

		account, err := accountsService.GetByID(ctx, claims.AccountID)
		must(t, err)
		if !account.CanAuthenticate() {
			t.Fatal("request changed account state")
		}
		_, err = sessions.GetByID(ctx, claims.SessionID)
		must(t, err)
	})
	t.Run("CSRF uses a live session without changing its expiry", func(t *testing.T) {
		verified, err := r.Verify(ctx, seedChallenge(t, "csrf@example.test", domain.OTPPurposeRegister))
		must(t, err)
		claims, err := manager.ValidateRefreshToken(verified.RefreshToken, time.Now())
		must(t, err)
		expired, err := manager.IssueTokenPair(claims.AccountID, claims.SessionID, verified.Account.Role, time.Now().Add(-20*time.Minute))
		must(t, err)
		key := "auth:session:" + claims.SessionID.String()
		expiry, err := client.PExpireTime(ctx, key).Result()
		must(t, err)
		if expiry <= 0 {
			t.Fatal("expected an expiring Redis session")
		}
		must(t, r.ValidateCSRF(ctx, claims.AccountID, claims.SessionID, verified.CSRFToken))
		if err := r.ValidateCSRF(ctx, claims.AccountID, claims.SessionID, "incorrect"); !errors.Is(err, domain.ErrInvalidCSRFToken) {
			t.Fatalf("wrong CSRF validation error: %v", err)
		}
		for _, access := range []domain.Secret{verified.AccessToken, "", expired.AccessToken} {
			csrf, err := r.GetCSRFToken(ctx, access, verified.RefreshToken)
			must(t, err)
			if csrf != verified.CSRFToken {
				t.Fatal("CSRF token changed")
			}
		}
		gotExpiry, err := client.PExpireTime(ctx, key).Result()
		must(t, err)
		if gotExpiry != expiry {
			t.Fatal("CSRF changed the session expiry")
		}
		rotated, err := r.Refresh(ctx, auth.RefreshInput{RefreshToken: verified.RefreshToken, CSRFToken: verified.CSRFToken})
		must(t, err)
		if _, err := r.GetCSRFToken(ctx, "", verified.RefreshToken); !errors.Is(err, domain.ErrInvalidToken) {
			t.Fatalf("old refresh remained valid for CSRF: %v", err)
		}
		csrf, err := r.GetCSRFToken(ctx, "", rotated.RefreshToken)
		must(t, err)
		if csrf != verified.CSRFToken {
			t.Fatal("rotation changed CSRF token")
		}
		_, err = pool.Exec(ctx, "UPDATE auth.accounts SET status = 'blocked' WHERE id = $1", claims.AccountID)
		must(t, err)
		if _, err := r.GetCSRFToken(ctx, rotated.AccessToken, rotated.RefreshToken); !errors.Is(err, accountdomain.ErrAccountBlocked) {
			t.Fatalf("expected blocked account error: %v", err)
		}
		_, err = pool.Exec(ctx, "UPDATE auth.accounts SET status = 'active', deleted_at = now() WHERE id = $1", claims.AccountID)
		must(t, err)
		if _, err := r.GetCSRFToken(ctx, "", rotated.RefreshToken); !errors.Is(err, auth.ErrAccountUnavailable) {
			t.Fatalf("expected deleted account error: %v", err)
		}
		must(t, r.Logout(ctx, auth.LogoutInput{RefreshToken: rotated.RefreshToken, CSRFToken: verified.CSRFToken}))
		if _, err := r.GetCSRFToken(ctx, "", rotated.RefreshToken); !errors.Is(err, domain.ErrSessionNotFound) {
			t.Fatalf("expected revoked session error: %v", err)
		}
	})
	t.Run("confirm delete lifecycle and concurrent operations", func(t *testing.T) {
		ip := netip.MustParseAddr("192.0.2.77")
		register := func(email string) *auth.VerifyOutput {
			t.Helper()
			ch, err := r.Register(ctx, auth.RegisterInput{Email: email, IP: ip})
			must(t, err)
			out, err := r.Verify(ctx, auth.VerifyInput{IP: verifyIP, ChallengeID: ch.ChallengeID, Code: "012345"})
			must(t, err)
			mac := hmac.New(sha256.New, bytes.Repeat([]byte{4}, 32))
			_, _ = mac.Write([]byte("auth:otp-rate-email\x00" + email))
			must(t, client.Del(ctx, "auth:cooldown:"+hex.EncodeToString(mac.Sum(nil))).Err())
			return out
		}
		sessionID := func(out *auth.VerifyOutput) uuid.UUID {
			t.Helper()
			claims, err := manager.ValidateRefreshToken(out.RefreshToken, time.Now())
			must(t, err)
			return claims.SessionID
		}
		request := func(out *auth.VerifyOutput) auth.ConfirmDeleteInput {
			t.Helper()
			input := auth.ConfirmDeleteInput{IP: verifyIP, AccountID: out.Account.ID, SessionID: sessionID(out), Code: "012345"}
			ch, err := r.RequestDelete(ctx, auth.RequestDeleteInput{AccountID: input.AccountID, SessionID: input.SessionID, IP: ip})
			must(t, err)
			input.ChallengeID = ch.ChallengeID
			return input
		}
		other := register("delete-other@example.test")
		for _, scenario := range []string{"registered", "login", "concurrent confirm", "concurrent verify", "concurrent refresh", "revocation unavailable"} {
			t.Run(scenario, func(t *testing.T) {
				email := "delete-" + strings.ReplaceAll(scenario, " ", "-") + "@example.test"
				registered := register(email)
				current := registered
				if scenario == "login" || scenario == "concurrent verify" {
					ch, err := r.Login(ctx, auth.LoginInput{Email: email, IP: ip})
					must(t, err)
					mac := hmac.New(sha256.New, bytes.Repeat([]byte{4}, 32))
					_, _ = mac.Write([]byte("auth:otp-rate-email\x00" + email))
					must(t, client.Del(ctx, "auth:cooldown:"+hex.EncodeToString(mac.Sum(nil))).Err())
					if scenario == "login" {
						current, err = r.Verify(ctx, auth.VerifyInput{IP: verifyIP, ChallengeID: ch.ChallengeID, Code: "012345"})
						must(t, err)
					} else {
						input := request(current)
						var confirmed bool
						racing := newWithSessions(profiles, tx, deleteRaceSessions{SessionsRepository: sessions, beforeCreate: func() {
							must(t, r.ConfirmDelete(ctx, input))
							confirmed = true
						}})
						newSession, err := racing.Verify(ctx, auth.VerifyInput{IP: verifyIP, ChallengeID: ch.ChallengeID, Code: "012345"})
						if !confirmed || newSession != nil || !errors.Is(err, auth.ErrAccountUnavailable) {
							t.Fatalf("concurrent Verify: %v", err)
						}
					}
				}
				switch scenario {
				case "concurrent verify":
					// Confirmed while Verify was about to write its session.
				case "concurrent refresh":
					input := request(current)
					var confirmed bool
					racing := newWithSessions(profiles, tx, deleteRaceSessions{SessionsRepository: sessions, afterRotate: func() {
						must(t, r.ConfirmDelete(ctx, input))
						confirmed = true
					}})
					out, err := racing.Refresh(ctx, auth.RefreshInput{RefreshToken: current.RefreshToken, CSRFToken: current.CSRFToken})
					if !confirmed || out != nil || !errors.Is(err, auth.ErrAccountUnavailable) {
						t.Fatalf("concurrent Refresh: %v", err)
					}
				case "concurrent confirm":
					input := request(current)
					results := make(chan error, 2)
					start := make(chan struct{})
					for range 2 {
						go func() { <-start; results <- r.ConfirmDelete(ctx, input) }()
					}
					close(start)
					first, second := <-results, <-results
					if (first == nil) == (second == nil) {
						t.Fatalf("expected one successful confirmation: %v, %v", first, second)
					}
				case "revocation unavailable":
					input := request(current)
					conn := redis.NewClient(client.Options())
					must(t, conn.Close())
					unavailable := newWithSessions(profiles, tx, closedRevocation{SessionsRepository: sessions, closed: authredis.NewRedisSessions(conn)})
					must(t, unavailable.ConfirmDelete(ctx, input))
					_, err := sessions.GetByID(ctx, input.SessionID)
					must(t, err)
				default:
					input := request(current)
					payload := strings.NewReader(`{"challenge_id":"` + input.ChallengeID.String() + `","code":"012345"}`)
					req := httptest.NewRequest(http.MethodDelete, "/api/v1/accounts/me", payload).WithContext(ctx)
					req.AddCookie(&http.Cookie{Name: httpcookies.AccessCookieName, Value: string(current.AccessToken)})
					req.Header.Set("Origin", "https://app.example.test")
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set(middleware.CSRFHeader, string(current.CSRFToken))
					res := httptest.NewRecorder()
					middleware.RequireOrigin([]string{"https://app.example.test"})(middleware.Authenticate(r, cookies)(middleware.RequireCSRF(r)(http.HandlerFunc(accountsHandler.ConfirmDelete)))).ServeHTTP(res, req)
					if res.Code != http.StatusNoContent || res.Body.Len() != 0 {
						t.Fatalf("DELETE: HTTP %d", res.Code)
					}
				}

				stored, err := accountsService.GetByID(ctx, current.Account.ID)
				must(t, err)
				if stored.DeletedAt == nil || !stored.DeletedAt.Equal(stored.UpdatedAt) || stored.Email == nil ||
					*stored.Email != email || stored.Status != accountdomain.StatusActive || stored.Role != current.Account.Role || stored.AnonymizedAt != nil {
					t.Fatal("incorrect deleted account state")
				}
				var profileID uuid.UUID
				must(t, pool.QueryRow(ctx, "SELECT id FROM users.users WHERE id=$1", stored.ID).Scan(&profileID))
				if err := accountsService.SoftDelete(ctx, stored.ID, time.Now().Add(time.Hour), stored.AuthVersion); !errors.Is(err, accountdomain.ErrAccountDeleted) {
					t.Fatalf("repeat delete: %v", err)
				}
				again, err := accountsService.GetByID(ctx, stored.ID)
				must(t, err)
				if !again.DeletedAt.Equal(*stored.DeletedAt) {
					t.Fatal("repeated delete modified deleted_at")
				}
				if scenario != "revocation unavailable" {
					for _, out := range []*auth.VerifyOutput{registered, current} {
						if _, err := sessions.GetByID(ctx, sessionID(out)); !errors.Is(err, domain.ErrSessionNotFound) {
							t.Fatalf("session survived: %v", err)
						}
					}
				}
				if _, err := r.Authenticate(ctx, current.AccessToken); err == nil {
					t.Fatal("deleted account authenticated")
				}
				if _, err := r.Refresh(ctx, auth.RefreshInput{RefreshToken: current.RefreshToken, CSRFToken: current.CSRFToken}); err == nil {
					t.Fatal("deleted account refreshed")
				}
				if _, err := r.Verify(ctx, seedChallenge(t, email, domain.OTPPurposeRegister)); !errors.Is(err, accountdomain.ErrAccountAlreadyExists) {
					t.Fatalf("deleted email was released: %v", err)
				}
				if scenario == "login" {
					mac := hmac.New(sha256.New, bytes.Repeat([]byte{4}, 32))
					_, _ = mac.Write([]byte("auth:otp-rate-email\x00" + email))
					must(t, client.Del(ctx, "auth:cooldown:"+hex.EncodeToString(mac.Sum(nil))).Err())
					ch, err := r.Login(ctx, auth.LoginInput{Email: email, IP: ip})
					must(t, err)
					if _, err := r.Verify(ctx, auth.VerifyInput{IP: verifyIP, ChallengeID: ch.ChallengeID, Code: "012345"}); !errors.Is(err, domain.ErrInvalidOTP) {
						t.Fatalf("deleted account logged in: %v", err)
					}
				}
				_, err = sessions.GetByID(ctx, sessionID(other))
				must(t, err)
			})
		}
	})
	t.Run("auth version invalidates sessions and login OTP after restore", func(t *testing.T) {
		const email = "auth-version@example.test"
		ip := netip.MustParseAddr("192.0.2.90")
		repo := accountsrepo.NewPostgres(pool)
		out, err := r.Verify(ctx, seedChallenge(t, email, domain.OTPPurposeRegister))
		must(t, err)
		if out.Account.AuthVersion != 1 {
			t.Fatal("account must start at version 1")
		}
		other, err := r.Verify(ctx, seedChallenge(t, "auth-version-other@example.test", domain.OTPPurposeRegister))
		must(t, err)
		login, err := r.Login(ctx, auth.LoginInput{Email: email, IP: ip})
		must(t, err)
		pending, err := otpRepo.GetByID(ctx, login.ChallengeID)
		must(t, err)
		if pending.AuthVersion != out.Account.AuthVersion {
			t.Fatal("login OTP did not capture the account version")
		}

		rotated, err := r.Refresh(ctx, auth.RefreshInput{RefreshToken: out.RefreshToken, CSRFToken: out.CSRFToken})
		must(t, err)
		claims, err := manager.ValidateRefreshToken(rotated.RefreshToken, time.Now())
		must(t, err)
		stored, err := sessions.GetByID(ctx, claims.SessionID)
		must(t, err)
		if stored.AuthVersion != 1 {
			t.Fatal("refresh must retain the authorization version")
		}

		stale := *pending
		stale.ID = uuid.New()
		stale.CodeHash = hasher.Hash(stale.ID, "012345")
		must(t, otpRepo.Create(ctx, stale, time.Minute))

		// Pause Verify after reading the old account, then perform deletion and restoration.
		racing := newWithSessions(profiles, tx, deleteRaceSessions{SessionsRepository: sessions, beforeCreate: func() {
			now := time.Now().UTC()
			deleted, err := repo.SoftDelete(ctx, out.Account.ID, now, out.Account.AuthVersion)
			must(t, err)
			restored, err := repo.Restore(ctx, deleted.ID, now.Add(time.Second), now.Add(-time.Hour), deleted.AuthVersion)
			must(t, err)
			if deleted.AuthVersion != 2 || restored.AuthVersion != 3 {
				t.Fatal("incorrect account version transitions")
			}
		}})
		raced, err := racing.Verify(ctx, auth.VerifyInput{IP: verifyIP, ChallengeID: login.ChallengeID, Code: "012345"})
		if raced != nil || !errors.Is(err, auth.ErrAccountUnavailable) {
			t.Fatalf("concurrent restore returned a session: %v", err)
		}
		if _, err := repo.SoftDelete(ctx, out.Account.ID, time.Now(), out.Account.AuthVersion); !errors.Is(err, accountdomain.ErrAccountStateConflict) {
			t.Fatalf("stale confirmation changed restored account: %v", err)
		}
		if _, err := r.Authenticate(ctx, rotated.AccessToken); !errors.Is(err, domain.ErrSessionNotFound) {
			t.Fatalf("old access accepted after restore: %v", err)
		}
		for _, raw := range []struct{ access, refresh domain.Secret }{{rotated.AccessToken, ""}, {"", rotated.RefreshToken}} {
			if _, err := r.GetCSRFToken(ctx, raw.access, raw.refresh); !errors.Is(err, domain.ErrSessionNotFound) {
				t.Fatalf("old session gave out CSRF after restore: %v", err)
			}
		}
		if err := r.ValidateCSRF(ctx, out.Account.ID, claims.SessionID, out.CSRFToken); !errors.Is(err, domain.ErrSessionNotFound) {
			t.Fatalf("old CSRF accepted after restore: %v", err)
		}
		if _, err := r.Refresh(ctx, auth.RefreshInput{RefreshToken: rotated.RefreshToken, CSRFToken: out.CSRFToken}); !errors.Is(err, domain.ErrSessionNotFound) {
			t.Fatalf("old refresh accepted after restore: %v", err)
		}

		if _, err := r.Verify(ctx, auth.VerifyInput{IP: verifyIP, ChallengeID: stale.ID, Code: "012345"}); !errors.Is(err, domain.ErrInvalidOTP) {
			t.Fatalf("login OTP from the old version accepted: %v", err)
		}

		otherClaims, err := manager.ValidateRefreshToken(other.RefreshToken, time.Now())
		must(t, err)
		_, err = r.Authenticate(ctx, other.AccessToken)
		must(t, err)
		must(t, client.HDel(ctx, "auth:session:"+otherClaims.SessionID.String(), "auth_version").Err())
		if _, err := r.Authenticate(ctx, other.AccessToken); !errors.Is(err, domain.ErrSessionNotFound) {
			t.Fatalf("legacy session authenticated: %v", err)
		}
	})
	t.Run("restore confirms by OTP and invalidates late old sessions", func(t *testing.T) {
		const email = "restore-flow@example.test"
		ip := netip.MustParseAddr("192.0.2.99")
		input := auth.RegisterInput{Email: email, IP: ip}
		clearCooldown := func() {
			mac := hmac.New(sha256.New, bytes.Repeat([]byte{4}, 32))
			_, _ = mac.Write([]byte("auth:otp-rate-email\x00" + email))
			must(t, client.Del(ctx, "auth:cooldown:"+hex.EncodeToString(mac.Sum(nil))).Err())
		}
		register, err := r.Register(ctx, input)
		must(t, err)
		original, err := r.Verify(ctx, auth.VerifyInput{IP: verifyIP, ChallengeID: register.ChallengeID, Code: "012345"})
		must(t, err)
		claims, err := manager.ValidateRefreshToken(original.RefreshToken, time.Now())
		must(t, err)
		late, err := sessions.GetByID(ctx, claims.SessionID)
		must(t, err)
		_, err = pool.Exec(ctx, "UPDATE users.users SET first_name = 'Restore' WHERE id = $1", original.Account.ID)
		must(t, err)

		clearCooldown()
		login, err := r.Login(ctx, input)
		must(t, err)
		clearCooldown()
		remove, err := r.RequestDelete(ctx, auth.RequestDeleteInput{AccountID: claims.AccountID, SessionID: claims.SessionID, IP: ip})
		must(t, err)
		must(t, r.ConfirmDelete(ctx, auth.ConfirmDeleteInput{IP: verifyIP, AccountID: claims.AccountID, SessionID: claims.SessionID, ChallengeID: remove.ChallengeID, Code: "012345"}))
		clearCooldown()

		req := httptest.NewRequest(http.MethodPost, "/api/v1/accounts/restore", strings.NewReader(`{"email":"restore-flow@example.test"}`)).WithContext(ctx)
		req.RemoteAddr = "192.0.2.99:1234"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://app.example.test")
		res := httptest.NewRecorder()
		middleware.RequireOrigin([]string{"https://app.example.test"})(middleware.RequireJSON(http.HandlerFunc(accountsHandler.Restore))).ServeHTTP(res, req)
		if res.Code != http.StatusAccepted || res.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("restore request: HTTP %d", res.Code)
		}
		var response httpdto.ChallengeResponse
		must(t, json.Unmarshal(res.Body.Bytes(), &response))
		restoreInput := auth.VerifyInput{IP: verifyIP, ChallengeID: response.ChallengeID, Code: "012345"}
		challenge, err := otpRepo.GetByID(ctx, restoreInput.ChallengeID)
		must(t, err)
		if challenge.AuthVersion != 2 || challenge.Purpose != domain.OTPPurposeRestore {
			t.Fatal("challenge is not bound to the deleted version")
		}

		// Two independent confirmations can race after consumption. Only one UPDATE can win.
		other := *challenge
		other.ID = uuid.New()
		other.CodeHash = hasher.Hash(other.ID, "012345")
		must(t, otpRepo.Create(ctx, other, time.Minute))
		type result struct {
			out *auth.VerifyOutput
			err error
		}
		results := make(chan result, 2)
		lateCreated, racingDone := make(chan struct{}), make(chan struct{})
		racing := newWithSessions(profiles, tx, restoreRaceSessions{
			SessionsRepository: sessions, late: *late, afterCreate: func() { close(lateCreated) },
		})
		go func() {
			defer close(racingDone)
			out, err := racing.Verify(ctx, restoreInput)
			results <- result{out, err}
		}()
		go func() {
			select {
			case <-lateCreated:
			case <-racingDone:
			}
			out, err := r.Verify(ctx, auth.VerifyInput{IP: verifyIP, ChallengeID: other.ID, Code: "012345"})
			results <- result{out, err}
		}()
		first, second := <-results, <-results
		select {
		case <-lateCreated:
		default:
			t.Fatal("late old session was not written after revocation")
		}
		if first.err != nil {
			first, second = second, first
		}
		must(t, first.err)
		if second.out != nil || (!errors.Is(second.err, accountdomain.ErrAccountStateConflict) && !errors.Is(second.err, accountdomain.ErrRestorePeriodExpired)) {
			t.Fatalf("concurrent restore should fail: %v", second.err)
		}
		restored := first.out
		if restored.Account.ID != original.Account.ID || restored.Account.AuthVersion != 3 || restored.Account.IsDeleted() || !restored.Account.CreatedAt.Equal(original.Account.CreatedAt) {
			t.Fatal("restore changed account identity or returned incorrect state")
		}
		var firstName string
		must(t, pool.QueryRow(ctx, "SELECT first_name FROM users.users WHERE id = $1", restored.Account.ID).Scan(&firstName))
		if firstName != "Restore" {
			t.Fatal("profile was modified")
		}
		principal, err := r.Authenticate(ctx, restored.AccessToken)
		must(t, err)
		if principal.SessionID == claims.SessionID {
			t.Fatal("restore reused the old session")
		}
		// Reinsert if the competing cleanup removed the late write.
		if err := sessions.Create(ctx, *late); err != nil && !errors.Is(err, domain.ErrSessionAlreadyExists) {
			t.Fatal(err)
		}
		if _, err := r.Authenticate(ctx, original.AccessToken); !errors.Is(err, domain.ErrSessionNotFound) {
			t.Fatalf("late old session authenticated: %v", err)
		}
		if _, err := r.Refresh(ctx, auth.RefreshInput{RefreshToken: original.RefreshToken, CSRFToken: original.CSRFToken}); !errors.Is(err, domain.ErrSessionNotFound) {
			t.Fatalf("late old session refreshed: %v", err)
		}
		for _, id := range []uuid.UUID{restoreInput.ChallengeID, other.ID, login.ChallengeID} {
			if _, err := r.Verify(ctx, auth.VerifyInput{IP: verifyIP, ChallengeID: id, Code: "012345"}); !errors.Is(err, domain.ErrInvalidOTP) {
				t.Fatalf("old OTP accepted: %v", err)
			}
		}
	})

	t.Run("anonymization preserves history and releases email once", func(t *testing.T) {
		const email, grace = "anonymization@example.test", time.Hour
		out, err := r.Verify(ctx, seedChallenge(t, email, domain.OTPPurposeRegister))
		must(t, err)
		id := out.Account.ID
		claims, err := manager.ValidateRefreshToken(out.RefreshToken, time.Now())
		must(t, err)
		deletedAt := time.Now().UTC().Add(-2 * grace)
		must(t, accountsService.SoftDelete(ctx, id, deletedAt, out.Account.AuthVersion))
		anonymizer := accountsService.NewAnonymizer(postgres.NewRootTxManager(pool), profiles, r, grace)
		if _, err := accountsrepo.NewPostgres(pool).GetForUpdate(ctx, id); !errors.Is(err, postgres.ErrTransactionRequired) {
			t.Fatalf("row lock outside transaction: %v", err)
		}
		must(t, tx.WithTx(ctx, func(txCtx context.Context) error {
			if _, err := anonymizer.AnonymizeAccount(txCtx, id, time.Now()); !errors.Is(err, postgres.ErrNestedTransaction) {
				t.Fatalf("anonymization did not protect commit boundary: %v", err)
			}
			return nil
		}))

		var order, chat uuid.UUID
		must(t, pool.QueryRow(ctx, `INSERT INTO orders.orders (user_id,order_number,type,recipient_name,recipient_phone,description,approximate_budget,idempotency_key,request_hash)
			VALUES ($1,'anonymization-history','custom','Name','123','Cake','5000',uuidv7(),'hash') RETURNING id`, id).Scan(&order))
		must(t, pool.QueryRow(ctx, "INSERT INTO chat.chats (order_id) VALUES ($1) RETURNING id", order).Scan(&chat))
		_, err = pool.Exec(ctx, "INSERT INTO chat.messages (chat_id,sender_id,content,client_message_id) VALUES ($1,$2,'History',uuidv7())", chat, id)
		must(t, err)
		_, err = pool.Exec(ctx, "INSERT INTO media.images (uploaded_by,object_key,visibility,status,content_type,size_bytes) VALUES ($1,'anonymization-image','private','ready','image/png',1)", id)
		must(t, err)

		checkRollback := func() {
			t.Helper()
			changed, err := anonymizer.AnonymizeAccount(ctx, id, time.Now().UTC())
			if changed || err == nil {
				t.Fatal("expected PostgreSQL rollback")
			}
			account, err := accountsService.GetByID(ctx, id)
			must(t, err)
			if account.Email == nil || *account.Email != email || account.AuthVersion != out.Account.AuthVersion+1 || account.AnonymizedAt != nil {
				t.Fatal("failed anonymization released email or changed account state")
			}
			var profile uuid.UUID
			must(t, pool.QueryRow(ctx, "SELECT id FROM users.users WHERE id=$1", id).Scan(&profile))
			_, err = sessions.GetByID(ctx, claims.SessionID)
			must(t, err)
		}

		_, err = pool.Exec(ctx, "CREATE TABLE users.fixture_block_profile (id uuid REFERENCES users.users(id) ON DELETE RESTRICT)")
		must(t, err)
		_, err = pool.Exec(ctx, "INSERT INTO users.fixture_block_profile VALUES ($1)", id)
		must(t, err)
		checkRollback()
		_, err = pool.Exec(ctx, "DROP TABLE users.fixture_block_profile")
		must(t, err)

		_, err = pool.Exec(ctx, "ALTER TABLE auth.accounts ADD CONSTRAINT fixture_block_anonymization CHECK (anonymized_at IS NULL) NOT VALID")
		must(t, err)
		checkRollback()
		_, err = pool.Exec(ctx, "ALTER TABLE auth.accounts DROP CONSTRAINT fixture_block_anonymization")
		must(t, err)

		workerCtx, stop := context.WithCancel(ctx)
		defer stop()
		var listed sync.WaitGroup
		listed.Add(2)
		results := make(chan anonymizationResult, 2)
		wrapped := synchronizedAnonymization{Anonymizer: anonymizer, listed: &listed, results: results}
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		done := make(chan error, 2)
		for range 2 {
			w := worker.NewAnonymization(wrapped, logger, time.Hour, 1)
			go func() { done <- w.Run(workerCtx) }()
		}
		var first, second anonymizationResult
		select {
		case first = <-results:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		select {
		case second = <-results:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		stop()
		must(t, <-done)
		must(t, <-done)
		must(t, first.err)
		must(t, second.err)
		if first.changed == second.changed {
			t.Fatal("exactly one worker should commit anonymization")
		}
		stored, err := accountsService.GetByID(ctx, id)
		must(t, err)
		if stored.Email != nil || stored.AnonymizedAt == nil || !stored.UpdatedAt.Equal(*stored.AnonymizedAt) ||
			stored.AuthVersion != out.Account.AuthVersion+2 || stored.DeletedAt == nil || stored.ID != id ||
			stored.Role != out.Account.Role || stored.Status != out.Account.Status || !stored.CreatedAt.Equal(out.Account.CreatedAt) {
			t.Fatal("incorrect anonymized account state")
		}
		changed, err := anonymizer.AnonymizeAccount(ctx, id, time.Now().Add(time.Hour))
		must(t, err)
		again, err := accountsService.GetByID(ctx, id)
		must(t, err)
		if changed || !again.AnonymizedAt.Equal(*stored.AnonymizedAt) || again.AuthVersion != stored.AuthVersion {
			t.Fatal("repeated anonymization modified the account")
		}
		var retained int
		must(t, pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM orders.orders WHERE id=$1 AND user_id=$2) +
			(SELECT count(*) FROM chat.messages WHERE chat_id=$3 AND sender_id=$2) +
			(SELECT count(*) FROM media.images WHERE uploaded_by=$2)`, order, id, chat).Scan(&retained))
		if retained != 3 {
			t.Fatal("history or image was removed")
		}
		var profilesLeft int
		must(t, pool.QueryRow(ctx, "SELECT count(*) FROM users.users WHERE id=$1", id).Scan(&profilesLeft))
		if profilesLeft != 0 {
			t.Fatal("profile survived anonymization")
		}
		if _, err := r.Authenticate(ctx, out.AccessToken); !errors.Is(err, domain.ErrSessionNotFound) {
			t.Fatalf("old session survived: %v", err)
		}
		now := time.Now()
		if _, err := accountsService.Restore(ctx, id, now, now.Add(-grace), stored.AuthVersion); !errors.Is(err, accountdomain.ErrAccountAnonymized) {
			t.Fatalf("restore after anonymization: %v", err)
		}
		replacement, err := r.Register(ctx, auth.RegisterInput{Email: email, IP: netip.MustParseAddr("192.0.2.120")})
		must(t, err)
		newAccount, err := r.Verify(ctx, auth.VerifyInput{IP: verifyIP, ChallengeID: replacement.ChallengeID, Code: "012345"})
		must(t, err)
		if newAccount.Account.ID == id {
			t.Fatal("registration reused old UUID")
		}
	})

	t.Run("restore and anonymization serialize on the account row", func(t *testing.T) {
		const grace = time.Hour
		out, err := r.Verify(ctx, seedChallenge(t, "anonymization-restore-race@example.test", domain.OTPPurposeRegister))
		must(t, err)
		deleted, cutoff := time.Now().UTC().Add(-2*grace), time.Now().UTC().Add(-grace)
		must(t, accountsService.SoftDelete(ctx, out.Account.ID, deleted, out.Account.AuthVersion))
		u := accountsService.NewAnonymizer(postgres.NewRootTxManager(pool), profiles, r, grace)
		start := make(chan struct{})
		anonymized, restored := make(chan anonymizationResult, 1), make(chan error, 1)
		go func() {
			<-start
			changed, err := u.AnonymizeAccount(ctx, out.Account.ID, time.Now().UTC())
			anonymized <- anonymizationResult{changed, err}
		}()
		go func() {
			<-start
			_, err := accountsService.Restore(ctx, out.Account.ID, cutoff.Add(-time.Second), deleted.Add(-time.Second), out.Account.AuthVersion+1)
			restored <- err
		}()
		close(start)
		a, b := <-anonymized, <-restored
		must(t, a.err)
		if a.changed {
			if !errors.Is(b, accountdomain.ErrAccountAnonymized) {
				t.Fatalf("expected restore to fail: %v", b)
			}
		} else {
			must(t, b)
		}
	})
	t.Run("Auth HTTP handlers issue, rotate and clear cookies", func(t *testing.T) {
		handler := authhttp.NewHandler(r, cookies)
		call := func(fn http.HandlerFunc, path, body, refresh, csrf string) *httptest.ResponseRecorder {
			t.Helper()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/"+path, strings.NewReader(body)).WithContext(ctx)
			if body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			if refresh != "" {
				req.AddCookie(&http.Cookie{Name: httpcookies.RefreshCookieName, Value: refresh})
			}
			if csrf != "" {
				req.Header.Set(middleware.CSRFHeader, csrf)
			}
			w := httptest.NewRecorder()
			fn(w, req)
			return w
		}

		w := call(handler.Register, "register", `{"email":"auth-http@example.test"}`, "", "")
		if w.Code != http.StatusOK || len(w.Result().Cookies()) != 0 {
			t.Fatalf("register: HTTP %d", w.Code)
		}
		var challenge httpdto.ChallengeResponse
		must(t, json.Unmarshal(w.Body.Bytes(), &challenge))
		w = call(handler.Verify, "verify", `{"challenge_id":"`+challenge.ChallengeID.String()+`","code":"012345"}`, "", "")
		issued := w.Result().Cookies()
		if w.Code != http.StatusOK || len(issued) != 2 || strings.Contains(w.Body.String(), issued[0].Value) || strings.Contains(w.Body.String(), issued[1].Value) {
			t.Fatalf("verify: HTTP %d", w.Code)
		}
		var verified httpdto.VerifyResponse
		must(t, json.Unmarshal(w.Body.Bytes(), &verified))
		access, err := manager.ValidateAccessToken(domain.Secret(issued[0].Value), time.Now())
		must(t, err)
		refresh, err := manager.ValidateRefreshToken(domain.Secret(issued[1].Value), time.Now())
		must(t, err)
		if !issued[0].Expires.Equal(access.ExpiresAt) || !issued[1].Expires.Equal(refresh.ExpiresAt) {
			t.Fatal("cookie expiry differs from signed JWT expiry")
		}
		w = call(handler.Refresh, "refresh", "", issued[1].Value, verified.CSRFToken)
		rotated := w.Result().Cookies()
		if w.Code != 204 || len(rotated) != 2 || issued[1].Value == rotated[1].Value {
			t.Fatalf("refresh: HTTP %d", w.Code)
		}
		w = call(handler.Logout, "logout", "", rotated[1].Value, verified.CSRFToken)
		cleared := w.Result().Cookies()
		if w.Code != 204 || len(cleared) != 2 || cleared[0].MaxAge != -1 || cleared[1].MaxAge != -1 {
			t.Fatalf("logout: HTTP %d", w.Code)
		}
		w = call(handler.Logout, "logout", "", rotated[1].Value, verified.CSRFToken)
		if w.Code != 204 || len(w.Result().Cookies()) != 2 {
			t.Fatalf("repeated logout: HTTP %d", w.Code)
		}
	})

	t.Run("Redis closed after commit", func(t *testing.T) {
		email := "committed@example.test"
		output, err := newUseCase(profiles, afterCommit{TransactionManager: tx, closeRedis: client.Close}).Verify(ctx,
			seedChallenge(t, email, domain.OTPPurposeRegister))
		if output != nil || !errors.Is(err, redis.ErrClosed) {
			t.Fatalf("expected Redis write failure: %v", err)
		}
		account, err := accountsService.GetByEmail(ctx, email)
		must(t, err)
		var id uuid.UUID
		must(t, pool.QueryRow(ctx, "SELECT id FROM users.users WHERE id=$1", account.ID).Scan(&id))
	})
}

func verifyRedis(t *testing.T, ctx context.Context) *redis.Client {
	t.Helper()
	docker := func(args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	id := docker("run", "--detach", "--rm", "--publish", "127.0.0.1::6379", "redis:7-alpine")
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(cleanup, "docker", "rm", "-f", id).CombinedOutput(); err != nil {
			t.Errorf("remove Redis: %v: %s", err, out)
		}
	})
	client := redis.NewClient(&redis.Options{Addr: docker("port", id, "6379/tcp"), ContextTimeoutEnabled: true})
	t.Cleanup(func() { _ = client.Close() })
	for client.Ping(ctx).Err() != nil {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
	return client
}
