package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/nemolucky/SLOY/backend/internal/modules/basket/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/repository"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/usecase"
	"github.com/nemolucky/SLOY/backend/internal/transport/httprequest"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

func writeError(w http.ResponseWriter, err error) {
	var committed *usecase.CommittedError
	switch {
	case errors.As(err, &committed):
		httpresponse.Error(w, 503, "basket_mutation_committed_view_unavailable", "The basket changed, but its updated view is temporarily unavailable.")
	case errors.Is(err, repository.ErrMutationUnknown):
		httpresponse.Error(w, 503, "basket_mutation_outcome_unknown", "The basket may have changed. Reload it before making another change.")
	case errors.Is(err, domain.ErrInvalidProductID):
		httpresponse.Error(w, 400, "invalid_product_id", "Invalid product ID")
	case errors.Is(err, domain.ErrInvalidQuantity):
		httpresponse.Error(w, 400, "invalid_quantity", "Invalid quantity")
	case errors.Is(err, errRequest), errors.Is(err, usecase.ErrInvalidArguments), errors.Is(err, repository.ErrInvalidArguments):
		httpresponse.Error(w, 400, "invalid_request", "Invalid request")
	case errors.Is(err, httprequest.ErrUnsupportedMediaType):
		httpresponse.Error(w, 415, "unsupported_media_type", "Expected application/json")
	case errors.Is(err, repository.ErrItemNotFound):
		httpresponse.Error(w, 404, "basket_item_not_found", "Basket item not found")
	case errors.Is(err, repository.ErrRevisionConflict):
		httpresponse.Error(w, 409, "basket_revision_conflict", "Basket changed. Reload it before making another change.")
	case errors.Is(err, repository.ErrQuantityLimit):
		httpresponse.Error(w, 409, "basket_quantity_limit_exceeded", "Basket quantity limit exceeded")
	case errors.Is(err, repository.ErrProductLimit):
		httpresponse.Error(w, 409, "basket_product_limit_exceeded", "Basket product limit exceeded")
	case errors.Is(err, usecase.ErrProductUnavailable):
		httpresponse.Error(w, 409, "product_unavailable", "Product unavailable")
	case errors.Is(err, repository.ErrCorruptedBasket):
		httpresponse.Error(w, 500, "basket_corrupted", "Basket state could not be read")
	case errors.Is(err, repository.ErrRedisUnavailable):
		httpresponse.Error(w, 503, "basket_redis_unavailable", "Basket storage temporarily unavailable")
	case errors.Is(err, usecase.ErrCatalogUnavailable):
		httpresponse.Error(w, 503, "basket_catalog_unavailable", "Catalog temporarily unavailable")
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		httpresponse.AuthError(w, http.StatusServiceUnavailable)
	default:
		httpresponse.Error(w, 500, "internal_error", "Internal server error")
	}
}
