package docs

func imagesPath() object {
	headers := responseHeaders("")
	headers["Content-Length"] = object{"description": "Размер обработанного изображения в байтах.", "schema": object{"type": "integer", "format": "int64", "minimum": 1}}
	headers["X-Content-Type-Options"] = object{"schema": object{"type": "string", "enum": []string{"nosniff"}}, "example": "nosniff"}
	binary := object{"schema": object{"type": "string", "format": "binary"}}
	success := object{
		"description": "Обработанное изображение. При обрыве потока передача завершается без дополнительного JSON.",
		"headers":     headers,
		"content":     object{"image/jpeg": binary, "image/png": binary},
	}
	result := responses("200", success, "400", "500", "503")
	result["404"] = ref("responses", "ImageNotFound")
	op := operation("Images", "imagesGet", "Получить публичное изображение", []object{}, result)
	op["description"] = "Публичное изображение со статусом ready доступно анонимно. Отсутствующее, приватное, pending или deleted изображение возвращает 404. Все ответы имеют Cache-Control: no-store."
	op["parameters"] = []object{{
		"name": "id", "in": "path", "required": true, "description": "Ненулевой UUID изображения.",
		"schema": object{"type": "string", "format": "uuid"},
	}}
	return object{"get": op}
}
