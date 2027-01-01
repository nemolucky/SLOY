package docs_test

import (
	"bytes"
	"encoding/json"
	docs "github.com/nemolucky/SLOY/backend/internal/docs"
	"net/mail"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/nemolucky/SLOY/backend/internal/config"
)

type object = map[string]any

func generatedSpec(t *testing.T) (object, []byte) {
	t.Helper()
	var out bytes.Buffer
	if err := docs.WriteSpec(&out); err != nil {
		t.Fatal(err)
	}
	var spec object
	if err := json.Unmarshal(out.Bytes(), &spec); err != nil {
		t.Fatal(err)
	}
	return spec, out.Bytes()
}

func resolve(t *testing.T, root object, node object) object {
	t.Helper()
	link, ok := node["$ref"].(string)
	if !ok {
		return node
	}
	if !strings.HasPrefix(link, "#/") {
		t.Fatalf("unexpected nonlocal ref: %s", link)
	}
	var current any = root
	for _, part := range strings.Split(strings.TrimPrefix(link, "#/"), "/") {
		m, ok := current.(map[string]any)
		if !ok {
			t.Fatalf("ref is not an object: %s", link)
		}
		current, ok = m[strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")]
		if !ok {
			t.Fatalf("unresolved ref: %s", link)
		}
	}
	return current.(map[string]any)
}

func TestGeneratedSpecIsCurrent(t *testing.T) {
	_, generated := generatedSpec(t)
	stored, err := os.ReadFile("../../../docs/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, generated) {
		t.Fatal("docs/openapi.json is stale: run make docs")
	}
}

func TestAllReferencesResolve(t *testing.T) {
	spec, _ := generatedSpec(t)
	var walk func(any)
	walk = func(value any) {
		switch v := value.(type) {
		case map[string]any:
			if _, ok := v["$ref"]; ok {
				resolve(t, spec, v)
			}
			for _, child := range v {
				walk(child)
			}
		case []any:
			for _, child := range v {
				walk(child)
			}
		}
	}
	walk(spec)
}

func TestOperationsSecurityAndResponses(t *testing.T) {
	spec, _ := generatedSpec(t)
	cases := []struct {
		path, method, id, success string
		security                  []object
		request                   bool
	}{
		{"/api/v1/auth/register", "post", "authRegister", "200", []object{}, true},
		{"/api/v1/auth/login", "post", "authLogin", "200", []object{}, true},
		{"/api/v1/auth/verify", "post", "authVerify", "200", []object{}, true},
		{"/api/v1/auth/refresh", "post", "authRefresh", "204", []object{{"refreshCookie": []string{}, "csrfToken": []string{}}}, false},
		{"/api/v1/auth/logout", "post", "authLogout", "204", []object{{"refreshCookie": []string{}, "csrfToken": []string{}}}, false},
		{"/api/v1/auth/csrf", "get", "authCSRF", "200", []object{{"accessCookie": []string{}}, {"refreshCookie": []string{}}}, false},
		{"/api/v1/accounts/me", "get", "accountsMe", "200", []object{{"accessCookie": []string{}}}, false},
		{"/api/v1/accounts/me/delete", "post", "accountsRequestDelete", "202", []object{{"accessCookie": []string{}, "csrfToken": []string{}}}, false},
		{"/api/v1/accounts/me", "delete", "accountsConfirmDelete", "204", []object{{"accessCookie": []string{}, "csrfToken": []string{}}}, true},
		{"/api/v1/accounts/restore", "post", "accountsRestore", "202", []object{}, true},
		{"/api/v1/users/me", "get", "usersMe", "200", []object{{"accessCookie": []string{}}}, false},
		{"/api/v1/users/me", "patch", "usersPatchMe", "200", []object{{"accessCookie": []string{}, "csrfToken": []string{}}}, true},
		{"/api/v1/images/{id}", "get", "imagesGet", "200", []object{}, false},
	}
	paths := spec["paths"].(map[string]any)
	ids := map[string]bool{}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			op := paths[tc.path].(map[string]any)[tc.method].(map[string]any)
			if op["operationId"] != tc.id || ids[tc.id] || op["x-implementation-status"] != "implemented" {
				t.Fatal("missing/duplicate operationId or implementation marker")
			}
			ids[tc.id] = true
			actual, _ := json.Marshal(op["security"])
			expected, _ := json.Marshal(tc.security)
			if !bytes.Equal(actual, expected) {
				t.Fatalf("unexpected security: %s", actual)
			}
			_, hasBody := op["requestBody"]
			if hasBody != tc.request {
				t.Fatal("incorrect request body contract")
			}
			result := op["responses"].(map[string]any)
			success := result[tc.success].(map[string]any)
			if tc.success == "204" {
				if _, ok := success["content"]; ok {
					t.Fatal("204 must not contain a response body")
				}
			}
			for code, raw := range result {
				response := resolve(t, spec, raw.(map[string]any))
				headers := response["headers"].(map[string]any)
				cache := resolve(t, spec, headers["Cache-Control"].(map[string]any))
				if cache["example"] != "no-store" {
					t.Fatalf("response %s lacks no-store", code)
				}
				if code == "429" {
					if _, ok := headers["Retry-After"]; !ok {
						t.Fatal("429 lacks Retry-After")
					}
				}
			}
			if tc.id == "authVerify" || tc.id == "authRefresh" || tc.id == "authLogout" || tc.id == "accountsConfirmDelete" {
				if _, ok := success["headers"].(map[string]any)["Set-Cookie"]; !ok {
					t.Fatal("missing cookie response")
				}
			}
			if tc.id == "authRegister" || tc.id == "authLogin" || tc.id == "accountsRestore" {
				if _, ok := result["409"]; ok {
					t.Fatal("public challenge must not expose account conflicts")
				}
				forbidden := resolve(t, spec, result["403"].(map[string]any))
				examples := forbidden["content"].(map[string]any)["application/json"].(map[string]any)["examples"].(map[string]any)
				if len(examples) != 1 || examples["origin"].(map[string]any)["value"].(map[string]any)["code"] != "origin_not_allowed" {
					t.Fatal("public challenge 403 must not reveal account state")
				}
			}
		})
	}
	for _, path := range []string{"/health/live", "/health/ready"} {
		if _, ok := paths[path]; !ok {
			t.Fatalf("health path removed: %s", path)
		}
	}
}

func TestSecuritySchemeLocations(t *testing.T) {
	spec, _ := generatedSpec(t)
	schemes := spec["components"].(map[string]any)["securitySchemes"].(map[string]any)
	for _, tc := range []struct{ key, location, name string }{
		{"accessCookie", "cookie", "access_token"}, {"refreshCookie", "cookie", "refresh_token"}, {"csrfToken", "header", "X-CSRF-Token"},
	} {
		scheme := schemes[tc.key].(map[string]any)
		if scheme["type"] != "apiKey" || scheme["in"] != tc.location || scheme["name"] != tc.name {
			t.Fatalf("incorrect scheme: %s", tc.key)
		}
	}
}

func TestExamplesMatchSchemas(t *testing.T) {
	spec, _ := generatedSpec(t)
	components := spec["components"].(map[string]any)
	for name, raw := range components["schemas"].(map[string]any) {
		schema := raw.(map[string]any)
		if example, ok := schema["example"]; ok {
			t.Run(name, func(t *testing.T) { validateExample(t, spec, schema, example) })
		}
		if properties, ok := schema["properties"].(map[string]any); ok {
			for _, forbidden := range []string{"access_token", "refresh_token", "access_jwt", "refresh_jwt"} {
				if _, ok := properties[forbidden]; ok {
					t.Fatal("JWT must not appear in JSON DTO")
				}
			}
		}
	}
	for _, raw := range components["responses"].(map[string]any) {
		response := raw.(map[string]any)
		content := response["content"].(map[string]any)["application/json"].(map[string]any)
		examples, _ := content["examples"].(map[string]any)
		for _, rawExample := range examples {
			validateExample(t, spec, content["schema"].(map[string]any), rawExample.(map[string]any)["value"])
		}
	}
	for _, raw := range components["headers"].(map[string]any) {
		header := raw.(map[string]any)
		schema := header["schema"].(map[string]any)
		if example, ok := header["example"]; ok {
			validateExample(t, spec, schema, example)
		}
		if examples, ok := header["examples"].(map[string]any); ok {
			for _, rawExample := range examples {
				validateExample(t, spec, schema, rawExample.(map[string]any)["value"])
			}
		}
	}
}

// Validate the schema features used by our examples; this is not a general OAS validator.
func validateExample(t *testing.T, root object, schema object, value any) {
	t.Helper()
	schema = resolve(t, root, schema)
	if value == nil && schema["nullable"] == true {
		return
	}
	if choices, ok := schema["enum"].([]any); ok {
		found := false
		for _, choice := range choices {
			found = found || reflect.DeepEqual(choice, value)
		}
		if !found {
			t.Fatalf("example not in enum: %v", value)
		}
	}
	switch schema["type"] {
	case "boolean":
		if _, ok := value.(bool); !ok {
			t.Fatal("example must be boolean")
		}
	case "array":
		items, ok := value.([]any)
		if !ok {
			t.Fatal("example must be array")
		}
		for _, item := range items {
			validateExample(t, root, schema["items"].(object), item)
		}
	case "object":
		v, ok := value.(map[string]any)
		if !ok {
			t.Fatal("example must be an object")
		}
		requiredFields, _ := schema["required"].([]any)
		for _, required := range requiredFields {
			if _, ok := v[required.(string)]; !ok {
				t.Fatalf("example missing %s", required)
			}
		}
		properties := schema["properties"].(map[string]any)
		for key, child := range v {
			property, ok := properties[key]
			if !ok {
				t.Fatalf("unexpected example field: %s", key)
			}
			validateExample(t, root, property.(map[string]any), child)
		}
	case "string":
		v, ok := value.(string)
		if !ok {
			t.Fatal("example must be a string")
		}
		if min, ok := schema["minLength"].(float64); ok && len(v) < int(min) {
			t.Fatal("example below minLength")
		}
		if max, ok := schema["maxLength"].(float64); ok && len(v) > int(max) {
			t.Fatal("example above maxLength")
		}
		if pattern, ok := schema["pattern"].(string); ok && !regexp.MustCompile(pattern).MatchString(v) {
			t.Fatal("example violates pattern")
		}
		switch schema["format"] {
		case "uuid":
			if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`).MatchString(v) {
				t.Fatal("invalid UUID example")
			}
		case "date-time":
			if _, err := time.Parse(time.RFC3339, v); err != nil {
				t.Fatal(err)
			}
		case "email":
			address, err := mail.ParseAddress(v)
			if err != nil || address.Address != v {
				t.Fatal("invalid email example")
			}
		}
	case "integer":
		v, ok := value.(float64)
		if !ok || v != float64(int64(v)) {
			t.Fatal("example must be integer")
		}
		if min, ok := schema["minimum"].(float64); ok && v < min {
			t.Fatal("example below minimum")
		}
	default:
		t.Fatalf("unexpected example schema type: %v", schema["type"])
	}
}

func TestAccountEnumsMatchSQLAndTimingMatchesConfig(t *testing.T) {
	spec, _ := generatedSpec(t)
	schemas := spec["components"].(map[string]any)["schemas"].(map[string]any)
	properties := schemas["AccountResponse"].(map[string]any)["properties"].(map[string]any)
	migration, err := os.ReadFile("../../../migrations/20261221201314_sloy_accounts.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"role", "status"} {
		match := regexp.MustCompile(field + ` IN \(([^)]+)\)`).FindStringSubmatch(string(migration))
		if len(match) != 2 {
			t.Fatalf("SQL enum not found: %s", field)
		}
		values := strings.Split(match[1], ", ")
		actual := properties[field].(map[string]any)["enum"].([]any)
		if len(values) != len(actual) {
			t.Fatalf("SQL enum length changed: %s", field)
		}
		for i, value := range values {
			if strings.Trim(value, "'") != actual[i] {
				t.Fatalf("SQL enum differs: %s", field)
			}
		}
	}
	var cfg config.AuthConfig
	if err := env.ParseWithOptions(&cfg, env.Options{Environment: map[string]string{}}); err != nil {
		t.Fatal(err)
	}
	example := schemas["ChallengeResponse"].(map[string]any)["example"].(map[string]any)
	if example["expires_in"] != cfg.OTPTTL.Seconds() || example["resend_after"] != cfg.OTPResendInterval.Seconds() || cfg.OTPLength != 6 {
		t.Fatal("examples no longer match config defaults")
	}
	pattern := regexp.MustCompile(schemas["OTPVerificationRequest"].(map[string]any)["properties"].(map[string]any)["code"].(map[string]any)["pattern"].(string))
	for _, code := range []string{"012345", "123456", "12345", "1234567", "１２３４５６", "abcdef"} {
		want := code == "012345" || code == "123456"
		if pattern.MatchString(code) != want {
			t.Fatal("OTP schema must accept exactly six ASCII digits")
		}
	}
}

func TestUsersProfileSchemas(t *testing.T) {
	spec, _ := generatedSpec(t)
	schemas := spec["components"].(object)["schemas"].(object)
	for _, tc := range []struct {
		name     string
		response bool
	}{
		{"PatchProfileRequest", false}, {"ProfileResponse", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema := schemas[tc.name].(object)
			properties := schema["properties"].(object)
			required, _ := schema["required"].([]any)
			if tc.response {
				if len(required) != 8 || len(properties) != 8 {
					t.Fatal("profile response must declare all eight fields")
				}
			} else if len(required) != 0 || len(properties) != 5 || schema["minProperties"] != float64(1) || schema["additionalProperties"] != false {
				t.Fatal("PATCH must accept any non-empty subset of the five fields")
			}
			for _, field := range []string{"first_name", "last_name", "middle_name", "phone", "telegram"} {
				property, ok := properties[field].(object)
				if !ok || property["type"] != "string" || property["nullable"] != true {
					t.Fatalf("%s must be a nullable string", field)
				}
			}
		})
	}
}

func TestImagesBinaryOpenAPI(t *testing.T) {
	spec, _ := generatedSpec(t)
	op := spec["paths"].(object)["/api/v1/images/{id}"].(object)["get"].(object)
	params := op["parameters"].([]any)
	if len(params) != 1 {
		t.Fatal("expected one image path parameter")
	}
	id := params[0].(object)
	if id["name"] != "id" || id["in"] != "path" || id["required"] != true || id["schema"].(object)["format"] != "uuid" {
		t.Fatalf("unexpected UUID parameter: %v", id)
	}
	success := op["responses"].(object)["200"].(object)
	content := success["content"].(object)
	if len(content) != 2 {
		t.Fatal("expected exactly two binary response types")
	}
	for _, mime := range []string{"image/jpeg", "image/png"} {
		schema := content[mime].(object)["schema"].(object)
		if schema["type"] != "string" || schema["format"] != "binary" {
			t.Fatalf("unexpected %s schema: %v", mime, schema)
		}
	}
	headers := success["headers"].(object)
	if headers["X-Content-Type-Options"].(object)["example"] != "nosniff" ||
		headers["Content-Length"].(object)["schema"].(object)["type"] != "integer" {
		t.Fatal("missing binary response headers")
	}
}

func TestCatalogOpenAPI(t *testing.T) {
	spec, _ := generatedSpec(t)
	paths := spec["paths"].(object)
	count := 0
	for path, raw := range paths {
		if !strings.Contains(path, "/catalog/") {
			continue
		}
		for method, raw := range raw.(object) {
			count++
			op := raw.(object)
			want := []object{}
			if strings.Contains(path, "/admin/") {
				want = append(want, object{"accessCookie": []string{}})
				if method != "get" {
					want[0]["csrfToken"] = []string{}
				}
			}
			a, _ := json.Marshal(op["security"])
			b, _ := json.Marshal(want)
			if !bytes.Equal(a, b) {
				t.Fatalf("%s %s security = %s; want %s", method, path, a, b)
			}
		}
	}
	if count != 13 {
		t.Fatalf("Catalog operations: %d", count)
	}
	patch := paths["/api/v1/admin/catalog/products/{id}"].(object)["patch"].(object)
	jsonMedia := patch["requestBody"].(object)["content"].(object)["application/json"].(object)
	for name, raw := range jsonMedia["examples"].(object) {
		t.Run(name, func(t *testing.T) { validateExample(t, spec, jsonMedia["schema"].(object), raw.(object)["value"]) })
	}
	schemas := spec["components"].(object)["schemas"].(object)
	fields := schemas["PatchProduct"].(object)["properties"].(object)
	for _, key := range []string{"price", "is_active", "category_ids", "image_ids"} {
		if fields[key].(object)["nullable"] == true {
			t.Fatalf("%s is nullable", key)
		}
	}
	for _, key := range []string{"description", "weight_grams", "nutrition"} {
		if resolve(t, spec, fields[key].(object))["nullable"] != true {
			t.Fatalf("%s is non-nullable", key)
		}
	}
	upload := paths["/api/v1/admin/catalog/images"].(object)["post"].(object)
	schema := upload["requestBody"].(object)["content"].(object)["multipart/form-data"].(object)["schema"].(object)
	if schema["properties"].(object)["file"].(object)["format"] != "binary" || !reflect.DeepEqual(schema["required"], []any{"file"}) {
		t.Fatal("multipart contract must require a binary file")
	}
}

func TestCatalogSchemaLimits(t *testing.T) {
	spec, _ := generatedSpec(t)
	schemas := spec["components"].(object)["schemas"].(object)
	create := schemas["CreateProduct"].(object)
	if !reflect.DeepEqual(create["required"], []any{"title", "price", "unit"}) || create["additionalProperties"] != false {
		t.Fatal("creation request field contract changed")
	}
	fields := create["properties"].(object)
	price := fields["price"].(object)
	if price["type"] != "integer" || price["minimum"] != float64(1) || price["maximum"] != float64(9007199254740991) {
		t.Fatalf("unexpected price schema: %v", price)
	}
	if !reflect.DeepEqual(fields["unit"].(object)["enum"], []any{"piece", "set"}) {
		t.Fatal("product unit enum changed")
	}
	for name, maxItems := range map[string]int{"category_ids": 20, "image_ids": 5} {
		field := fields[name].(object)
		if field["maxItems"] != float64(maxItems) || field["uniqueItems"] != true || field["nullable"] == true {
			t.Fatalf("%s limit or nullable semantics changed: %v", name, field)
		}
	}
	for _, name := range []string{"Nutrition", "NutritionInput"} {
		schema := schemas[name].(object)
		child := schema["properties"].(object)["calories"].(object)
		if schema["nullable"] != true || child["nullable"] != true || child["type"] != "string" {
			t.Fatalf("%s must preserve nullable decimal strings", name)
		}
	}
	pagination := schemas["CatalogPagination"].(object)
	if !reflect.DeepEqual(pagination["required"], []any{"has_more", "limit", "offset"}) {
		t.Fatal("pagination response contract changed")
	}
	errors := schemas["CatalogErrorResponse"].(object)["properties"].(object)["code"].(object)["enum"].([]any)
	for _, code := range []string{"category_cycle", "publication_requirements_not_met", "image_referenced", "payload_too_large"} {
		if !slices.Contains(errors, any(code)) {
			t.Fatalf("missing Catalog error code %s", code)
		}
	}
}

func TestBasketOpenAPIContract(t *testing.T) {
	spec, _ := generatedSpec(t)
	paths := spec["paths"].(object)
	operations := 0
	basketOperations := 0
	for path, methods := range paths {
		if strings.HasPrefix(path, "/api/v1/") {
			operations += len(methods.(object))
		}
		if strings.HasPrefix(path, "/api/v1/basket") {
			basketOperations += len(methods.(object))
		}
	}
	if operations != 31 || basketOperations != 5 {
		t.Fatalf("API operations=%d Basket operations=%d", operations, basketOperations)
	}
	for _, tc := range []struct {
		method, path, id, request, statuses string
	}{
		{"get", "/basket", "basketGet", "", "200 400 401 403 500 503"},
		{"post", "/basket/items", "basketAddItem", "AddBasketItemRequest", "200 400 401 403 409 415 500 503"},
		{"patch", "/basket/items/{product_id}", "basketSetQuantity", "SetBasketQuantityRequest", "200 400 401 403 404 409 415 500 503"},
		{"delete", "/basket/items/{product_id}", "basketRemoveItem", "", "200 400 401 403 409 500 503"},
		{"delete", "/basket", "basketClear", "", "200 400 401 403 409 500 503"},
	} {
		op := paths["/api/v1"+tc.path].(object)[tc.method].(object)
		if op["operationId"] != tc.id || !reflect.DeepEqual(op["tags"], []any{"Basket"}) {
			t.Fatalf("unexpected operation identity: %v", op)
		}
		security := []any{object{"accessCookie": []any{}}}
		if tc.method != "get" {
			security[0].(object)["csrfToken"] = []any{}
		}
		if !reflect.DeepEqual(op["security"], security) {
			t.Fatalf("%s security = %v", tc.id, op["security"])
		}

		var revision, product bool
		params, _ := op["parameters"].([]any)
		for _, raw := range params {
			p := resolve(t, spec, raw.(object))
			switch p["name"] {
			case "X-Basket-Revision":
				schema := p["schema"].(object)
				pattern := regexp.MustCompile(schema["pattern"].(string))
				revision = p["required"] == true && p["in"] == "header" &&
					pattern.MatchString("empty") && pattern.MatchString("aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa") &&
					!pattern.MatchString("null") && !pattern.MatchString("empty,empty")
			case "product_id":
				product = p["required"] == true && p["in"] == "path" && p["schema"].(object)["format"] == "uuid"
			}
		}
		if revision != (tc.method != "get") || product != strings.Contains(tc.path, "{product_id}") {
			t.Fatalf("%s unexpected parameters: %v", tc.id, params)
		}
		if tc.request != "" {
			req := op["requestBody"].(object)
			content := req["content"].(object)["application/json"].(object)
			if req["required"] != true || content["schema"].(object)["$ref"] != "#/components/schemas/"+tc.request {
				t.Fatalf("%s request body: %v", tc.id, req)
			}
		} else if op["requestBody"] != nil {
			t.Fatalf("%s unexpectedly documents request body", tc.id)
		}
		responses := op["responses"].(object)
		statuses := strings.Fields(tc.statuses)
		if len(responses) != len(statuses) {
			t.Fatalf("%s invalid responses: %v", tc.id, responses)
		}
		for _, status := range statuses {
			response := resolve(t, spec, responses[status].(object))
			if response["headers"].(object)["Cache-Control"] == nil {
				t.Fatalf("%s status %s missing no-store", tc.id, status)
			}
			content := response["content"].(object)["application/json"].(object)
			_ = resolve(t, spec, content["schema"].(object))
			if tc.id == "basketGet" && status == "403" {
				examples := content["examples"].(object)
				if len(examples) != 1 || examples["account_forbidden"] == nil {
					t.Fatalf("GET unreachable forbidden examples: %v", examples)
				}
			}
			if tc.id == "basketClear" && status == "503" {
				examples := content["examples"].(object)
				if examples["basket_mutation_committed_view_unavailable"] != nil || examples["basket_catalog_unavailable"] != nil {
					t.Fatalf("Clear unreachable examples: %v", examples)
				}
			}
			if status == "200" {
				names := []string{"empty", "available", "unavailable", "overflow"}
				if tc.id == "basketClear" {
					names = names[:1]
				}
				if len(content["examples"].(object)) != len(names) {
					t.Fatalf("%s unexpected success examples", tc.id)
				}
				for _, name := range names {
					if content["examples"].(object)[name] == nil {
						t.Fatalf("%s missing success example %s", tc.id, name)
					}
				}
			}
			if tc.id == "basketAddItem" && status == "503" {
				for _, code := range []string{"basket_mutation_outcome_unknown", "basket_mutation_committed_view_unavailable"} {
					if content["examples"].(object)[code] == nil {
						t.Fatalf("missing failure example %s", code)
					}
				}
			}
		}
	}
	schemas := spec["components"].(object)["schemas"].(object)
	item := schemas["BasketItem"].(object)["properties"].(object)
	view := schemas["Basket"].(object)["properties"].(object)
	for _, field := range []string{"title", "unit", "unit_price", "total_price", "image_id"} {
		if item[field].(object)["nullable"] != true {
			t.Fatalf("BasketItem %s must be nullable", field)
		}
	}
	for _, schema := range []object{item["unit_price"].(object), item["total_price"].(object), view["subtotal_price"].(object)} {
		if schema["type"] != "integer" || schema["format"] != "int64" || schema["nullable"] != true ||
			schema["maximum"] != float64(9007199254740991) {
			t.Fatalf("invalid monetary schema: %v", schema)
		}
	}
	if view["revision"].(object)["nullable"] != true {
		t.Fatal("revision must be nullable")
	}
	for _, schema := range []object{item, schemas["AddBasketItemRequest"].(object)["properties"].(object), schemas["SetBasketQuantityRequest"].(object)["properties"].(object)} {
		quantity := schema["quantity"].(object)
		if quantity["type"] != "integer" || quantity["minimum"] != float64(1) || quantity["maximum"] != float64(99) {
			t.Fatalf("invalid quantity schema: %v", quantity)
		}
	}
}
