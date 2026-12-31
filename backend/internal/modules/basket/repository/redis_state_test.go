package repository_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/repository"
)

const (
	revision = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	productA = "11111111-1111-4111-8111-111111111111"
	productB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	nilID    = "00000000-0000-0000-0000-000000000000"
)

func TestBasketKey(t *testing.T) {
	key, err := repository.BasketKey(uuid.MustParse(revision))
	if err != nil || key != "basket:"+revision {
		t.Fatalf("BasketKey() = %q, %v", key, err)
	}
	if key, err := repository.BasketKey(uuid.Nil); key != "" || !errors.Is(err, domain.ErrInvalidBasket) {
		t.Errorf("BasketKey(nil) = %q, %v", key, err)
	}
	if repository.BasketTTL != 720*time.Hour {
		t.Errorf("BasketTTL = %s, want 720h", repository.BasketTTL)
	}
}

func TestDecodeHash(t *testing.T) {
	for _, fields := range []map[string]string{nil, {}} {
		basket, err := repository.DecodeHash(fields)
		if err != nil || basket.Revision != nil || len(basket.Items) != 0 {
			t.Fatalf("missing hash: got %+v, %v", basket, err)
		}
	}

	fields := map[string]string{productB: "99", "_revision": revision, productA: "1"}
	want := []domain.Item{
		{ProductID: uuid.MustParse(productA), Quantity: 1},
		{ProductID: uuid.MustParse(productB), Quantity: 99},
	}
	basket, err := repository.DecodeHash(fields)
	if err != nil {
		t.Fatal(err)
	}
	if basket.Revision == nil || *basket.Revision != uuid.MustParse(revision) || !slices.Equal(basket.Items, want) {
		t.Fatalf("DecodeHash() = %+v, want revision %s and ordered items %v", basket, revision, want)
	}
}

func TestDecodeCorruptedHash(t *testing.T) {
	oversized := map[string]string{"_revision": revision}
	for i := range 51 {
		oversized[(uuid.UUID{15: byte(i + 1)}).String()] = "1"
	}

	tests := []struct {
		name   string
		fields map[string]string
	}{
		{"missing revision", map[string]string{productA: "1"}},
		{"invalid revision", map[string]string{"_revision": "invalid", productA: "1"}},
		{"nil revision", map[string]string{"_revision": nilID, productA: "1"}},
		{"uppercase revision", map[string]string{"_revision": "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA", productA: "1"}},
		{"revision without products", map[string]string{"_revision": revision}},
		{"invalid product ID", map[string]string{"_revision": revision, "not-a-uuid": "1"}},
		{"nil product ID", map[string]string{"_revision": revision, nilID: "1"}},
		{"uppercase product ID", map[string]string{"_revision": revision, "BBBBBBBB-BBBB-4BBB-8BBB-BBBBBBBBBBBB": "1"}},
		{"compact UUID", map[string]string{"_revision": revision, "11111111111141118111111111111111": "1"}},
		{"unknown reserved field", map[string]string{"_revision": revision, productA: "1", "_other": "1"}},
		{"invalid quantity", map[string]string{"_revision": revision, productA: "two"}},
		{"zero quantity", map[string]string{"_revision": revision, productA: "0"}},
		{"negative quantity", map[string]string{"_revision": revision, productA: "-1"}},
		{"excess quantity", map[string]string{"_revision": revision, productA: "100"}},
		{"leading zero", map[string]string{"_revision": revision, productA: "01"}},
		{"leading plus", map[string]string{"_revision": revision, productA: "+1"}},
		{"leading space", map[string]string{"_revision": revision, productA: " 1"}},
		{"oversized", oversized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := repository.DecodeHash(tt.fields); !errors.Is(err, repository.ErrCorruptedBasket) {
				t.Fatalf("DecodeHash() error = %v, want ErrCorruptedBasket", err)
			}
		})
	}
}

func TestDecodeHashAtFieldLimit(t *testing.T) {
	fields := map[string]string{"_revision": revision}
	for i := range 50 {
		fields[(uuid.UUID{15: byte(i + 1)}).String()] = "99"
	}
	basket, err := repository.DecodeHash(fields)
	if err != nil || len(basket.Items) != 50 || basket.TotalQuantity() != 4950 {
		t.Fatalf("50 products: got %d items, total %d, error %v", len(basket.Items), basket.TotalQuantity(), err)
	}
}
