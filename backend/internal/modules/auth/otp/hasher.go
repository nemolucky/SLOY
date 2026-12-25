package otp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

type Hasher struct {
	key []byte
}

func NewHasher(secret string) (*Hasher, error) {
	key, err := base64.StdEncoding.Strict().DecodeString(secret)
	if err != nil || len(key) < 32 {
		return nil, fmt.Errorf("otp: expected a Base64 key of at least 32 bytes")
	}
	return &Hasher{key: key}, nil
}

func (h *Hasher) Hash(challengeID uuid.UUID, code string) domain.Secret {
	mac := hmac.New(sha256.New, h.key)
	_, _ = mac.Write([]byte("auth:otp-code\x00"))
	_, _ = mac.Write(challengeID[:])
	_, _ = mac.Write([]byte(code))
	return domain.Secret(hex.EncodeToString(mac.Sum(nil)))
}
