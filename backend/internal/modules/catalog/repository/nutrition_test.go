package repository

import (
	"errors"
	"math/big"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestHundredths(t *testing.T) {
	for _, tc := range []struct {
		name    string
		input   pgtype.Numeric
		want    int32
		invalid bool
	}{
		{name: "whole", input: pgtype.Numeric{Int: big.NewInt(1), Valid: true}, want: 100},
		{name: "tenths", input: pgtype.Numeric{Int: big.NewInt(52), Exp: -1, Valid: true}, want: 520},
		{name: "extra trailing zeros", input: pgtype.Numeric{Int: big.NewInt(320500), Exp: -3, Valid: true}, want: 32050},
		{name: "positive exponent", input: pgtype.Numeric{Int: big.NewInt(1), Exp: 2, Valid: true}, want: 10000},
		{name: "non-exact", input: pgtype.Numeric{Int: big.NewInt(1), Exp: -3, Valid: true}, invalid: true},
		{name: "nil coefficient", input: pgtype.Numeric{Valid: true}, invalid: true},
		{name: "NaN", input: pgtype.Numeric{Valid: true, NaN: true}, invalid: true},
		{name: "infinity", input: pgtype.Numeric{Valid: true, InfinityModifier: pgtype.Infinity}, invalid: true},
		{name: "overflow", input: pgtype.Numeric{Int: new(big.Int).Lsh(big.NewInt(1), 65), Exp: -2, Valid: true}, invalid: true},
		{name: "huge exponent", input: pgtype.Numeric{Int: big.NewInt(1), Exp: 2000000000, Valid: true}, invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := hundredths(tc.input)
			if tc.invalid {
				if got != nil || !errors.Is(err, ErrInvalidNumeric) {
					t.Fatalf("got %v, %v", got, err)
				}
				return
			}
			if err != nil || got == nil || *got != tc.want {
				t.Fatalf("got %v, %v, want %d", got, err, tc.want)
			}
		})
	}
	got, err := hundredths(pgtype.Numeric{})
	if err != nil || got != nil {
		t.Fatalf("NULL: %v, %v", got, err)
	}
}
