# REST-контракты Auth и Accounts

Статус: **план API v1**, handlers и бизнес-логика отсутствуют. Все операции помечены
`x-implementation-status: planned` в [OpenAPI](openapi.json).
Архитектурные инварианты и хранение описаны в [auth-accounts.md](auth-accounts.md).

Машиночитаемый источник контракта — существующий генератор `internal/docs.WriteSpec`:
`auth_accounts.go` описывает операции, `auth_accounts_schemas.go` — DTO, ошибки и security.
`make docs` из `backend` генерирует `docs/openapi.json`; вручную этот JSON не редактируется.
Спецификация не зависит от регистрации handlers и не требует загрузки `.env` или подключения к сервисам.
DTO на этом этапе — `components.schemas`; неиспользуемые runtime-структуры и handlers ради документации не создаются.

## Общие правила

- Тела запросов/ответов — `application/json`, один JSON object. Неизвестные, отсутствующие обязательные и `null` поля отклоняются.
- В операциях «без тела» тело должно отсутствовать, в том числе не допускается `{}`.
- Успешный `204` не содержит тела: ни `{}`, ни `null`. Пустого response DTO нет.
- Все ответы Auth/Accounts, включая ошибки и `204`, имеют `Cache-Control: no-store`.
- JWT передаются **только** cookies. Ни JSON, ни Authorization/header CSRF не являются транспортом JWT этого API.
- Каждый защищённый запрос проверяет серверную сессию и актуальное состояние аккаунта.
- Браузерные POST/DELETE требуют Origin из явного allowlist; отсутствующий/null Origin не принимается автоматически.
  Небраузерные клиенты и параметры CORS ещё требуют согласования.

## Маршруты

Здесь Access/Refresh означают соответствующую cookie и действующую сессию; CSRF — `X-CSRF-Token` той же сессии.
Если access отсутствует/истёк, только logout и csrf допускают указанный fallback на текущий refresh.

| Метод и путь | operationId | Запрос | Успех | Доступ |
| --- | --- | --- | --- | --- |
| `POST /api/v1/auth/register` | `authRegister` | EmailRequest | `202` ChallengeResponse | Публичный; Origin, лимиты, cooldown |
| `POST /api/v1/auth/login` | `authLogin` | EmailRequest | `202` ChallengeResponse | Публичный; те же проверки |
| `POST /api/v1/auth/verify` | `authVerify` | OTPVerificationRequest | `200` VerifyResponse + две Set-Cookie | Публичный; Origin, challenge register/login/restore, лимиты |
| `POST /api/v1/auth/refresh` | `authRefresh` | Без тела | `204` + две новые Set-Cookie | Refresh **и** CSRF; access не требуется |
| `POST /api/v1/auth/logout` | `authLogout` | Без тела | `204` + очистка двух cookies | (Access **или** текущий Refresh) **и** CSRF |
| `GET /api/v1/auth/csrf` | `authCSRF` | Без тела | `200` CSRFResponse | Access **или** текущий Refresh; CSRF-заголовок не нужен |
| `GET /api/v1/accounts/me` | `accountsMe` | Без тела | `200` AccountResponse | Access |
| `POST /api/v1/accounts/me/delete` | `accountsRequestDelete` | Без тела | `202` ChallengeResponse | Access **и** CSRF; OTP отправляется на email аккаунта |
| `DELETE /api/v1/accounts/me` | `accountsConfirmDelete` | OTPVerificationRequest | `204` + очистка двух cookies | Access **и** CSRF; delete challenge того же аккаунта и сессии |
| `POST /api/v1/accounts/restore` | `accountsRestore` | EmailRequest | `202` ChallengeResponse | Публичный; завершение через auth/verify, назначение restore |

Register/login/restore всегда возвращают одинаковый успешный статус и форму challenge, включая неподходящий сценарий:
существующий/неизвестный/заблокированный/удалённый аккаунт не различаются ответом.
Challenge для неподходящего сценария не отправляет OTP и не выдаёт сессию.
Это `202 Accepted`, а не обещание доставки письма.
Cooldown и email/IP limits применяются без проверки существования аккаунта.
Нельзя вернуть `409 email_exists` или только для существующего адреса показать сбой Mail Provider через `503`.
Инфраструктурный `503` на этих endpoint допустим как единая ошибка доступности, не зависящая от наличия аккаунта;
детали индивидуальной доставки остаются внутренними.

Verify принимает только challenge, назначение хранится на сервере. Для register аккаунт создаётся после OTP;
для login проверяется существующий, для restore восстанавливается исходный UUID в пределах срока.
Успех сразу возвращает account и CSRF. Delete challenge погашается только в `DELETE /accounts/me`.

GET csrf при отсутствующем/истёкшем access проверяет подпись/срок **текущего** refresh, его хеш,
сессию и разрешённое состояние аккаунта. Возвращается существующий CSRF без ротации JWT и продления сессии.
Ответ не доступен чужому origin через CORS и не кешируется.

Logout не является безусловным выходом без авторизации: недействительная сессия даёт `401`.
Confirm delete возвращает `204` после soft delete и завершения отзыва **всех** сессий.
Если PostgreSQL уже зафиксировал удаление, а Redis недоступен, возможен `503`: доступ остаётся запрещённым,
сервер обязан повторять очистку; повтор HTTP-запроса может получить `401`, а не `204`.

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
| 429 | `rate_limited` | Cooldown или превышен лимит запросов/отправок; обязательно Retry-After |
| 500 | `internal_error` | Непредвиденная внутренняя ошибка |
| 503 | `service_unavailable` | Нужная зависимость недоступна; fail closed, без внутренних подробностей |

Полный набор допустимых HTTP responses указан отдельно для каждой операции в OpenAPI.
При `429` заголовок `Retry-After` — положительное целое число секунд, например `Retry-After: 60`.
Если сработали несколько ограничений, вернуть максимум оставшихся задержек с округлением вверх.
Один `429` не означает, что срок действия challenge продлён.

При `401` из-за недействительного refresh/отозванной сессии cookies очищаются.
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
Срок cookies не должен превышать срок JWT; при дробной конфигурации округление срока cookie вниз, JWT не выдаётся на нулевой срок.
Минимальную точность TTL перед реализацией нужно согласовать, поскольку config допускает положительные доли секунды.
Logout, успешное удаление и недействительная сессия очищают cookies с теми же Path/Domain и `Max-Age=0`.
В development Secure соответствует `AUTH_COOKIE_SECURE` (по умолчанию false).

Схемы `AccessCookie` и `RefreshCookie` — `type: apiKey`, `in: cookie` с указанными именами.
`CSRFToken` — `type: apiKey`, `in: header`, `name: X-CSRF-Token`.
Один объект security означает AND, несколько объектов — OR; поэтому logout имеет две альтернативы,
но каждая требует CSRF. У публичных операций явно `security: []`.
Это соответствует [OpenAPI 3.0.3](https://spec.openapis.org/oas/v3.0.3.html#security-requirement-object).
Cookie authentication в браузерном Swagger UI не заменяет настоящий клиентский CSRF-flow;
модель описывается согласно [Cookie Authentication](https://swagger.io/docs/specification/v3_0/authentication/cookie-authentication/).

## Противоречия и границы текущего этапа

- Контракт v1 фиксирует 6 цифр, конфиг допускает `AUTH_OTP_LENGTH=7/8`. Реализация должна запретить несовместимый запуск
  либо сначала версионировать контракт; молча принимать 7/8 нельзя. Здесь конфиг не меняется.
- Контракт фиксирует SameSite=Lax, конфиг разрешает strict/none. До реализации закрепить `AUTH_COOKIE_SAME_SITE=lax`
  для этого контракта или явно пересмотреть документацию.
- Политика удаления — 168h, SQL требует минимум 168h, а конфиг принимает любое положительное время;
  расхождение описано в архитектуре и остаётся нерешённым.
- Origin allowlist/IP limits ещё не заданы в конфиге; реальные JWT, session/OTP repositories и Mail Provider отсутствуют.
- AccountResponse не дублирует профиль Users; SQL enum `blocked` не означает, что такой аккаунт можно авторизовать.

В этом этапе не добавляются handlers, repositories, middleware, JWT-код или зависимости.
