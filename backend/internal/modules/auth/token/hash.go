package token

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

func HashRefreshToken(raw domain.Secret) domain.Secret {
	digest := sha256.Sum256([]byte(raw))
	return domain.Secret(hex.EncodeToString(digest[:]))
}
