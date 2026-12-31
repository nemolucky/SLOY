package repository

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/domain"
	"github.com/redis/go-redis/v9"
)

var (
	ErrInvalidArguments = errors.New("invalid basket repository arguments")
	ErrRevisionConflict = errors.New("basket revision conflict")
	ErrProductLimit     = errors.New("basket product limit exceeded")
	ErrQuantityLimit    = errors.New("basket quantity limit exceeded")
	ErrItemNotFound     = errors.New("basket item not found")
	ErrRedisUnavailable = errors.New("basket Redis unavailable")
	ErrMutationUnknown  = errors.New("basket mutation outcome unknown")
)

//go:embed scripts/basket.lua
var basketLua string

var basketScript = redis.NewScript(basketLua)

type Redis struct {
	read    *redis.Client
	write   *redis.Client
	timeout time.Duration
}

func NewRedis(read, write *redis.Client, timeout time.Duration) (*Redis, error) {
	// go-redis normalizes MaxRetries: -1 to zero retries.
	if read == nil || write == nil || read == write || timeout <= 0 ||
		write.Options().MaxRetries != 0 || !write.Options().ContextTimeoutEnabled ||
		!read.Options().ContextTimeoutEnabled {
		return nil, ErrInvalidArguments
	}
	return &Redis{read: read, write: write, timeout: timeout}, nil
}

type Mutation struct {
	Basket  domain.Basket
	Changed bool
}

type CleanupResult uint8

const (
	Cleared CleanupResult = iota + 1
	AlreadyEmpty
	RevisionMismatch
)

func (r *Redis) Get(ctx context.Context, accountID uuid.UUID) (domain.Basket, error) {
	result, err := r.run(ctx, "get", accountID, nil, uuid.Nil, uuid.Nil, 0)
	return result.Basket, err
}

func (r *Redis) Add(ctx context.Context, accountID uuid.UUID, expected *uuid.UUID, candidate, productID uuid.UUID, quantity int) (Mutation, error) {
	return r.run(ctx, "add", accountID, expected, candidate, productID, quantity)
}

func (r *Redis) SetQuantity(ctx context.Context, accountID uuid.UUID, expected *uuid.UUID, candidate, productID uuid.UUID, quantity int) (Mutation, error) {
	return r.run(ctx, "set", accountID, expected, candidate, productID, quantity)
}

func (r *Redis) Remove(ctx context.Context, accountID uuid.UUID, expected *uuid.UUID, candidate, productID uuid.UUID) (Mutation, error) {
	return r.run(ctx, "remove", accountID, expected, candidate, productID, 0)
}

func (r *Redis) Clear(ctx context.Context, accountID uuid.UUID, expected *uuid.UUID) (Mutation, error) {
	return r.run(ctx, "clear", accountID, expected, uuid.Nil, uuid.Nil, 0)
}

func (r *Redis) ClearIfRevision(ctx context.Context, accountID, revision uuid.UUID) (CleanupResult, error) {
	result, err := r.run(ctx, "cleanup", accountID, &revision, uuid.Nil, uuid.Nil, 0)
	switch {
	case errors.Is(err, ErrRevisionConflict):
		return RevisionMismatch, nil
	case err != nil:
		return 0, err
	case result.Changed:
		return Cleared, nil
	default:
		return AlreadyEmpty, nil
	}
}

// Delete is reserved for account anonymization. It also removes corrupted state.
func (r *Redis) Delete(ctx context.Context, accountID uuid.UUID) error {
	key, err := BasketKey(accountID)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidArguments, err)
	}
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := r.write.Del(ctx, key).Err(); err != nil {
		return executionError("delete", err, true)
	}
	return nil
}

func (r *Redis) run(ctx context.Context, op string, accountID uuid.UUID, expected *uuid.UUID, candidate, productID uuid.UUID, quantity int) (Mutation, error) {
	key, err := BasketKey(accountID)
	if err != nil {
		return Mutation{}, fmt.Errorf("%w: %w", ErrInvalidArguments, err)
	}

	var expectedValue string
	if expected != nil {
		if *expected == uuid.Nil || *expected == candidate {
			return Mutation{}, fmt.Errorf("%w: invalid expected or candidate revision", ErrInvalidArguments)
		}
		expectedValue = expected.String()
	}
	if op == "add" || op == "set" || op == "remove" {
		if candidate == uuid.Nil {
			return Mutation{}, fmt.Errorf("%w: candidate revision required", ErrInvalidArguments)
		}
		if productID == uuid.Nil {
			return Mutation{}, fmt.Errorf("%w: %w", ErrInvalidArguments, domain.ErrInvalidProductID)
		}
	}
	if (op == "add" || op == "set") && (quantity < domain.MinQuantity || quantity > domain.MaxQuantity) {
		return Mutation{}, fmt.Errorf("%w: %w", ErrInvalidArguments, domain.ErrInvalidQuantity)
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return Mutation{}, err
	}
	keys := []string{key}
	args := []any{op, revisionField, maxHashFields, domain.MinQuantity, domain.MaxQuantity, BasketTTL.Milliseconds(),
		expectedValue, candidate.String(), productID.String(), quantity}
	var cmd *redis.Cmd
	if op == "get" {
		cmd = basketScript.RunRO(ctx, r.read, keys, args...)
	} else {
		cmd = basketScript.Run(ctx, r.write, keys, args...)
	}
	value, err := cmd.Result()
	if err != nil {
		return Mutation{}, executionError(op, err, op != "get")
	}
	return decodeResult(op, value)
}

func executionError(op string, err error, mutation bool) error {
	category := ErrRedisUnavailable
	var network *net.OpError
	failedToDial := errors.As(err, &network) && network.Op == "dial"
	if mutation && !failedToDial {
		category = ErrMutationUnknown
	}
	return fmt.Errorf("basket %s: %w: %w", op, category, err)
}

func decodeResult(op string, value any) (Mutation, error) {
	result, ok := value.([]any)
	if !ok || len(result) == 0 {
		return Mutation{}, executionError(op, errors.New("invalid Lua result"), op != "get")
	}
	switch result[0] {
	case "empty":
		return Mutation{}, nil
	case "invalid":
		return Mutation{}, ErrInvalidArguments
	case "corrupt":
		return Mutation{}, ErrCorruptedBasket
	case "conflict":
		return Mutation{}, ErrRevisionConflict
	case "quantity_limit":
		return Mutation{}, ErrQuantityLimit
	case "product_limit":
		return Mutation{}, ErrProductLimit
	case "missing":
		return Mutation{}, ErrItemNotFound
	case "denied":
		return Mutation{}, ErrRedisUnavailable
	case "ok", "changed":
		if len(result) == 2 {
			if basket, err := decodeSnapshot(result[1]); err == nil {
				return Mutation{Basket: basket, Changed: result[0] == "changed"}, nil
			} else {
				return Mutation{}, executionError(op, err, op != "get")
			}
		}
	}
	return Mutation{}, executionError(op, errors.New("invalid Lua result"), op != "get")
}

func decodeSnapshot(value any) (domain.Basket, error) {
	fields, ok := value.([]any)
	if !ok || len(fields)%2 != 0 || len(fields)/2 > maxHashFields {
		return domain.Basket{}, errors.New("invalid Lua snapshot")
	}
	hash := make(map[string]string, len(fields)/2)
	for i := 0; i < len(fields); i += 2 {
		name, nameOK := fields[i].(string)
		value, valueOK := fields[i+1].(string)
		if _, duplicate := hash[name]; !nameOK || !valueOK || duplicate {
			return domain.Basket{}, errors.New("invalid Lua snapshot field")
		}
		hash[name] = value
	}
	return DecodeHash(hash)
}
