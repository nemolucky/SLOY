package redis

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/redis/go-redis/v9"
)

const sessionPrefix = "auth:session:"

type RedisSessions struct {
	client                                                 *redis.Client
	maxSessions, revokeBatchSize                           int
	create, rotate, revoke, revokeAll, revokeAuthenticated *redis.Script
}

var _ usecase.SessionsRepository = (*RedisSessions)(nil)

func NewRedisSessions(client *redis.Client, maxSessions, revokeBatchSize int) *RedisSessions {
	return &RedisSessions{
		client:              client,
		maxSessions:         maxSessions,
		revokeBatchSize:     revokeBatchSize,
		create:              redis.NewScript(sessionIndexLua + "\n" + createSessionLua),
		rotate:              redis.NewScript(sessionIndexLua + "\n" + rotateSessionLua),
		revoke:              redis.NewScript(sessionIndexLua + "\n" + revokeSessionLua),
		revokeAll:           redis.NewScript(sessionIndexLua + "\n" + revokeAllSessionsLua),
		revokeAuthenticated: redis.NewScript(sessionIndexLua + "\n" + revokeAuthenticatedSessionLua),
	}
}

func sessionKey(id uuid.UUID) string      { return sessionPrefix + id.String() }
func sessionIndexKey(id uuid.UUID) string { return "auth:account_sessions:" + id.String() }

func (r *RedisSessions) Create(ctx context.Context, s domain.Session) error {
	if !validSession(s) || r.maxSessions < 1 || r.maxSessions > 100 || !r.validBatchSize() {
		return fmt.Errorf("auth: invalid session parameters")
	}
	return r.run(ctx, "create", r.create, []string{sessionKey(s.ID), sessionIndexKey(s.AccountID)},
		s.AccountID.String(), string(s.RefreshTokenHash), string(s.CSRFToken), s.CreatedAt.UnixMilli(),
		s.LastRefreshedAt.UnixMilli(), s.ID.String(), s.ExpiresAt.UnixMilli(), strconv.FormatInt(s.AuthVersion, 10), sessionPrefix, r.maxSessions, r.revokeBatchSize)
}

func (r *RedisSessions) GetByID(ctx context.Context, id uuid.UUID) (*domain.Session, error) {
	fields, err := r.client.HGetAll(ctx, sessionKey(id)).Result()
	if err != nil {
		return nil, fmt.Errorf("%w: read session: %w", usecase.ErrDependencyUnavailable, err)
	}
	if len(fields) == 0 {
		return nil, domain.ErrSessionNotFound
	}
	version, err := strconv.ParseInt(fields["auth_version"], 10, 64)
	if err != nil || version <= 0 {
		return nil, domain.ErrSessionNotFound
	}
	accountID, err1 := uuid.Parse(fields["account_id"])
	created, err2 := parseSessionTime(fields["created_at"])
	refreshed, err3 := parseSessionTime(fields["last_refreshed_at"])
	expiry, err4 := parseSessionTime(fields["expires_at"])
	s := domain.Session{AuthVersion: version, ID: id, AccountID: accountID, RefreshTokenHash: domain.Secret(fields["refresh_token_hash"]),
		CSRFToken: domain.Secret(fields["csrf_token"]), CreatedAt: created, LastRefreshedAt: refreshed, ExpiresAt: expiry}
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || !validSession(s) {
		return nil, fmt.Errorf("auth: invalid stored session")
	}
	if s.IsExpired(time.Now()) {
		return nil, domain.ErrSessionExpired
	}
	return &s, nil
}

func (r *RedisSessions) Rotate(ctx context.Context, change usecase.SessionRotation) error {
	if change.AuthVersion <= 0 || change.SessionID == uuid.Nil || change.AccountID == uuid.Nil || !validRefreshHash(change.CurrentHash) ||
		!validRefreshHash(change.NewHash) || change.CurrentHash == change.NewHash || !validSessionTime(change.RefreshedAt) ||
		!validSessionTime(change.ExpiresAt) || change.ExpiresAt.UnixMilli() <= change.RefreshedAt.UnixMilli() {
		return fmt.Errorf("auth: invalid session rotation parameters")
	}
	if change.CSRFToken == "" {
		return domain.ErrInvalidCSRFToken
	}
	return r.run(ctx, "rotate", r.rotate, []string{sessionKey(change.SessionID), sessionIndexKey(change.AccountID)},
		change.AccountID.String(), change.SessionID.String(), string(change.CurrentHash), string(change.NewHash),
		string(change.CSRFToken), change.RefreshedAt.UnixMilli(), change.ExpiresAt.UnixMilli(), strconv.FormatInt(change.AuthVersion, 10))
}

func (r *RedisSessions) Revoke(ctx context.Context, sessionID, accountID uuid.UUID) error {
	if sessionID == uuid.Nil || accountID == uuid.Nil {
		return fmt.Errorf("auth: invalid session revocation parameters")
	}
	return r.run(ctx, "revoke", r.revoke, []string{sessionKey(sessionID), sessionIndexKey(accountID)}, accountID.String(), sessionID.String())
}

func (r *RedisSessions) RevokeAuthenticated(ctx context.Context, sessionID, accountID uuid.UUID, refreshHash, csrfToken domain.Secret) error {
	if sessionID == uuid.Nil || accountID == uuid.Nil || !validRefreshHash(refreshHash) {
		return domain.ErrInvalidToken
	}
	if csrfToken == "" {
		return domain.ErrInvalidCSRFToken
	}
	return r.run(ctx, "revoke authenticated", r.revokeAuthenticated, []string{sessionKey(sessionID), sessionIndexKey(accountID)},
		accountID.String(), sessionID.String(), string(refreshHash), string(csrfToken))
}

func (r *RedisSessions) RevokeAll(ctx context.Context, accountID uuid.UUID, throughVersion int64) error {
	if accountID == uuid.Nil || throughVersion <= 0 || !r.validBatchSize() {
		return fmt.Errorf("auth: invalid session batch parameters")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return r.run(ctx, "revoke batch", r.revokeAll, []string{sessionIndexKey(accountID)}, accountID.String(), sessionPrefix, strconv.FormatInt(throughVersion, 10), r.revokeBatchSize)
}

func (r *RedisSessions) validBatchSize() bool {
	return r.revokeBatchSize >= 1 && r.revokeBatchSize <= 500
}

func (r *RedisSessions) run(ctx context.Context, op string, script *redis.Script, keys []string, args ...any) error {
	result, err := script.Run(ctx, r.client, keys, args...).Text()
	if err != nil {
		return fmt.Errorf("%w: %s session: %w", usecase.ErrDependencyUnavailable, op, err)
	}
	switch result {
	case "ok":
		return nil
	case "missing":
		return domain.ErrSessionNotFound
	case "expired":
		return domain.ErrSessionExpired
	case "exists":
		return domain.ErrSessionAlreadyExists
	case "account":
		return domain.ErrSessionAccountMismatch
	case "csrf":
		return domain.ErrInvalidCSRFToken
	case "refresh_mismatch":
		return domain.ErrRefreshTokenMismatch
	case "reused":
		return domain.ErrRefreshTokenReused
	case "capacity":
		return fmt.Errorf("%w: session index exceeds admission scan limit", usecase.ErrDependencyUnavailable)
	case "corrupt":
		return fmt.Errorf("auth: invalid stored session")
	case "deadline":
		return fmt.Errorf("auth: invalid session rotation time or deadline")
	default:
		return fmt.Errorf("auth: unexpected session script response")
	}
}

func validRefreshHash(hash domain.Secret) bool {
	if len(hash) != 64 {
		return false
	}
	for _, c := range hash {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func validSession(s domain.Session) bool {
	return s.AuthVersion > 0 && s.ID != uuid.Nil && s.AccountID != uuid.Nil && validRefreshHash(s.RefreshTokenHash) && s.CSRFToken != "" &&
		validSessionTime(s.CreatedAt) && validSessionTime(s.LastRefreshedAt) && validSessionTime(s.ExpiresAt) &&
		s.LastRefreshedAt.UnixMilli() >= s.CreatedAt.UnixMilli() && s.ExpiresAt.UnixMilli() > s.LastRefreshedAt.UnixMilli()
}

func validSessionTime(value time.Time) bool {
	// Redis Sorted Set scores and Lua numbers must represent the timestamp exactly.
	ms := value.UnixMilli()
	return ms > 0 && ms <= 1<<53-1
}

func parseSessionTime(raw string) (time.Time, error) {
	ms, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(ms).UTC(), nil
}
