package httpapi

import (
	"encoding/json"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/usecase"
)

type profileField struct {
	usecase.FieldUpdate
}

func (f *profileField) UnmarshalJSON(data []byte) error {
	if !utf8.Valid(data) {
		return errors.New("invalid UTF-8")
	}
	var value *string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	f.FieldUpdate = usecase.FieldUpdate{Set: true, Value: value}
	return nil
}

type patchProfileRequest struct {
	FirstName  profileField `json:"first_name"`
	LastName   profileField `json:"last_name"`
	MiddleName profileField `json:"middle_name"`
	Phone      profileField `json:"phone"`
	Telegram   profileField `json:"telegram"`
}

type profileResponse struct {
	ID         uuid.UUID `json:"id"`
	FirstName  *string   `json:"first_name"`
	LastName   *string   `json:"last_name"`
	MiddleName *string   `json:"middle_name"`
	Phone      *string   `json:"phone"`
	Telegram   *string   `json:"telegram"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}
