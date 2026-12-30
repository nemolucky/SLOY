package httprequest

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
)

var ErrUnsupportedMediaType = errors.New("expected application/json")
var errInvalidJSON = errors.New("invalid JSON request")

func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	return ReadJSON(w, r, dst) == nil
}

// ReadJSON requires application/json and decodes one value from a bounded body.
// Unknown fields and trailing values are rejected.
func ReadJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if !IsJSON(r) {
		return ErrUnsupportedMediaType
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(dst) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		return errInvalidJSON
	}
	return nil
}

func IsJSON(r *http.Request) bool {
	values := r.Header.Values("Content-Type")
	if len(values) != 1 {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(values[0])
	return err == nil && mediaType == "application/json"
}
