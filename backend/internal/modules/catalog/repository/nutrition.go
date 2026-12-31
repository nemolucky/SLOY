package repository

import (
	"context"
	"errors"
	"math/big"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

func (r *Postgres) GetNutrition(ctx context.Context, id uuid.UUID) (*domain.Nutrition, error) {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	var values [4]pgtype.Numeric
	err = db.QueryRow(ctx, `SELECT calories,protein,fat,carbohydrates FROM catalog.nutrition_facts WHERE product_id=$1`, id).
		Scan(&values[0], &values[1], &values[2], &values[3])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, queryError("get nutrition", err)
	}
	nutrition, err := decodeNutrition(values)
	if err == nil && nutrition == nil {
		return nil, ErrInvalidNumeric
	}
	return nutrition, err
}

func (r *Postgres) UpsertNutrition(ctx context.Context, id uuid.UUID, n domain.Nutrition) error {
	if n.Empty() {
		return domain.ErrInvalidNutrition
	}
	if err := n.Validate(); err != nil {
		return err
	}
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `
	INSERT INTO catalog.nutrition_facts(product_id,calories,protein,fat,carbohydrates)
	VALUES ($1,$2,$3,$4,$5)
	ON CONFLICT (product_id) DO UPDATE SET calories=excluded.calories,protein=excluded.protein,
		fat=excluded.fat,carbohydrates=excluded.carbohydrates,updated_at=clock_timestamp()
	`, id, numeric(n.Calories), numeric(n.Protein), numeric(n.Fat), numeric(n.Carbohydrates))
	return queryError("upsert nutrition", err)
}

func (r *Postgres) DeleteNutrition(ctx context.Context, id uuid.UUID) error {
	db, err := postgres.Executor(ctx, r.pool)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, "DELETE FROM catalog.nutrition_facts WHERE product_id=$1", id)
	return queryError("delete nutrition", err)
}

func numeric(value *int32) pgtype.Numeric {
	if value == nil {
		return pgtype.Numeric{}
	}
	return pgtype.Numeric{Int: big.NewInt(int64(*value)), Exp: -2, Valid: true}
}

func decodeNutrition(values [4]pgtype.Numeric) (*domain.Nutrition, error) {
	n, err := decodeStoredNutrition(values)
	if err != nil || n == nil {
		return n, err
	}
	if err := n.Validate(); err != nil {
		return nil, errors.Join(ErrInvalidNumeric, err)
	}
	return n, nil
}

func decodeStoredNutrition(values [4]pgtype.Numeric) (*domain.Nutrition, error) {
	var n domain.Nutrition
	for i, dst := range []**int32{&n.Calories, &n.Protein, &n.Fat, &n.Carbohydrates} {
		value, err := hundredths(values[i])
		if err != nil {
			return nil, err
		}
		*dst = value
	}
	if n.Empty() {
		return nil, nil
	}
	return &n, nil
}

func hundredths(n pgtype.Numeric) (*int32, error) {
	if !n.Valid {
		return nil, nil
	}
	if n.Int == nil || n.NaN || n.InfinityModifier != pgtype.Finite || n.Int.Sign() < 0 {
		return nil, ErrInvalidNumeric
	}
	if n.Int.Sign() == 0 {
		var zero int32
		return &zero, nil
	}
	// Shift the coefficient by Exp+2 without accepting precision loss or a
	// large exponent that would allocate a huge power of ten.
	shift := int64(n.Exp) + 2
	if shift > 6 || shift < -int64(n.Int.BitLen()) {
		return nil, ErrInvalidNumeric
	}
	coefficient := new(big.Int).Set(n.Int)
	if shift < 0 {
		power := new(big.Int).Exp(big.NewInt(10), big.NewInt(-shift), nil)
		var remainder big.Int
		coefficient.QuoRem(coefficient, power, &remainder)
		if remainder.Sign() != 0 {
			return nil, ErrInvalidNumeric
		}
	} else if shift > 0 {
		coefficient.Mul(coefficient, new(big.Int).Exp(big.NewInt(10), big.NewInt(shift), nil))
	}
	if !coefficient.IsInt64() || coefficient.Int64() > 9_999_999 {
		return nil, ErrInvalidNumeric
	}
	v := int32(coefficient.Int64())
	return &v, nil
}
