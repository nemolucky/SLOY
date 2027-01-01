package docs

import (
	"encoding/json"
	"io"
)

type object = map[string]any

func WriteSpec(w io.Writer) error {
	components := authAccountsComponents()
	addUserSchemas(components["schemas"].(object))
	addCatalogComponents(components)
	addBasketSchemas(components["schemas"].(object))
	spec := map[string]any{
		"openapi":    "3.0.3",
		"info":       object{"title": "backend", "version": "0.1.0", "description": "REST API Auth, Accounts, Users, Images, Catalog и Basket."},
		"tags":       []object{{"name": "Auth", "description": "OTP, JWT, сессии и CSRF"}, {"name": "Accounts", "description": "Учётные записи и их жизненный цикл"}, {"name": "Users", "description": "Профиль пользователя"}, {"name": "Images", "description": "Публичные изображения"}, {"name": "Catalog"}, {"name": "Admin Catalog"}, {"name": "Basket"}},
		"components": components,
		"paths": map[string]any{
			"/health/live": map[string]any{"get": map[string]any{"responses": map[string]any{"200": map[string]string{"description": "Process is running"}}}},
			"/health/ready": map[string]any{"get": map[string]any{"responses": map[string]any{
				"200": map[string]string{"description": "PostgreSQL, Redis and the S3 bucket are available"},
				"503": map[string]string{"description": "A required dependency is unavailable"},
			}}},
		},
	}
	paths := spec["paths"].(map[string]any)
	for path, methods := range authAccountsPaths() {
		paths[path] = methods
	}
	paths["/api/v1/users/me"] = usersPath()
	paths["/api/v1/images/{id}"] = imagesPath()
	for path, methods := range catalogPaths() {
		paths[path] = methods
	}
	for path, methods := range basketPaths() {
		paths[path] = methods
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(spec)
}
