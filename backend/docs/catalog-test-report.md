# Catalog Integration & E2E · 26.9

## 1. Scope

Проверены зарегистрированные маршруты Catalog, инварианты категорий и товарного агрегата, взаимодействие с Auth и Images, SQL-блокировки и S3 lifecycle.

## 2. Environment

Linux, Go 1.26.12 и gofmt из того же toolchain. Одноразовые PostgreSQL 18 Alpine, Redis 7 Alpine и S3 на loopback. Штатный fixture использует Silo, дополнительный overlay — MinIO RELEASE.2025-09-07T16-13-09Z с image ID `sha256:a1a8bd4ac40ad7881a245bab97323e18f971e4d4cba2c2007ec1bedd21cbaba2`. [E2E fixture](../internal/app/e2e_fixture_test.go) · [S3 fixture](../internal/app/s3_e2e_test.go)

## 3. Baseline

Ветка `feature/catalog`, HEAD `a462728d13c471ef2d471cd1f8c53579d4c7f245`, merge-base с локальной main `cbd066b5b113f54285a554f59c6695d4a2bd82a8`. Рабочее дерево и индекс на входе чистые. Этап 26.8 подключил 13 операций Catalog. Всего 26 операций под /api/v1 и два health routes. Предыдущий полный прогон 26.8 — 1142 passed, 0 failed, 0 skipped. Последняя миграция — `20261230102037`, исходная Catalog — `20261221201317`, жизненный цикл Images — `20261229180000`. [Архитектура 26.8](catalog-architecture.md#http--268) · [OpenAPI](openapi.json)

## 4. Test architecture

HTTP E2E использует production composition root и chi router в TLS httptest, реальные PostgreSQL, Redis и S3, Email OTP через тестовый LogProvider. Контейнеры, buckets и данные одноразовые. У новых сценариев уникальные аккаунты и имена ресурсов, раздельные cookie jars. SQL fixtures задают роль admin, legacy image states, Chat references и одинаковые timestamps для tie-breaker. [HTTP matrix](../internal/app/catalog_matrix_e2e_test.go) · [HTTP concurrency](../internal/app/catalog_concurrency_e2e_test.go)

## 5. Requirements coverage matrix

| Требование | Исходное покрытие и уровень | Дополнительная проверка и инфраструктура | Граница покрытия |
| --- | --- | --- | --- |
| Категории и visibility | Domain normalization, PostgreSQL hierarchy и UseCase | Реальный HTTP проверяет 3 уровня, ошибки глубины и цикла, move, rollback rename, сортировку, stored/effective flags, скрытые и пустые ветки | Повреждённые legacy-деревья проверяются в repository и UseCase |
| Create, PATCH, nutrition | UseCase shape, merge и rollback, HTTP DTO | Реальный HTTP → PostgreSQL проверяет атомарность, tri-state, timestamps и точные сотые в JSON и numeric | Commit error проверяется unit double |
| Публикация и запросы | Public projections и Images integration | Lifecycle E2E, альтернативная категория, скрытый active товар, combined PATCH, Cyrillic literal search, сортировки с UUID ties, страницы | Offset между конкурентными commits не обещает snapshot |
| Admin и lifecycle аккаунта | HTTP smoke, Auth/Users E2E | Все 10 admin операций, 6 write-путей, чужой CSRF, реальные revoke и in-flight request | Background revoke допущенных операций не гарантируется |
| Multipart и бинарное чтение | Unit admission, staging cleanup, Images processor и S3 E2E | Форматы, лишние части, framing, файл и chunked body caps, PNG alpha и заголовки | Нет отдельного сквозного теста отмены уже идущего multipart чтения |
| Image library, attach/delete | PostgreSQL ordered locks, rollback, S3 retry | HTTP admin list, Catalog/Chat references, shared image, detach, logical и physical delete | Chat проверяется SQL fixture |
| Concurrency | Детерминированные PG schedule в 26.6–26.7 | Два HTTP клиента, PostgreSQL wait observation, повтор concurrency tests | HTTP допускает оба законных порядка commit |
| Faults и миграции | Rollback, uncertain Put, компенсация, migration suite | Полная регрессия, Catalog 503 при недоступном pool, Silo и MinIO fixtures | Неизвестный исход commit требует собственного протокола reconciliation |
| OpenAPI | Parity, IDs, security, references, examples | Schema constraints и реальные DTO/statuses | Внешний валидатор отдельно не запускался |
| Performance | Малый fixture с EXPLAIN | 600 дополнительных товаров, tracer, восемь вызовов на проекцию | Локальный sanity check, без production SLA |

## 6. Domain tests

Переиспользованы TestCategoryNormalized, TestProductNormalized, TestNutrition, TestValidateCategoryIDs и TestNewGallery. [Domain tests](../internal/modules/catalog/domain/tests/catalog_test.go)

## 7. Repository tests

TestCatalogPostgres проверяет дерево, блокировки, constraints, связи и планы SQL. Добавлен query budget tracer. [Repository tests](../internal/modules/catalog/repository/tests/postgres_test.go) · [Performance sanity](../internal/modules/catalog/repository/tests/performance_test.go)

## 8. UseCase tests

Unit проверяет merge, tri-state, commit error и план галереи. PostgreSQL проверки закрывают rollback агрегата и сериализацию writers. [UseCase PostgreSQL](../internal/modules/catalog/usecase/tests/postgres_test.go) · [Attach/delete schedules](../internal/modules/catalog/usecase/tests/images_test.go)

## 9. HTTP tests

Сохранены проверки строгого UTF-8 JSON, UUID, query, body limits, DTO, admission и cleanup. E2E проверяет 400/401/403/404/409/413/415/503. 429 и редактированный 500 проверяются HTTP unit-тестами. [HTTP tests](../internal/modules/catalog/transport/http/handler_test.go)

## 10. E2E scenarios

Сценарии разделены на дерево, цикл товара, rollback создания и КБЖУ, поиск и страницы, multipart, concurrent PATCH, библиотеку и in-flight revoke. Lifecycle сверяет admin/public проекции, timestamps, logical delete, S3 Stat и object_deleted_at.

## 11. Authorization tests

Для 10 admin маршрутов anonymous даёт 401, customer — 403, admin проходит middleware. Для всех шести мутаций проверены missing/invalid/cross-session CSRF и missing/disallowed Origin. Штатный smoke покрывает блокировку, удаление, logout, role downgrade, auth_version и истечение access. Отдельный тест наблюдает ожидающий tree lock в PostgreSQL, отзывает сессию и подтверждает, что допущенная операция завершилась, а новый запрос получил 401.

## 12. Multipart tests

Проверены JPEG, PNG, WebP, прозрачность, Content-Length, MIME, nosniff и no-store. Негативные сценарии включают отсутствующий/пустой/повторный файл, дополнительные metadata, malformed/truncated boundary, неверные байты, тип, размер файла и chunked body, превышение ширины. Сверены rows и S3 objects. Output/pixel limits и освобождение слотов покрывают существующие Images тесты. HTTP fixture использует два admission slots, максимум 4096 байт файла и 64 KiB multipart overhead. Пиковая heap/RSS отдельно не измерялась.

## 13. Concurrency tests

PostgreSQL проверяет противоположные moves, глубину, tree mutation против activation/membership, attach first, delete first, оба rollback, UUID order и cancellation. HTTP добавляет независимые поля, пересечение reorder/replace, activation/deactivation, no-op с записью и attach/delete. Коммит должен оставить целый агрегат и допустимые ссылки.

## 14. Fault injection

Прежние fixtures покрывают S3 Put/Get/Delete, commit error, rollback и context cancellation. Ошибка S3 Delete оставляет retryable candidate. Uncertain Put не подтверждается как очищенный. Новый сценарий проверяет Catalog 503 при закрытии pool. Отдельный сценарий Redis outage на Catalog маршруте не строился, Auth и readiness покрывают отказ Redis штатным E2E.

## 15. PostgreSQL verification

Реальная PostgreSQL 18 подтверждает numeric через текстовое представление, atomic rollback counts, constraints, ссылки и транзакционные блокировки. SQL Chat fixture подтверждает reference detection после удаления последней связи Catalog.

## 16. Redis verification

OTP, JWT session lookup, смена auth_version и revoke используют isolated Redis 7. FLUSHALL и рабочие cache datasets не применялись.

## 17. Silo verification

Штатный fixture проверяет upload, public binary GET, публикацию, conflict, detach, logical и physical deletion, object_deleted_at, retry, retention и purge. Поздний Put остаётся в fail-safe состоянии.

## 18. MinIO verification

Дополнительный прогон использует локальный Go overlay. В копии тестовой фикстуры заменён только pinned Docker image. Production Compose и приложение общие со штатным Silo прогоном.

## 19. Migration verification

TestMigrations проверяет fresh Up, повтор, Catalog upgrade/down/up, исторические продукты, ссылки, nutrition, defaults, отклонение нулевой цены и Images cleanup DDL/backfill. Upgrade воспроизводится данными и версиями из migration fixture. Смешанный rollout бинарников отдельно не запускался. [Migration tests](../migrations/tests)

## 20. OpenAPI verification

make docs не меняет committed JSON. Parity проверяет 26 API operations, уникальные ID, локальные refs, примеры, required/optional/nullable PATCH, maxItems, integer price, pagination, multipart и бинарный GET. Для admin writes accessCookie и CSRF находятся в одном Security Requirement. [Contract tests](../internal/docs/tests/docs_test.go)

## 21. Coverage results

Измерения по statements. Unit запускается без интеграционных флагов. Integration-only запускает именованные PostgreSQL/S3/HTTP/migration suites. Combined измеряется одним instrumented race-прогоном. В скобках — покрытые statements и общее число. Конкурентные сценарии и cleanup могут проходить разные допустимые ветки в разных запусках.

| Пакет | Unit | Integration-only | Combined |
| --- | ---: | ---: | ---: |
| catalog/domain | 100.0% (54/54) | 90.7% (49/54) | 100.0% (54/54) |
| catalog/repository | 8.5% (21/247) | 85.0% (210/247) | 88.7% (219/247) |
| catalog/usecase | 25.6% (90/351) | 87.2% (306/351) | 88.0% (309/351) |
| catalog/transport/http | 78.2% (333/426) | 83.8% (357/426) | 87.8% (374/426) |
| images/domain | 97.5% (39/40) | 35.0% (14/40) | 97.5% (39/40) |
| images/processing | 84.0% (126/150) | 73.3% (110/150) | 85.3% (128/150) |
| images/repository | 0.0% (0/151) | 86.1% (130/151) | 85.4% (129/151) |
| images/storage | 0.0% (0/79) | 81.0% (64/79) | 81.0% (64/79) |
| images/usecase | 61.5% (75/122) | 82.8% (101/122) | 87.7% (107/122) |
| images/worker | 72.9% (51/70) | 77.1% (54/70) | 77.1% (54/70) |
| images/transport/http | 95.2% (40/42) | 83.3% (35/42) | 95.2% (40/42) |

Покрытие не доказывает исход неопределённого COMMIT, production S3 lifecycle при versioning и конкурентный доступ будущего Chat writer. Ветка commit error проверяется double, успешный rollback — реальным PostgreSQL.

## 22. Performance sanity check

600 дополнительных товаров, по две category memberships и одной галерейной ссылке. Из них 480 active. Public/admin list используют фильтр по ветке, подстроку, limit 100 и offset 100. Каждый из восьми последовательных вызовов на проекцию должен выполнять один SQL statement. Замер включает SQL и scan. В полном instrumented race-прогоне на PostgreSQL 18.7 среднее составило **97.99 мс** для public list, **133.02 мс** для admin list и **77.15 мс** для public tree. По восемь запросов на проекцию, один SQL statement на вызов во всех 24 измерениях. В этот момент одновременно выполнялись другие тестовые контейнеры. Эти значения описывают конкретный тестовый запуск.

## 23. Regression results

Именованные тесты и подтесты считаются по событиям Go JSON. Пакеты без тестов и фильтры выбора не входят в test skip. Числа разных прогонов пересекаются.

| Прогон | Passed | Failed | Skipped | Not executed |
| --- | --- | ---: | ---: | --- |
| Полный race, все три integration flags и combined coverage | 180 тестов + 1033 подтеста | 0 | 0 | — |
| Штатный make test-e2e, Silo | Успешно | 0 | 0 | — |
| E2E, MinIO Server overlay | 3 теста + 114 подтестов | 0 | 0 | — |
| MinIO bootstrap, race с count=3 | 3 теста + 15 подтестов | 0 | 0 | — |
| Coverage integration-only | 8 тестов + 160 подтестов | 0 | 0 | Прочие тесты исключены выборкой |
| Coverage unit без integration flags | 162 теста + 799 подтестов | 0 | 18 | — |
| PostgreSQL Catalog UseCase и Images, race с count=3 | 6 тестов + 60 подтестов | 0 | 0 | — |
| gofmt, go vet, lint, make ci, make docs, go mod verify, git diff --check | Успешно | 0 | — | — |
| make docker-check и make docker-build | Успешно | 0 | — | — |

Матрица Catalog дала 65 прошедших именованных сценариев, включая родительские подтесты, на каждом из двух S3 backend. Повторы PostgreSQL не выявили race или зависаний. Ранние прогоны включали падения Catalog 500 на закрытом pool и readiness MinIO. В таблице приведены успешные прогоны после исправлений.

## 24. Fixed defects

- Закрытый PostgreSQL pool приводил к Catalog 500. Публичные проекции использовали Executor, и ошибка выдачи соединения обходила действующую классификацию. Используется существующий AcquireExecutor с release и сохранением текущей транзакции из context. Три публичных URL проверяются на стабильный 503 в E2E.
- В отдельных запусках MinIO health endpoint отвечал раньше успешных S3 операций. Fixture ждёт signed ListBuckets с ограниченным контекстом. Production startup и Compose не изменены.

## 25. Remaining limitations

Полной production аттестации ingress, S3 provisioning и смешанного rollout нет. Отдельный тест отмены уже идущего multipart HTTP чтения, отдельный отказ Redis внутри Catalog API и внешняя OpenAPI валидация не запускались. Race и повторные наблюдения не дают общего доказательства отсутствия утечек и дедлоков. Chat writer и reconciliation позднего Put остаются отдельной работой.

## 26. Security findings

UI-SA-01, UI-SA-04, UI-SA-05 и UI-SA-08 остаются Open. UI-SA-02 и UI-SA-03 остаются Partially Fixed. UI-SA-07 Fixed для application-level лимита, production ingress budget остаётся открытым. Ограничения Auth/Accounts сохраняются. [Users/Images audit](users-images-security-audit.md) · [Auth/Accounts audit](auth-accounts-security-audit.md)

## 27. Final verdict

Ready with limitations. Сквозные сценарии подтверждают проверенный Catalog contract перед этапом 26.10. Оставшиеся тестовые и эксплуатационные ограничения перечислены выше.
