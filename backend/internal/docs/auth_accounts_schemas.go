package docs

import httpcookies "github.com/nemolucky/SLOY/backend/internal/transport/http/cookies"

func authAccountsSchemas() object {
	challengeExample := object{
		"challenge_id": "8c8f79c4-5c0e-4abe-89a8-6b69b367ab18", "expires_in": 300, "resend_after": 60,
	}
	accountExample := object{
		"id": "019b4870-7c00-7000-8000-000000000001", "email": "owner@example.test",
		"role": "customer", "status": "active",
		"created_at": "2026-12-23T09:00:00Z", "updated_at": "2026-12-23T09:00:00Z",
	}
	csrfExample := "example-csrf-token-not-a-credential"
	return object{
		"EmailRequest": object{
			"type": "object", "additionalProperties": false, "required": []string{"email"},
			"properties": object{"email": object{
				"type": "string", "format": "email", "minLength": 3, "maxLength": 254,
				"description": "Один email, без display name. После удаления внешних пробелов: ASCII-адрес длиной до 254 байт, без внутренних пробелов; нижний регистр перед поиском. Доставляемость подтверждается только OTP.",
			}},
			"example": object{"email": "owner@example.test"},
		},
		"OTPVerificationRequest": object{
			"type": "object", "additionalProperties": false, "required": []string{"challenge_id", "code"},
			"properties": object{
				"challenge_id": object{"type": "string", "format": "uuid"},
				"code":         object{"type": "string", "minLength": 6, "maxLength": 6, "pattern": "^[0-9]{6}$", "description": "Ровно 6 ASCII-цифр. Строка сохраняет ведущие нули."},
			},
			"example": object{"challenge_id": "8c8f79c4-5c0e-4abe-89a8-6b69b367ab18", "code": "012345"},
		},
		"ChallengeResponse": object{
			"type": "object", "additionalProperties": false, "required": []string{"challenge_id", "expires_in", "resend_after"},
			"properties": object{
				"challenge_id": object{"type": "string", "format": "uuid"},
				"expires_in":   object{"type": "integer", "format": "int64", "minimum": 1, "description": "Оставшийся срок challenge в целых секундах, округлённый вверх; AUTH_OTP_TTL, по умолчанию 300."},
				"resend_after": object{"type": "integer", "format": "int64", "minimum": 0, "description": "До окончания cooldown в целых секундах, округлённых вверх; AUTH_OTP_RESEND_INTERVAL, по умолчанию 60. Не отменяет часовой лимит."},
			},
			"example": challengeExample,
		},
		"AccountResponse": object{
			"type": "object", "additionalProperties": false,
			"required": []string{"id", "email", "role", "status", "created_at", "updated_at"},
			"properties": object{
				"id":         object{"type": "string", "format": "uuid", "description": "auth.accounts.id, UUIDv7 по умолчанию в БД."},
				"email":      object{"type": "string", "format": "email", "description": "Непустой канонический email доступного аккаунта. Анонимизированные аккаунты не возвращаются этим API."},
				"role":       object{"type": "string", "enum": []string{"customer", "admin"}},
				"status":     object{"type": "string", "enum": []string{"active", "blocked"}, "description": "Enum из SQL. Текущие успешные verify/me возвращают active; blocked не авторизуется."},
				"created_at": object{"type": "string", "format": "date-time", "description": "RFC 3339, UTC."},
				"updated_at": object{"type": "string", "format": "date-time", "description": "RFC 3339, UTC."},
			},
			"example": accountExample,
		},
		"VerifyResponse": object{
			"type": "object", "additionalProperties": false, "required": []string{"account", "csrf_token"},
			"properties": object{"account": ref("schemas", "AccountResponse"), "csrf_token": object{"type": "string", "minLength": 1}},
			"example":    object{"account": accountExample, "csrf_token": csrfExample},
		},
		"CSRFResponse": object{
			"type": "object", "additionalProperties": false, "required": []string{"csrf_token"},
			"properties": object{"csrf_token": object{"type": "string", "minLength": 1}},
			"example":    object{"csrf_token": csrfExample},
		},
		"ErrorResponse": object{
			"type": "object", "additionalProperties": false, "required": []string{"code", "message"},
			"properties": object{
				"code": object{"type": "string", "enum": []string{
					"invalid_request", "not_found", "unsupported_media_type", "invalid_otp", "unauthorized", "origin_not_allowed", "csrf_invalid", "account_forbidden",
					"account_state_conflict", "rate_limited", "rate_limit_exceeded", "internal_error", "service_unavailable",
				}},
				"message": object{"type": "string", "minLength": 1, "description": "Безопасное пояснение для человека. Клиент использует code; текст не является стабильным идентификатором."},
			},
			"example": object{"code": "invalid_otp", "message": "Invalid or expired verification code"},
		},
	}
}

func authAccountsComponents() object {
	return object{
		"schemas": authAccountsSchemas(),
		"securitySchemes": object{
			"accessCookie":  object{"type": "apiKey", "in": "cookie", "name": httpcookies.AccessCookieName, "description": "Access JWT: HttpOnly; Secure в production; SameSite по AUTH_COOKIE_SAME_SITE; Path=/api/v1; Expires и Max-Age по фактическому JWT exp. Проверяются серверная сессия и аккаунт."},
			"refreshCookie": object{"type": "apiKey", "in": "cookie", "name": httpcookies.RefreshCookieName, "description": "Refresh JWT: HttpOnly; Secure в production; SameSite по AUTH_COOKIE_SAME_SITE; Path=/api/v1/auth; Expires и Max-Age по фактическому JWT exp. Для refresh/CSRF/logout проверяется текущий хеш."},
			"csrfToken":     object{"type": "apiKey", "in": "header", "name": "X-CSRF-Token", "description": "Synchronizer token той же серверной сессии, полученный в verify или GET /api/v1/auth/csrf. JWT не передаётся в этом заголовке."},
		},
		"parameters": object{
			"Origin":  object{"name": "Origin", "in": "header", "schema": object{"type": "string", "format": "uri"}, "example": "https://shop.example.test", "description": "Для изменяющих запросов origin должен точно совпасть со списком разрешённых. Origin: null отклоняется. При отсутствии Origin проверяется Referer."},
			"Referer": object{"name": "Referer", "in": "header", "schema": object{"type": "string", "format": "uri"}, "example": "https://shop.example.test/catalog", "description": "Используется только при отсутствии Origin. Сервер сравнивает origin из URL со списком разрешённых. При отсутствии обоих заголовков сервер возвращает 403."},
		},
		"headers": object{
			"NoStore":    object{"description": "Обязателен на всех ответах Auth/Accounts, включая ошибки и 204.", "schema": object{"type": "string", "enum": []string{"no-store"}}, "example": "no-store"},
			"RetryAfter": object{"description": "Обязателен при 429. Целое положительное число секунд до следующей допустимой попытки: максимум задержек сработавших лимитов/cooldown, округлённый вверх.", "schema": object{"type": "string", "pattern": "^[1-9][0-9]*$"}, "example": "60"},
			"TokenCookies": object{
				"description": "Два отдельных заголовка Set-Cookie, не одна строка через запятую. Примеры показаны для production; срок ограничен фактическим JWT exp, Domain отсутствует (host-only). Каждый пример ниже — отдельное значение заголовка.",
				"schema":      object{"type": "string"},
				"examples": object{
					"access":  object{"value": httpcookies.AccessCookieName + "=ACCESS_JWT; Path=/api/v1; Expires=Fri, 25 Dec 2026 12:15:00 GMT; Max-Age=900; HttpOnly; Secure; SameSite=Lax"},
					"refresh": object{"value": httpcookies.RefreshCookieName + "=REFRESH_JWT; Path=/api/v1/auth; Expires=Sun, 24 Jan 2027 12:00:00 GMT; Max-Age=2592000; HttpOnly; Secure; SameSite=Lax"},
				},
			},
			"ClearedCookies": object{
				"description": "Два отдельных Set-Cookie с пустыми значениями и Max-Age=0, Expires в прошлом и теми же Path/Domain и атрибутами. Примеры для production.",
				"schema":      object{"type": "string"},
				"examples": object{
					"access":  object{"value": httpcookies.AccessCookieName + "=; Path=/api/v1; Expires=Thu, 01 Jan 1970 00:00:00 GMT; Max-Age=0; HttpOnly; Secure; SameSite=Lax"},
					"refresh": object{"value": httpcookies.RefreshCookieName + "=; Path=/api/v1/auth; Expires=Thu, 01 Jan 1970 00:00:00 GMT; Max-Age=0; HttpOnly; Secure; SameSite=Lax"},
				},
			},
		},
		"responses": authAccountsErrors(),
	}
}

func authAccountsErrors() object {
	errorResponse := func(description string, examples object) object {
		return object{
			"description": description, "headers": responseHeaders(""),
			"content": object{"application/json": object{"schema": ref("schemas", "ErrorResponse"), "examples": examples}},
		}
	}
	example := func(code, message string) object { return object{"value": object{"code": code, "message": message}} }
	unavailable := errorResponse("Зависимость недоступна. Детали PostgreSQL, Redis и почты не раскрываются.", object{"unavailable": example("service_unavailable", "Service temporarily unavailable")})
	unauthorized := errorResponse("Отсутствующий/неверный/истёкший JWT, отозванная сессия, удалённый аккаунт или повтор refresh. Ошибочные ответы не очищают cookies.", object{"unauthorized": example("unauthorized", "Authentication required")})
	limited := errorResponse("Лимит запросов, отправок или cooldown. Обязателен Retry-After; ограничения независимы от существования аккаунта.", object{"limited": example("rate_limited", "Too many requests")})
	limited["headers"].(object)["Retry-After"] = ref("headers", "RetryAfter")
	verificationLimited := errorResponse("Исчерпан общий или IP-бюджет проверки OTP. Ответ не зависит от существования challenge.", object{"limited": example("rate_limit_exceeded", "Too many requests")})
	verificationLimited["headers"].(object)["Retry-After"] = ref("headers", "RetryAfter")
	return object{
		"BadRequest": errorResponse("Невалидный JSON, неизвестные/отсутствующие/null поля, неверные типы, email/UUID/формат кода или тело у операции без request body.", object{"invalidRequest": example("invalid_request", "Invalid request")}),
		"InvalidOTPOrRequest": errorResponse("400 invalid_request для формата DTO; invalid_otp для неверного, истёкшего, погашенного, исчерпанного или неподходящего challenge. Случаи invalid_otp не различаются внешним ответом.", object{
			"invalidRequest": example("invalid_request", "Invalid request"),
			"invalidOTP":     example("invalid_otp", "Invalid or expired verification code"),
		}),
		"OriginForbidden": errorResponse("Origin не разрешён. Никакой информации о состоянии аккаунта.", object{"origin": example("origin_not_allowed", "Origin is not allowed")}),
		"Unauthorized":    unauthorized,
		"Forbidden": errorResponse("Origin не разрешён; CSRF отсутствует/не совпадает; либо аккаунт заблокирован после подтверждения личности. На публичных challenge-запросах допустим только origin_not_allowed.", object{
			"origin":  example("origin_not_allowed", "Origin is not allowed"),
			"csrf":    example("csrf_invalid", "Invalid CSRF token"),
			"account": example("account_forbidden", "Account access is forbidden"),
		}),
		"InvalidProfileRequest":   errorResponse("Некорректный запрос профиля, пустой PATCH или превышен предел тела.", object{"invalidRequest": example("invalid_request", "Invalid request")}),
		"ImageNotFound":           errorResponse("Изображение недоступно.", object{"notFound": example("not_found", "Image not found")}),
		"ProfileNotFound":         errorResponse("Профиль отсутствует.", object{"notFound": example("not_found", "Profile not found")}),
		"UnsupportedMediaType":    errorResponse("Требуется application/json.", object{"unsupported": example("unsupported_media_type", "Expected application/json")}),
		"Conflict":                errorResponse("Конфликт состояния после подтверждения владения аккаунтом/авторизации: например, восстановление уже недопустимо или параллельно изменился lifecycle. Не используется для публичного запроса challenge.", object{"conflict": example("account_state_conflict", "Account state does not allow this operation")}),
		"TooManyRequests":         limited,
		"VerificationRateLimited": verificationLimited,
		"InternalError":           errorResponse("Непредвиденная внутренняя ошибка без SQL, ключей Redis, токенов и stack trace.", object{"internal": example("internal_error", "Internal server error")}),
		"Unavailable":             unavailable,
	}
}
