package docs

func usersPath() object {
	success := jsonResponse("Полный профиль пользователя.", "ProfileResponse", "")
	get := operation("Users", "usersMe", "Получить собственный профиль", []object{{"accessCookie": []string{}}},
		responses("200", success, "400", "401", "403", "404", "500", "503"))
	patch := operation("Users", "usersPatchMe", "Обновить собственный профиль", []object{{"accessCookie": []string{}, "csrfToken": []string{}}},
		responses("200", success, "400", "401", "403", "404", "415", "500", "503"))
	get["responses"].(object)["400"] = ref("responses", "InvalidProfileRequest")
	patch["responses"].(object)["400"] = ref("responses", "InvalidProfileRequest")
	patch["requestBody"] = jsonRequest("PatchProfileRequest")
	patch["parameters"] = []object{ref("parameters", "Origin"), ref("parameters", "Referer")}
	patch["description"] = "Пропущенные поля сохраняются, null очищает поле. Требуется хотя бы одно поле. Лимит тела 4096 байт. Все ответы имеют Cache-Control: no-store."
	return object{"get": get, "patch": patch}
}

func addUserSchemas(schemas object) {
	personalFields := func() object {
		name := func() object { return object{"type": "string", "nullable": true, "minLength": 1, "maxLength": 100} }
		return object{
			"first_name": name(), "last_name": name(), "middle_name": name(),
			"phone":    object{"type": "string", "nullable": true, "pattern": `^\+[1-9][0-9]{1,14}$`},
			"telegram": object{"type": "string", "nullable": true, "pattern": "^[A-Za-z0-9_]{5,32}$"},
		}
	}
	patchFields := personalFields()
	for _, field := range patchFields {
		field.(object)["description"] = "Необязательное поле. null очищает значение. Ограничения применяются после удаления внешних пробелов."
	}
	schemas["PatchProfileRequest"] = object{"type": "object", "additionalProperties": false, "minProperties": 1, "properties": patchFields,
		"example": object{"first_name": "Анна", "middle_name": nil, "phone": "+79991234567"}}
	profileFields := personalFields()
	for _, field := range profileFields {
		delete(field.(object), "pattern")
		delete(field.(object), "minLength")
		delete(field.(object), "maxLength")
	}
	profileFields["id"] = object{"type": "string", "format": "uuid"}
	profileFields["created_at"] = object{"type": "string", "format": "date-time"}
	profileFields["updated_at"] = object{"type": "string", "format": "date-time"}
	schemas["ProfileResponse"] = object{"type": "object", "additionalProperties": false, "properties": profileFields,
		"required": []string{"id", "first_name", "last_name", "middle_name", "phone", "telegram", "created_at", "updated_at"},
		"example": object{"id": "019b4870-7c00-7000-8000-000000000001", "first_name": "Анна", "last_name": nil, "middle_name": nil,
			"phone": "+79991234567", "telegram": nil, "created_at": "2026-12-23T09:00:00Z", "updated_at": "2026-12-28T10:00:00Z"}}
}
