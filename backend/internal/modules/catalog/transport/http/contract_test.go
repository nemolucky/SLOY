package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/docs"
	auth "github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	images "github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
)

func TestCatalogRequestKeysMatchOpenAPI(t *testing.T) {
	var spec bytes.Buffer
	if err := docs.WriteSpec(&spec); err != nil {
		t.Fatal(err)
	}
	var openAPI struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(spec.Bytes(), &openAPI); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, keys string
		dto        any
	}{
		{"CreateCategory", categoryFields, categoryRequest{}},
		{"PatchCategory", categoryFields + " is_active", categoryRequest{}},
		{"CreateProduct", productFields, productRequest{}},
		{"PatchProduct", productFields + " is_active", productRequest{}},
		{"NutritionInput", nutritionFields, nutritionRequest{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var tagged []string
			for _, f := range reflect.VisibleFields(reflect.TypeOf(tc.dto)) {
				name := f.Tag.Get("json")
				if name == "is_active" && strings.HasPrefix(tc.name, "Create") {
					continue
				}
				tagged = append(tagged, name)
			}
			expected := strings.Fields(tc.keys)
			slices.Sort(expected)
			slices.Sort(tagged)
			if !slices.Equal(expected, tagged) {
				t.Fatalf("allowlist=%v tags=%v", expected, tagged)
			}
			var schema []string
			for key := range openAPI.Components.Schemas[tc.name].Properties {
				schema = append(schema, key)
			}
			slices.Sort(schema)
			if !slices.Equal(expected, schema) {
				t.Fatalf("allowlist=%v schema=%v", expected, schema)
			}
		})
	}
}

func TestStagingCleanupFailureDiagnostics(t *testing.T) {
	var logs bytes.Buffer
	h := Handler{log: slog.New(slog.NewJSONHandler(&logs, nil))}
	dir := t.TempDir()
	f, err := os.CreateTemp(dir, "private-path-")
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "fixture"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	h.discardStaging(t.Context(), f)
	got := logs.String()
	if !strings.Contains(got, `"stage":"close"`) || !strings.Contains(got, `"stage":"remove"`) ||
		!strings.Contains(got, `"category":"filesystem"`) || strings.Contains(got, path) {
		t.Fatalf("unexpected cleanup diagnostics: %s", got)
	}
}

type interruptedStagingReader struct{}

func (interruptedStagingReader) Read([]byte) (int, error) { panic("staging reader interrupted") }

func TestStagingUnwindsOnPanic(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	const boundary = "temporary-boundary"
	const part = "--" + boundary + "\r\nContent-Disposition: form-data; name=\"file\"; filename=\"image.png\"\r\n\r\ninitial"
	body := io.MultiReader(strings.NewReader(part), interruptedStagingReader{})
	req := httptest.NewRequest("POST", "/", body)
	h := Handler{maxFile: 1024, log: slog.Default()}
	func() {
		defer func() {
			if recover() != "staging reader interrupted" {
				t.Fatal("staging did not propagate the read panic")
			}
		}()
		_, _ = h.stageUpload(httptest.NewRecorder(), req, boundary)
	}()
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 0 {
		t.Fatalf("staging not released after panic: files=%v err=%v", files, err)
	}
}

func TestCanceledUploadAfterStagingReleasesFileAndAdmission(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var staged string
	uploader := imageUploaderFn(func(ctx context.Context, _ uuid.UUID, _ images.Visibility, reader io.Reader) (*images.Image, error) {
		staged = reader.(*os.File).Name()
		cancel()
		return nil, ctx.Err()
	})
	h := NewHandler(nil, uploader, 1024, 1, slog.Default())
	const boundary = "stage-cancel-test"
	const body = "--" + boundary + "\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.png\"\r\n\r\nexample\r\n--" + boundary + "--\r\n"
	req := httptest.NewRequest("POST", "/", strings.NewReader(body))
	req = req.WithContext(middleware.WithPrincipal(ctx, auth.Principal{AccountID: uuid.New()}))
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	h.uploadImage(httptest.NewRecorder(), req)
	if staged == "" || len(h.uploads) != 0 {
		t.Fatal("expected staging followed by cancellation and slot release")
	}
	if _, err := os.Stat(staged); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging file left on cancel: %v", err)
	}
}
