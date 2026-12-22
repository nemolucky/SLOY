package app

import (
	"encoding/json"
	"io"
)

func WriteSpec(w io.Writer) error {
	spec := map[string]any{
		"openapi": "3.0.3",
		"info":    map[string]string{"title": "backend", "version": "0.1.0"},
		"paths":   map[string]any{},
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(spec)
}
