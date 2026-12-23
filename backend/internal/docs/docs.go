package docs

import (
	"encoding/json"
	"io"
)

func WriteSpec(w io.Writer) error {
	spec := map[string]any{
		"openapi": "3.0.3",
		"info":    map[string]string{"title": "backend", "version": "0.1.0"},
		"paths": map[string]any{
			"/health/live": map[string]any{"get": map[string]any{"responses": map[string]any{"200": map[string]string{"description": "Process is running"}}}},
			"/health/ready": map[string]any{"get": map[string]any{"responses": map[string]any{
				"200": map[string]string{"description": "PostgreSQL is available"},
				"503": map[string]string{"description": "PostgreSQL is unavailable"},
			}}},
		},
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(spec)
}
