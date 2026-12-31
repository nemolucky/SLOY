package usecase

import (
	"math"
	"testing"
)

func TestPriceArithmetic(t *testing.T) {
	const limit = 9007199254740991
	for _, tt := range []struct {
		name     string
		price    int64
		quantity int
		want     int64
		ok       bool
	}{
		{"normal", 125, 2, 250, true},
		{"exact limit", limit, 1, limit, true},
		{"one above limit", (limit + 1) / 2, 2, 0, false},
		{"int64 multiplication overflow", math.MaxInt64, 2, 0, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got, ok := lineTotal(tt.price, tt.quantity); got != tt.want || ok != tt.ok {
				t.Fatalf("lineTotal = %d, %v, want %d, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
	if got, ok := addAmount(125, 250); !ok || got != 375 {
		t.Fatalf("subtotal = %d, %v, want 375", got, ok)
	}
	if got, ok := addAmount(limit-1, 1); !ok || got != limit {
		t.Fatalf("subtotal = %d, %v, want exact limit", got, ok)
	}
	if _, ok := addAmount(limit, 1); ok {
		t.Fatal("subtotal above safe integer limit accepted")
	}
	if _, ok := addAmount(math.MaxInt64, 1); ok {
		t.Fatal("int64 accumulation overflow accepted")
	}
}
