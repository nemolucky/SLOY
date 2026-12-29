package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func testImagesUseCase(t *testing.T, e *e2eAPI) {
	client := e.client(t, true)
	id, code := e.challenge(t, client, "/auth/register", "images-usecase@example.test", "")
	account := e.verify(t, client, id, code).account
	pixels := image.NewRGBA(image.Rect(0, 0, 2, 1))
	pixels.Set(0, 0, color.White)
	pixels.Set(1, 0, color.White)
	var input bytes.Buffer
	mustE2E(t, png.Encode(&input, pixels))
	err := postgres.NewTxManager(e.pool).WithTx(e.ctx, func(ctx context.Context) error {
		_, err := e.images.Upload(ctx, account.ID, domain.VisibilityPublic, bytes.NewReader(input.Bytes()))
		return err
	})
	if !errors.Is(err, postgres.ErrNestedTransaction) {
		t.Fatalf("upload inside transaction: %v", err)
	}

	created, err := e.images.Upload(e.ctx, account.ID, domain.VisibilityPublic, &input)
	mustE2E(t, err)
	if created.Status != domain.StatusReady || created.UploadedBy != account.ID || created.ContentType == nil || *created.ContentType != "image/jpeg" {
		t.Fatalf("unexpected upload: %+v", created)
	}
	metadata, stream, err := e.images.OpenPublic(e.ctx, created.ID)
	mustE2E(t, err)
	defer func() { _ = stream.Close() }()
	decoded, err := jpeg.Decode(stream)
	mustE2E(t, err)
	if metadata.ID != created.ID || decoded.Bounds() != pixels.Bounds() {
		t.Fatal("stored image differs from upload")
	}
	if _, err := e.images.Delete(e.ctx, created.ID); !errors.Is(err, domain.ErrInvalidImageTransition) {
		t.Fatalf("ready image deletion: %v", err)
	}
}
