# Catalog Remediation · 26.10.3

## 1. Scope

CAT-CR-01, CAT-SA-01 и CAT-SA-02. Локальные изменения CAT-CR-03/04/05, постоянные регрессии аудита, без изменений HTTP-контракта, миграций и зависимостей.

## 2. Repository baseline

Ветка feature/catalog, начальный HEAD `5c93dfa6221b4755f9bfe4a768bc2713c8513d28`, merge-base с локальной main `cbd066b5b113f54285a554f59c6695d4a2bd82a8`. Рабочее дерево и индекс были чистыми. Toolchain Go 1.26.12 linux/amd64. OpenAPI содержит 26 API operations, плюс два health routes. [Исходное ревью](catalog-code-review.md) · [Исходный аудит](catalog-security-audit.md)

## 3. CAT-CR-01 root cause

Историческая SQL схема принимает protein=101.00. Текущий домен ограничивает БЖУ до 100.00. До исправления UpdateProduct читал строгий admin DTO под product lock. Сохранённый макрос блокировал выполнение до merge, поэтому даже явный nutrition:null не мог удалить строку. Постоянный PostgreSQL тест сначала упал с ErrInvalidNumeric, SQL EXISTS подтвердил наличие исторической записи.

## 4. Nutrition remediation

В repository port добавлен GetProductForMutation. Он требует текущий TX executor и вызывается после Product FOR UPDATE. Запрос и сканер общие с действующими projections. Декодер mutation snapshot принимает представимые значения в целых сотых. Public/admin reads валидируют их как прежде. Merge валидирует итог, в том числе когда nutrition отсутствует в команде. Непредставимое numeric остаётся ошибкой; значения не округляются и не изменяются автоматически. После repair строгий read выполняется до commit. [Repository projections](../internal/modules/catalog/repository/queries.go) · [Numeric decoding](../internal/modules/catalog/repository/nutrition.go) · [Merge](../internal/modules/catalog/usecase/nutrition.go)

Проверены удаление целого объекта, обнуление поля до null, replacement с нулём, partial repair, invalid sibling, unrelated scalar, timestamps, повторный no-op и восстановление строки после rollback. Реальный HTTP PATCH чинит значение через существующий admin маршрут; ошибка строгого чтения и invalid PATCH сохраняют прежний envelope.

## 5. CAT-SA-01 root cause

Каталог выбирал public ready изображения по более слабому критерию. Исторические связи могли участвовать в публичном дереве и списках, даже когда изображения не были готовы к выдаче. Attach guard раньше остальных проверял upload_completed и MIME.

## 6. Image readiness contract

Требуются одновременно ready, public, upload_completed, MIME image/jpeg или image/png, size_bytes > 0. Null metadata SQL-фильтр исключает. Локальный NOT MATERIALIZED CTE public_images применён к visible_products, main image и публичной галерее, поэтому дерево, список, detail и is_visible используют одну проверку. Images library использует такой же SQL-фильтр, attach и OpenPublic — общий Go guard. Admin gallery сохраняет все исторические связи. Metadata eligibility не гарантирует наличие объекта в S3. Для бинарной выдачи сохранено сравнение фактических метаданных storage и streaming. В частности, incomplete public ready недоступен по GET, unsupported MIME сохраняет прежний internal-error для некорректной ready metadata. [SQL predicate](../internal/modules/catalog/repository/sql/visible_products.sql) · [Public GET](../internal/modules/images/usecase/usecase.go#L26) · [Library](../internal/modules/images/repository/attachments.go#L86)

## 7. Legacy repair policy

[Читающий preflight SQL](catalog-legacy-preflight.sql) выявляет неполные ready, неподдерживаемый MIME, некорректные метаданные, затронутые ссылки и сохранённые active товары, а также историческое КБЖУ. Запускать с read-only ролью на авторизованном снимке. Production данные в ходе этапа не читались.

Оператору следует сверить затронутые связи и оставить первичные данные для расследования. Существующий admin PATCH может отвязать/заменить invalid gallery либо деактивировать товар и очистить её атомарно. Снятые связи блокируются, валидируются новые и сохраняемые. Pure reorder не добавляет ссылки, а явная активация повторно валидирует все retained images. Историческое КБЖУ исправляется точными согласованными значениями или явным null с одобрения владельца данных. Автоматическое удаление S3 объектов, подтверждение подозрительного upload и массовая перезапись отсутствуют.

## 8. CAT-SA-02 root cause

Staging cleanup игнорировал Close/Remove, а остановка read timer не была привязана к unwind staging. Файлы общего temp filesystem могли пережить процесс или Docker restart. Transport slots ограничивают активные запросы, но не ранее оставленные файлы.

## 9. Staging cleanup

Read timer принадлежит stageUpload и останавливается через defer, с ожиданием уже начатого callback до возврата. Первоначальные HTTP server deadlines сохраняются. На всех возвратах незавершённый файл закрывается и удаляется. После успешной staging освобождение остаётся у upload handler. Существующий slog предупреждает о значимом отказе, указывая operation, stage close/remove и категорию filesystem. Полный путь, имя клиента и необработанные ошибки отсутствуют. Уже подтверждённый upload остаётся успешным при последующей ошибке cleanup. [Staging](../internal/modules/catalog/transport/http/images.go)

## 10. Deployment storage budget

Фактический compose api использует обычный writable layer; отдельной staging volume, restart policy или TMPDIR в compose api нет. Процесс работает под 65532. При defaults максимум файла 5 MiB и два slots → 10 MiB активного содержимого. Multipart headers и overhead читаются, но не пишутся как часть staging файла. Потребны ещё filesystem metadata/rounding и эксплуатационный резерв. Диспозабельный fixture получил 16 MiB (10 MiB полезных данных плюс 6 MiB резерва; не оценка всего процесса). При других ENV нужен пересчёт maxFile × slots + измеренные накладные расходы + резерв. tmpfs учитывается в memory budget. Предпочтительная production схема — отдельный per-instance tmpfs/ephemeral том, TMPDIR внутри него, приватный режим 0700 для UID/GID процесса. Compose не изменён, поскольку production budget и допустимые override не подтверждены. [Compose](../compose.yaml) · [Image config](../internal/config/images.go)

## 11. Restart/recreate evidence

Одноразовые контейнеры запускались без сети на локальном runtime image sloy-api. Docker writable layer сохранил marker под /tmp после container restart. Изолированный tmpfs /stage с size=16m, mode=0700, uid/gid=65532 вместил два файла по 5 MiB и отклонил ещё 7 MiB (ENOSPC). Завершение отдельного процесса при живом контейнере сохраняло staging файл, соседний instance его не видел. Docker restart, SIGKILL контейнера с последующим start, и удаление/пересоздание дали пустой tmpfs. Это проверка mount lifecycle, а не подтверждение production quota или graceful shutdown всего приложения.

## 12. Permanent audit regressions

Используется production router с локальными PostgreSQL, Redis и Silo. Redis unavailable даёт 503 для admin GET/POST, без commit, публичный GET работает. При отмене уже начатого multipart наблюдается реальный временный файл, затем его удаление. Оба admission slots повторно занимаются, metadata rows и S3 objects не появляются. Дополнительные unit fixtures проверяют отказ Close/Remove без раскрытия пути, panic при staging read и отмену после staging. Существующий Images E2E покрывает S3 Put failures, компенсацию и processor slot handling. [Постоянные E2E](../internal/app/catalog_audit_e2e_test.go) · [Unit fixtures](../internal/modules/catalog/transport/http/contract_test.go)

## 13. Local code improvements

CAT-CR-03 — GalleryMetadata удалён, repository test сверяет production AdminProductDetails у обоих товаров, order и положение общей картинки; прежняя проверка retention не изменена. CAT-CR-04 — lockAndCheckGallery и имена explicitActivation/resultingActive отображают условия блокировок, pure reorder объяснён. CAT-CR-05 — contract test сверяет parser allowlists, JSON tags и OpenAPI schemas, существующие runtime tests сохраняют strict key behavior и tri-state.

## 14. Deferred findings

CAT-CR-02 — полное дерево под lock требует отдельного измерения contention и решения о поведении при legacy errors в несвязанных ветках. CAT-CR-06 — nil embedded test ports не препятствуют проверке целевых инвариантов. CAT-CR-07 — error markers обслуживают существующие assertions; пересмотр классификации не нужен для исправлений P1.

## 15. Transaction guarantees

Порядок Tree → Product → UUID-ordered Images сохраняется. Mutation snapshot читается отдельным fresh READ COMMITTED statement после product lock в том же TX. Side effects S3/Redis вне Catalog SQL transaction. Commit error не гарантирует rollback, успешный HTTP response только после подтверждения commit. Сохранены deterministic attach/delete, rollback и uncertain Put guards. По прямому запросу количество SQL statements в repair включает begin, isolation, product lock, snapshot, delete, touch, финальное чтение и commit. No-op использует только begin, isolation, product lock, snapshot и commit. Публичные запросы остаются одним SQL statement каждый, без S3 round trips на строки.

## 16. API compatibility

26 маршрутов, OpenAPI version и JSON не изменены. Существующие DTO, pagination, cookies, CSRF и error envelope сохранены. Миграции, требования к зависимостям и worker lifecycle не изменены.

## 17. Verification results

| Прогон | Passed | Failed | Skipped / Not executed |
| --- | --- | --- | --- |
| Исходный PostgreSQL regression КБЖУ | — | Ожидаемый красный тест, строка оставалась в БД | — |
| Целевые PostgreSQL/race, Catalog, Images repository и migrations | 183 теста и подтеста | 0 | 0 |
| Целевые HTTP race, legacy repair и постоянные audit probes | 7 тестов и подтестов | 0 | 0 |
| Auth Redis race | 28 тестов и подтеста | 0 | 0 |
| make test-e2e, штатный Silo | Да | 0 | — |
| make ci, make docs, go mod verify, git diff --check | Да, Go 1.26.12, lint 0 issues | 0 | Интеграции без флагов пропускаются в make ci |
| Read-only preflight на одноразовой PostgreSQL | Да | 0 | Production read: Not executed |
| Docker restart, SIGKILL/start, recreate и изоляция tmpfs | Да | Первый fixture не запустился из-за отсутствия локального alpine:3.22; прогон на образе SLOY прошёл | Production mount и graceful shutdown всего приложения: Not executed |
| Полная регрессия на обоих S3 backends | — | — | Not executed, этап 26.10.4 |

Один промежуточный HTTP-прогон выявил неверное ожидание статуса строгой проекции и недетерминированный порядок ошибок смешанной галереи в тесте. Assertions приведены к существующему HTTP mapping и стабильному UUID order. Итоговые HTTP и Silo прогоны прошли.

## 18. Before/after metrics

Физические Go LOC подсчитаны по методике 26.10.2, документация и SQL не входят.

| Область | Production LOC | Test LOC | Production interfaces |
| --- | ---: | ---: | ---: |
| Backend | 11 234 → 11 255 | 16 826 → 17 310 | 42 → 42 |
| Catalog | 2 667 → 2 687 | 2 191 → 2 458 | 5 → 5 |
| Images | 1 580 → 1 581 | 1 780 → 1 780 | 7 → 7 |

Один метод добавлен в существующий Catalog Repository port; новый интерфейс не введён. SQL statements в Apply repair/no-op подтверждены трассировкой, удаления SQL query helper не влияют на runtime.

## 19. Updated findings status

| Finding | Раньше | Изменение и evidence | Текущий статус |
| --- | --- | --- | --- |
| CAT-CR-01 | Open P1 | Постоянный red→green PostgreSQL тест и admin HTTP repair, строгие reads сохранены | Fixed |
| CAT-SA-01 | Open Low | Общий SQL/Go критерий metadata, HTTP fixture с legacy состояниями, mixed/invalid galleries, reactivation и detach | Fixed для кода, production preflight открыт |
| CAT-SA-02 | Open Low | Вызовы Close/Remove диагностируются, read timer завершён при panic/cancel, disposable tmpfs проверен | Partially Fixed, production quota/lifecycle открыты |
| CAT-CR-03/04/05 | Open P2 | Удалён диагностический helper, lock naming уточнён, schema/runtime keys сверяются | Fixed |
| CAT-CR-02/06/07 | Deferred | Scope сохранён | Deferred |
| UI-SA-03 | Partially Fixed | Тот же lock protocol и regression; будущего Chat writer нет | Partially Fixed |

## 20. Remaining limitations

Не проверены production volume/quota, production S3/Redis provisioning, ingress, Mail Provider и preflight реальной БД. S3 availability не выводится из SQL metadata. Проверка tmpfs не гарантирует очистку после рестарта процесса внутри живого контейнера. Полная повторная регрессия на обоих S3 backend относится к 26.10.4.

## 21. Final verdict

**Ready with limitations.** Код ремедиации готов к 26.10.4. CAT-SA-02 остаётся частично закрытым до проверки production storage contract, UI-SA-03 — до реализации и тестирования Chat writer.
