package httprequest

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
)

func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if !IsJSON(r) {
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	return decoder.Decode(dst) == nil && errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF)
}

func IsJSON(r *http.Request) bool {
	values := r.Header.Values("Content-Type")
	if len(values) != 1 {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(values[0])
	return err == nil && mediaType == "application/json"
}
