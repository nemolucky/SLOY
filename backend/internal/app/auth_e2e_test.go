package app

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
	accountsdomain "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	imagesdomain "github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	users "github.com/nemolucky/SLOY/backend/internal/modules/users/usecase"
	"github.com/nemolucky/SLOY/backend/internal/shared"
	cookies "github.com/nemolucky/SLOY/backend/internal/transport/http/cookies"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpdto"
	"github.com/redis/go-redis/v9"
)

func TestAuthAccountsE2E(t *testing.T) {
	if os.Getenv("SLOY_E2E_TEST") != "1" {
		t.Skip("set SLOY_E2E_TEST=1 for disposable PostgreSQL and Redis and the TLS HTTP router")
	}
	e, anonymizer := newE2EAPI(t)

	t.Run("readiness recovers after S3 bucket returns", func(t *testing.T) {
		assertHealth(t, e, "ready", http.StatusOK)
		pgProbe, err := pgxpool.NewWithConfig(e.ctx, e.pool.Config())
		mustE2E(t, err)
		defer pgProbe.Close()
		pgCheck := &shared.Shared{Postgres: pgProbe, Redis: e.redis, Minio: e.objectClient}
		mustE2E(t, pgCheck.Ready(e.ctx, e.objectBucket))
		pgProbe.Close()
		if err := pgCheck.Ready(e.ctx, e.objectBucket); err == nil {
			t.Fatal("ready with unavailable PostgreSQL")
		}
		pgCheck.Postgres = e.pool
		mustE2E(t, pgCheck.Ready(e.ctx, e.objectBucket))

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
		replay := e.request(t, c, "POST", "/auth/verify", e2eRequest{body: httpdto.OTPVerificationRequest{ChallengeID: id, Code: code}, origin: allowedOrigin})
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
			res := e.request(t, client, "POST", "/auth/login", e2eRequest{body: httpdto.EmailRequest{Email: email}, origin: allowedOrigin})
			expectHTTP(t, res, 200, "")
			var neutral httpdto.ChallengeResponse
			mustE2E(t, json.Unmarshal(res.body, &neutral))
			if neutral.ChallengeID == uuid.Nil || neutral.ExpiresIn != 300 || neutral.ResendAfter != 60 || e.mail.snapshot() != before {
				t.Fatal("ineligible Login was not neutral")
			}
			expectHTTP(t, e.request(t, client, "POST", "/auth/verify", e2eRequest{body: httpdto.OTPVerificationRequest{ChallengeID: neutral.ChallengeID, Code: "000000"}, origin: allowedOrigin}), 400, "invalid_otp")
		}
		e.clearCooldown(t, email)
		id, code = e.challenge(t, client, "/auth/login", email, "")
		cooldown := e.request(t, client, "POST", "/accounts/restore", e2eRequest{body: httpdto.EmailRequest{Email: email}, origin: allowedOrigin})
		expectHTTP(t, cooldown, 429, "rate_limited")
		if cooldown.header.Get("Retry-After") == "" {
			t.Fatal("missing Retry-After")
		}
		wrong := "000000"
		if code == wrong {
			wrong = "111111"
		}
		for range 5 {
			expectHTTP(t, e.request(t, client, "POST", "/auth/verify", e2eRequest{body: httpdto.OTPVerificationRequest{ChallengeID: id, Code: wrong}, origin: allowedOrigin}), 400, "invalid_otp")
		}
		expectHTTP(t, e.request(t, client, "POST", "/auth/verify", e2eRequest{body: httpdto.OTPVerificationRequest{ChallengeID: id, Code: code}, origin: allowedOrigin}), 400, "invalid_otp")
		e.clearCooldown(t, email)
		id, code = e.challenge(t, client, "/auth/login", email, "")
		mustE2E(t, e.redis.HSet(e.ctx, "auth:otp:"+id.String(), "expires_at", time.Now().Add(-time.Second).UnixMilli()).Err())
		expectHTTP(t, e.request(t, client, "POST", "/auth/verify", e2eRequest{body: httpdto.OTPVerificationRequest{ChallengeID: id, Code: code}, origin: allowedOrigin}), 400, "invalid_otp")
		e.clearCooldown(t, email)
		id, code = e.challenge(t, client, "/auth/login", email, "")
		logged := e.verify(t, client, id, code)
		if logged.account.ID != active.account.ID {
			t.Fatal("Login changed account ID")
		}
		e.clearCooldown(t, email)
		e.challenge(t, client, "/auth/login", email, "")
		e.clearCooldown(t, email)
		expectHTTP(t, e.request(t, client, "POST", "/accounts/restore", e2eRequest{body: httpdto.EmailRequest{Email: email}, origin: allowedOrigin}), 429, "rate_limited")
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
			expectHTTP(t, e.request(t, raw, "POST", "/auth/refresh", e2eRequest{csrf: tc.csrf, origin: tc.origin, cookies: []*http.Cookie{a.refresh}}), 403, tc.code)
		}
		old, err := e.jwt.ValidateRefreshToken(domain.Secret(a.refresh.Value), time.Now())
		mustE2E(t, err)
		originalExpiry, err := e.redis.PExpireTime(e.ctx, "auth:session:"+a.id.String()).Result()
		mustE2E(t, err)
		for _, tokens := range [][]*http.Cookie{{a.refresh}, {expiredAccess, a.refresh}} {
			res := e.request(t, raw, "GET", "/auth/csrf", e2eRequest{cookies: tokens})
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
		refreshed := e.request(t, raw, "POST", "/auth/refresh", e2eRequest{csrf: a.csrf, origin: allowedOrigin, cookies: []*http.Cookie{expiredAccess, a.refresh}})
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
		expectHTTP(t, e.request(t, raw, "GET", "/accounts/me", e2eRequest{cookies: []*http.Cookie{refreshed.cookies[0]}}), 200, "")
		expectHTTP(t, e.request(t, raw, "GET", "/auth/csrf", e2eRequest{cookies: []*http.Cookie{a.refresh}}), 401, "unauthorized")
		csrfRes := e.request(t, raw, "GET", "/auth/csrf", e2eRequest{cookies: []*http.Cookie{refreshed.cookies[1]}})
		expectHTTP(t, csrfRes, 200, "")
		var csrf httpdto.CSRFResponse
		mustE2E(t, json.Unmarshal(csrfRes.body, &csrf))
		if csrf.CSRFToken != a.csrf {
			t.Fatal("rotation changed CSRF")
		}
		loggedOut := e.request(t, raw, "POST", "/auth/logout", e2eRequest{csrf: a.csrf, origin: allowedOrigin, cookies: []*http.Cookie{expiredAccess, refreshed.cookies[1]}})
		expectHTTP(t, loggedOut, 204, "")
		u, _ := url.Parse(e.server.URL + "/api/v1/auth/")
		first.Jar.SetCookies(u, loggedOut.cookies)
		if len(first.Jar.Cookies(u)) != 0 {
			t.Fatal("logout did not remove both cookies")
		}
		expectHTTP(t, e.request(t, raw, "GET", "/accounts/me", e2eRequest{cookies: []*http.Cookie{refreshed.cookies[0]}}), 401, "unauthorized")
		e.me(t, second, b.account.ID)

		replayed := e.request(t, raw, "POST", "/auth/refresh", e2eRequest{csrf: b.csrf, origin: allowedOrigin, cookies: []*http.Cookie{b.refresh}})
		expectHTTP(t, replayed, 204, "")
		rejected := e.request(t, raw, "POST", "/auth/refresh", e2eRequest{csrf: b.csrf, origin: allowedOrigin, cookies: []*http.Cookie{b.refresh}})
		expectHTTP(t, rejected, 401, "unauthorized")
		if len(rejected.cookies) != 0 {
			t.Fatal("stale refresh response tried to overwrite browser cookies")
		}
		expectHTTP(t, e.request(t, raw, "GET", "/accounts/me", e2eRequest{cookies: []*http.Cookie{replayed.cookies[0]}}), 401, "unauthorized")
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

		savedProfile := e.request(t, first, "PATCH", "/users/me", e2eRequest{body: map[string]string{"first_name": "Lifecycle", "phone": "+79991234567"}, csrf: a.csrf, origin: allowedOrigin})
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
		known := e.request(t, raw, "POST", "/auth/verify", e2eRequest{body: check, origin: allowedOrigin})
		unknown := e.request(t, raw, "POST", "/auth/verify", e2eRequest{body: httpdto.OTPVerificationRequest{ChallengeID: uuid.New(), Code: deleteCode}, origin: allowedOrigin})
		protected := e.request(t, first, "DELETE", "/accounts/me", e2eRequest{body: check, csrf: a.csrf, origin: allowedOrigin})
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
		expectHTTP(t, e.request(t, first, "DELETE", "/accounts/me", e2eRequest{body: otherPurpose, csrf: a.csrf, origin: allowedOrigin}), 400, "invalid_otp")
		del := httpdto.OTPVerificationRequest{ChallengeID: deleteID, Code: deleteCode}
		expectHTTP(t, e.request(t, second, "DELETE", "/accounts/me", e2eRequest{body: del, csrf: b.csrf, origin: allowedOrigin}), 400, "invalid_otp")
		type concurrentPatchResult struct {
			response e2eResponse
			err      error
		}
		patchDone := make(chan concurrentPatchResult, 1)
		go func() {
			response, patchErr := e.send(first, "PATCH", "/users/me", e2eRequest{body: map[string]string{"first_name": "Lifecycle"}, csrf: a.csrf, origin: allowedOrigin})
			patchDone <- concurrentPatchResult{response, patchErr}
		}()
		expectHTTP(t, e.request(t, first, "DELETE", "/accounts/me", e2eRequest{body: del, csrf: a.csrf, origin: allowedOrigin}), 204, "")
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
		expectHTTP(t, e.request(t, raw, "GET", "/users/me", e2eRequest{cookies: []*http.Cookie{a.access}}), 401, "unauthorized")
		expectHTTP(t, e.request(t, raw, "PATCH", "/users/me", e2eRequest{body: map[string]string{"first_name": "Rejected"}, csrf: a.csrf, origin: allowedOrigin, cookies: []*http.Cookie{a.access}}), 401, "unauthorized")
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
			expectHTTP(t, e.request(t, raw, "GET", "/accounts/me", e2eRequest{cookies: []*http.Cookie{s.access}}), 401, "unauthorized")
			_, err := e.redis.HGet(e.ctx, "auth:session:"+s.id.String(), "account_id").Result()
			if err != redis.Nil {
				t.Fatalf("session survived soft delete: %v", err)
			}
		}
		expectHTTP(t, e.request(t, raw, "DELETE", "/accounts/me", e2eRequest{body: del, csrf: a.csrf, origin: allowedOrigin, cookies: []*http.Cookie{a.access}}), 401, "unauthorized")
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
		expectHTTP(t, e.request(t, raw, "POST", "/auth/register", e2eRequest{body: httpdto.EmailRequest{Email: email}, origin: allowedOrigin}), 200, "")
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
		afterRestore := e.request(t, first, "GET", "/users/me", e2eRequest{})
		expectHTTP(t, afterRestore, 200, "")
		if !bytes.Equal(afterRestore.body, savedProfile.body) {
			t.Fatal("restore changed profile")
		}
		expectHTTP(t, e.request(t, raw, "GET", "/accounts/me", e2eRequest{cookies: []*http.Cookie{a.access}}), 401, "unauthorized")
		expectHTTP(t, e.request(t, raw, "POST", "/auth/verify", e2eRequest{body: otherPurpose, origin: allowedOrigin}), 400, "invalid_otp")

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
		expectHTTP(t, e.request(t, raw, "GET", "/users/me", e2eRequest{cookies: []*http.Cookie{restored.access}}), 401, "unauthorized")
		e.clearCooldown(t, email)
		before = e.mail.snapshot()
		expectHTTP(t, e.request(t, raw, "POST", "/accounts/restore", e2eRequest{body: httpdto.EmailRequest{Email: email}, origin: allowedOrigin}), 202, "")
		if e.mail.snapshot() != before {
			t.Fatal("anonymized email received restore OTP")
		}
		e.clearCooldown(t, email)
		newBrowser := e.client(t, true)
		id, code = e.challenge(t, newBrowser, "/auth/register", email, "")
		replacement := e.verify(t, newBrowser, id, code)
		checkHistory()
		expectEmptyUsersProfile(t, e.request(t, newBrowser, "GET", "/users/me?account_id="+a.account.ID.String(), e2eRequest{}), replacement.account.ID)
		expectHTTP(t, e.request(t, raw, "PATCH", "/users/me", e2eRequest{body: map[string]string{"first_name": "Old session"}, csrf: restored.csrf, origin: allowedOrigin, cookies: []*http.Cookie{restored.access}}), 401, "unauthorized")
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
		expectHTTP(t, e.request(t, c, "POST", "/auth/verify", e2eRequest{body: httpdto.OTPVerificationRequest{ChallengeID: id, Code: code}, origin: allowedOrigin}), 409, "account_state_conflict")
		e.clearCooldown(t, email)
		before := e.mail.snapshot()
		expectHTTP(t, e.request(t, c, "POST", "/accounts/restore", e2eRequest{body: httpdto.EmailRequest{Email: email}, origin: allowedOrigin}), 202, "")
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
					res, err := e.send(c, "POST", path, e2eRequest{body: body, csrf: csrf, origin: allowedOrigin, cookies: tokens})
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
		expectHTTP(t, e.request(t, c, "GET", "/accounts/me", e2eRequest{cookies: []*http.Cookie{rotated.cookies[0]}}), 401, "unauthorized")
		sessions, err = e.redis.ZCard(e.ctx, "auth:account_sessions:"+verified.Account.ID.String()).Result()
		mustE2E(t, err)
		if sessions != 0 {
			t.Fatal("refresh replay left a session in the account index")
		}
	})

	t.Run("Users profiles", func(t *testing.T) { testUsersProfiles(t, e) })

	t.Run("Images use case", func(t *testing.T) { testImagesUseCase(t, e) })
	t.Run("Catalog HTTP", func(t *testing.T) { testCatalogHTTP(t, e) })
	t.Run("Catalog matrix", func(t *testing.T) { testCatalogMatrix(t, e) })
	t.Run("Catalog legacy repair", func(t *testing.T) { testCatalogLegacyRepair(t, e) })

	t.Run("reject dependency failures at the HTTP boundary", func(t *testing.T) {
		c := e.client(t, false)
		e.pool.Close()
		assertHealth(t, e, "ready", http.StatusServiceUnavailable)
		assertHealth(t, e, "live", http.StatusOK)
		expectHTTP(t, e.request(t, c, http.MethodGet, "/images/"+uuid.NewString(), e2eRequest{}), 503, "service_unavailable")
		for _, path := range []string{"/catalog/categories", "/catalog/products", "/catalog/products/" + uuid.NewString()} {
			expectHTTP(t, e.request(t, c, http.MethodGet, path, e2eRequest{}), 503, "service_unavailable")
		}
		expectHTTP(t, e.request(t, c, "POST", "/auth/register", e2eRequest{body: httpdto.EmailRequest{Email: "pg-down@example.test"}, origin: allowedOrigin}), 503, "service_unavailable")
		mustE2E(t, e.redis.Close())
		expectHTTP(t, e.request(t, c, "POST", "/auth/register", e2eRequest{body: httpdto.EmailRequest{Email: "redis-down@example.test"}, origin: allowedOrigin}), 503, "service_unavailable")
		expectHTTP(t, e.request(t, c, "POST", "/auth/verify", e2eRequest{body: httpdto.OTPVerificationRequest{ChallengeID: uuid.New(), Code: "012345"}, origin: allowedOrigin}), 503, "service_unavailable")
	})
	t.Run("Catalog audit regressions", testCatalogAuditRegressions)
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
