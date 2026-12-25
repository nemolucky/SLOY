package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/utils"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

type MeReader interface {
	Me(context.Context, uuid.UUID) (*domain.Account, error)
}

func Me(reader MeReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal, ok := utils.PrincipalFromContext(r.Context())
		if !ok {
			httpresponse.Error(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
			return
		}
		account, err := reader.Me(r.Context(), principal.AccountID)
		switch {
		case errors.Is(err, domain.ErrAccountNotFound), errors.Is(err, domain.ErrAccountDeleted), errors.Is(err, domain.ErrAccountAnonymized):
			httpresponse.Error(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		case errors.Is(err, domain.ErrAccountBlocked):
			httpresponse.Error(w, http.StatusForbidden, "account_forbidden", "Access forbidden")
		case errors.Is(err, usecase.ErrRepositoryUnavailable):
			httpresponse.Error(w, http.StatusServiceUnavailable, "service_unavailable", "Service temporarily unavailable")
		case err != nil || account == nil || account.Email == nil:
			httpresponse.Error(w, http.StatusInternalServerError, "internal_error", "Internal server error")
		default:
			httpresponse.JSON(w, http.StatusOK, AccountResponse{
				ID: account.ID, Email: *account.Email, Role: account.Role, Status: account.Status,
				CreatedAt: account.CreatedAt.UTC(), UpdatedAt: account.UpdatedAt.UTC(),
			})
		}
	}
}
