package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/usecase"
	"github.com/nemolucky/SLOY/backend/internal/transport/httprequest"
)

const jsonLimit = 64 << 10

var errRequest = errors.New("invalid catalog request")

func readJSON(w http.ResponseWriter, r *http.Request, dst any, fields string) error {
	if _, err := query(r, ""); err != nil {
		return err
	}
	if !httprequest.IsJSON(r) {
		return httprequest.ErrUnsupportedMediaType
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, jsonLimit))
	if err != nil {
		return err
	}
	if !utf8.Valid(data) {
		return errRequest
	}
	return decodeObject(data, dst, fields)
}

// Check exact, unique keys before typed decoding. Raw values are decoded by
// the DTO, including the separately checked nested nutrition object.
func decodeObject(data []byte, dst any, fields string) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	token, err := dec.Token()
	if err != nil || token != json.Delim('{') {
		return errRequest
	}
	seen := make(map[string]bool)
	allowed := strings.Fields(fields)
	for dec.More() {
		token, err := dec.Token()
		key, ok := token.(string)
		if err != nil || !ok || seen[key] || !slices.Contains(allowed, key) {
			return errRequest
		}
		seen[key] = true
		if err := dec.Decode(new(json.RawMessage)); err != nil {
			return errRequest
		}
	}
	if _, err := dec.Token(); err != nil {
		return errRequest
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return errRequest
	}
	return nil
}

type field[T any] struct{ usecase.Field[T] }

func (f *field[T]) UnmarshalJSON(data []byte) error {
	f.Present = true
	return json.Unmarshal(data, &f.Value)
}

type inputID uuid.UUID

func (id *inputID) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	parsed, err := parseUUID(value)
	if err != nil {
		return err
	}
	*id = inputID(parsed)
	return nil
}

type inputIDs []uuid.UUID

func (ids *inputIDs) UnmarshalJSON(data []byte) error {
	var values []inputID
	if err := json.Unmarshal(data, &values); err != nil {
		return err
	}
	parsed := make(inputIDs, 0, len(values))
	for _, id := range values {
		if id == (inputID{}) {
			return errRequest
		}
		parsed = append(parsed, uuid.UUID(id))
	}
	*ids = parsed
	return nil
}

func parseUUID(value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil || len(value) != 36 {
		return uuid.Nil, errRequest
	}
	return id, nil
}

func query(r *http.Request, allowed string) (url.Values, error) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, errRequest
	}
	keys := strings.Fields(allowed)
	for key, v := range values {
		if len(v) != 1 || !slices.Contains(keys, key) {
			return nil, errRequest
		}
	}
	return values, nil
}

func optionalBool(q url.Values, key string) (*bool, error) {
	if !q.Has(key) {
		return nil, nil
	}
	value := q.Get(key)
	if value != "true" && value != "false" {
		return nil, errRequest
	}
	parsed := value == "true"
	return &parsed, nil
}

func pageQuery(q url.Values) (offset int, limit *int, err error) {
	for _, name := range []string{"offset", "limit"} {
		if !q.Has(name) {
			continue
		}
		s := q.Get(name)
		if s == "" || strings.IndexFunc(s, func(c rune) bool { return c < '0' || c > '9' }) >= 0 {
			return 0, nil, errRequest
		}
		n, e := strconv.Atoi(s)
		if e != nil {
			return 0, nil, errRequest
		}
		if name == "offset" {
			offset = n
		} else {
			limit = &n
		}
	}
	return offset, limit, nil
}

func productQuery(r *http.Request, admin bool) (usecase.ProductListFilter, error) {
	keys := "category_id q sort offset limit"
	if admin {
		keys += " is_active"
	}
	q, err := query(r, keys)
	if err != nil {
		return usecase.ProductListFilter{}, err
	}
	in := usecase.ProductListFilter{Search: q.Get("q"), Sort: q.Get("sort")}
	if q.Has("category_id") {
		id, err := parseUUID(q.Get("category_id"))
		if err != nil {
			return in, err
		}
		in.CategoryID = &id
	}
	if q.Has("sort") {
		switch in.Sort {
		case "newest", "title_asc", "title_desc", "price_asc", "price_desc":
		default:
			return in, errRequest
		}
	}
	in.IsActive, err = optionalBool(q, "is_active")
	if err != nil {
		return in, err
	}
	in.Offset, in.Limit, err = pageQuery(q)
	return in, err
}
