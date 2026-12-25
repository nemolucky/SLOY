package docs

// Auth/Accounts operations describe the public API contracts.
func authAccountsPaths() object {
	public := []object{}
	access := []object{{"AccessCookie": []string{}}}
	accessCSRF := []object{{"AccessCookie": []string{}, "CSRFToken": []string{}}}
	refreshCSRF := []object{{"RefreshCookie": []string{}, "CSRFToken": []string{}}}
	either := []object{{"AccessCookie": []string{}}, {"RefreshCookie": []string{}}}
	eitherCSRF := []object{
		{"AccessCookie": []string{}, "CSRFToken": []string{}},
		{"RefreshCookie": []string{}, "CSRFToken": []string{}},
	}

	register := challengeOperation("Auth", "authRegister", "Запросить OTP регистрации")
	login := challengeOperation("Auth", "authLogin", "Запросить OTP входа")
	restore := challengeOperation("Accounts", "accountsRestore", "Запросить OTP восстановления")
	restore["x-implementation-status"] = "implemented"
	restore["description"] = "Канонизация email, Origin, общие лимиты и cooldown. Для неподходящего аккаунта возвращается нейтральный challenge без отправки OTP."

	verify := operation("Auth", "authVerify", "Подтвердить OTP и создать сессию", public,
		responses("200", jsonResponse("Аккаунт, CSRF и две JWT cookies. JWT отсутствуют в JSON.", "VerifyResponse", "TokenCookies"), "400", "403", "409", "429", "500", "503"))
	verify["requestBody"] = jsonRequest("OTPVerificationRequest")
	verify["responses"].(object)["400"] = ref("responses", "InvalidOTPOrRequest")
	verify["description"] = "Планируемый контракт. Назначение register/login/restore определяется серверным challenge, не клиентским полем. Delete challenge здесь не принимается. Состояние аккаунта раскрывается только после проверки владения email."

	refresh := operation("Auth", "authRefresh", "Ротировать токены и продлить сессию", refreshCSRF,
		responses("204", emptyResponse("Новые access/refresh cookies; сессия продлена на AUTH_REFRESH_TTL. Тела ответа нет.", "TokenCookies"), "400", "401", "403", "429", "500", "503"))
	refresh["description"] = "Планируемый контракт. Тело запроса отсутствует. Access не требуется. Нужны текущий refresh и CSRF. Старый корректный refresh приводит к отзыву сессии, 401 и очистке cookies."

	logout := operation("Auth", "authLogout", "Отозвать текущую сессию", eitherCSRF,
		responses("204", emptyResponse("Текущая сессия отозвана, обе cookies очищены; тела нет.", "ClearedCookies"), "400", "401", "403", "429", "500", "503"))
	logout["description"] = "Планируемый контракт. Тело запроса отсутствует. Access + CSRF либо текущий refresh + CSRF при отсутствующем/истёкшем access. Недействительная сессия даёт 401; это не безусловный идемпотентный logout."

	csrf := operation("Auth", "authCSRF", "Получить CSRF текущей сессии", either,
		responses("200", jsonResponse("CSRF-токен без ротации JWT и продления сессии.", "CSRFResponse", ""), "401", "403", "429", "500", "503"))
	csrf["description"] = "Планируемый контракт. При отсутствующем/истёкшем access проверяются текущий refresh, его хеш, серверная сессия и состояние аккаунта. Сам CSRF-заголовок не нужен. Ответ нельзя кешировать."

	me := operation("Accounts", "accountsMe", "Получить текущую учётную запись", access,
		responses("200", jsonResponse("Учётная запись без профиля Users и без полей удаления.", "AccountResponse", ""), "401", "403", "500", "503"))

	requestDelete := operation("Accounts", "accountsRequestDelete", "Запросить OTP удаления", accessCSRF,
		responses("202", jsonResponse("Challenge удаления для email текущего аккаунта.", "ChallengeResponse", ""), "400", "401", "403", "409", "429", "500", "503"))
	requestDelete["description"] = "Тело запроса отсутствует; email берётся из аккаунта. Challenge привязан к аккаунту и инициирующей сессии; применяются общие email/IP limits и cooldown."

	confirmDelete := operation("Accounts", "accountsConfirmDelete", "Подтвердить soft delete аккаунта", accessCSRF,
		responses("204", emptyResponse("Soft delete подтверждён PostgreSQL. Отзыв сессий выполняется после удаления, обе cookies очищаются; тела нет.", "ClearedCookies"), "400", "401", "403", "409", "429", "500", "503"))
	confirmDelete["x-implementation-status"] = "implemented"
	confirmDelete["requestBody"] = jsonRequest("OTPVerificationRequest")
	confirmDelete["responses"].(object)["400"] = ref("responses", "InvalidOTPOrRequest")
	confirmDelete["description"] = "Принимается только delete challenge того же аккаунта и сессии. После подтверждённого soft delete сервер пытается отозвать все сессии; ошибка отзыва логируется и сохраняется ответ 204. Обе cookies очищаются через общий cookie manager."

	for _, op := range []object{register, login, restore, verify, refresh, logout, requestDelete, confirmDelete} {
		op["parameters"] = []object{ref("parameters", "Origin")}
	}
	return object{
		"/api/v1/auth/register":      object{"post": register},
		"/api/v1/auth/login":         object{"post": login},
		"/api/v1/auth/verify":        object{"post": verify},
		"/api/v1/auth/refresh":       object{"post": refresh},
		"/api/v1/auth/logout":        object{"post": logout},
		"/api/v1/auth/csrf":          object{"get": csrf},
		"/api/v1/accounts/me":        object{"get": me, "delete": confirmDelete},
		"/api/v1/accounts/me/delete": object{"post": requestDelete},
		"/api/v1/accounts/restore":   object{"post": restore},
	}
}

func challengeOperation(tag, id, summary string) object {
	op := operation(tag, id, summary, []object{},
		responses("202", jsonResponse("Единый ответ независимо от существования, блокировки или удаления аккаунта; отправка письма не гарантируется этим ответом.", "ChallengeResponse", ""), "400", "403", "429", "500", "503"))
	op["requestBody"] = jsonRequest("EmailRequest")
	op["responses"].(object)["403"] = ref("responses", "OriginForbidden")
	op["description"] = "Планируемый контракт. Канонизация email, Origin, общие лимиты и cooldown. Наличие аккаунта не меняет статус, форму ответа или TTL. Для неподходящего сценария возвращается неотличимый challenge без отправки OTP. 409 здесь не возвращается."
	return op
}

func operation(tag, id, summary string, security []object, result object) object {
	return object{
		"tags": []string{tag}, "operationId": id, "summary": summary,
		"description":             "Планируемый контракт; handler пока не реализован. Все ответы имеют Cache-Control: no-store.",
		"x-implementation-status": "planned", "security": security, "responses": result,
	}
}

func ref(section, name string) object { return object{"$ref": "#/components/" + section + "/" + name} }

func jsonRequest(schema string) object {
	return object{"required": true, "content": object{"application/json": object{"schema": ref("schemas", schema)}}}
}

func responseHeaders(cookies string) object {
	headers := object{"Cache-Control": ref("headers", "NoStore")}
	if cookies != "" {
		headers["Set-Cookie"] = ref("headers", cookies)
	}
	return headers
}

func jsonResponse(description, schema, cookies string) object {
	return object{
		"description": description, "headers": responseHeaders(cookies),
		"content": object{"application/json": object{"schema": ref("schemas", schema)}},
	}
}

func emptyResponse(description, cookies string) object {
	return object{"description": description, "headers": responseHeaders(cookies)}
}

func responses(successCode string, success object, errors ...string) object {
	result := object{successCode: success}
	names := map[string]string{
		"400": "BadRequest", "401": "Unauthorized", "403": "Forbidden", "409": "Conflict",
		"429": "TooManyRequests", "500": "InternalError", "503": "Unavailable",
	}
	for _, code := range errors {
		result[code] = ref("responses", names[code])
	}
	return result
}
