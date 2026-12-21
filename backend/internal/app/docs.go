package app

import (
	_ "embed"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"io"
	"net/http"
)

//go:embed docs.html
var page string

type obj = map[string]any

func WriteSpec(w io.Writer) error {
	ok := obj{"description": "OK"}
	down := obj{"description": "Dependency unavailable"}
	paths := obj{
		"/health/live":  obj{"get": obj{"summary": "Liveness", "responses": obj{"200": ok}}},
		"/health/ready": obj{"get": obj{"summary": "Readiness", "responses": obj{"200": ok, "503": down}}},
	}
	name := obj{"type": "string", "minLength": 1, "maxLength": 120, "example": "Медовик"}
	item := obj{"type": "object", "required": []string{"id", "name"}, "properties": obj{"id": obj{"type": "integer", "format": "int64"}, "name": name}}
	input := obj{"type": "object", "additionalProperties": false, "required": []string{"name"}, "properties": obj{"name": name}}
	content := func(schema obj) obj { return obj{"application/json": obj{"schema": schema}} }
	fail := obj{"description": "Storage error"}
	for _, f := range features {
		paths[f.path] = obj{
			"get":  obj{"summary": "Последние 100 записей", "responses": obj{"200": obj{"description": "OK", "content": content(obj{"type": "array", "items": item})}, "500": fail}},
			"post": obj{"summary": "Создать запись", "requestBody": obj{"required": true, "content": content(input)}, "responses": obj{"201": obj{"description": "Created", "content": content(item)}, "400": obj{"description": "Invalid input"}, "500": fail}},
		}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(obj{"openapi": "3.0.3", "info": obj{"title": "backend", "version": "0.1.0"}, "paths": paths})
}
func registerDocs(r chi.Router) {
	r.Get("/openapi.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = WriteSpec(w)
	})
	r.Get("/docs", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, page)
	})
}
