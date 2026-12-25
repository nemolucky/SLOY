package httpapi

import (
	"errors"
	"net/http"

	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpdto"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	principal, ok := middleware.PrincipalFromContext(r.Context())
	if !ok {
		httpresponse.Error(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return
	}
	account, err := h.usecase.Me(r.Context(), principal.AccountID)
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
		httpresponse.JSON(w, http.StatusOK, httpdto.Account(account))
	}
}
