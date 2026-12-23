package repository

import (
	"context"
	_ "embed"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/redis/go-redis/v9"
)

//go:embed lua/create_otp.lua
var createOTPScript string

//go:embed lua/verify_otp.lua
var verifyOTPScript string

type RedisOTP struct {
	client *redis.Client
	create *redis.Script
	verify *redis.Script
}

var _ usecase.OTPRepository = (*RedisOTP)(nil)

func NewRedisOTP(client *redis.Client) *RedisOTP {
	return &RedisOTP{client: client, create: redis.NewScript(createOTPScript), verify: redis.NewScript(verifyOTPScript)}
}

func otpKey(id uuid.UUID) string { return "auth:otp:" + id.String() }

func optionalID(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

func (r *RedisOTP) Create(ctx context.Context, c domain.OTPChallenge, ttl time.Duration) error {
	if !c.Purpose.IsValid() {
		return domain.ErrOTPPurposeMismatch
	}
	if (c.Purpose == domain.OTPPurposeDelete && (c.SessionID == nil || *c.SessionID == uuid.Nil)) ||
		((c.Purpose == domain.OTPPurposeDelete || c.Purpose == domain.OTPPurposeRestore) && (c.AccountID == nil || *c.AccountID == uuid.Nil)) {
		return domain.ErrOTPBindingMismatch
	}
	if c.ID == uuid.Nil || c.Email == "" || c.CodeHash == "" || c.Attempts < 0 ||
		ttl.Milliseconds() < 1 || !c.ExpiresAt.After(c.CreatedAt) {
		return fmt.Errorf("auth: invalid OTP challenge parameters")
	}
	result, err := r.create.Run(ctx, r.client, []string{otpKey(c.ID)}, c.Email,
		string(c.Purpose), optionalID(c.AccountID), optionalID(c.SessionID), string(c.CodeHash),
		c.Attempts, c.CreatedAt.UnixMilli(), c.ExpiresAt.UnixMilli(), ttl.Milliseconds()).Int()
	if err != nil {
		return fmt.Errorf("auth: create OTP challenge: %w", err)
	}
	switch result {
	case 1:
		return nil
	case 0:
		return domain.ErrOTPChallengeAlreadyExists
	case -1:
		return domain.ErrOTPExpired
	default:
		return fmt.Errorf("auth: unexpected OTP creation result")
	}
}

func (r *RedisOTP) GetByID(ctx context.Context, id uuid.UUID) (domain.OTPChallenge, error) {
	fields, err := r.client.HMGet(ctx, otpKey(id), "email", "purpose", "account_id", "session_id", "code_hash", "attempts", "created_at", "expires_at").Result()
	if err != nil {
		return domain.OTPChallenge{}, fmt.Errorf("auth: get OTP challenge: %w", err)
	}
	if fields[0] == nil {
		return domain.OTPChallenge{}, domain.ErrOTPChallengeNotFound
	}
	return parseOTP(id, fields)
}

func (r *RedisOTP) VerifyAndConsume(ctx context.Context, id uuid.UUID, hash domain.Secret, maxAttempts int, binding *usecase.OTPDeletionBinding) (domain.OTPChallenge, error) {
	if maxAttempts <= 0 || hash == "" {
		return domain.OTPChallenge{}, fmt.Errorf("auth: invalid OTP verification parameters")
	}
	mode, accountID, sessionID := "public", "", ""
	if binding != nil {
		if binding.AccountID == uuid.Nil || binding.SessionID == uuid.Nil {
			return domain.OTPChallenge{}, domain.ErrOTPBindingMismatch
		}
		mode, accountID, sessionID = "delete", binding.AccountID.String(), binding.SessionID.String()
	}
	result, err := r.verify.Run(ctx, r.client, []string{otpKey(id)}, string(hash), maxAttempts, mode, accountID, sessionID).Slice()
	if err != nil {
		return domain.OTPChallenge{}, fmt.Errorf("auth: verify OTP challenge: %w", err)
	}
	if len(result) == 0 {
		return domain.OTPChallenge{}, fmt.Errorf("auth: empty OTP verification result")
	}
	switch result[0] {
	case "ok":
		return parseOTP(id, result[1:])
	case "missing":
		return domain.OTPChallenge{}, domain.ErrOTPChallengeNotFound
	case "expired":
		return domain.OTPChallenge{}, domain.ErrOTPExpired
	case "purpose":
		return domain.OTPChallenge{}, domain.ErrOTPPurposeMismatch
	case "binding":
		return domain.OTPChallenge{}, domain.ErrOTPBindingMismatch
	case "attempts":
		return domain.OTPChallenge{}, domain.ErrOTPAttemptsExceeded
	case "invalid":
		return domain.OTPChallenge{}, domain.ErrInvalidOTP
	default:
		return domain.OTPChallenge{}, fmt.Errorf("auth: unexpected OTP verification result")
	}
}

func (r *RedisOTP) Delete(ctx context.Context, id uuid.UUID) error {
	if err := r.client.Del(ctx, otpKey(id)).Err(); err != nil {
		return fmt.Errorf("auth: delete OTP challenge: %w", err)
	}
	return nil
}

func parseOTP(id uuid.UUID, fields []any) (domain.OTPChallenge, error) {
	invalid := func() (domain.OTPChallenge, error) {
		return domain.OTPChallenge{}, fmt.Errorf("auth: invalid stored OTP challenge")
	}
	var values [8]string
	if len(fields) != len(values) {
		return invalid()
	}
	for i, field := range fields {
		value, ok := field.(string)
		if !ok {
			return invalid()
		}
		values[i] = value
	}
	attempts, err1 := strconv.Atoi(values[5])
	created, err2 := strconv.ParseInt(values[6], 10, 64)
	expires, err3 := strconv.ParseInt(values[7], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return invalid()
	}
	challenge := domain.OTPChallenge{ID: id, Email: values[0], Purpose: domain.OTPPurpose(values[1]),
		CodeHash: domain.Secret(values[4]), Attempts: attempts,
		CreatedAt: time.UnixMilli(created).UTC(), ExpiresAt: time.UnixMilli(expires).UTC()}
	for i, dest := range []**uuid.UUID{&challenge.AccountID, &challenge.SessionID} {
		if values[i+2] != "" {
			parsed, err := uuid.Parse(values[i+2])
			if err != nil {
				return invalid()
			}
			*dest = &parsed
		}
	}
	return challenge, nil
}
