package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	cookies "github.com/nemolucky/SLOY/backend/internal/transport/http/cookies"
)

func testCatalogHTTP(t *testing.T, e *e2eAPI) {
	admin, anon := e.client(t, true), e.client(t, false)
	const email = "catalog-admin@example.test"
	const root = "/admin/catalog"
	id, code := e.challenge(t, admin, "/auth/register", email, "")
	session := e.verify(t, admin, id, code)
	expectHTTP(t, e.request(t, anon, "GET", root+"/products", e2eRequest{}), 401, "unauthorized")
	expectHTTP(t, e.request(t, admin, "GET", root+"/products", e2eRequest{}), 403, "account_forbidden")
	_, err := e.pool.Exec(e.ctx, "UPDATE auth.accounts SET role='admin' WHERE id=$1", session.account.ID)
	mustE2E(t, err)

	req := func(method, path string, body any) e2eResponse {
		return e.request(t, admin, method, root+path, e2eRequest{body: body, origin: allowedOrigin, csrf: session.csrf})
	}
	for _, bad := range []struct{ origin, csrf, code string }{
		{allowedOrigin, "", "csrf_invalid"}, {allowedOrigin, "bad", "csrf_invalid"}, {"https://untrusted.example", session.csrf, "origin_not_allowed"},
	} {
		expectHTTP(t, e.request(t, admin, "POST", root+"/categories", e2eRequest{
			body: map[string]string{"title": "Rejected"}, origin: bad.origin, csrf: bad.csrf,
		}), 403, bad.code)
	}

	readID := func(response e2eResponse, want int) uuid.UUID {
		t.Helper()
		expectHTTP(t, response, want, "")
		var value struct {
			ID uuid.UUID `json:"id"`
		}
		mustE2E(t, json.Unmarshal(response.body, &value))
		if value.ID == uuid.Nil {
			t.Fatal("response missing ID")
		}
		return value.ID
	}
	category := readID(req("POST", "/categories", map[string]string{"title": "Catalog smoke"}), 201)
	expectHTTP(t, req("GET", "/categories", nil), 200, "")
	expectHTTP(t, req("PATCH", "/categories/"+category.String(), map[string]any{"parent_id": nil}), 200, "")
	var imageData, jpegData bytes.Buffer
	pixels := image.NewGray(image.Rect(0, 0, 2, 2))
	mustE2E(t, png.Encode(&imageData, pixels))
	mustE2E(t, jpeg.Encode(&jpegData, pixels, nil))
	webp, err := base64.StdEncoding.DecodeString("UklGRjgAAABXRUJQVlA4ICwAAACQAQCdASoDAAIAAUAmJaACdLoAA5gA/vlPP/97Bf+7Bf+7Bf7MfxQCkcB4AA==")
	mustE2E(t, err)
	upload := func(data []byte, extra string, want int) e2eResponse {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		file, err := form.CreateFormFile("file", "untrusted.svg")
		mustE2E(t, err)
		_, err = file.Write(data)
		mustE2E(t, err)
		if extra != "" {
			mustE2E(t, form.WriteField(extra, "forged"))
		}
		mustE2E(t, form.Close())
		input, err := http.NewRequestWithContext(e.ctx, "POST", e.server.URL+"/api/v1"+root+"/images", &body)
		mustE2E(t, err)
		input.Header.Set("Content-Type", form.FormDataContentType())
		input.Header.Set("Origin", allowedOrigin)
		input.Header.Set("X-CSRF-Token", session.csrf)
		response, err := admin.Do(input)
		mustE2E(t, err)
		raw, err := io.ReadAll(response.Body)
		mustE2E(t, err)
		mustE2E(t, response.Body.Close())
		result := e2eResponse{status: response.StatusCode, body: raw}
		expectHTTP(t, result, want, "")
		return result
	}
	before := imageObjectCount(t, e)
	for _, extra := range []string{"file", "uploaded_by", "visibility"} {
		upload(imageData.Bytes(), extra, 400)
	}
	upload([]byte("not an image"), "", 400)
	if imageObjectCount(t, e) != before {
		t.Fatal("rejected upload created an object")
	}
	for _, data := range [][]byte{jpegData.Bytes(), webp} {
		extra := readID(upload(data, "", 201), 201)
		expectHTTP(t, req("DELETE", "/images/"+extra.String(), nil), 204, "")
	}
	imageID := readID(upload(imageData.Bytes(), "", 201), 201)
	var uploader uuid.UUID
	mustE2E(t, e.pool.QueryRow(e.ctx, "SELECT uploaded_by FROM media.images WHERE id=$1", imageID).Scan(&uploader))
	if uploader != session.account.ID {
		t.Fatal("uploader differs from Principal")
	}
	product := readID(req("POST", "/products", map[string]any{"title": "Cake", "price": 250000, "unit": "piece",
		"category_ids": []uuid.UUID{category}, "image_ids": []uuid.UUID{imageID}, "nutrition": map[string]string{"calories": "320.50"},
	}), 201)
	path := "/products/" + product.String()
	expectHTTP(t, req("GET", path, nil), 200, "")
	expectHTTP(t, e.request(t, anon, "GET", "/catalog"+path, e2eRequest{}), 404, "not_found")
	expectHTTP(t, req("PATCH", path, map[string]bool{"is_active": true}), 200, "")
	for _, p := range []string{"/catalog/categories", "/catalog/products", "/catalog" + path} {
		result := e.request(t, anon, "GET", p, e2eRequest{})
		expectHTTP(t, result, 200, "")
		if strings.Contains(string(result.body), "\"is_active\"") || strings.Contains(string(result.body), "object_key") {
			t.Fatal("admin metadata in public response")
		}
	}
	for _, bad := range []string{`{}`, `{"price":null}`, `{"image_ids":null}`, `{"nutrition":{}}`, `{"title":"X","title":"Y"}`} {
		expectHTTP(t, e.request(t, admin, "PATCH", root+path, e2eRequest{raw: []byte(bad), origin: allowedOrigin, csrf: session.csrf}), 400, "invalid_request")
	}
	productResult := e.request(t, anon, "GET", "/catalog"+path, e2eRequest{})
	if !bytes.Contains(productResult.body, []byte(`"320.50"`)) {
		t.Fatal("nutrition precision lost")
	}
	binary, err := anon.Get(e.server.URL + "/api/v1/images/" + imageID.String())
	mustE2E(t, err)
	defer func() { _ = binary.Body.Close() }()
	if binary.StatusCode != 200 || binary.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("image status %d, type %s", binary.StatusCode, binary.Header.Get("Content-Type"))
	}
	_, err = io.Copy(io.Discard, binary.Body)
	mustE2E(t, err)
	expectHTTP(t, req("GET", "/images?unused_only=false", nil), 200, "")
	expectHTTP(t, req("DELETE", "/images/"+imageID.String(), nil), 409, "image_referenced")
	expectHTTP(t, req("PATCH", path, map[string]any{"is_active": false, "image_ids": []uuid.UUID{}, "category_ids": []uuid.UUID{}}), 200, "")
	expectHTTP(t, req("DELETE", "/images/"+imageID.String(), nil), 204, "")
	expectHTTP(t, e.request(t, anon, "GET", "/images/"+imageID.String(), e2eRequest{}), 404, "not_found")

	expired, err := e.jwt.IssueTokenPair(session.account.ID, session.id, "admin", time.Now().Add(-time.Hour))
	mustE2E(t, err)
	expectHTTP(t, e.request(t, anon, "GET", root+"/products", e2eRequest{cookies: []*http.Cookie{
		{Name: cookies.AccessCookieName, Value: string(expired.AccessToken)},
	}}), 401, "unauthorized")
	for _, test := range []struct {
		set, reset string
		status     int
		code       string
	}{
		{"role='customer'", "role='admin'", 403, "account_forbidden"},
		{"status='blocked'", "status='active'", 403, "account_forbidden"},
		{"deleted_at=now()", "deleted_at=NULL", 401, "unauthorized"},
		{"auth_version=auth_version+1", "auth_version=auth_version-1", 401, "unauthorized"},
	} {
		_, err := e.pool.Exec(e.ctx, "UPDATE auth.accounts SET "+test.set+" WHERE id=$1", session.account.ID)
		mustE2E(t, err)
		expectHTTP(t, req("GET", "/products", nil), test.status, test.code)
		expectHTTP(t, req("PATCH", path, map[string]int{"price": 1}), test.status, test.code)
		_, err = e.pool.Exec(e.ctx, "UPDATE auth.accounts SET "+test.reset+" WHERE id=$1", session.account.ID)
		mustE2E(t, err)
	}
	expectHTTP(t, e.request(t, admin, "POST", "/auth/logout", e2eRequest{origin: allowedOrigin, csrf: session.csrf}), 204, "")
	expectHTTP(t, e.request(t, anon, "GET", root+"/products", e2eRequest{cookies: []*http.Cookie{session.access}}), 401, "unauthorized")
}
