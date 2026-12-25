package docs

import (
	"encoding/json"
	"io"
)

type object = map[string]any

func WriteSpec(w io.Writer) error {
	spec := map[string]any{
		"openapi":    "3.0.3",
		"info":       object{"title": "backend", "version": "0.1.0", "description": "Health реализован. Auth и Accounts — планируемые REST-контракты; handlers ещё не подключены."},
		"tags":       []object{{"name": "Auth", "description": "OTP, JWT, сессии и CSRF — план"}, {"name": "Accounts", "description": "Учётные записи и их жизненный цикл — план"}},
		"components": authAccountsComponents(),
		"paths": map[string]any{
			"/health/live": map[string]any{"get": map[string]any{"responses": map[string]any{"200": map[string]string{"description": "Process is running"}}}},
			"/health/ready": map[string]any{"get": map[string]any{"responses": map[string]any{
				"200": map[string]string{"description": "PostgreSQL is available"},
				"503": map[string]string{"description": "PostgreSQL is unavailable"},
			}}},
		},
	}
	paths := spec["paths"].(map[string]any)
	for path, methods := range authAccountsPaths() {
		paths[path] = methods
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(spec)
}
