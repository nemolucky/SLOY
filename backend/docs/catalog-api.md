# Catalog API Contracts

## 1. Overview

На этапе 26.8 подключены 13 операций Catalog. Генератор описывает 26 операций под `/api/v1`, включая прежние Auth, Accounts, Users и Images. Health endpoints учитываются отдельно. [Архитектура](catalog-architecture.md) · [Роутер](../internal/app/router.go#L35) · [OpenAPI](openapi.json)

## 2. Conventions

Префикс `/api/v1`, JSON snake_case, UUID в стандартном 36-символьном формате, нулевой UUID запрещён. Ответы времени — RFC3339 в UTC. Успешное чтение/изменение возвращает непосредственно DTO; дерево — JSON array, списки — объект `items/pagination`. Массивы и `children` всегда массивы; nullable ключи ответа присутствуют со значением null. Предлагается `Cache-Control: no-store` в рамках действующей политики. POST отвечает 201 с телом, PATCH 200 с актуальным телом, DELETE 204 без тела. Location у POST товара указывает на admin detail; у категории и изображения отдельный обязательный Location не задан. Параметры и тело, не указанные для операции, контрактом не предусмотрены. В curl-примерах ниже `$API` — origin сервера, `$ADMIN_COOKIE` — строка `access_token=…`, `$CSRF` — токен сессии, `$ORIGIN` — доверенный origin. [HTTP helpers](../internal/transport/httpresponse)

## 3. Authorization

Public — без сессии. Admin GET — Authenticate → RequireRole(admin). Admin write — Origin → Authenticate → RequireRole(admin) → RequireCSRF. Используются cookie `access_token` и заголовок `X-CSRF-Token`. Origin проверяется существующим middleware с правилами доверенного Referer при отсутствии Origin. У Upload actor только `Principal.AccountID`. Проверка на входе не отменяет уже начатую операцию после revoke. [Role](../internal/transport/http/middleware/role.go#L10) · [Origin](../internal/transport/http/middleware/origin.go#L12) · [CSRF](../internal/transport/http/middleware/csrf.go#L18) · [Auth](auth-accounts.md)

## 4. Routes Summary

В таблице опущен общий префикс `/api/v1`. `P` — public, `R` — admin read, `W` — admin write. Ошибки каждой строки приведены в §15. Parent, активация, цена, nutrition, категории и галерея меняются PATCH агрегата. Новые группы `/catalog` и `/admin/catalog` не пересекаются с существующей `/images`.

| Метод и путь | Auth | Параметры | Тело | Ответ | operationId |
| --- | --- | --- | --- | --- | --- |
| GET /catalog/categories | P | — | — | 200 CategoryNode[] | catalogCategories |
| GET /catalog/products | P | ListQuery | — | 200 ProductPage | catalogProducts |
| GET /catalog/products/{id} | P | id UUID | — | 200 ProductDetails | catalogProduct |
| GET /admin/catalog/categories | R | — | — | 200 AdminCategoryNode[] | catalogAdminCategories |
| POST /admin/catalog/categories | W | — | CreateCategory | 201 AdminCategoryNode | catalogAdminCreateCategory |
| PATCH /admin/catalog/categories/{id} | W | id UUID | PatchCategory | 200 AdminCategoryNode | catalogAdminUpdateCategory |
| GET /admin/catalog/products | R | AdminListQuery | — | 200 AdminProductPage | catalogAdminProducts |
| GET /admin/catalog/products/{id} | R | id UUID | — | 200 AdminProductDetails | catalogAdminProduct |
| POST /admin/catalog/products | W | — | CreateProduct | 201 AdminProductDetails | catalogAdminCreateProduct |
| PATCH /admin/catalog/products/{id} | W | id UUID | PatchProduct | 200 AdminProductDetails | catalogAdminUpdateProduct |
| POST /admin/catalog/images | W | — | multipart file | 201 UploadedImage | catalogAdminUploadImage |
| GET /admin/catalog/images | R | ImageListQuery | — | 200 AdminImagePage | catalogAdminImages |
| DELETE /admin/catalog/images/{id} | W | id UUID | — | 204 без тела | catalogAdminDeleteImage |

Существующий GET `/api/v1/images/{id}` сохраняет бинарное тело и прежний контракт. [Images API](users-images-api.md#images)

## 5. Public Categories

Возвращает вложенное дерево максимум из трёх уровней. Категории с выключенным предком исключаются. Узел остаётся видим, если доступный товар есть в нём или в видимом потомке. Siblings по title ASC, id ASC в collation базы. В повреждённом дереве публичное чтение исключает ветки вне допустимого пути от корня, включая циклы и превышение глубины.

```text
GET /api/v1/catalog/categories
200 [{"id":"10000000-0000-4000-8000-000000000001","title":"Торты","children":[]}]
```

## 6. Public Products

List фильтрует эффективные товары, одна позиция на ID. Неизвестная, скрытая либо пустая категория даёт пустую страницу; синтаксически неверный UUID даёт 400. Главное изображение — первое доступное public ready фото по порядку галереи. Цена в копейках.

```text
GET /api/v1/catalog/products?q=мед&sort=price_asc&offset=0&limit=20
200 {"items":[{"id":"20000000-0000-4000-8000-000000000001","title":"Медовик","price":250000,"unit":"piece","weight_grams":1200,"image_id":"30000000-0000-4000-8000-000000000001"}],"pagination":{"offset":0,"limit":20,"has_more":false}}
```

Detail возвращает только effective visible memberships и public ready фото, отсортированные по sort_order ASC, image_id ASC. Неизвестный и скрытый товар дают одинаковый 404. Клиент выбирает путь breadcrumbs по контексту перехода, если он совпадает с одной из цепочек или её префиксом; иначе использует путь первого membership, отсортированного по title/id. Первичная категория в БД не нужна.

```text
GET /api/v1/catalog/products/20000000-0000-4000-8000-000000000001
200
```

```json
{
  "id":"20000000-0000-4000-8000-000000000001", "title":"Медовик",
  "description":null, "price":250000, "unit":"piece", "weight_grams":1200,
  "nutrition":{"calories":"320.50","protein":null,"fat":null,"carbohydrates":null},
  "categories":[{"id":"10000000-0000-4000-8000-000000000001","title":"Торты","path":[{"id":"10000000-0000-4000-8000-000000000001","title":"Торты"}]}],
  "images":[{"id":"30000000-0000-4000-8000-000000000001","sort_order":0}]
}
```

## 7. Admin Categories

GET показывает все категории, включая пустые, выключенные и скрытые предками. `effective_active` отражает только активность всей цепочки. При цикле, недостижимом узле или глубине свыше 3 предлагается вернуть 500, записать ограниченную диагностику на сервере и исключить частичное дерево. POST принимает title и optional/nullable parent_id. Пропуск/null создают корень, is_active берётся из default true. PATCH атомарно меняет title/parent/is_active и не изменяет сохранённые флаги детей или товаров. При перемещении проверяется максимальная глубина всего поддерева.

```text
GET /api/v1/admin/catalog/categories
200 [{"id":"10000000-0000-4000-8000-000000000001","parent_id":null,"title":"Торты","is_active":true,"effective_active":true,"created_at":"2026-12-30T10:00:00Z","updated_at":"2026-12-30T10:00:00Z","children":[]}]

POST /api/v1/admin/catalog/categories
{"title":"Торты","parent_id":null}
201 {"id":"10000000-0000-4000-8000-000000000001","parent_id":null,"title":"Торты","is_active":true,"effective_active":true,"created_at":"2026-12-30T10:00:00Z","updated_at":"2026-12-30T10:00:00Z","children":[]}

PATCH /api/v1/admin/catalog/categories/10000000-0000-4000-8000-000000000001
{"title":"Муссовые торты","parent_id":null,"is_active":false}
200 {"id":"10000000-0000-4000-8000-000000000001","parent_id":null,"title":"Муссовые торты","is_active":false,"effective_active":false,"created_at":"2026-12-30T10:00:00Z","updated_at":"2026-12-30T10:05:00Z","children":[]}
```

Примеры POST/PATCH показывают лист. PATCH возвращает актуальный AdminCategoryNode с дочерними узлами из согласованного снимка.

## 8. Admin Products

List принимает ListQuery и optional `is_active=true|false`; отсутствие фильтра возвращает оба состояния. Category filter включает выбранную категорию и её административное поддерево, включая скрытые. `is_visible` вычисляется по public predicate независимо от фильтра. Admin detail показывает все memberships и полную галерею связей в сохранённом порядке. Для каждого membership достаточно id/title/parent_id/is_active/effective_active, а полное дерево загружается отдельным запросом. Admin gallery возвращает ID и позиции даже при повреждённой legacy-связи; выдача бинарного файла остаётся по guard Images GET. Admin card image_id — первое фактически выдаваемое public ready фото или null.

```text
GET /api/v1/admin/catalog/products?is_active=false&limit=20
200 {"items":[{"id":"20000000-0000-4000-8000-000000000001","title":"Медовик","price":250000,"unit":"piece","weight_grams":1200,"is_active":false,"is_visible":false,"categories":[],"image_id":null,"created_at":"2026-12-30T10:00:00Z","updated_at":"2026-12-30T10:00:00Z"}],"pagination":{"offset":0,"limit":20,"has_more":false}}

GET /api/v1/admin/catalog/products/20000000-0000-4000-8000-000000000001
200 {"id":"20000000-0000-4000-8000-000000000001","title":"Медовик","description":null,"price":250000,"unit":"piece","weight_grams":1200,"nutrition":null,"categories":[],"images":[],"is_active":false,"is_visible":false,"created_at":"2026-12-30T10:00:00Z","updated_at":"2026-12-30T10:00:00Z"}
```

POST принимает title/price/unit и необязательные данные. Товар сохраняется inactive, `is_active` в create — неизвестное поле. Категории, КБЖУ и галерея фиксируются в общей транзакции; неудачное создание не удаляет заранее загруженные изображения.

```text
POST /api/v1/admin/catalog/products
{"title":"Медовик","description":"Медовые коржи","price":250000,"unit":"piece","weight_grams":1200,"nutrition":{"calories":"320.50"}}
201 {"id":"20000000-0000-4000-8000-000000000001","title":"Медовик","description":"Медовые коржи","price":250000,"unit":"piece","weight_grams":1200,"nutrition":{"calories":"320.50","protein":null,"fat":null,"carbohydrates":null},"categories":[],"images":[],"is_active":false,"is_visible":false,"created_at":"2026-12-30T10:00:00Z","updated_at":"2026-12-30T10:00:00Z"}
```

PATCH возвращает полный AdminProductDetails. Пример публикации предполагает существующую эффективную категорию и заранее загруженное public ready фото.

```text
PATCH /api/v1/admin/catalog/products/20000000-0000-4000-8000-000000000001
{"is_active":true,"category_ids":["10000000-0000-4000-8000-000000000001"],"image_ids":["30000000-0000-4000-8000-000000000001"]}
200 {"id":"20000000-0000-4000-8000-000000000001","title":"Медовик","description":"Медовые коржи","price":250000,"unit":"piece","weight_grams":1200,"nutrition":{"calories":"320.50","protein":null,"fat":null,"carbohydrates":null},"categories":[{"id":"10000000-0000-4000-8000-000000000001","title":"Торты","parent_id":null,"is_active":true,"effective_active":true}],"images":[{"id":"30000000-0000-4000-8000-000000000001","sort_order":0}],"is_active":true,"is_visible":true,"created_at":"2026-12-30T10:00:00Z","updated_at":"2026-12-30T10:05:00Z"}
```

## 9. Admin Images

Пути монтируются в admin Catalog group с общими guards; обработчики коллекции и lifecycle делегируют Images UseCase. Предлагаемый владелец HTTP этих трёх операций — Images transport, путь отражает назначение UI. Catalog UseCase управляет только связями; он не читает Images repository напрямую.

**Upload.** Одна часть `file` и ровно один файл. Не принимать дополнительные parts, actor, content_type override или lifecycle flags. Parts проверяются до вызова Upload, включая отсутствие второй части. Первый part потоково записывается во временный файл под лимитом. Закрывающий boundary и остаток запроса проверяются до вызова Images. Временный файл закрывается и удаляется при любом результате. Исходное имя не используется как путь. Admission действует на процесс до первого чтения тела. Ёмкость берётся из `IMAGES_MAX_CONCURRENT_PROCESSING` (по умолчанию 2), без очереди. Этот budget защищает multipart до внутреннего processor slot и не заменяет его. File cap = Images MaxSizeBytes (текущий default 5 MiB), весь body ≤ file cap + 64 KiB с проверкой переполнения. Multipart overhead включает boundary и headers; отдельно ограничен числом parts и потолком overhead. Проверять поток даже без Content-Length. Чтение staging ограничено 10 с и действующими server deadlines. При поддержке ResponseController транспорт прерывает зависшее чтение, не продлевая уже выставленный сервером дедлайн. Origin/session/role/CSRF проверяются до admission. Перегрузка — 429; ошибки чтения по дедлайну — 408, если соединение позволяет ответ; отключившемуся клиенту ответ не гарантируется. Изображения декодирует Images, поддерживаются JPEG/PNG/WebP с существующими ограничениями и перекодированием. [Processor](../internal/modules/images/processing/processor.go) · [Лимиты Images](../internal/config/images.go#L9) · [HTTP timeouts](../internal/config/server.go#L8)

```bash
curl -b "$ADMIN_COOKIE" -H "Origin: $ORIGIN" -H "X-CSRF-Token: $CSRF" \
  -F 'file=@photo.jpg' "$API/api/v1/admin/catalog/images"
```

```text
201 {"id":"30000000-0000-4000-8000-000000000001","content_type":"image/jpeg","size_bytes":123456,"created_at":"2026-12-30T10:00:00Z"}
```

**List.** Только public ready. Query offset/limit как у товаров; `unused_only=true` оставляет строки без связей в Catalog и Chat, false или отсутствие возвращают обе группы. Порядок created_at DESC, id DESC. `is_referenced` — состояние снимка чтения. Результат не раскрывает число связей, Chat ID, object_key, bucket, credentials или presigned URL.

```text
GET /api/v1/admin/catalog/images?unused_only=true&offset=0&limit=20
200 {"items":[{"id":"30000000-0000-4000-8000-000000000001","content_type":"image/jpeg","size_bytes":123456,"created_at":"2026-12-30T10:00:00Z","is_referenced":false}],"pagination":{"offset":0,"limit":20,"has_more":false}}
```

**Delete.** Images берёт row lock, проверяет public visibility, статус, upload_completed и обе таблицы ссылок свежим SQL statement. Ready + completed + без ссылок переходят deleted; S3 выполняет worker после commit. Повтор для логически deleted public при сохранившейся metadata и отсутствии ссылок — 204 даже для deleted с неподтверждённым Upload; это не разрешение физической очистки. После purge, для неизвестного или private ID — одинаковый 404. Pending или ready без подтверждения — 409, ссылка — 409. Если обнаружен аномальный deleted со ссылкой, вернуть 409 и оставить для диагностики. Уже начатый public stream не закрывается по факту логического удаления.

```text
DELETE /api/v1/admin/catalog/images/30000000-0000-4000-8000-000000000001
204 No Content
```

## 10. DTO Reference

Все поля в response обязательны по присутствию.

| DTO | Поля |
| --- | --- |
| CategoryNode | id UUID, title string, children CategoryNode[] |
| AdminCategoryNode | id, title, parent_id UUID/null, is_active bool, effective_active bool, created_at/updated_at date-time, children AdminCategoryNode[] |
| CategoryRef / PublicMembership | CategoryRef: id/title. PublicMembership: id/title и path CategoryRef[] от корня до этой категории, включая её. |
| AdminMembership | id/title, parent_id UUID/null, is_active/effective_active bool |
| ProductCard | id UUID, title, price integer, unit piece/set, weight_grams int32/null, image_id UUID |
| ProductDetails | id/title, description string/null, price/unit/weight_grams, nutrition Nutrition/null, categories PublicMembership[], images GalleryImage[] |
| AdminProductCard | id/title/price/unit/weight_grams, image_id UUID/null, is_active/is_visible bool, categories AdminMembership[], created_at/updated_at |
| AdminProductDetails | Поля ProductDetails с AdminMembership[] вместо PublicMembership[] плюс is_active/is_visible и даты. |
| GalleryImage | id UUID, sort_order integer ≥0 |
| Nutrition | calories/protein/fat/carbohydrates decimal string/null, все четыре ключа обязательны в ответе |
| UploadedImage / AdminImage | UploadedImage: id UUID, content_type, size_bytes positive int64, created_at. AdminImage добавляет is_referenced bool. |
| ProductPage / AdminProductPage / AdminImagePage | items — массив соответствующего DTO, pagination — объект offset/limit/has_more. |

| Вход | Required | Optional |
| --- | --- | --- |
| CreateCategory | title | parent_id UUID/null |
| PatchCategory | хотя бы одно допустимое поле | title, parent_id UUID/null, is_active bool |
| CreateProduct | title, price, unit | description string/null, weight_grams int32/null, category_ids UUID[], nutrition NutritionInput/null, image_ids UUID[] |
| PatchProduct | хотя бы одно допустимое поле | поля CreateProduct, плюс is_active bool |
| NutritionInput | хотя бы одно допустимое поле | calories, protein, fat, carbohydrates: decimal string/null |
| ListQuery / AdminListQuery | — | category_id UUID, q string, sort enum, offset/limit integer; Admin добавляет is_active bool |
| ImageListQuery | — | unused_only bool, offset/limit integer |
| Upload | file binary | — |

## 11. PATCH Semantics

Отсутствующее поле сохраняется; explicit null очищает только nullable: parent_id (корень), description, weight_grams, nutrition и его значения. Title, price, unit, is_active и UUID массивы отвергают null. Массив [] очищает, непустой список полностью заменяет связи; дубликаты отклоняются, позиции фото равны индексам. Nutrition object частично меняет значения, `nutrition:null` убирает строку, итог из всех null тоже убирает её. `nutrition:{}` и корневой `{}` отклоняются; на create null/отсутствие nutrition означает её отсутствие, object со всеми явными null строку не создаёт. Unknown fields на всех уровнях отклоняются. Корневой JSON null не считается объектом. Presence и null фиксировать локально по примеру Users PATCH, без generic framework. [Users DTO](../internal/modules/users/transport/http/dto.go)

Проверки смотрят итоговое состояние независимо от порядка JSON. Публикация одновременно с корректным полным набором ссылок допустима. `{"is_active":false,"image_ids":[],"category_ids":[]}` деактивирует и очищает связи. Если товар остаётся active, изменение категорий сохраняет хотя бы одну effective category, изменение галереи сохраняет хотя бы одно public ready фото. Обычная смена цены/описания у скрытого через предка active товара разрешена. Явное `is_active:true` запрашивает проверку всех предусловий, включая повторную активацию. Inactive товар может быть без категорий/фото. Admin write принимает отсутствующую/нулевую только nullable характеристику; пустые UUID-списки допустимы по указанным правилам.

## 12. Price and Nutrition

- **Price.** JSON integer без дробной точки и экспоненты. `250000` означает 2500 RUB. Диапазон 1..9007199254740991, Go int64 и PostgreSQL BIGINT. Typed `encoding/json` int64 отвергает `1e3` и `1.0`; тесты фиксируют это, строка и overflow отклоняются. При checked arithmetic в Orders проверять и умножение, и итог.
- **Nutrition.** На 100 г. Вход — ASCII decimal string без знака, экспоненты и whitespace, десятичная точка с 1–2 знаками при наличии; например `"0"`, `"5.2"`, `"320.50"`. Ответ с двумя знаками, либо null. Calories 0..99999.99, БЖУ предлагается 0..100. NaN/Infinity/negative и лишние цифры отклоняются без округления. Домен хранит точные сотые целым числом, `pgtype.Numeric` только на SQL-границе. [Nutrition DDL](../migrations/20261221201317_sloy_catalog.sql#L40)

## 13. Validation Limits

| Поле | Предлагаемое правило |
| --- | --- |
| Product title / category title | После trim 1..200 / 1..100 Unicode runes, без управляющих символов. |
| Description | Nullable, до 5000 runes. Trim по краям, пустая строка после trim допустима и отличается от null. Перенос строки и табуляция внутри допустимы, прочие управляющие символы запрещены. |
| q | Trim, до 200 runes; пустое после trim эквивалентно отсутствию. Без управляющих символов. |
| category_ids | До 20 валидных UUID без повторов. |
| image_ids | До 5 валидных UUID без повторов, предел утверждён. |
| weight_grams | Nullable, JSON integer 1..2147483647, без экспоненты/дроби. |
| JSON | 64 KiB во входном Catalog body, один UTF-8 объект, без trailing values. |

Title/description покрывают карточку и многострочную форму, лимит связей сдерживает SQL работу, общий body budget ограничивает allocation и допускает многоязычное описание с escape. HTTP JSON cap действует отдельно от rune limits. Невалидный UTF-8 входа отклоняется до `encoding/json`. Предлагается отклонять повторяющиеся декодированные ключи и требовать точное snake_case на каждом DTO-уровне: стандартный Decode допускает повтор и нечувствительный к регистру fallback, даже с DisallowUnknownFields. Для Catalog достаточно локальной проверки ключей через bounded Decoder.Token, затем typed decode с EOF. Режим непарных UTF-16 surrogates остаётся стандартным для `encoding/json`; общий parser не переписывается. Стандартный ReadJSON сейчас имеет 4096 байт и смешивает oversized и invalid JSON; Catalog использует локальный bounded decoder, который различает 413 и 400 и сохраняет 415 при неверном media type. Контракты Auth/Users остаются со своим прежним лимитом. [Текущий decoder](../internal/transport/httprequest/request.go#L11) · [Users API](users-images-api.md#users)

В 26.4 домен использует эти пределы как рабочие технические defaults: заголовки 100/200 runes, описание 5000, до 20 категорий и пяти изображений, цена до 2^53−1 и БЖУ до 100. Это не меняет их продуктовый статус. Category/Product.Normalized возвращают нормализованную копию, даты и активность сохраняются. Для description внутри строки разрешены LF и TAB. Nutrition хранит nullable int32 в сотых, Empty означает отсутствие строки, Validate допускает частичное заполнение. NewGallery назначает позиции по порядку UUID во входном списке. Local validation не проверяет существование ссылок, статус Images или видимость. Формат JSON и предел body относятся к transport. [Category](../internal/modules/catalog/domain/category.go) · [Product](../internal/modules/catalog/domain/product.go) · [Nutrition](../internal/modules/catalog/domain/nutrition.go)

## 14. Pagination and Sorting

Query принимается однократно на имя, неизвестные и повторные параметры отклоняются, пустой UUID/boolean/integer отклоняется. Boolean строго true/false, nonnegative integer ASCII без знака и экспоненты. Offset default 0 и 0..10000, limit default 20 и 1..100. Sort default newest; whitelist newest (created_at DESC, id DESC), title_asc/title_desc и price_asc/price_desc с id в том же направлении. В SQL использовать фиксированное выражение по whitelist. Fetch limit+1 для has_more; total_count нет. Изменение данных между страницами может приводить к пропускам и повторам offset pagination. Детские коллекции извлекаются после определения страницы уникальных товаров.

q — literal substring через параметризованный ILIKE. Если escape-символ `!`, преобразовать `!` → `!!`, `%` → `!%`, `_` → `!_`, затем окружить pattern символами `%` и использовать `ESCAPE '!'`. Точное сложение регистра и сортировка русского текста зависят от collation. UI Home/Catalog/Admin Products сейчас демонстрирует grid, таблицу и фильтры; явного требования номерных страниц или total_count не найдено. [CatalogSection](../../frontend/src/widgets/catalog-section.tsx#L25) · [Admin list](../../frontend/src/pages/admin/products-page.tsx#L10)

## 15. Error Model

Текущий envelope — `{"code":"invalid_request","message":"Invalid request"}`. Reuse: `invalid_request` 400; `unauthorized` 401; `account_forbidden`, `csrf_invalid`, `origin_not_allowed` 403; `not_found` 404; `unsupported_media_type` 415; `rate_limited` 429; `internal_error` 500; `service_unavailable` 503. Универсальный код `forbidden` в текущем role middleware не используется. Категории ошибок из таблицы ниже не раскрывают внутренних SDK/SQL ошибок или чужой private metadata. [Auth mapping](../internal/transport/httpresponse/auth.go#L27) · [Error schemas](../internal/docs/auth_accounts_schemas.go#L65)

Предлагаемые коды: `category_cycle` 409 для self-parent/descendant; `category_depth_exceeded` 409; `publication_requirements_not_met` 409; `image_not_ready` 409; `image_limit_exceeded` 400; `image_referenced` 409; `payload_too_large` 413; `request_timeout` 408. Неверное UUID — 400, неизвестный родитель или membership UUID — 404 с общим кодом. Unknown/private image при attach или delete — одинаковый 404. Дубликаты в массивах и неверный nutrition используют 400. Повреждение дерева или неожиданный DB invariant — 500. Для rate/admission 429 Retry-After только при наличии достоверной оценки. Неподдерживаемый тип запроса — 415, неподдерживаемые байты файла внутри корректного multipart — 400.

| Операция | Все предусмотренные ошибки помимо отмены клиентом |
| --- | --- |
| catalogCategories | 400 неверные query/body; 500/503 |
| catalogProducts | 400 неверные фильтры, sort или page; 500/503 |
| catalogProduct | 400 неверный UUID/query; 404 hidden/missing; 500/503 |
| catalogAdminCategories | 400 неверный запрос; 401/403; 500 повреждённое дерево; 503 |
| catalogAdminCreateCategory | 400 invalid JSON/title/UUID; 401/403; 404 parent; 409 depth; 413/415; 500/503 |
| catalogAdminUpdateCategory | 400 invalid JSON/UUID/title/empty; 401/403; 404 цель/parent; 409 cycle/depth; 413/415; 500/503 |
| catalogAdminProducts | 400 неверные фильтры; 401/403; 500/503 |
| catalogAdminProduct | 400 неверный UUID/query; 401/403; 404; 500/503 |
| catalogAdminCreateProduct | 400 invalid JSON/поле/duplicate/image limit; 401/403; 404 категория/image; 409 image_not_ready; 413/415; 500/503 |
| catalogAdminUpdateProduct | 400 invalid JSON/UUID/поле/duplicate/empty/image limit; 401/403; 404 товар/категория/image; 409 publication/image_not_ready; 413/415; 500/503 |
| catalogAdminUploadImage | 400 multipart/формат/повреждение файла или ограничения изображения кроме размера входа; 401/403; 408 read timeout; 413 body/file; 415 media type; 429 admission/processor capacity; 500/503 |
| catalogAdminImages | 400 неверные фильтры; 401/403; 500/503 |
| catalogAdminDeleteImage | 400 неверный UUID/query или тело; 401/403; 404 missing/private/purged; 409 referenced/pending или unconfirmed ready; 500/503 |

## 16. Transaction Guarantees

Все SQL mutations агрегата атомарны. Lock plan выбирается по наличию категорий, явной активации и галереи до первого lock: Tree (shared для проверки, exclusive для дерева) → Product → Images по UUID. Shared → exclusive upgrade отсутствует. Простой update цены не блокирует дерево, галерея сериализуется по product row. При attach/replace под image lock проверяются ready/public, при логическом delete Images повторно читает ссылки Catalog/Chat в свежем statement. Upload, multipart и удаление S3 вне SQL TX. Сбой attach оставляет ранее загруженный UUID для повтора, удаление только через Images. При неоднозначном результате COMMIT клиент сначала перечитывает ресурс; создание через POST/Upload не имеет гарантии идемпотентного повтора. Согласованное чтение eligibility и публикационных DTO использует один snapshot. [Lock order](catalog-architecture.md#17-lock-order) · [Upload](catalog-architecture.md#15-upload-lifecycle)

## 17. Frontend Integration

| Экран | Контракт и адаптация |
| --- | --- |
| Home / Catalog | ProductCard и Page, поиск, сортировка и дерево категорий; Home переиспользует list. Placeholder ID заменить на UUID при реализации. |
| Product Detail | Breadcrumbs из membership.path и навигационного контекста; галерея через Images GET; цена форматируется из копеек; labels piece/set локализует клиент. Null nutrition скрыть или показать известные значения, quantity ведёт будущая корзина. |
| Admin Products | is_active и is_visible дают разные статусы; миниатюра nullable, категории списком. |
| Admin Product Form | AdminCategoryNode загружается отдельно, AdminProductDetails заполняет форму. Upload отдельный, reorder меняет полный image_ids. Create сохраняет inactive, publish делает PATCH, при edit допустимо отправить весь агрегат одним PATCH. Звёздочка у description в макете противоречит nullable контракту. |
| Admin Categories | Отображать stored/effective separately, выбирать parent из актуального дерева; cycle/depth errors привязать к полю родителя. |
| Ошибки | Отдельная UX реакция на publication, invalid order/limit, unavailable и referenced. Обычный invalid_request не обещает поле-специфичную карту. |

Макеты не показывают реальный admin image picker, reorder и форму ошибок. Восьмистрочные skeleton и числовые ID не требования контракта. [Frontend анализ](catalog-analysis.md#7-frontend-requirements) · [Форма товара](../../frontend/src/pages/admin/product-form-page.tsx#L16) · [Карточка товара](../../frontend/src/pages/product-page.tsx#L10)

## 18. OpenAPI Preparation

Генератор использует OpenAPI 3.0.3. Использовать tags `Catalog` и `Admin Catalog`, operation IDs из §4, schemas §10, error responses §15 и examples из §§5–9. UUID/date-time через format, price/size_bytes — integer int64 с соответствующим maximum, weight — int32. Decimal — string pattern с отдельными входным и выходным масштабами. Строгие входные объекты — `additionalProperties:false`, PATCH — `minProperties:1`, nullable на schema с явно заданным type. Nullable Nutrition в 3.0.3 описывать именованной nullable object schema или inline, а не sibling к `$ref` и не union через type array. Вход multipart — object, file required, format binary. У response trees recursive items refs; security admin write — один объект accessCookie + csrfToken (AND), admin read — accessCookie, public — security []. Origin и admin role описать текстом операции. Используется общая сборка генератора с Catalog schemas, ответами и проверкой parity. [Generator](../internal/docs/docs.go#L14) · [Пример Users](../internal/docs/users.go#L5) · [Security schemes](../internal/docs/auth_accounts_schemas.go#L80)

## 19. API Test Matrix

Во всех строках проверить 503 от зависимости и redaction при 500. Public routes проходят без credentials, admin GET проверяет отсутствие/отзыв сессии и customer-role denial, admin writes дополнительно проверяют недопустимый Origin и отсутствующий/неверный CSRF до чтения тела. Ошибки и отсутствие/конфликт сверяются с §15.

| Операция | Happy path, ошибочные входы и границы |
| --- | --- |
| catalogCategories | 3 уровня, empty hidden, видимые предки, повреждённая ветка исключается; нет query/body. |
| catalogProducts | Subtree, отсутствие дублей, неизвестная/скрытая категория пустая, escaped search, offsets 0/10000, limit 1/100, invalid UUID/sort и стабильный tie-breaker. |
| catalogProduct | Детальный ответ и ordered gallery, hidden/missing одинаковый 404, malformed ID. |
| catalogAdminCategories | Active/inactive/empty и hidden descendants, malformed query, повреждённое дерево даёт 500. |
| catalogAdminCreateCategory | Root/child/depth 3, depth >3, неизвестный родитель, JSON ошибки, title rune bounds и oversized. |
| catalogAdminUpdateCategory | Absent/null/value, subtree move, self/cycle, unknown ID, конкурентные opposing moves, rollback и отказ пустого PATCH. |
| catalogAdminProducts | Both states/true/false, административное скрытое поддерево, invalid boolean, sorted pages. |
| catalogAdminProduct | Полный агрегат со скрытыми memberships, nullable поля, invalid/missing UUID. |
| catalogAdminCreateProduct | Inactive, дубликаты и отсутствующие ссылки, private rejection, reuse, rollback целого товара, целые price и decimal boundaries. |
| catalogAdminUpdateProduct | Tri-state, пустой вложенный nutrition, activation с новой галереей, deactivation с пустой, rollback и последние effective category/photo, конкурентные gallery replacement и attach/delete. |
| catalogAdminUploadImage | Ready/public, wrong/missing part, extra part, oversized/chunked multipart, unsupported media, admission до первого Read, timeout/cancel и тест реального S3. |
| catalogAdminImages | unused_only учитывает Catalog и Chat, private исключены, invalid query и pagination bounds. |
| catalogAdminDeleteImage | 204 при первом и повторном удалении, pending/unknown/private/linked, attach vs delete и attach vs cleanup, отмена и повтор после purge. |

## 20. Remaining Decisions

**Неутверждённые defaults.** Единая валюта RUB, nullable описание/вес/КБЖУ (вес всего набора, КБЖУ на 100 г), граница БЖУ 0..100, decimal strings, JSON integer цены до 2^53−1, title/description/query/category caps из §13, JSON body 64 KiB и локальная strict keys policy. Admin category default true, обработка повреждённого admin tree, Breadcrumb fallback, галерея с полным replacement и каноническими позициями. Поиск literal case-insensitive substring, фильтр потомков, пустая страница для неизвестной/скрытой категории, sort whitelist/newest, offset 0..10000, limit 1..100 default 20, has_more без total_count, Home reuse. Entry-time admin authorization, last successful write wins, правила правок active, отсутствие hard delete, семантика повторного DELETE, transport ownership Images и error codes/statuses. Upload: один файл, 64 KiB overhead, body cap, 2 in-flight без очереди, read timeout до 10 с и 408 при нём. Настройки orphan retention, права удаления/reuse, collation и release budget остаются открытыми. [Согласованные правила](catalog-architecture.md#2-approved-business-decisions)

**Уточнения проекта.** Набор путей совпадает с предложенным. Дерево возвращается массивом. Код роли — существующий account_forbidden. Для read timeout добавлен явный кандидат 408. Multipart требует bounded spool или эквивалентной проверки всех parts до Upload, чтобы лишняя часть не оставляла объект после 400. 64 KiB нельзя получить текущим ReadJSON без локального изменения при реализации. Политика Upload публикует изображение сразу и поэтому требует согласования orphan budget независимо от публикации продукта. Архитектурный документ 26.2 остаётся историей принятых бизнес-решений и предложений; этот документ конкретизирует будущий wire contract.

## Реализация HTTP · 26.8

Catalog JSON ограничен 64 KiB. Тест максимального запроса включает 5000 символов описания и 200 символов заголовка, закодированных 12-байтовыми surrogate escapes, 25 UUID, все поля КБЖУ и остальные поля команды. Объект помещается в лимит. Используются точные ключи snake_case, повтор ключа и невалидный UTF-8 отклоняются; обработка непарных UTF-16 surrogates соответствует `encoding/json`.

Upload использует один part `file`, `IMAGES_MAX_SIZE_BYTES` для файла и ещё максимум 64 KiB для multipart overhead. Лимит применяется к потоку, включая запросы без Content-Length. Временные данные на диск ограничены размером файла на принятый запрос и числом in-flight запросов. При defaults это до 10 MiB полезных данных staging на процесс. Слот удерживается до завершения Images.Upload и освобождения временного файла. Приложение отвечает 429 без обещания Retry-After. Production ingress и temp-volume budget должны быть проверены отдельно.

Новые запросы admin проходят актуальные Auth-проверки Redis-сессии, статуса аккаунта, роли и auth_version. После допуска операции последующий отзыв не гарантирует её прерывание. Существующий Auth, cookie и policy не изменены. Денормализованные данные хранилища в Catalog DTO отсутствуют.

[Production router](../internal/app/router.go) · [HTTP smoke](../internal/app/catalog_e2e_test.go) · [OpenAPI](openapi.json)
