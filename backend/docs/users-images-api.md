# REST-контракты Users и Images

Маршруты Users и Images подключены и включены в [OpenAPI](openapi.json). [Хранение и жизненный цикл](users-images.md) · [Соглашения Auth и Accounts](auth-accounts-api.md)

| Метод и путь | Запрос | Успех | Доступ |
| --- | --- | --- | --- |
| `GET /api/v1/users/me` | Без тела | `200` ProfileResponse | Access Cookie |
| `PATCH /api/v1/users/me` | PatchProfileRequest | `200` ProfileResponse после обновления | Access Cookie и `X-CSRF-Token` той же сессии |
| `GET /api/v1/images/{id}` | Ненулевой UUID в пути, без тела | `200` байты изображения | Публичный доступ для `public` + `ready`. Для `private` требуется бизнес-проверка, поэтому до её реализации выдача закрыта |

## Users

Access Cookie — существующая `access_token`. Оба маршрута используют проверку серверной сессии и текущего состояния аккаунта. ID профиля берётся из авторизованного principal. PATCH использует общие проверки Origin и CSRF. При отсутствии Origin применяется действующее правило Referer. Ответы Users и ошибки возвращаются с `Cache-Control: no-store`.

### PatchProfileRequest

Тело — один JSON-объект с `Content-Type: application/json`. Допустимы только поля из таблицы. Для каждого поля отсутствующий ключ оставляет значение прежним, явный `null` записывает SQL `NULL`, строка проходит нормализацию и валидацию. Пустой объект `{}` отклоняется с `400 invalid_request`. Типы кроме строки и `null`, неизвестные поля и лишнее JSON-значение отклоняются. Все изменения применяются атомарно после проверки всего запроса.

| Поле | Тип | Предлагаемая валидация строки |
| --- | --- | --- |
| `first_name`, `last_name`, `middle_name` | `string ⎮ null` | 1–100 кодовых точек Unicode после trim |
| `phone` | `string ⎮ null` | Строка E.164, `+` и до 15 цифр, первая цифра ненулевая. Пробелы внутри, скобки и дефисы недопустимы |
| `telegram` | `string ⎮ null` | 5–32 ASCII-символа по `^[A-Za-z0-9_]{5,32}$`, без префикса `@` |

Для всех строк отклоняются управляющие символы Unicode, в том числе по краям исходного значения. Внешние пробельные символы удаляются, пустой результат отклоняется. Обязательность имени и телефона проверяет Orders при checkout.

```json
{"first_name":"Анна","middle_name":null,"phone":"+79991234567"}
```

В этом запросе `last_name` и `telegram` сохраняют текущие значения.

### ProfileResponse

JSON-объект всегда содержит все восемь полей. `id` — строка UUID, `created_at` и `updated_at` — строки RFC 3339 UTC, пять персональных полей — строки или `null`. Данные Accounts остаются в `AccountResponse`.

```json
{
  "id": "019b4870-7c00-7000-8000-000000000001",
  "first_name": "Анна",
  "last_name": null,
  "middle_name": null,
  "phone": "+79991234567",
  "telegram": null,
  "created_at": "2026-12-23T09:00:00Z",
  "updated_at": "2026-12-28T10:00:00Z"
}
```

## Images

`GET /api/v1/images/{id}` доступен анонимно для `public` + `ready`. Отсутствующая запись, `pending`, `deleted` и `private` возвращают одинаковый `404 not_found`. Доступ к `private` требует будущих бизнес-проверок Catalog и Chat.

Успешный ответ передаёт двоичный поток. `Content-Type` содержит проверенный MIME `image/jpeg` или `image/png`, `Content-Length` содержит проверенный размер. Ответ имеет `X-Content-Type-Options: nosniff` и `Cache-Control: no-store`. Ошибки также возвращают `Cache-Control: no-store`.

Некорректный или нулевой UUID даёт `400 invalid_request`. Отсутствие объекта S3 при доступной записи `ready`, несовпадение метаданных и отказ S3 в доступе дают `500 internal_error`. Недоступность зависимости и таймаут до начала передачи дают `503 service_unavailable`. Сбой или преждевременный EOF во время передачи обрывают поток. Клиент должен считать такой ответ неполным, даже если успел получить статус `200`.

## Ошибки

Используется существующий JSON-формат `httpresponse.Error` с полями `code` и `message`. Клиент ветвится по `code`. Сообщения не включают персональные значения, токены и детали PostgreSQL, Redis или S3.

```json
{"code":"invalid_request","message":"Invalid request"}
```

| HTTP | Code | Применение |
| --- | --- | --- |
| 400 | `invalid_request` | Неверный или нулевой UUID Images, тело в Users GET, некорректный JSON или поля PATCH, превышение лимита тела PATCH в 4096 байт |
| 401 | `unauthorized` | Users без действующей access cookie и сессии либо с удалённым или анонимизированным аккаунтом |
| 403 | `account_forbidden` | Users для установленной личности с заблокированным аккаунтом |
| 403 | `origin_not_allowed` | PATCH с недопустимым Origin или Referer |
| 403 | `csrf_invalid` | PATCH без корректного CSRF той же сессии |
| 404 | `not_found` | Профиль отсутствует у авторизованного аккаунта или запрошенное изображение недоступно |
| 415 | `unsupported_media_type` | PATCH без `Content-Type: application/json` |
| 500 | `internal_error` | Непредвиденная ошибка или нарушение инварианта, например отсутствующий объект для доступной записи `ready` |
| 503 | `service_unavailable` | Временная недоступность нужной зависимости |
