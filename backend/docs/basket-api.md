# Basket API Contracts — этап 27.3

## 1. Overview

Проект REST-контракта для авторизованной корзины. Реализация появится на следующих этапах. Текущая OpenAPI 3.0.3 содержит 26 операций под `/api/v1` и две health-операции. После подключения Basket ожидается 31 операция под `/api/v1`, 33 с health.

| Метод и путь | Operation ID | Вход | Успех |
|---|---|---|---|
| GET `/api/v1/basket` | `basketGet` | Без тела | 200 Basket |
| POST `/api/v1/basket/items` | `basketAddItem` | AddBasketItemRequest | 200 Basket |
| PATCH `/api/v1/basket/items/{product_id}` | `basketSetQuantity` | SetBasketQuantityRequest | 200 Basket |
| DELETE `/api/v1/basket/items/{product_id}` | `basketRemoveItem` | Без тела | 200 Basket |
| DELETE `/api/v1/basket` | `basketClear` | Без тела | 200 Basket |

Один Redis Hash `basket:<account_uuid>`, до 50 разных товаров, количество от 1 до 99, целые позиции в `piece/set`. UUID-ревизия относится ко всей корзине. TTL 30 суток обновляется только при содержательной мутации сохраняемого Hash. Пустое состояние ключа не имеет. Add увеличивает, Set устанавливает, Remove удаляет строку, Clear удаляет корзину. Актуальные цены и доступность даёт Catalog. Недоступные строки сохраняются. Checkout оформляет всю корзину, требует подтверждения при смене цены и после commit очищает её только по условию совпадения ревизии.

Отдельных HTTP-операций для badge, totals, revision, гостевой корзины, снимка Checkout и условной очистки нет. [Basket Architecture](basket-architecture.md) · [Basket Analysis](basket-analysis.md) · [OpenAPI](openapi.json) · [Go Style](go-style-guide.md)

## 2. Authentication and Authorization

GET использует существующий Authenticate. Порядок для мутаций — Origin protection → Authenticate → CSRF protection. Origin/Referer проверяет действующий allowlist. Authenticate требует действительную Access Cookie, серверную сессию и пригодный к авторизации аккаунт. CSRF — существующий `X-CSRF-Token` для текущей сессии. Сохраняются существующие roles customer и admin без дополнительного требования customer-only.

Account ID всегда берётся из Auth Principal. DTO, query, path и пользовательские заголовки не могут выбрать владельца. Корзина привязана к UUID аккаунта. Отсутствующая, истёкшая или отозванная сессия, невалидная Access Cookie и удалённый или анонимизированный аккаунт дают 401 `unauthorized`. Подтверждённый заблокированный аккаунт даёт 403 `account_forbidden`. Недоверенный Origin и неверный CSRF дают отдельные 403. При сбое авторизации из-за Redis запрос завершается 503 без обращения к Basket. Для ответов, включая ошибки, использовать `Cache-Control: no-store`. [Router](../internal/app/router.go) · [Authenticate](../internal/modules/auth/usecase/authenticate.go) · [Auth/Accounts API](auth-accounts-api.md)

## 3. Revision Header

Обязателен для всех четырёх мутаций. На GET заголовок не читается для принятия решения.

```http
X-Basket-Revision: aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa
X-Basket-Revision: empty
```

Это два альтернативных примера. Клиент посылает ровно одну строку заголовка и ровно одно значение. `empty` в нижнем регистре представляет expected null. Непустая ревизия передаётся каноническим lowercase UUID с дефисами, 36 символов, ненулевое значение. Применяется значение, полученное от HTTP-парсера после разбора OWS на границах заголовка. Внутренние пробелы, CSV/несколько значений, повтор заголовка независимо от регистра имени, пустое значение, `null`, `*`, quoted UUID, URN и nil UUID отклоняются. Для дубликатов проверять все значения, одного `Header.Get` недостаточно.

Missing/invalid precondition — 400 `invalid_request`. В Redis expected empty совпадает только с отсутствующим ключом. Expected UUID сравнивается со stored UUID. Несовпадение — 409 `basket_revision_conflict` без правки и продления TTL. CAS выполняется перед определением no-op на Redis-границе. Ревизия возвращается в JSON, для пустой корзины — `null`. Header `empty` не различает истории разных пустых состояний. ETag для enriched Basket не вводится: Catalog может поменяться без изменения ревизии.

## 4. DTOs

Прикладные DTO ниже описаны как JSON. Все перечисленные поля ответа присутствуют, включая nullable поля.

| Basket field | Тип и ограничения |
|---|---|
| `revision` | UUID string или null, null только при пустой корзине |
| `items` | BasketItem[], 0–50, неповторяющиеся product IDs, сортировка canonical UUID ASC |
| `total_quantity` | integer 0–4950, сумма quantity всех строк |
| `subtotal_price` | integer int64 0–9007199254740991 или null, в копейках |
| `can_checkout` | boolean |
| `checkout_blockers` | array без повторов, значения и порядок в §11, пустой список допустим |

| BasketItem field | Тип и ограничения |
|---|---|
| `product_id` | Ненулевой UUID string, canonical lowercase |
| `title` | string или null |
| `unit` | `piece`, `set` или null |
| `unit_price` | integer int64, 1–9007199254740991, или null |
| `quantity` | integer 1–99 |
| `total_price` | integer int64, 1–9007199254740991, или null |
| `image_id` | Ненулевой UUID string или null |
| `is_available` | boolean |

Доступная строка получает актуальные title, unit, unit price и main image ID Catalog. Overflow может обнулить только вычисленную сумму строки. Недоступная строка сохраняет ID и quantity, `is_available=false`, остальные поля равны null. Локализованную заглушку строит frontend. Hidden metadata не записываются в Redis и не выдаются через Basket.

| Request DTO | Обязательные поля |
|---|---|
| AddBasketItemRequest | `product_id`: ненулевой canonical UUID string, `quantity`: integer 1–99 |
| SetBasketQuantityRequest | `quantity`: integer 1–99 |

### Валидация запросов

Query parameters отсутствуют на всех пяти маршрутах. Неизвестные поля, включая account ID, отклоняются. Для POST/PATCH использовать `application/json`, допускаются поддерживаемые существующим `IsJSON` параметры media type. Локальный лимит 1 KiB после чтения, типовое компактное тело Add около 67 байт, Set меньше 20. Лимит покрывает пробельное форматирование с запасом. Неподдерживаемый тип — 415, превышение лимита — 400 `invalid_request` в проектируемом Basket-контракте. Глобальные лимиты не меняются.

Принимать один UTF-8 JSON object. Отклонять malformed JSON, второй документ, неизвестные, повторные и неверно написанные ключи, отсутствие и null у обязательных полей. Сопоставлять точные декодированные имена ключей до typed decode по примеру Catalog, чтобы избежать case-insensitive matching стандартного Go decoder. Quantity принимается только как целочисленный JSON token из десятичных цифр, без дроби, экспоненты, строки и знака. Проверять UUID через парсинг и точное каноническое представление. Валидный объект с полем неверного типа или значения получает `invalid_product_id` либо `invalid_quantity`. Структурная ошибка, null или отсутствующее обязательное поле — `invalid_request`.

На GET/DELETE данные тела запрещены, включая JSON `{}`, `null` и пробельные байты. При неизвестной длине проверять отсутствие данных ограниченным чтением до первого байта или EOF в рамках request deadline. `Content-Type` без тела не делает JSON обязательным. Тело, path и headers валидируются после middleware, до вызова бизнес-операции. [Strict Catalog parsing](../internal/modules/catalog/transport/http/request.go) · [Shared HTTP request helpers](../internal/transport/httprequest/request.go)

## 5. GET Basket

Прочитать атомарный Redis snapshot. Для непустого снимка обогатить строки одним batch Catalog и вычислить суммы. GET не создаёт ключ, не меняет ревизию и не продлевает TTL. Пустой ответ не вызывает Catalog.

```json
{"revision":null,"items":[],"total_quantity":0,"subtotal_price":0,"can_checkout":false,"checkout_blockers":["empty_basket"]}
```

## 6. POST AddItem

```http
POST /api/v1/basket/items
Content-Type: application/json
X-Basket-Revision: empty

{"product_id":"11111111-1111-4111-8111-111111111111","quantity":2}
```

Пример включает прикладные заголовки, авторизационные cookies, Origin и CSRF передаются согласно §2. Delta 1–99. До Redis-записи проверить текущую доступность в Catalog. При недоступности вернуть 409, корзину не менять. При отказе Catalog вернуть 503 до записи. Redis проверяет CAS, distinct limit для новой строки и результирующее quantity для существующей. Предварительный отказ Catalog может наступить раньше Redis CAS. Принятый Add меняет ревизию и TTL. Возвращается 200 Basket как при создании первой позиции, так и при инкременте.

```json
{
  "revision":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
  "items":[{
    "product_id":"11111111-1111-4111-8111-111111111111",
    "title":"Медовик","unit":"piece","unit_price":150000,"quantity":2,
    "total_price":300000,"image_id":"22222222-2222-4222-8222-222222222222","is_available":true
  }],
  "total_quantity":2,"subtotal_price":300000,"can_checkout":true,"checkout_blockers":[]
}
```

## 7. PATCH SetQuantity

`PATCH /api/v1/basket/items/{product_id}`, тело `{"quantity":3}`. Устанавливает абсолютное количество существующей строки. При совпавшей ревизии отсутствующая позиция даёт 404 `basket_item_not_found`. Значение 0 запрещено. Для удаления используется DELETE.

Доступному товару можно увеличить или уменьшить количество. Для unavailable разрешены уменьшение и удаление через DELETE. Увеличение unavailable даёт 409 `product_unavailable`. При равном количестве CAS всё равно проверяется, затем возвращается 200 с текущим представлением этого снимка. Ревизия и TTL остаются прежними. При применении политики UseCase сверяет количество в снимке той же ревизии, Catalog lookup нужен перед увеличением, Redis CAS проверяет неизменность предпосылки. Для итогового ответа действует обогащение из §13.

## 8. DELETE RemoveItem

`DELETE /api/v1/basket/items/{product_id}`, без тела, обязательный `X-Basket-Revision`. Можно удалить недоступную строку. При matching revision и отсутствующем товаре — идемпотентный no-op с 200. Stale revision — 409 даже при отсутствующей позиции. После удаления последней строки Redis key удаляется, возвращается пустой DTO. Удаление непоследней строки меняет ревизию и продлевает TTL.

## 9. DELETE ClearBasket

`DELETE /api/v1/basket`, без тела, обязательный `X-Basket-Revision`. Совпавшая непустая корзина удаляется атомарно. Отсутствующий ключ с expected `empty` — 200 empty Basket, ключ не создаётся. Несовпадение — 409. Публичная операция никогда не выполняет unconditional DEL.

## 10. Monetary Calculations

Денежные значения — копейки, `int64`, без `float64`. Перед вычислением `unit_price × quantity` проверяется `price <= MaxInt64 / quantity`, перед добавлением строки к итогу — `line <= MaxInt64 - subtotal`. Каждое отправляемое число проверяется также по `9007199254740991`. Для неотрицательных значений допустимо сразу проверять меньший предел.

`unit_price` сохраняет валидную цену Catalog. Если строка не помещается в допустимый диапазон, `total_price=null` для этой строки и `subtotal_price=null`. Если переполнен только итог, корректные line totals сохраняются. Корзина остаётся доступной для чтения и правок. Уменьшение, Remove, Clear позволяют восстановить валидное состояние. Oversized amount не является причиной отменять уже принятую Redis-мутацию.

## 11. Checkout Readiness

Blockers в фиксированном порядке `empty_basket`, `unavailable_items`, `amount_overflow`. `empty_basket` появляется только для пустого списка и стоит отдельно. Два других могут появляться одновременно, если есть unavailable строки и безопасный денежный предел превышен на доступных строках или в их сумме. Неизвестная цена unavailable строки сама по себе не означает overflow.

`subtotal_price=0` для пустой корзины. При любой unavailable строке или amount overflow — null. Остальное время subtotal — точная сумма. `can_checkout = len(checkout_blockers) == 0`. Это предварительная готовность всей корзины. Orders проверяет профиль, доставку, актуальный Catalog и подтверждение цены.

Пример недоступной строки и валидной ревизии.

```json
{
  "revision":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
  "items":[{
    "product_id":"11111111-1111-4111-8111-111111111111",
    "title":null,"unit":null,"unit_price":null,"quantity":2,
    "total_price":null,"image_id":null,"is_available":false
  }],
  "total_quantity":2,"subtotal_price":null,"can_checkout":false,
  "checkout_blockers":["unavailable_items"]
}
```

## 12. Error Contract

Существующий JSON envelope `{"code":"…","message":"…"}` через `httpresponse.Error`. Клиент ветвится по code. Сообщения безопасны и не включают Redis keys, SQL, Lua, credentials, connection details или hidden metadata.

| HTTP | Code | Причина |
|---|---|---|
| 400 | `invalid_request` | Malformed/oversized JSON, неверная структура, query/body там, где их нет, missing/invalid revision |
| 400 | `invalid_product_id` | Не канонический, нулевой или некорректный product ID в корректной структуре/path |
| 400 | `invalid_quantity` | Некорректный тип, лексическая форма или диапазон quantity |
| 401 | `unauthorized` | Нет действующей авторизации |
| 403 | `account_forbidden`, `origin_not_allowed`, `csrf_invalid` | Текущие Auth middleware outcomes |
| 404 | `basket_item_not_found` | Set для отсутствующей строки при совпавшей ревизии |
| 409 | `basket_product_limit_exceeded` | Add новой позиции при 50 существующих при совпавшей ревизии |
| 409 | `basket_quantity_limit_exceeded` | Add даёт итог выше 99 |
| 409 | `product_unavailable` | Add или увеличение unavailable |
| 409 | `basket_revision_conflict` | CAS не совпал |
| 415 | `unsupported_media_type` | POST/PATCH с неподдерживаемым Content-Type |
| 500 | `basket_corrupted` | Обнаружено некорректное сохранённое состояние до изменения |
| 500 | `internal_error` | Неожиданная ошибка до записи, без отдельной безопасной классификации |
| 503 | `basket_redis_unavailable` | Сбой хранилища при чтении или достоверный отказ до записи. Auth middleware при собственном сбое сохраняет `service_unavailable`. |
| 503 | `basket_catalog_unavailable` | Отказ Catalog при GET, до мутации или при обогащении подтверждённого no-op |
| 503 | `basket_mutation_outcome_unknown` | Команда могла примениться, подтверждения нет |
| 503 | `basket_mutation_committed_view_unavailable` | Redis подтвердил эффективную мутацию, итоговое представление временно недоступно |

Если HTTP context закрыт, тело может не дойти. Для timeout/cancellation после возможной отправки Redis-команды клиент применяет unknown outcome. Известный отказ, например проверка CAS внутри Lua, остаётся бизнес-ошибкой. Runtime error Redis после возможной первой записи не даёт основания объявить откат. [Shared error envelope](auth-accounts-api.md#ошибки) · [HTTP response helpers](../internal/transport/httpresponse)

```json
{"code":"basket_revision_conflict","message":"Basket changed. Reload it before making another change."}
```

```json
{"code":"basket_mutation_outcome_unknown","message":"The basket may have changed. Reload it before making another change."}
```

```json
{"code":"basket_mutation_committed_view_unavailable","message":"The basket changed, but its updated view is temporarily unavailable."}
```

## 13. Mutation Failure Semantics

| Наблюдение | HTTP и действия клиента |
|---|---|
| Команда отклонена | Обычный код валидации, CAS, бизнес-правила или достоверная ошибка до записи. Эта попытка не меняла revision/TTL. При конфликте нужен GET. |
| Исход неизвестен | 503 `basket_mutation_outcome_unknown` при доступном ответе. При обрыве применяется та же политика. Перечитать корзину, сообщить, что изменение могло примениться. |
| Redis подтвердил изменение, Catalog не дал итоговую проекцию | 503 `basket_mutation_committed_view_unavailable`. Изменение состоялось, TTL и ревизия уже изменены либо ключ удалён. Клиент перечитывает GET без повторной записи. |
| Redis подтвердил no-op, обогащение недоступно | 503 `basket_catalog_unavailable`, подтверждённого изменения state нет. |
| Redis и обогащение успешны | 200 Basket на базе снимка из результата Lua. |

Непустой результат обогащается одним Catalog batch по IDs из самого атомарного результата мутации. Пустой результат возвращается без Catalog. Поздняя мутация может опередить HTTP-ответ. Ответ привязан к своему Redis snapshot и более позднему моменту чтения Catalog, а не к последней версии на момент доставки. HTTP 503 в этих случаях не инициирует автоматическое повторение Add. При ошибке UI использует code и новый GET, без отдельного error DTO с частичным snapshot.

Реализация 27.6 сохраняет отказы Redis, бизнес-отказы и unknown outcome с исходной категорией. После подтверждённой мутации ошибка обогащения доступна через `errors.As` как `*usecase.CommittedError` с результирующей ревизией и причиной. Подтверждённый no-op такого признака не получает. Ошибка `ErrCatalogUnavailable` сохраняет ошибку поставщика. Если Catalog ответил успешно, но нарушил контракт проекции, `ErrInvalidProjection` обозначает нарушение внутреннего контракта. Для чтения или до записи это внутренняя ошибка, после подтверждённой записи транспорт должен учитывать признак committed. [Basket UseCase](../internal/modules/basket/usecase)

## 14. Redis Retry Safety

Проверен фактически подключённый `go-redis/v9 v9.17.2` по `go.mod` и локальному исходнику. Текущий `pkg/redis.New` включает `ContextTimeoutEnabled`, MaxRetries оставляет нулём. В `options.go` 0 преобразуется в три повтора сверх первой попытки, -1 отключает повторы команды. По умолчанию dial 5 s, read/write 3 s, pool timeout 4 s. В `redis.go` baseClient повторяет команду после оценки `shouldRetry`. EOF, unexpected EOF, некоторые socket и pool timeout, LOADING, READONLY, TRYAGAIN и другие выбранные ошибки могут вызвать replay. Ошибки `context.Canceled` и `context.DeadlineExceeded` сами по себе не повторяются. Отправленная команда может завершиться при закрытом context. Повторы установки соединения до отправки бизнес-команды отделены от её исполнения.

`Script.Run` делает EVALSHA, затем EVAL при NOSCRIPT. В обычном клиенте оба вызова идут через retry loop. NOSCRIPT подтверждает, что именно этот EVALSHA не исполнил скрипт. Если SDK ранее уже повторял команду после потерянного ответа, заключительный NOSCRIPT не даёт гарантии о предыдущей отправке. С отключёнными повторами команд допустим EVAL fallback после достоверного NOSCRIPT в единственной попытке. При неопределённой доставке fallback запрещён.

| Состояние | Что гарантирует CAS |
|---|---|
| Commit A → B, ответ потерян, затем replay с A | При существующей B либо иной ненулевой ревизии replay конфликтует. Тот же candidate сохраняется для диагностики, но исчезает при дальнейшей правке или очистке. |
| Clear или последний Remove применился, ответ потерян | Повтор с исходной ненулевой ревизией конфликтует при пустой или новой корзине. Это не доказывает, какой запрос удалил ключ. |
| Add с expected empty применился, затем Clear или expiry, после чего SDK повторяет Add | Expected снова совпадает, корзина создаётся повторно. UUID candidate и атомарность Lua не закрывают ABA пустого состояния. |
| Потеря ответа без replay | Возврат unknown. UI перечитывает состояние, без автоматического Add retry. |

На текущем общем клиенте обычные `Eval/EvalSha/Script.Run` не дают гарантии «не повторять после возможной отправки». `Conn()` наследует опции и тот же механизм командных retries, `WithTimeout` меняет socket timeouts, а не MaxRetries. `Options()` предназначен для чтения. Простая замена на TxPipeline также недостаточна: закреплённый SDK разрешает повтор после ошибки записи pipeline, а неоднозначная socket write не гарантирует, что сервер не получил EXEC. Deadline сам по себе не различает «не отправили» и «не получили ответ».

**Retry safety blocker закрыт на 27.5 для проверенного standalone Redis 7.** Сетевой тест на Go `net.Conn` подтверждает запись через независимый клиент, выполняет конкурентный Clear и скрывает ответ. Для тёплого кэша наблюдается один EVALSHA. После SCRIPT FLUSH — один EVALSHA с NOSCRIPT и один EVAL. В обоих случаях Add возвращает `ErrMutationUnknown` и корзина остаётся пустой без автоматического replay. Сценарии повторены под race detector. Выделенный mutation client использует `MaxRetries: -1` и RESP2, общий клиент сохраняет прежнюю политику. Exactly-once не гарантируется. [Go module](../go.mod) · [Инициализация клиента](../pkg/redis/redis.go) · [Fault-injection tests](../internal/modules/basket/repository/redis_fault_test.go)

## 15. Catalog Integration Contract

Будущий Go-порт принадлежит Basket. Типы ниже описывают границу без реализации.

```go
type CatalogReader interface {
    LookupAvailable(ctx context.Context, ids []uuid.UUID) ([]AvailableProduct, error)
}

type AvailableProduct struct {
    ID          uuid.UUID
    Title       string
    UnitPrice   int64
    Unit        string // piece or set
    MainImageID uuid.UUID
}
```

Ограниченный вход 1–50 уникальных ненулевых UUID. Пустой batch пропускает вызов. Успешный ответ содержит только доступные запрошенные товары, не более одной проекции на ID. Порядок результата несущественен. Пропущенный ID означает unavailable только при nil error. Некорректная проекция или выход за запрошенный набор — внутренняя ошибка, без выдачи hidden metadata.

На 27.7 адаптер в composition root преобразует типы и вызывает `Catalog.GetAvailableProducts`. Пустой набор возвращает пустую коллекцию без SQL. Нулевой UUID, дубли и более 50 ID отклоняются до запроса. Catalog применяет общий visibility predicate и main image ordering в одном параметризованном SQL statement с единым snapshot. Внутренний lookup не вызывает S3. Изменение цены или доступности между чтениями Catalog не меняет ревизию Redis. Если enrichment после подтверждённой мутации завершается ошибкой, Basket сохраняет результат записи и категорию `CommittedError`. [Application adapter](../internal/app/basket.go) · [Catalog queries](../internal/modules/catalog/repository/queries.go) [Catalog API](catalog-api.md) · [Catalog Architecture](catalog-architecture.md) · [Visibility predicate](../internal/modules/catalog/repository/sql/visible_products.sql)

## 16. Future Orders Contract

| Прикладная операция | Результат |
|---|---|
| `GetSnapshot(ctx, accountID, expectedRevision)` | Account ID, non-null UUID revision и ordered список product ID/quantity для всей корзины. Ошибка для empty, stale revision или сбоя Redis. |
| `ClearIfRevision(ctx, accountID, orderedRevision)` | Cleared, AlreadyEmpty, RevisionMismatch или InfrastructureError. Только после SQL commit. |

Expected revision сверяется при атомарном захвате. После захвата изменение Basket не блокирует завершение заказа по снимку. Orders читает актуальные цены Catalog и сверяет подтверждённые условия. Клиентская цена участвует только в сравнении, авторитетная цена заказа приходит из Catalog. Смена цены требует переподтверждения. Форма подтверждения и точка окончательной проверки — этап Orders.

DDL содержит `orders.orders.basket_revision`, уникальность `(user_id, basket_revision)` и `cleanup_pending`. Будущий Orders фиксирует флаг с заказом, снимает после Cleared, AlreadyEmpty или RevisionMismatch. При ошибке флаг остаётся для безопасного повтора. Новая корзина при mismatch сохраняется полностью и может содержать уже оформленные позиции, о чём следует сообщить пользователю. Публичных HTTP-операций для этих контрактов нет. [Orders DDL](../migrations/20261221201318_sloy_orders.sql)

## 17. Account Lifecycle Contract

Soft delete сохраняет Redis Hash и его обычный TTL. Auth отклоняет новые запросы. Restore с тем же account UUID возвращает доступ, если ключ ещё жив.

При анонимизации Accounts после SQL commit вызывает узкую операцию `DeleteAnonymizedAccountBasket(ctx, accountID) error` на стороне Basket. Имя проектное. Accounts repository не работает с Redis key. Для MVP согласованы отдельный ограниченный timeout, best-effort cleanup, безопасный лог об ошибке и TTL fallback. Ошибка очистки не отменяет commit и не должна теряться за результатом отзыва сессий.

Сбой Redis или crash после commit могут оставить ключ до expiry. Durable retry отсутствует. Уже допущенная мутация может записать ключ после cleanup и начать новый TTL, поэтому строгий срок физического удаления не гарантирован. Повторная регистрация с тем же email имеет новый UUID. Tombstones, fences и новые таблицы требуют отдельного решения. [Anonymizer](../internal/modules/accounts/usecase/anonymize.go) · [Account lifecycle architecture](basket-architecture.md#19-account-lifecycle)

## 18. Frontend Integration

1. На входе получить GET. Хранить revision из последнего принятого успешного снимка, для null посылать header `empty`. При перекрывающихся запросах игнорировать устаревшие по локальному порядку ответы или перечитать корзину. UUID нельзя сравнивать как версии по порядку.
2. Add отправляет delta. Quantity controls отправляют абсолютный Set. Remove и Clear отправляют DELETE без тела. После 200 обновить представление этой ревизии, badge равен `total_quantity`.
3. Показывать empty state для `items:[]`, unavailable строки с локальной заглушкой и возможностью удалить. По blockers показывать причину отключения Checkout. Для unavailable или overflow не отображать null subtotal как ноль.
4. На 409 revision conflict перечитать Basket и показать текущее состояние. Повтор действия выполняется только по новому явному выбору пользователя. Не повторять Add автоматически.
5. На unknown outcome или потере HTTP-ответа перечитать Basket и показать, что запрос мог выполниться. На committed view unavailable сообщить, что изменение сохранено, и повторять только GET.
6. При Redis/Catalog outage показывать временную недоступность. Ошибку чтения не превращать в пустое состояние. При 401 вернуться к авторизации по текущему UX.

## 19. OpenAPI Design

Добавить tag Basket, операции и operation IDs из §1 через существующий генератор. Сохранить OpenAPI 3.0.3. GET использует `security: [{accessCookie: []}]`, мутации — один security object `{accessCookie: [], csrfToken: []}` для AND. Origin и account-level semantics описываются в operation description. Для мутаций добавить обязательный header parameter `X-Basket-Revision`, строка с pattern для канонического UUID либо `empty`, двумя примерами и пояснением о запрете nil и повторных значений. `product_id` в path — required, type string, format uuid.

Schemas `Basket`, `BasketItem`, `AddBasketItemRequest`, `SetBasketQuantityRequest`, `BasketCheckoutBlocker`. Required поля согласно §4. Request objects — `additionalProperties: false`. Для nullable scalar в OpenAPI 3.0.3 задавать type и `nullable: true` в одном schema object. Nullable unit описать inline с допустимыми `piece`, `set` и null. Nullable UUID — type string, format uuid, nullable true. Money — type integer, format int64, maximum 9007199254740991. Quantity 1–99, total_quantity 0–4950, items maxItems=50, blockers без повторов. Explicit null и обязательность присутствия полей — отдельные свойства схемы.

GET и DELETE без requestBody. POST/PATCH required JSON requestBody. Примеры empty, available, unavailable и overflow. Для ошибок использовать существующую `ErrorResponse`. При реализации генератора расширить текущий enum `ErrorResponse.code` новыми Basket codes из §12 и добавить отдельные examples на статус, включая конфликт, unknown outcome и committed view unavailable. GET описывает 200/400/401/403/500/503, POST/PATCH — 200/400/401/403/409/415/500/503, дополнительно 404 для PATCH. DELETE — 200/400/401/403/409/500/503. Проверить count 31 под API, сохранение прежних 26 и двух health operations. На этом этапе generated JSON остаётся без изменений. [Генератор](../internal/docs/docs.go) · [Catalog generator](../internal/docs/catalog.go) · [Users/Images API](users-images-api.md)

Пример overflow. При `unit_price=9007199254740991` и `quantity=2` JSON сохраняет unit price, возвращает `total_price:null`, `subtotal_price:null`, `can_checkout:false`, `checkout_blockers:["amount_overflow"]`.

## 20. Test Matrix

В таблице A/B/C — разные непустые ревизии, X/Y — товары, «тот же TTL» означает отсутствие продления, естественный отсчёт продолжается. По умолчанию запросы авторизованы, у мутаций валидные Origin/CSRF. Для внутренних операций HTTP отсутствует.

| Предусловие | Запрос / событие | Ожидаемый результат | Redis после запроса | Revision | TTL |
|---|---|---|---|---|---|
| Ключа нет, Catalog отключён | GET | 200 empty, каталог не вызван | Ключа нет | null | Нет |
| X доступен, пусто | POST X +2, empty | 200, X=2 | Hash X=2 | B новая | 30d |
| X=2 при A | POST X +3, A | 200, X=5 | X=5 | B новая | 30d |
| X=98 при A | POST X +2, A | 409 quantity limit | X=98 | A | Тот же |
| 50 строк при A | POST новый Y +1, A | 409 product limit | 50 строк | A | Тот же |
| X скрыт | POST X +1 | 409 product unavailable | Без изменений | Та же | Тот же |
| X=2 при A, доступен | PATCH X=3, A, затем X=1, B | Оба 200 | X=1 | B, затем C | 30d на каждой |
| X=2 при A, unavailable | PATCH X=1, A | 200 при принятой политике, unavailable blocker | X=1 | B новая | 30d |
| X=2 при A, unavailable | PATCH X=3, A | 409 product unavailable | X=2 | A | Тот же |
| X=2 при A | PATCH X=2, A | 200 no-op | X=2 | A | Тот же |
| Y отсутствует при A | PATCH Y=1, A | 404 | Без изменений | A | Тот же |
| X,Y при A, X может быть скрыт | DELETE X, A | 200, только Y | Y | B новая | 30d |
| Только X при A | DELETE X, A | 200 empty | Ключ удалён | null | Нет |
| X уже отсутствует при A | DELETE X, A | 200 no-op | Без изменений | A | Тот же |
| Есть A | DELETE Basket, A | 200 empty | Ключ удалён | null | Нет |
| Ключа нет | DELETE Basket, empty | 200 no-op | Ключа нет | null | Нет |
| Есть B | PATCH с A и неизменённым quantity, DELETE с A | 409 revision conflict | Без изменений | B | Тот же |
| Есть A | Мутация без header | 400 | Без изменений | A | Тот же |
| Есть A | Header пустой, nil, malformed, `null`, ETag/wildcard | 400 | Без изменений | A | Тот же |
| Есть A | Две строки header или comma-separated values | 400 | Без изменений | A | Тот же |
| Неверные DTO | duplicate/unknown/case keys, null, дробь, строка, второй JSON, oversized | 400 | Без изменений | Та же | Тот же |
| Неверный Content-Type | POST или PATCH | 415 | Без изменений | Та же | Тот же |
| Ключ есть | DELETE с телом | 400 | Без изменений | Та же | Тот же |
| Доступная дорогая строка, quantity=2 | GET | 200, amount overflow, unit price сохранена, sums null | Без изменений | A | Тот же |
| Строки individually safe, aggregate overflow, есть unavailable | GET | 200, оба blockers, subtotal null | Без изменений | A | Тот же |
| Два аккаунта, A принадлежит первому | Второй GET и попытка owner override | Только данные второго, 400 для запрещённого ввода | Первый ключ не меняется | A у первого | Тот же |
| Сессия недоступна или аккаунт удалён | Любой маршрут | 401, blocked отдельно 403 | Без изменений | Та же | Тот же |
| CSRF пропущен/неверен | Мутация с trusted Origin | 403 | Без изменений | Та же | Тот же |
| Недоверенный Origin | Мутация | 403 | Без изменений | Та же | Тот же |
| Redis не отвечает | GET или отказ mutation command до отправки | 503, при Auth outage общий code | От этой попытки изменений нет | Та же | Тот же |
| Corrupted Hash или нет expiry | GET либо mutation | 500 basket_corrupted | Без autorepair | Та же / невалидна | Тот же |
| Catalog недоступен | GET непустой, Add preflight, Set no-op enrichment | 503 basket_catalog_unavailable | Без изменений | A | Тот же |
| Redis применил мутацию, затем Catalog упал | Add с A | 503 committed view unavailable | Новое количество | B новая | 30d |
| Redis подтверждает запись на стороне сервера, HTTP не получает ответ | Add с A, fault injection | 503 unknown либо обрыв, GET проверяет состояние | Запись одна, без replay | B новая | 30d от записи |
| После отправки сервер мог не применить запись | Add с A, обрыв до подтверждения | 503 unknown либо обрыв | A или B, требуется GET | A или B | Тот же или 30d |
| Пусто, первая запись прошла, ответ потерян, конкурентный Clear | Add empty и управляемая потеря ответа | 503 unknown либо обрыв, SDK не повторяет Add | Ключ остаётся отсутствующим после Clear | null | Нет |
| Заказ commit, текущая A | Внутренний ClearIfRevision(A) | Cleared | Ключ удалён | null | Нет |
| Заказ commit, ключ истёк | Внутренний ClearIfRevision(A) | AlreadyEmpty | Ключа нет | null | Нет |
| Заказ commit, новый B | Внутренний ClearIfRevision(A) | RevisionMismatch | B сохранена целиком | B | Тот же |
| Заказ commit, отказ Redis до отправки | Внутренний ClearIfRevision(A) | InfrastructureError, оставить cleanup_pending | Без изменений | A | Тот же |
| Ответ очистки потерян, затем создан B | Повтор ClearIfRevision(A) | RevisionMismatch | B сохранена | B | Тот же |

## 21. Remaining Decisions and Blockers

- **Retry safety** — закрыто на 27.5 для проверенного Redis 7. Будущий HTTP-клиент должен сохранять правило reload без автоматического Add retry при неизвестном исходе.
- **HTTP-предложения к согласованию** — `X-Basket-Revision: empty`, строгий canonical UUID, ответ 400 при превышении согласованного локального предела JSON 1 KiB, no-op Remove для отсутствующего товара и три различимых класса mutation failure. Уменьшение unavailable согласовано на 27.4. Nullable subtotal при unavailable/overflow описан в проекте контракта.
- **Lifecycle** — best-effort anonymization с bounded timeout и TTL fallback согласован для MVP. Строгий срок хранения и durable retry требуют отдельного privacy-контракта.
- **Этап Orders** — wire-форма подтверждения цены, точка финальной проверки относительно commit и исполнитель reconciliation. Approved compare-and-delete и оформление всей корзины остаются обязательными.
