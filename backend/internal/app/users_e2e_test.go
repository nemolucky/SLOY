package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/domain"
	cookies "github.com/nemolucky/SLOY/backend/internal/transport/http/cookies"
)

const usersMe = "/users/me"

func readUsersProfile(t *testing.T, res e2eResponse, id uuid.UUID) domain.Profile {
	t.Helper()
	expectHTTP(t, res, 200, "")
	var fields map[string]json.RawMessage
	mustE2E(t, json.Unmarshal(res.body, &fields))
	if len(fields) != 8 {
		t.Fatalf("unexpected profile shape: %s", res.body)
	}
	for _, key := range []string{"id", "first_name", "last_name", "middle_name", "phone", "telegram", "created_at", "updated_at"} {
		if _, ok := fields[key]; !ok {
			t.Fatalf("profile missing %s", key)
		}
	}
	var p domain.Profile
	// Decode using the wire field names, including snake_case timestamps.
	mustE2E(t, json.Unmarshal(fields["id"], &p.ID))
	mustE2E(t, json.Unmarshal(fields["created_at"], &p.CreatedAt))
	mustE2E(t, json.Unmarshal(fields["updated_at"], &p.UpdatedAt))
	for key, dst := range map[string]**string{"first_name": &p.FirstName, "last_name": &p.LastName, "middle_name": &p.MiddleName, "phone": &p.Phone, "telegram": &p.Telegram} {
		mustE2E(t, json.Unmarshal(fields[key], dst))
	}
	if p.ID != id || p.CreatedAt.IsZero() || p.UpdatedAt.Before(p.CreatedAt) {
		t.Fatalf("unexpected profile identity or timestamps: %s", res.body)
	}
	return p
}

func expectEmptyUsersProfile(t *testing.T, res e2eResponse, id uuid.UUID) {
	t.Helper()
	p := readUsersProfile(t, res, id)
	if p.FirstName != nil || p.LastName != nil || p.MiddleName != nil || p.Phone != nil || p.Telegram != nil || !p.UpdatedAt.Equal(p.CreatedAt) {
		t.Fatalf("new profile is not empty: %s", res.body)
	}
}

func testUsersProfiles(t *testing.T, e *e2eAPI) {
	const email = "users-profile@example.test"
	browser, other, raw := e.client(t, true), e.client(t, true), e.client(t, false)
	id, code := e.challenge(t, browser, "/auth/register", email, "")
	session := e.verify(t, browser, id, code)
	accountID := session.account.ID
	get := func(t *testing.T) e2eResponse {
		return e.request(t, browser, http.MethodGet, usersMe, e2eRequest{})
	}
	patch := func(t *testing.T, body any) e2eResponse {
		return e.request(t, browser, http.MethodPatch, usersMe, e2eRequest{body: body, csrf: session.csrf, origin: allowedOrigin})
	}
	expectEmptyUsersProfile(t, get(t), accountID)

	t.Run("partial updates and validation", func(t *testing.T) {
		first := readUsersProfile(t, patch(t, map[string]string{"first_name": "  АнНа  "}), accountID)
		if first.FirstName == nil || *first.FirstName != "АнНа" || first.Phone != nil {
			t.Fatal("single-field update was not normalized")
		}
		multi := patch(t, map[string]string{"phone": " +79991234567 ", "telegram": " Anna_1 ", "last_name": " Ли "})
		many := readUsersProfile(t, multi, accountID)
		if many.FirstName == nil || *many.FirstName != "АнНа" || many.Phone == nil || *many.Phone != "+79991234567" ||
			many.Telegram == nil || *many.Telegram != "Anna_1" || many.LastName == nil || *many.LastName != "Ли" ||
			!many.CreatedAt.Equal(first.CreatedAt) || !many.UpdatedAt.After(first.UpdatedAt) {
			t.Fatalf("unexpected multi-field update: %s", multi.body)
		}
		cleared := patch(t, map[string]any{"phone": nil})
		clearedProfile := readUsersProfile(t, cleared, accountID)
		if clearedProfile.Phone != nil || clearedProfile.FirstName == nil || *clearedProfile.FirstName != "АнНа" ||
			clearedProfile.LastName == nil || *clearedProfile.LastName != "Ли" || clearedProfile.Telegram == nil || *clearedProfile.Telegram != "Anna_1" ||
			!bytes.Equal(cleared.body, get(t).body) {
			t.Fatal("clear changed omitted fields or failed to persist")
		}
		for _, tc := range []struct{ name, body string }{
			{"empty", `{}`}, {"unknown", `{"nickname":"Anna"}`}, {"type", `{"phone":42}`},
			{"malformed", `{"first_name":`}, {"invalid value", `{"first_name":"Must not persist","phone":"invalid"}`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				res, err := e.send(browser, http.MethodPatch, usersMe, e2eRequest{raw: []byte(tc.body), csrf: session.csrf, origin: allowedOrigin})
				mustE2E(t, err)
				expectHTTP(t, res, 400, "invalid_request")
				if !bytes.Equal(cleared.body, get(t).body) {
					t.Fatal("rejected PATCH changed persisted profile")
				}
			})
		}
	})

	t.Run("authentication and isolation", func(t *testing.T) {
		saved := get(t)
		update := map[string]string{"first_name": "Rejected"}
		expectHTTP(t, e.request(t, raw, http.MethodGet, usersMe, e2eRequest{}), 401, "unauthorized")
		expectHTTP(t, e.request(t, raw, http.MethodPatch, usersMe, e2eRequest{body: update, csrf: session.csrf, origin: allowedOrigin}), 401, "unauthorized")
		expired, err := e.jwt.IssueTokenPair(accountID, session.id, session.account.Role, time.Now().Add(-16*time.Minute))
		mustE2E(t, err)
		expiredAccess := &http.Cookie{Name: cookies.AccessCookieName, Value: string(expired.AccessToken)}
		expectHTTP(t, e.request(t, raw, http.MethodGet, usersMe, e2eRequest{cookies: []*http.Cookie{expiredAccess}}), 401, "unauthorized")
		expectHTTP(t, e.request(t, raw, http.MethodPatch, usersMe, e2eRequest{body: update, csrf: session.csrf, origin: allowedOrigin, cookies: []*http.Cookie{expiredAccess}}), 401, "unauthorized")

		for _, tc := range []struct{ csrf, origin, code string }{
			{"", allowedOrigin, "csrf_invalid"}, {"incorrect", allowedOrigin, "csrf_invalid"},
			{session.csrf, "https://untrusted.example.test", "origin_not_allowed"},
		} {
			expectHTTP(t, e.request(t, browser, http.MethodPatch, usersMe, e2eRequest{body: update, csrf: tc.csrf, origin: tc.origin}), 403, tc.code)
		}

		id, code := e.challenge(t, other, "/auth/register", "users-other@example.test", "")
		second := e.verify(t, other, id, code)
		spoofedPath := usersMe + "?account_id=" + accountID.String()
		expectEmptyUsersProfile(t, e.request(t, other, http.MethodGet, spoofedPath, e2eRequest{}), second.account.ID)
		expectHTTP(t, e.request(t, other, http.MethodPatch, usersMe, e2eRequest{body: map[string]any{"id": accountID, "first_name": "Rejected"}, csrf: second.csrf, origin: allowedOrigin}), 400, "invalid_request")
		secondUpdate := e.request(t, other, http.MethodPatch, spoofedPath, e2eRequest{body: map[string]string{"first_name": "Другой"}, csrf: second.csrf, origin: allowedOrigin})
		secondProfile := readUsersProfile(t, secondUpdate, second.account.ID)
		if secondProfile.FirstName == nil || *secondProfile.FirstName != "Другой" || !bytes.Equal(saved.body, get(t).body) {
			t.Fatal("updates were not isolated by principal")
		}
		_, err = e.pool.Exec(e.ctx, "UPDATE auth.accounts SET status='blocked' WHERE id=$1", second.account.ID)
		mustE2E(t, err)
		expectHTTP(t, e.request(t, other, http.MethodGet, usersMe, e2eRequest{}), 403, "account_forbidden")
		expectHTTP(t, e.request(t, other, http.MethodPatch, usersMe, e2eRequest{body: update, csrf: second.csrf, origin: allowedOrigin}), 403, "account_forbidden")

		expectHTTP(t, e.request(t, browser, http.MethodPost, "/auth/logout", e2eRequest{csrf: session.csrf, origin: allowedOrigin}), 204, "")
		expectHTTP(t, e.request(t, raw, http.MethodGet, usersMe, e2eRequest{cookies: []*http.Cookie{session.access}}), 401, "unauthorized")
		expectHTTP(t, e.request(t, raw, http.MethodPatch, usersMe, e2eRequest{body: update, csrf: session.csrf, origin: allowedOrigin, cookies: []*http.Cookie{session.access}}), 401, "unauthorized")
		e.clearCooldown(t, email)
		id, code = e.challenge(t, browser, "/auth/login", email, "")
		session = e.verify(t, browser, id, code)
		if session.account.ID != accountID || !bytes.Equal(saved.body, get(t).body) {
			t.Fatal("login did not preserve profile")
		}
	})

	t.Run("concurrent PATCH", func(t *testing.T) {
		racePatches := func(t *testing.T, updates ...map[string]string) {
			t.Helper()
			start := make(chan struct{})
			type result struct {
				response e2eResponse
				err      error
			}
			results := make(chan result, len(updates))
			for _, update := range updates {
				go func() {
					<-start
					response, err := e.send(browser, http.MethodPatch, usersMe, e2eRequest{body: update, csrf: session.csrf, origin: allowedOrigin})
					results <- result{response, err}
				}()
			}
			close(start)
			for range updates {
				r := <-results
				mustE2E(t, r.err)
				readUsersProfile(t, r.response, accountID)
			}
		}
		racePatches(t, map[string]string{"first_name": "Анна"}, map[string]string{"phone": "+12025550123"})
		p := readUsersProfile(t, get(t), accountID)
		if p.FirstName == nil || *p.FirstName != "Анна" || p.Phone == nil || *p.Phone != "+12025550123" {
			t.Fatal("lost a disjoint update")
		}
		racePatches(t, map[string]string{"first_name": "Alice"}, map[string]string{"first_name": "Bob"})
		p = readUsersProfile(t, get(t), accountID)
		if p.FirstName == nil || (*p.FirstName != "Alice" && *p.FirstName != "Bob") || p.Phone == nil || *p.Phone != "+12025550123" ||
			p.LastName == nil || *p.LastName != "Ли" || p.Telegram == nil || *p.Telegram != "Anna_1" {
			t.Fatal("same-field race corrupted profile")
		}
	})
	t.Run("HTTP error contracts", func(t *testing.T) {
		expectHTTP(t, patch(t, nil), 415, "unsupported_media_type")
		// Simulate an active account whose profile row is missing.
		tag, err := e.pool.Exec(e.ctx, "DELETE FROM users.users WHERE id=$1", accountID)
		mustE2E(t, err)
		if tag.RowsAffected() != 1 {
			t.Fatal("missing profile fixture was not installed")
		}
		expectHTTP(t, get(t), 404, "not_found")
		expectHTTP(t, patch(t, map[string]string{"first_name": "Still missing"}), 404, "not_found")
		expectHTTP(t, get(t), 404, "not_found")
	})

}
