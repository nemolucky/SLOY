package redis

import (
	"context"
	"fmt"
	"net/netip"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/redis/go-redis/v9"
)

type RedisOTP struct {
	emailKey []byte
	limits   usecase.VerificationRateLimits
	client   *redis.Client
	create   *redis.Script
	verify   *redis.Script
}

var _ usecase.OTPRepository = (*RedisOTP)(nil)

func NewRedisOTP(client *redis.Client, emailKey []byte, limits usecase.VerificationRateLimits) (*RedisOTP, error) {
	ipLimited := limits.IPMax != 0 || limits.IPWindow != 0
	if len(emailKey) < 32 || limits.GlobalMax <= 0 || limits.GlobalWindow < time.Millisecond ||
		limits.EmailMax <= 0 || limits.EmailWindow < time.Millisecond ||
		(ipLimited && (limits.IPMax <= 0 || limits.IPWindow < time.Millisecond)) {
		return nil, fmt.Errorf("auth: invalid OTP verification budget configuration")
	}
	return &RedisOTP{client: client, emailKey: append([]byte(nil), emailKey...), limits: limits,
		create: redis.NewScript(createOTPScript), verify: redis.NewScript(otpBudgetScript + "\n" + verifyOTPScript)}, nil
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
		(c.Purpose != domain.OTPPurposeRegister && (c.AccountID == nil || *c.AccountID == uuid.Nil || c.AuthVersion <= 0)) ||
		(c.Purpose == domain.OTPPurposeRegister && (c.AccountID != nil || c.SessionID != nil || c.AuthVersion != 0)) {
		return domain.ErrOTPBindingMismatch
	}
	if c.ID == uuid.Nil || c.Email == "" || c.CodeHash == "" || c.Attempts < 0 ||
		ttl.Milliseconds() < 1 || !c.ExpiresAt.After(c.CreatedAt) {
		return fmt.Errorf("auth: invalid OTP challenge parameters")
	}
	result, err := r.create.Run(ctx, r.client, []string{otpKey(c.ID)}, c.Email,
		string(c.Purpose), optionalID(c.AccountID), optionalID(c.SessionID), string(c.CodeHash),
		c.Attempts, c.CreatedAt.UnixMilli(), c.ExpiresAt.UnixMilli(), ttl.Milliseconds(), strconv.FormatInt(c.AuthVersion, 10), otpEmailHash(r.emailKey, c.Email)).Int()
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

func (r *RedisOTP) GetByID(ctx context.Context, id uuid.UUID) (*domain.OTPChallenge, error) {
	fields, err := r.client.HMGet(ctx, otpKey(id), "email", "purpose", "account_id", "session_id", "code_hash", "attempts", "created_at", "expires_at", "auth_version").Result()
	if err != nil {
		return nil, fmt.Errorf("auth: get OTP challenge: %w", err)
	}
	if fields[0] == nil {
		return nil, domain.ErrOTPChallengeNotFound
	}
	if fields[8] == nil && fields[1] == string(domain.OTPPurposeRegister) {
		fields[8] = "0"
	}
	return parseOTP(id, fields)
}

func (r *RedisOTP) VerifyAndConsume(ctx context.Context, id uuid.UUID, hash domain.Secret, maxAttempts int, binding *usecase.OTPDeletionBinding, ip netip.Addr) (*domain.OTPChallenge, error) {
	if id == uuid.Nil || maxAttempts <= 0 || hash == "" || !ip.IsValid() || ip.Zone() != "" {
		return nil, fmt.Errorf("auth: invalid OTP verification parameters")
	}
	mode, accountID, sessionID, version := "public", "", "", ""
	if binding != nil {
		if binding.AccountID == uuid.Nil || binding.SessionID == uuid.Nil || binding.AuthVersion <= 0 {
			return nil, domain.ErrOTPBindingMismatch
		}
		mode, accountID, sessionID, version = "delete", binding.AccountID.String(), binding.SessionID.String(), strconv.FormatInt(binding.AuthVersion, 10)
	}
	keys := []string{otpKey(id), "auth:verify:global"}
	if r.limits.IPMax > 0 {
		keys = append(keys, "auth:verify:ip:"+ip.Unmap().String())
	}
	result, err := r.verify.Run(ctx, r.client, keys, string(hash), maxAttempts, mode, accountID, sessionID, version,
		r.limits.GlobalMax, r.limits.GlobalWindow.Milliseconds(), r.limits.IPMax, r.limits.IPWindow.Milliseconds(),
		r.limits.EmailMax, r.limits.EmailWindow.Milliseconds()).Slice()
	if err != nil {
		return nil, fmt.Errorf("%w: verify OTP challenge: %w", usecase.ErrDependencyUnavailable, err)
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("auth: empty OTP verification result")
	}
	switch result[0] {
	case "ok":
		return parseOTP(id, result[1:])
	case "limited":
		if len(result) == 2 {
			if wait, ok := result[1].(int64); ok && wait > 0 {
				return nil, &usecase.RateLimitError{Verification: true, RetryAfter: time.Duration(wait) * time.Millisecond}
			}
		}
		return nil, fmt.Errorf("%w: invalid verification retry delay", usecase.ErrDependencyUnavailable)
	case "missing":
		return nil, domain.ErrOTPChallengeNotFound
	case "expired":
		return nil, domain.ErrOTPExpired
	case "purpose":
		return nil, domain.ErrOTPPurposeMismatch
	case "binding":
		return nil, domain.ErrOTPBindingMismatch
	case "attempts":
		return nil, domain.ErrOTPAttemptsExceeded
	case "invalid":
		return nil, domain.ErrInvalidOTP
	default:
		return nil, fmt.Errorf("auth: unexpected OTP verification result")
	}
}

func (r *RedisOTP) Delete(ctx context.Context, id uuid.UUID) error {
	if err := r.client.Del(ctx, otpKey(id)).Err(); err != nil {
		return fmt.Errorf("auth: delete OTP challenge: %w", err)
	}
	return nil
}

func parseOTP(id uuid.UUID, fields []any) (*domain.OTPChallenge, error) {
	invalid := func() (*domain.OTPChallenge, error) {
		return nil, fmt.Errorf("auth: invalid stored OTP challenge")
	}
	var values [9]string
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
	version, err := strconv.ParseInt(values[8], 10, 64)
	if err != nil || (values[1] != string(domain.OTPPurposeRegister) && version <= 0) {
		return nil, domain.ErrOTPBindingMismatch
	}
	challenge := domain.OTPChallenge{AuthVersion: version, ID: id, Email: values[0], Purpose: domain.OTPPurpose(values[1]),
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
	return &challenge, nil
}
