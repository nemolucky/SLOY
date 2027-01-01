package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/usecase"
	"github.com/nemolucky/SLOY/backend/internal/transport/httprequest"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

const revisionHeader = "X-Basket-Revision"

var errRequest = errors.New("invalid basket HTTP request")

type itemInput struct {
	productID uuid.UUID
	quantity  int
}

func canonicalUUID(value string) (uuid.UUID, bool) {
	id, err := uuid.Parse(value)
	return id, err == nil && id != uuid.Nil && id.String() == value
}

func expectedRevision(r *http.Request) (*uuid.UUID, error) {
	values := r.Header.Values(revisionHeader)
	if len(values) != 1 {
		return nil, errRequest
	}
	if values[0] == "empty" {
		return nil, nil
	}
	id, ok := canonicalUUID(values[0])
	if !ok {
		return nil, errRequest
	}
	return &id, nil
}

func requireNoBody(r *http.Request) error {
	if r.Body == nil || r.Body == http.NoBody {
		return nil
	}
	var first [1]byte
	if n, err := io.ReadFull(r.Body, first[:]); n != 0 || err != io.EOF {
		return errRequest
	}
	return nil
}

func readItem(w http.ResponseWriter, r *http.Request, withProduct bool) (itemInput, error) {
	const maxBodyBytes = 1024
	if !httprequest.IsJSON(r) {
		return itemInput{}, httprequest.ErrUnsupportedMediaType
	}
	if r.Body == nil {
		return itemInput{}, errRequest
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil || !utf8.Valid(data) {
		return itemInput{}, errRequest
	}

	// Decoding directly into a struct accepts duplicate and case-insensitive keys.
	dec := json.NewDecoder(bytes.NewReader(data))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return itemInput{}, errRequest
	}
	fields := make(map[string]json.RawMessage, 2)
	for dec.More() {
		token, err := dec.Token()
		name, ok := token.(string)
		allowed := name == "quantity" || (withProduct && name == "product_id")
		if err != nil || !ok || !allowed {
			return itemInput{}, errRequest
		}
		if _, duplicate := fields[name]; duplicate {
			return itemInput{}, errRequest
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil || bytes.Equal(raw, []byte("null")) {
			return itemInput{}, errRequest
		}
		fields[name] = raw
	}
	if _, err := dec.Token(); err != nil {
		return itemInput{}, errRequest
	}
	if _, err := dec.Token(); err != io.EOF || len(fields) < 1 || (withProduct && len(fields) != 2) {
		return itemInput{}, errRequest
	}

	var input itemInput
	if withProduct {
		var value string
		if err := json.Unmarshal(fields["product_id"], &value); err != nil {
			return itemInput{}, domain.ErrInvalidProductID
		}
		id, ok := canonicalUUID(value)
		if !ok {
			return itemInput{}, domain.ErrInvalidProductID
		}
		input.productID = id
	}
	qty, err := strconv.Atoi(string(fields["quantity"]))
	if err != nil || qty < domain.MinQuantity || qty > domain.MaxQuantity {
		return itemInput{}, domain.ErrInvalidQuantity
	}
	input.quantity = qty
	return input, nil
}

type basketResponse struct {
	Revision         *uuid.UUID        `json:"revision"`
	Items            []itemResponse    `json:"items"`
	TotalQuantity    int               `json:"total_quantity"`
	SubtotalPrice    *int64            `json:"subtotal_price"`
	CanCheckout      bool              `json:"can_checkout"`
	CheckoutBlockers []usecase.Blocker `json:"checkout_blockers"`
}

type itemResponse struct {
	ProductID   uuid.UUID  `json:"product_id"`
	Title       *string    `json:"title"`
	Unit        *string    `json:"unit"`
	UnitPrice   *int64     `json:"unit_price"`
	Quantity    int        `json:"quantity"`
	TotalPrice  *int64     `json:"total_price"`
	ImageID     *uuid.UUID `json:"image_id"`
	IsAvailable bool       `json:"is_available"`
}

func (h *Handler) writeView(w http.ResponseWriter, r *http.Request, operation string, view usecase.View, err error) {
	if err != nil {
		status, code, message := errorResponse(err)
		if status >= 500 {
			h.logFailure(r, operation, code)
		}
		httpresponse.Error(w, status, code, message)
		return
	}
	items := make([]itemResponse, 0, len(view.Items))
	for _, item := range view.Items {
		items = append(items, itemResponse{
			ProductID: item.ProductID, Title: item.Title, Unit: item.Unit, UnitPrice: item.UnitPrice,
			Quantity: item.Quantity, TotalPrice: item.TotalPrice, ImageID: item.ImageID, IsAvailable: item.IsAvailable,
		})
	}
	blockers := view.CheckoutBlockers
	if blockers == nil {
		blockers = []usecase.Blocker{}
	}
	httpresponse.JSON(w, http.StatusOK, basketResponse{
		Revision: view.Revision, Items: items, TotalQuantity: view.TotalQuantity,
		SubtotalPrice: view.SubtotalPrice, CanCheckout: view.CanCheckout, CheckoutBlockers: blockers,
	})
}
