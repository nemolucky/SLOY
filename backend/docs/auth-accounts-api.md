# REST-контракты Auth и Accounts

Все десять маршрутов API v1 подключены. [OpenAPI](openapi.json) описывает зарегистрированные операции.
Архитектурные инварианты и хранение описаны в [auth-accounts.md](auth-accounts.md).

Машиночитаемый источник контракта — существующий генератор `internal/docs.WriteSpec`:
`auth_accounts.go` описывает операции, `auth_accounts_schemas.go` — DTO, ошибки и security.
`make docs` из `backend` генерирует `docs/openapi.json`; вручную этот JSON не редактируется.
Спецификация не зависит от регистрации handlers и не требует загрузки `.env` или подключения к сервисам.
JSON DTO используются handlers из общего пакета `internal/transport/httpdto`.

## Общие правила

- Тела запросов/ответов — `application/json`, один JSON object. Неизвестные, отсутствующие обязательные и `null` поля отклоняются.
- В операциях «без тела» тело должно отсутствовать, в том числе не допускается `{}`.
- Успешный `204` не содержит тела: ни `{}`, ни `null`. Пустого response DTO нет.
- Все ответы Auth/Accounts, включая ошибки и `204`, имеют `Cache-Control: no-store`.
- JWT передаются **только** cookies. Ни JSON, ни Authorization/header CSRF не являются транспортом JWT этого API.
- Каждый защищённый запрос проверяет серверную сессию и актуальное состояние аккаунта.
- Для POST и DELETE проверяется Origin из явного allowlist. При отсутствии Origin проверяется origin из Referer.
  Origin со значением `null` и запрос без обоих заголовков отклоняются.

## Маршруты

Здесь Access/Refresh означают соответствующую cookie и действующую сессию; CSRF — `X-CSRF-Token` той же сессии.
Refresh и Logout работают по refresh cookie независимо от access. GET CSRF переходит на текущий refresh при отсутствующем или истёкшем access.

| Метод и путь | operationId | Запрос | Успех | Доступ |
| --- | --- | --- | --- | --- |
| `POST /api/v1/auth/register` | `authRegister` | EmailRequest | `200` ChallengeResponse | Публичный; Origin, лимиты, cooldown |
| `POST /api/v1/auth/login` | `authLogin` | EmailRequest | `200` ChallengeResponse | Публичный; те же проверки |
| `POST /api/v1/auth/verify` | `authVerify` | OTPVerificationRequest | `200` VerifyResponse + две Set-Cookie | Публичный; Origin, challenge register/login/restore, лимиты |
| `POST /api/v1/auth/refresh` | `authRefresh` | Без тела | `204` + две новые Set-Cookie | Refresh **и** CSRF; access не требуется |
| `POST /api/v1/auth/logout` | `authLogout` | Без тела | `204` + очистка двух cookies | Refresh **и** CSRF; access не требуется |
| `GET /api/v1/auth/csrf` | `authCSRF` | Без тела | `200` CSRFResponse | Access **или** текущий Refresh; CSRF-заголовок не нужен |
| `GET /api/v1/accounts/me` | `accountsMe` | Без тела | `200` AccountResponse | Access |
| `POST /api/v1/accounts/me/delete` | `accountsRequestDelete` | Без тела | `202` ChallengeResponse | Access **и** CSRF; OTP отправляется на email аккаунта |
| `DELETE /api/v1/accounts/me` | `accountsConfirmDelete` | OTPVerificationRequest | `204` + очистка двух cookies | Access **и** CSRF; delete challenge того же аккаунта и сессии |
| `POST /api/v1/accounts/restore` | `accountsRestore` | EmailRequest | `202` ChallengeResponse | Публичный; завершение через auth/verify, назначение restore |

Register/login/restore всегда возвращают одинаковый успешный статус и форму challenge, включая неподходящий сценарий:
существующий/неизвестный/заблокированный/удалённый аккаунт не различаются ответом.
Challenge для неподходящего сценария не отправляет OTP и не выдаёт сессию.
Успешная выдача challenge не гарантирует доставку письма. Cooldown и email/IP limits применяются
до проверки существования аккаунта. При недоступности зависимости возвращается безопасная ошибка без деталей доставки.

Verify принимает только challenge, назначение хранится на сервере. Для register аккаунт создаётся после OTP;
для login проверяется существующий, для restore восстанавливается исходный UUID в пределах срока.
Успех сразу возвращает account и CSRF. Delete challenge погашается только в `DELETE /accounts/me`.

GET csrf при отсутствующем/истёкшем access проверяет подпись/срок **текущего** refresh, его хеш,
сессию и разрешённое состояние аккаунта. Возвращается существующий CSRF без ротации JWT и продления сессии.
Ответ не доступен чужому origin через CORS и не кешируется.

Logout возвращает `401` при отсутствующем, недействительном или истёкшем refresh. При действующем refresh и уже отозванной сессии повторный Logout возвращает `204`.
Confirm delete возвращает `204` после подтверждённого soft delete. Ошибка последующего отзыва сессий
логируется, а доступ остаётся запрещённым по данным PostgreSQL. ConfirmDelete очищает access и refresh cookies через общий Cookie Manager. До будущего восстановления нужно гарантировать отзыв старых сессий.

## DTO и валидация

| Схема | Обязательные поля и ограничения |
| --- | --- |
| EmailRequest | `email: string`: один ASCII email до 254 байт после trim, без display name/внутренних пробелов; нормализовать lower-case; синтаксис не доказывает доставляемость |
| OTPVerificationRequest | `challenge_id: string(uuid)`; `code: string` по `^[0-9]{6}$`, длина ровно 6; число вместо строки недопустимо |
| ChallengeResponse | `challenge_id: string(uuid)`, `expires_in: integer >= 1`, `resend_after: integer >= 0`; оба времени в секундах, остаток округляется вверх |
| AccountResponse | `id: string(uuid)`, `email: string(email)`, `role: customer\|admin`, `status: active\|blocked`, `created_at`, `updated_at`: RFC 3339 UTC |
| VerifyResponse | `account: AccountResponse`, `csrf_token: непустая string`; полей access/refresh нет |
| CSRFResponse | `csrf_token: непустая string` |
| ErrorResponse | `code: string` из стабильного перечня ниже, `message: непустая string` |

Enum и имена AccountResponse соответствуют [auth.accounts](../migrations/20261221201314_sloy_accounts.sql).
При успешных verify/me аккаунт должен быть active, без deleted_at/anonymized_at.
В SQL email допускает NULL после анонимизации; такой аккаунт не доступен через этот API, поэтому в AccountResponse email не nullable.
Профиль, имя/фамилия и поля удаления не добавляются в DTO.

Срок challenge берётся из `AUTH_OTP_TTL`, cooldown — из `AUTH_OTP_RESEND_INTERVAL`;
значения в примерах — **defaults** 300 и 60 секунд, не константы runtime.
Часовой лимит — `AUTH_OTP_MAX_SENDS_PER_HOUR=5`, попытки — `AUTH_OTP_MAX_ATTEMPTS=5`.
`resend_after=0` не отменяет часовой лимит; при нём возвращается `429` с Retry-After.
Неверный/истёкший/неизвестный/погашенный OTP, неверное назначение и исчерпание попыток дают единый `400 invalid_otp`.
Отдельное ограничение частоты verify может дать `429`.

Примеры EmailRequest и ChallengeResponse для register/login/restore (и ответа request delete):

```json
{"email":"owner@example.test"}
```

```json
{"challenge_id":"8c8f79c4-5c0e-4abe-89a8-6b69b367ab18","expires_in":300,"resend_after":60}
```

Verify и confirm delete используют один DTO с сохранением ведущего нуля:

```json
{"challenge_id":"8c8f79c4-5c0e-4abe-89a8-6b69b367ab18","code":"012345"}
```

Пример VerifyResponse (account без оболочки используется также для me):

```json
{
  "account": {
    "id": "019b4870-7c00-7000-8000-000000000001",
    "email": "owner@example.test",
    "role": "customer",
    "status": "active",
    "created_at": "2026-12-23T09:00:00Z",
    "updated_at": "2026-12-23T09:00:00Z"
  },
  "csrf_token": "example-csrf-token-not-a-credential"
}
```

```json
{"csrf_token":"example-csrf-token-not-a-credential"}
```

Примеры — фиктивные данные, не действующие credentials. Все примеры request/response также включены в OpenAPI schemas.

## Ошибки

В текущем демонстрационном transport ошибки — `http.Error` с plain text; единого JSON envelope нет.
Ни старые handlers, ни health этим заданием не меняются. Для будущих Auth/Accounts принят простой JSON-контракт:

```json
{"code":"invalid_otp","message":"Invalid or expired verification code"}
```

Клиент ветвится по `code`, не по `message`. Ответ не содержит SQL/Redis ошибки, email существующего аккаунта,
JWT, OTP, stack trace или внутренние идентификаторы инфраструктуры.

| HTTP | code | Применение |
| --- | --- | --- |
| 400 | `invalid_request` | Некорректный JSON/DTO/email/UUID/формат кода, неизвестные/null поля или тело там, где его быть не должно |
| 400 | `invalid_otp` | Проверка корректно оформленного challenge/кода неуспешна; причины не различаются |
| 401 | `unauthorized` | Нет допустимого JWT/сессии; JWT истёк/невалиден, сессия отозвана, аккаунт удалён либо повторён refresh |
| 403 | `origin_not_allowed` | Origin не разрешён; единственный вариант 403 для публичных запросов challenge |
| 403 | `csrf_invalid` | Нет CSRF или он не соответствует авторизующей сессии |
| 403 | `account_forbidden` | Блокировка аккаунта после установления личности; не возвращается при запросе challenge |
| 409 | `account_state_conflict` | Состояние изменилось/восстановление уже недопустимо после доказательства владения или авторизации; не на register/login/restore challenge |
| 429 | `rate_limited` | Cooldown или превышен лимит выдачи OTP; обязательно Retry-After |
| 429 | `rate_limit_exceeded` | Исчерпан общий или IP-бюджет Verify/ConfirmDelete; обязательно Retry-After |
| 500 | `internal_error` | Непредвиденная внутренняя ошибка |
| 503 | `service_unavailable` | Нужная зависимость недоступна; fail closed, без внутренних подробностей |

Полный набор допустимых HTTP responses указан отдельно для каждой операции в OpenAPI.
При `429` заголовок `Retry-After` — положительное целое число секунд, например `Retry-After: 60`.
Если сработали несколько ограничений, вернуть максимум оставшихся задержек с округлением вверх.
Срок challenge не продлевается при `429`. Исчерпание email-бюджета Verify/ConfirmDelete даёт нейтральный `400 invalid_otp` без расходования попытки самого challenge.

Ответы с ошибками не очищают cookies.
Истечение только access не должно уничтожать действующий refresh и возможность получить csrf.
Возврат `403` из-за отсутствующего CSRF/чужого Origin не должен сам по себе отзывать сессию.

## Cookies и OpenAPI security

| Cookie | Атрибуты | Max-Age по умолчанию |
| --- | --- | --- |
| `access_token` | HttpOnly; Secure в production; SameSite=Lax; Path=/api/v1; без Domain (host-only) | 900 секунд из AUTH_ACCESS_TTL |
| `refresh_token` | HttpOnly; Secure в production; SameSite=Lax; Path=/api/v1/auth; без Domain | 2592000 секунд из AUTH_REFRESH_TTL |

Verify и refresh устанавливают **два отдельных** заголовка Set-Cookie.
В OpenAPI имя заголовка одно, examples показывают каждую cookie отдельно; объединять их через запятую нельзя.
Refresh обновляет Max-Age и срок серверной сессии от текущего момента.
Cookie Manager использует фактический JWT exp и округляет Max-Age вниз до целых секунд. Если одному из токенов осталось меньше секунды, пара cookies не устанавливается.
Успешные Logout и ConfirmDelete очищают cookies с теми же Path/Domain и `Max-Age=0`.
В development Secure соответствует `AUTH_COOKIE_SECURE` (по умолчанию false).

Схемы `accessCookie` и `refreshCookie` — `type: apiKey`, `in: cookie` с указанными именами.
`csrfToken` — `type: apiKey`, `in: header`, `name: X-CSRF-Token`.
Один объект security означает AND, несколько объектов — OR. Refresh и Logout требуют refresh cookie и CSRF. GET CSRF допускает access или refresh cookie. У публичных операций явно `security: []`.
Это соответствует [OpenAPI 3.0.3](https://spec.openapis.org/oas/v3.0.3.html#security-requirement-object).
Cookie authentication в браузерном Swagger UI не заменяет настоящий клиентский CSRF-flow;
модель описывается согласно [Cookie Authentication](https://swagger.io/docs/specification/v3_0/authentication/cookie-authentication/).

## Настройки развёртывания

Запросы с cookie зависят от `AUTH_COOKIE_SECURE`, `AUTH_COOKIE_SAME_SITE` и `AUTH_ALLOWED_ORIGINS`.
При пустом allowlist изменяющие запросы отклоняются. Клиентский IP для OTP rate limit берётся из
`RemoteAddr`. За reverse proxy это адрес прокси, пока в сервере не настроен список доверенных прокси.
Email и IP-лимиты применяются при запросе challenge. Verify ограничивает число попыток для конкретного challenge.
