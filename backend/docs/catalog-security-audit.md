# Catalog Security Audit · 26.10.1

## 1. Executive Summary

**Ready with limitations.** Подтверждены два Low finding. Публичная проекция и бинарная выдача применяют разные условия к историческим метаданным изображений. Закрытый лимит staging учитывает активные загрузки, но не учитывает остатки предыдущих процессов. Critical, High и Medium findings, новые для Catalog, в рассмотренных путях не подтверждены. UI-SA-03 остаётся Partially Fixed.

В изолированном E2E отказ Redis дал 503 для административного чтения и записи. При отмене загрузки во время чтения multipart освободились оба transport slots, временные файлы исчезли, ready rows и S3 objects не появились.

## 2. Audit Scope

Проверены Catalog transport, domain, UseCase, PostgreSQL projections, Auth/Accounts authorization, Images attach/delete/upload/cleanup, конфигурация, миграции, generated OpenAPI и существующие отчёты. Изучены AGENTS, Go Style Guide, Catalog analysis/architecture/API/test report, Auth/Accounts architecture и audit, Users/Images architecture/API/audit и backend final verification. Динамические проверки запускались на одноразовых PostgreSQL, Redis и Silo. Production code, тесты в репозитории, migrations, CI и API contracts не изменены. [Правила](../AGENTS.md) · [Отчёт 26.9](catalog-test-report.md) · [Baseline 25.19.3](backend-final-verification.md)

## 3. Repository Snapshot

| Параметр | Значение |
| --- | --- |
| Ветка | feature/catalog |
| HEAD | 56fdddb74dd9039597080bf7ff8c53579d4d8986 |
| Локальная main и merge-base | cbd066b5b113f54285a554f59c6695d4a2bd82a8 |
| Начальный status | Чистые индекс и рабочее дерево |
| main...HEAD | 83 файла, 10 223 добавленные строки и 498 удалённых. Catalog, Images integration, app wiring, документация, тесты |
| Зависимости и конфигурация | go.mod, go.sum, ENV example, Dockerfile, Compose и CI совпадают с локальной main. Новых ENV keys нет |
| Миграции | 20261230102037_sloy_catalog_activation_price.sql |
| Маршруты | 13 новых Catalog operations, 26 API operations суммарно и два health routes |

[Роутер](../internal/app/router.go#L21) · [Миграция](../migrations/20261230102037_sloy_catalog_activation_price.sql#L1)

## 4. Threat Model

| Активы | Акторы и применимые угрозы | Граница |
| --- | --- | --- |
| Каталог, цены, дерево и публикация | Anonymous и customer пытаются читать скрытые данные или писать через admin. Admin и параллельные клиенты меняют пересекающееся состояние | Роутер, Principal, DTO, PostgreSQL TX |
| Sessions, роли и авторство | Просроченный, отозванный или скомпрометированный admin session, blocked/deleted account, Redis outage | Access cookie, Redis session, SQL account, role, Origin и CSRF |
| Public/private images и S3 | Legacy metadata, параллельные attach/delete, будущий Chat writer, неопределённый ответ Put или commit | Images row lock, access guard, storage и cleanup worker |
| DB, S3, CPU, RAM, temp disk | Анонимные запросы чтения, медленный клиент, чрезмерная нагрузка, сбой процесса или зависимости | Входные budgets, ingress, worker и system quotas |

Скомпрометированная admin сессия сохраняет предусмотренные полномочия до отзыва. Future Chat writer учитывается как интеграционная граница, поскольку production writer отсутствует.

## 5. Attack Surface

Префикс всех путей — /api/v1. P — публичный запрос без Auth/Origin/CSRF. R — access cookie, актуальная сессия и роль admin. W — Origin либо доверенный Referer, access cookie, admin, CSRF. Все строки используют общий 500/503, R/W дополнительно 401/403. GET и DELETE не декодируют тело и не имеют отдельного body cap, сервер применяет read deadlines. Неизвестные query keys и повторы отклоняются на Catalog.

| Метод и путь | Доступ | Вход и пределы | Эффект | Дополнительные ошибки |
| --- | --- | --- | --- | --- |
| GET /catalog/categories | P | Без query | Effective tree с видимыми товарами | 400 |
| GET /catalog/products | P | category_id, q, sort, offset, limit | Public page | 400 |
| GET /catalog/products/{id} | P | UUID, без query | Public detail | 400/404 |
| GET /admin/catalog/categories | R | Без query | Полное дерево | 400 |
| POST /admin/catalog/categories | W | JSON ≤64 KiB, без query | Добавить категорию | 400/404/409/413/415 |
| PATCH /admin/catalog/categories/{id} | W | UUID, JSON ≤64 KiB | Изменить title, parent, active | 400/404/409/413/415 |
| GET /admin/catalog/products | R | Public list filters плюс is_active | Admin page | 400 |
| GET /admin/catalog/products/{id} | R | UUID, без query | Admin detail | 400/404 |
| POST /admin/catalog/products | W | JSON ≤64 KiB | Атомарно создать inactive aggregate | 400/404/409/413/415 |
| PATCH /admin/catalog/products/{id} | W | UUID, JSON ≤64 KiB | Атомарно изменить aggregate | 400/404/409/413/415 |
| GET /admin/catalog/images | R | unused_only, offset, limit | Public ready metadata и projection ссылок | 400 |
| POST /admin/catalog/images | W | multipart/form-data, один file, 5 MiB по умолчанию плюс ≤64 KiB overhead | Public Upload с actor из Principal | 400/408/413/415/429 |
| DELETE /admin/catalog/images/{id} | W | UUID, без query | Логически удалить public unused image | 400/404/409 |
| GET /images/{id} | P | UUID, тело и query не участвуют | Поток JPEG/PNG или унифицированный not found | 400/404 |

List: q до 200 рун, offset 0–10000, limit 1–100, фиксированный sort. У public image после начала передачи ошибка чтения завершает поток без JSON ответа. Маршруты сверены с OpenAPI: альтернативных production-регистраций для Catalog не найдено. [Handler registrations](../internal/modules/catalog/transport/http/handler.go#L22) · [Router middleware](../internal/app/router.go#L36) · [Query parsing](../internal/modules/catalog/transport/http/request.go#L119) · [Images GET](../internal/modules/images/transport/http/handler.go#L37)

## 6. Authentication and RBAC

Auth валидирует Access JWT и состояние сессии, читает текущую роль, account status и auth_version из Accounts. Admin groups используют RequireRole(admin), а uploader только Principal.AccountID. DTO не содержат role, account_id или uploader ID. Redis outage probe с живой БД показал 503 на admin GET и POST, отсутствующую запись и успешный public GET. 26.9 покрывает anonymous/customer, expired/revoked/blocked/deleted, role downgrade и auth_version mismatch. [Authenticate](../internal/modules/auth/usecase/authenticate.go#L23) · [Roles](../internal/transport/http/middleware/role.go#L10) · [Uploader](../internal/modules/catalog/transport/http/images.go#L52)

Entry-time policy согласована в Catalog API. Допущенные write операции, включая multipart, могут завершиться после отзыва. Реальный тест удерживает tree lock, отзывает сессию, затем видит успешный уже допущенный write и 401 нового запроса. Срочная принудительная отмена admin mutations потребует отдельного согласования. [Контракт](catalog-api.md#3-authorization) · [Проверка отзыва](../internal/app/catalog_concurrency_e2e_test.go)

## 7. CSRF and Origin

Для всех W общий порядок Origin → Authenticate → RequireRole → RequireCSRF. Origin принимается ровно один, без списка через запятую. При его отсутствии проверяется единственный Referer. Ошибочный Origin не переключает проверку на Referer. CSRF требует один заголовок и сверку с текущей сессией. Ни multipart, ни DELETE не обходят общий middleware. Missing/invalid/cross-session CSRF и missing/untrusted Origin проверены штатной матрицей. Дубликаты и Referer fallback сведены с реализацией middleware. [Origin](../internal/transport/http/middleware/origin.go#L42) · [CSRF](../internal/transport/http/middleware/csrf.go#L18) · [Матрица](../internal/app/catalog_matrix_e2e_test.go)

## 8. Input Validation

Локальный JSON decoder ограничивает тело до чтения, проверяет UTF-8, объект, точные имена и дубликаты декодированных keys, включая nutrition, затем typed decode отклоняет trailing values. Непарный surrogate нормализуется encoding/json до U+FFFD. Это известная граница UI-SA-09 и вопрос совместимости, а не отдельный обход. UUID — ненулевой и стандартной длины. PATCH различает absent/null/value. Категории/галерея проверяют nil, повторы и размер, числа декодируются в типизированные поля. DTO не принимают ID, timestamps, image keys, role, visibility и computed is_visible. Create product всегда inactive. Ненужное тело на DELETE не разбирается, хотя описание ошибок допускает 400 на тело. Это расхождение контракта, без обхода Auth/CSRF. [Parser](../internal/modules/catalog/transport/http/request.go#L24) · [DTO](../internal/modules/catalog/transport/http/dto.go#L15) · [Create SQL](../internal/modules/catalog/repository/products.go#L12)

## 9. SQL Security

Параметризованы IDs, UUID arrays, текст поиска, pagination и значения PATCH. Динамические ORDER BY выбираются из констант productSort, а SQL композиция включает только фиксированные CTE и projections. LIKE wildcard и escape character экранируются отдельно от параметризации. Recursive queries используют visited path. Свежие timeout и бюджет ресурса важны и при отсутствии SQL injection. [Queries](../internal/modules/catalog/repository/queries.go#L46) · [Sort whitelist](../internal/modules/catalog/repository/queries.go#L105) · [Relationships](../internal/modules/catalog/repository/relationships.go#L26) · [Image listing](../internal/modules/images/repository/attachments.go#L86)

## 10. Business Invariants

Цена в целых копейках, int64, SQL BIGINT, >0 и domain ceiling 2^53−1. HTTP integer rejects overflow, decimal и exponent. КБЖУ проходит ASCII decimal parser, целые сотые и pgtype.Numeric без float conversion. Null и zero различаются, all-null удаляет строку. Будущие Orders должны проверять актуальную цену и активность/видимость на сервере и сохранять ценовой snapshot. [Price](../internal/modules/catalog/domain/product.go#L19) · [Nutrition domain](../internal/modules/catalog/domain/nutrition.go#L20) · [Numeric decoding](../internal/modules/catalog/repository/nutrition.go#L72)

Дерево ограничено тремя уровнями, move проверяет всё поддерево под эксклюзивным xact lock. Public list/detail/tree используют общий visible_products и effective ancestry. Скрытие родителя не изменяет stored is_active товара. Combined PATCH проверяет итоговые категории и галерею. Расхождение read predicate и требуемых ready metadata описано в CAT-SA-01. [Hierarchy](../internal/modules/catalog/usecase/categories.go#L51) · [Recursive tree](../internal/modules/catalog/repository/sql/category_tree.sql#L1) · [Publication predicate](../internal/modules/catalog/repository/sql/visible_products.sql#L1)

## 11. Transactions and Concurrency

Catalog owns root commit через WithTx, отклоняет наружную TX и устанавливает READ COMMITTED до блокировок. Условия проверяются свежими statements после advisory/row locks. Tree shared/exclusive использует advisory tuple (1397509977, 1). Product write lock предшествует блокировкам image ID; наборы блокируются в UUID order. При create строка insert принадлежит текущей TX. S3/Redis I/O внутри Catalog SQL TX отсутствуют. HTTP success следует за подтверждённым commit. Ошибка ответа commit может означать неопределённый результат, поэтому автоматическую компенсацию товарной операции применять нельзя. No-op PATCH сохраняет updated_at. [Write boundary](../internal/modules/catalog/usecase/usecase.go#L28) · [Advisory locks](../internal/modules/catalog/repository/categories.go#L32) · [Aggregate mutation](../internal/modules/catalog/usecase/products.go#L69) · [Commit and pool affinity](../pkg/postgres/tx.go#L49)

## 12. Image Reference Protection

Catalog attach/replace проверяет retained/new rows под image lock. Чистая перестановка сохраняет membership и сериализуется product lock. Delete удерживает тот же image lock и выполняет новый statement с обеими таблицами ссылок. Cleanup обрабатывает только committed deleted с completed upload и повторной проверкой references, затем выполняет S3 Delete вне TX. SQL FK защищает целостность metadata, а протокол защищает объект. Проверены attach/delete в обоих порядках, rollback, reuse, Chat fixture, UUID ordering и cancellation. Прямой SQL writer и будущий Chat writer остаются доверенной границей. [Gallery](../internal/modules/catalog/usecase/images.go#L12) · [Image locks](../internal/modules/images/repository/attachments.go#L33) · [Cleanup recheck](../internal/modules/images/repository/cleanup.go#L54) · [Concurrency tests](../internal/modules/catalog/usecase/tests/images_test.go)

## 13. Multipart Security

Transport допускает ровно один file, проверяет boundary, initial headers, file size, окончание структуры и суммарный бюджет до Upload. Чтение контролируется даже при отсутствии Content-Length. Имя файла и MIME только входные метаданные, локальное имя создаёт os.CreateTemp, S3 key генерирует Images. Follow-up part отклоняется до любых writes в Images. MIME epilogue учитывается в общем лимите и не используется. Успешный metadata ответ формируется после Images.Upload. [Staging](../internal/modules/catalog/transport/http/images.go#L120) · [Upload](../internal/modules/images/usecase/upload.go#L39)

## 14. Resource Management

По умолчанию два transport slots до чтения без очереди. Каждый держится до удаления temp файла после обработки. Image processor использует свои bounded running/waiting slots на общем обработчике и держит running slot через S3 Put/компенсацию. Файлы создаются с приватными правами, размер по умолчанию до 5 MiB, до 10 MiB активного полезного staging на процесс плюс файловые накладные расходы. Server deadlines и дополнительный read timeout ограничивают slow body. Controlled cancellation probe наблюдал существующий temp файл, отменил запрос, дождался удаления, затем одновременно занял оба слота заново, отменил их и выполнил штатный upload. S3/SQL state до следующего успешного upload не изменились. Processor получает только целиком проверенное тело, отдельный слот на отменённой стадии staging не должен приобретаться. Ошибки cleanup файлов и аварийные остатки — CAT-SA-02. [Admission](../internal/modules/catalog/transport/http/images.go#L73) · [Processor admission](../internal/modules/images/processing/processor.go#L107)

JPEG/PNG/WebP определяются по содержимому, decoding предваряет проверка размеров и пикселей, после decoder размеры проверяются повторно. Re-encode ограничен writer cap и удаляет исходные metadata. APNG/animated WebP отклоняются. Defaults 4096×4096, 16 777 216 пикселей, 5 MiB вход и выход. Для 8-байтового представления пикселя полный буфер может составить 128 MiB на изображение, дополнительно вход, выход и scratch decoder. Это оценка составляющей, не верхняя граница heap. Синхронный стандартный decoder не прерывается посреди Decode. [Processor pipeline](../internal/modules/images/processing/processor.go#L68) · [Defaults](../internal/config/images.go#L9)

Public tree не имеет pagination и может отдавать все видимые категории. Limit/offset ограничивают результат list, но не всю работу CTE, ILIKE и сортировки. 26.9 на 600 товарах измерил около 98/133/77 мс для public/admin/tree в локальном race-прогоне, по одному statement. Подключения к PG ограничены pool, бинарная выдача потоковая, но активные публичные запросы и S3 streams нуждаются в ingress budget. Это расширение оценки существующего UI-SA-01. [Query plan evidence](catalog-test-report.md#22-performance-sanity-check) · [Server timeouts](../internal/app/router.go#L74)

## 15. S3 Lifecycle

CreatePending → Put → MarkReady. При ошибке Put выполняется best-effort компенсация и не выставляется completed без подтверждения. При неопределённом MarkReady сначала перечитывается состояние, ready объект сохраняется. Cleanup исключает uncertain upload из подтверждённой физической очистки. Late Put остаётся открытым через UI-SA-02. Public ready upload доступен до attach по утверждённому контракту, unused ready могут накапливаться. Versioning/Object Lock и реальный факт удаления версий зависят от production provisioning, как и private bucket, TLS, least privilege и отказ anonymous S3. [Compensation](../internal/modules/images/usecase/upload.go#L68) · [Cleanup](../internal/modules/images/usecase/cleanup.go#L11) · [S3 config](../internal/config/storage.go)

## 16. Information Disclosure

Public/admin DTO отделены, Images listing не сериализует object_key, uploader или credentials. Private/pending/deleted и неизвестный ID используют одинаковый 404 для корректных строк. Public GET сверяет metadata S3, выставляет Content-Type/Length, nosniff, no-store и ограничивает io.Copy. UUID идентифицирует ресурс, доступ решает политика. Stream warning содержит безопасную категорию и счётчики, ответы не передают err.Error, SQL и SDK payload. Dev mail logging остаётся отдельным SA-10. [Images stream](../internal/modules/images/transport/http/handler.go#L37) · [Catalog errors](../internal/modules/catalog/transport/http/errors.go) · [DTO](../internal/modules/catalog/transport/http/dto.go)

## 17. Migration Security

Catalog activation migration добавляет categories.is_active с default true и positive price CHECK. Историческая нулевая цена блокирует upgrade, данные не правятся. Миграция не чинит существующие cycles/depth, public CTE ограничивает пути от корректных корней, admin обнаруживает повреждение дерева. Fresh/upgrade/down/up проверены на одноразовой PostgreSQL. DDL duration на production и совместимость смешанного rollout не проверялись, UI-SA-08 открыт. [Migration](../migrations/20261230102037_sloy_catalog_activation_price.sql#L1) · [Migration tests](../migrations/tests/catalog_test.go)

## 18. Configuration Review

Branch не меняет ENV. Существующая конфигурация проверяет положительность timeouts/size/concurrency, защищает arithmetic bounds и требует production S3 TLS без auto-create. HTTP JSON и multipart имеют отдельные лимиты. TMPDIR задаётся средой процесса, отдельного Catalog quota или janitor нет. Startup проверяет зависимости, readiness ограничен временем. [Images config](../internal/config/images.go#L20) · [Server config](../internal/config/server.go#L19) · [Readiness](../internal/app/router.go#L26)

## 19. Dependency Audit

main...HEAD не меняет go.mod/go.sum. Go 1.26.12, go mod verify прошёл. govulncheck v1.8.0: 0 достижимых, 8 на уровне импортируемых пакетов, 37 на уровне модулей без установленного вызова. x/image v0.45.0 вне затронутых диапазонов GO-2026-5061, GO-2026-4961 и GO-2026-6222. Go 1.26.12 включает fixes MIME/multipart and net/http. Это Go source scan; проверка runtime images, бинарный scan и SBOM не выполнялись. Go build и Alpine runtime зафиксированы тегами, Silo зафиксирован digest, PostgreSQL и Redis в Compose заданных major tags. [go.mod](../go.mod) · [Dockerfile](../Dockerfile#L1) · [Compose](../compose.yaml#L6) · [Go release history](https://go.dev/doc/devel/release) · [GO-2026-5061](https://pkg.go.dev/vuln/GO-2026-5061) · [GO-2026-4961](https://pkg.go.dev/vuln/GO-2026-4961) · [GO-2026-6222](https://pkg.go.dev/vuln/GO-2026-6222)

## 20. Secret Scanning

Gitleaks не найден. Redacted эвристика по добавленным строкам всех commit main..HEAD не нашла markers PEM private keys, AWS keys, JWT literals или длинных credential-shaped assignments для заданных ENV. Отслеживаемых .env нет. Метод не покрывает нестандартные форматы, другие ветки, runtime secrets и внешние логи. Значения не выводились.

## 21. OpenAPI Security

Parity, локальные refs, уникальные IDs, public/no security, admin accessCookie, один Security Requirement с accessCookie AND csrfToken для mutations, multipart file, PATCH nullable, numeric/error schemas проверены штатными тестами. Внешний валидатор отсутствует и не запускался. OpenAPI JSON не изменялся. [Route parity](../internal/app/routes_test.go) · [OpenAPI tests](../internal/docs/tests/docs_test.go) · [Spec](openapi.json)

## 22. Previous Findings Status

Статусы ниже сравниваются с последним опубликованным статусом соответствующего finding. Тестовые доказательства не меняют эксплуатационные условия.

| ID | Прежний → текущий | Дополнительное доказательство и остаток | Зона | Merge / production |
| --- | --- | --- | --- | --- |
| UI-SA-01 | Open → Open | Catalog добавил publicly accessible list/tree/detail. Пределы выдачи и SQL планы проверены, входной бюджет запросов/streams не задан production fixture | Catalog, Images, ingress | Нет / да |
| UI-SA-02 | Partially Fixed → Partially Fixed | Действующие S3 fault/late Put checks сохранены. Стойкой reconciliation для позднего Put нет | Images, S3 | Нет / да для автоматической reconciliation |
| UI-SA-03 | Partially Fixed → Partially Fixed | HTTP attach/delete и оба deterministic PG schedules прошли. Chat проверен SQL fixture, будущий writer и прямой SQL вне протокола остаются | Catalog, Images, Chat | Нет / да для интеграции новых writers |
| UI-SA-04 | Open → Open | Test storage прошёл, семантика version IDs и Object Lock целевого bucket не аттестована | S3, cleanup | Нет / да |
| UI-SA-05 | Open → Open | Private guard подтверждён в приложении. TLS, anonymous denial, IAM и bucket privacy среды требуют отдельной проверки | S3, infrastructure | Нет / да |
| UI-SA-06 | Fixed → Fixed для Users | Users PATCH сериализуется через Accounts. Catalog использует отдельно согласованную entry-time policy, повторён её E2E | Users, Accounts, Catalog | Нет / условно для более строгой политики |
| UI-SA-07 | Fixed → Fixed для активных операций | Динамически подтверждены cancellation, освобождение слотов и удаление штатных staging files. Quota и crash residue вынесены в CAT-SA-02 | Images, Catalog upload | Нет / да для temp/ingress budget |
| UI-SA-08 | Open → Open | Fresh, upgrade/down/up на одноразовой PG прошли. Mixed deployment и длительность DDL на реальном объёме остаются | DB, deployment | Нет / да |
| UI-SA-09 | Deferred → Deferred | Catalog уже отклоняет duplicate keys и case mismatch. Go surrogate replacement и прежний shared decoder остаются | Catalog, Users, Auth | Нет / нет |
| UI-SA-10 | Fixed → Fixed | Readiness checks сохранились, Redis outage не стал fail-open на Catalog | App, Redis, PostgreSQL, S3 | Нет / нет |

[Прежний аудит](users-images-security-audit.md#статус-после-269) · [Users guard](../internal/modules/accounts/usecase/profile_update.go) · [Auth audit](auth-accounts-security-audit.md)

Применимые Auth/Accounts findings сохраняют статусы и блокеры последнего аудита:

| ID | Прежний → текущий | Доказательство или оставшийся риск | Merge / production |
| --- | --- | --- | --- |
| SA-01 | Partially Resolved → Partially Resolved | Redis budgets проверены, proxy и edge budgets среды не аттестованы | Нет / да |
| SA-02, SA-04 | Resolved → Resolved | Общие budgets и bounded revocation прошли Redis tests | Нет / нет |
| SA-03, SA-07 | Open → Open | Production mail delivery и timing не проверены, app по-прежнему использует dev provider | Нет / да для запуска Auth |
| SA-05, SA-09 | Open → Open | Sliding lifetime и strict rotation trade-offs унаследованы, admin Catalog использует те же sessions | Нет / зависит от политики |
| SA-06 | Open → Open | Fail-closed при отказе не подтверждает production ACL/TLS и изоляцию Redis | Нет / да |
| SA-08, SA-10 | Open → Open | Shared JSON semantics и dev OTP log сохраняются. Catalog decoder локальный | Нет / изоляция dev/test logs |
| SA-11, SA-12 | Open → Open | Retention связанных данных и best-effort cleanup после COMMIT унаследованы. Account state и auth_version блокируют новые запросы | Нет / условно для retention |
| SA-13, SA-14, SA-16 | Resolved → Resolved | Патченные pgx/x/text и startup redaction сохранены, новый source scan не выявил достижимых findings | Нет / нет |
| SA-15 | Partially Resolved → Partially Resolved | Redis tests прошли, частичные ACL/runtime faults требуют отдельной проверки | Нет / условно для Redis rollout |
| SA-17 | Open → Open | Oversized legacy session index остаётся условием rollout. Catalog не менял старые индексы | Нет / условно на legacy данных |

## 23. New Catalog Findings

### CAT-SA-01 · Public Catalog и Images используют разные предикаты готовности

- **Severity Low, confidence high.** Подтверждено сверкой SQL constraints и кода. Предпосылка — историческая или импортированная metadata, записанная доверенным writer вне Images Upload.
- **Инвариант.** Публичная карточка должна ссылаться на выдаваемое изображение. Public list/detail и выбор главного изображения используют status=ready и visibility=public без upload_completed и проверенного MIME. DDL допускает ready с upload_completed=false и непустым MIME вне JPEG/PNG. LockPublicAttachments отклоняет обе разновидности metadata. OpenPublic отклоняет неподдерживаемый MIME, но его текущая доменная проверка не требует upload_completed для ready.
- **Проверяемый сценарий.** В изолированном fixture импорта сравнить eligibility уже привязанного исторического ready объекта с attach guard и результатом Images GET. Основные штатные Upload и attach paths записывают completed и проверяют MIME под блокировкой.
- **Воздействие.** Идентификатор некорректного файла может попасть в публичную карточку, где файл не выдаётся. Для исторической public ready записи с допустимым MIME бинарная выдача игнорирует отсутствие маркера завершённости. Private images остаются исключены.
- **Ремедиация.** Согласовать один invariant выдаваемого изображения и применить к eligibility, main image, public detail и бинарному GET. Проверить legacy rows read-only до решения о remediation. Сложность небольшая–средняя. Merge blocker — нет. Production blocker — условно при наличии импортированных или legacy metadata вне инварианта.

[Visible products](../internal/modules/catalog/repository/sql/visible_products.sql#L13) · [Main image](../internal/modules/catalog/repository/queries.go#L30) · [Detail](../internal/modules/catalog/repository/queries.go#L138) · [Attach validation](../internal/modules/images/usecase/attachments.go#L28) · [Public metadata](../internal/modules/images/usecase/usecase.go#L26) · [Domain lifecycle](../internal/modules/images/domain/image.go#L57) · [SQL constraints](../migrations/20261229180000_sloy_image_cleanup.sql#L15)

### CAT-SA-02 · Аварийные остатки staging выходят за бюджет активных загрузок

- **Severity Low, confidence high по коду.** Штатная отмена подтверждена динамически. Process crash и filesystem fault не вводились. Предпосылка — writable temp filesystem, переживающий процесс, аварийное прерывание после staging или ошибка удаления файла.
- **Инвариант.** Disk budget должен учитывать весь staging lifecycle. Файлы удаляются через defer, ошибки Remove игнорируются. Нет startup recovery для файлов предыдущего процесса. После аварийного завершения defer не выполняется, а transport semaphore нового процесса учитывает только новые запросы.
- **Проверяемый сценарий.** При проверке deployment определить, переживает ли temp volume перезапуск, и подтвердить судьбу недействительных staging файлов. Динамическая проверка штатной отмены показала, что при живом процессе файлы удаляются и слоты освобождаются.
- **Воздействие и сдерживание.** Остатки могут накапливать байты до исчерпания filesystem и удерживать исходные изображения с embedded metadata до очистки. Временные файлы приватны, ограничены по размеру, путь не контролируется клиентом. Удалённого чтения остатка через Catalog не обнаружено.
- **Ремедиация.** Выделить quota-bound temp storage, проверяемый lifecycle удаления при перезапуске и безопасную диагностику отказов Remove. Если применяется зачистка, ограничить её выделенной директорией и принадлежащими процессу файлами, исключить живые instances. Сложность небольшая–средняя. Merge blocker — нет. Production blocker — до проверки temp volume budget и политики остаточных файлов.

[Upload cleanup](../internal/modules/catalog/transport/http/images.go#L99) · [Disk staging](../internal/modules/catalog/transport/http/images.go#L120) · [Temp file creation](../internal/modules/catalog/transport/http/images.go#L144)

## 24. Verification Results

| Проверка | Passed | Failed | Skipped / Not executed |
| --- | --- | --- | --- |
| make ci, go mod verify, git diff --check | Да, Go 1.26.12, lint 0 issues | 0 | Интеграции в обычном make ci пропускаются без флагов |
| Silo Auth/Accounts/Catalog E2E и два временных защитных probe | 107 тестов и подтестов, включая оба probe | 0 | 0 |
| Catalog/Images PostgreSQL и миграции, targeted race | 165 тестов и подтестов | 0 | 0 |
| Auth Redis, targeted race | 28 тестов и подтестов | 0 | 0 |
| Silo bucket/storage, targeted race | 13 тестов и подтестов | 0 | 0 |
| govulncheck ./... | 0 reachable, 8 imported-package, 37 module-only | 0 | Binary/runtime image scan: Not executed |
| OpenAPI parity и schema assertions | Да | 0 | Внешний validator: Not executed |
| Redacted heuristic secrets review | Да | 0 | Gitleaks: Not executed, инструмент не найден |

Временный test-only Go overlay использовал production router и fixtures. Для upload probe читался обычный неполный multipart через io.Pipe, отмена выполнялась после наблюдения temp файла. После отмены проверялись filesystem, reuse обоих slots, metadata rows и S3 objects. Redis probe закрывал только клиент Redis одноразовой сборки, оставляя БД и публичное чтение работоспособными. Full integration regression и отдельный MinIO Server были пройдены на 26.9 и не повторялись полностью в аудите. Crash, disk exhaustion, worst-case load, production infrastructure и mixed rollout не запускались.

## 25. Merge Blockers

Новые Critical/High merge blockers не обнаружены. CAT-SA-01 и CAT-SA-02 остаются P1 следующего этапа. UI-SA-03 учитывает, что Catalog и Images writers используют общий протокол, а будущий Chat writer должен подтвердить его отдельно.

## 26. Production Release Blockers

- UI-SA-01 и унаследованный SA-01 — измеримый ingress budget, защита публичных потоков и фактическая proxy/edge policy.
- UI-SA-04/UI-SA-05 и CAT-SA-02 — подтверждение private S3, TLS, IAM, versioning/Object Lock и bounded temp-volume lifecycle.
- UI-SA-08 — миграционный порядок, preflight и rollback в целевой среде.
- SA-06/SA-07 — production Redis isolation и реальный Mail Provider. SA-11/SA-17 — утверждённое retention и проверка legacy session indexes.
- UI-SA-02 и UI-SA-03 — границы автоматической reconciliation и любых новых writers. Release не должен заявлять эти гарантии в невыполненной части.

## 27. Deferred Improvements

Задокументированное поведение непарных surrogates, уточнение отказа на тело у bodyless операций, решение о более строгом in-flight revoke, замеры query cost при реалистичном размере базы, проверка внешним OpenAPI validator и runtime image scan. Продуктовый контракт жизненного цикла не изменялся.

## 28. Recommended Remediation Plan

| Приоритет | Действия |
| --- | --- |
| P0 | Новых Critical/High merge defects не подтверждено |
| P1 | CAT-SA-01 — согласовать и проверить общий ready predicate. CAT-SA-02 — гарантировать quota и lifecycle staging. Добавить регрессии перед 26.10.4 |
| P2 | Отработать ingress, S3/Redis provisioning, Mail Provider, migration rollout и эксплуатационные бюджеты |
| P3 | Перед интеграцией Chat потребовать тот же image row lock и проверку policy. Перед Checkout закрепить серверный snapshot цены и eligibility |
| P4 | Уточнить entry-time revocation, JSON interoperability и развить нагрузочные измерения |

## 29. Final Verdict

**Ready with limitations.** Catalog готов к Code Review и этапу 26.10.3. Повтор полной интеграционной регрессии требуется в 26.10.4. Production release зависит от P1/P2, существующих security findings и принимаемой политики для следующих writers.

## Статус после 26.10.3

- **CAT-SA-01 — Fixed для кода.** Public Catalog, библиотека, attach и Images GET согласованы по ready/public/completed, MIME и размеру. Исторические связи остаются доступны admin для исправления. Production preflight не запускался.
- **CAT-SA-02 — Partially Fixed.** Таймер ограничен staging scope, отказ cleanup диагностируется без путей. Постоянные E2E подтверждают отмену и освобождение слотов. Одноразовый Docker fixture подтвердил ограниченный tmpfs при container restart/SIGKILL/recreate. Production выделение, quota и process-restart policy остаются открытыми.
- **UI-SA-03 — Partially Fixed.** Lock order и reference checks сохранены. Future Chat writer и неопределённые Put не входят в закрытую область.

[Изменения и доказательства](catalog-remediation.md)
