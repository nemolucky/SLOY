# Catalog Go Code Review & Architecture Review · 26.10.2

## 1. Executive Summary

**Ready for Remediation.** Catalog соответствует уровню уверенного Middle Go Developer. Границы Catalog и Images, владение транзакциями, HTTP wiring и проверка конкурентных сценариев читаемы и обоснованы. Подтверждён один P1 по восстановлению исторического КБЖУ. P0 не выявлены. В 26.10.3 также входят CAT-SA-01 и CAT-SA-02 из отдельного аудита.

## 2. Review Scope

Ревью отталкивалось от AGENTS и Go Style Guide, документов Catalog analysis/architecture/API/test/security, Auth/Accounts, Users/Images и backend final verification. Проверены production и тесты Catalog, затронутый Images, composition root, соответствующие Auth guards, shared PostgreSQL infrastructure, SQL и генератор OpenAPI. Принципы Effective Go и практики Go Code Review Comments, Google, Uber и Go Proverbs применялись к конкретным обязанностям и вызывающим сторонам. Production, тесты, OpenAPI, миграции и зависимости в репозитории на этом этапе не изменены. [Go Style Guide](go-style-guide.md) · [Архитектура Catalog](catalog-architecture.md) · [Тестовый отчёт](catalog-test-report.md) · [Security audit](catalog-security-audit.md) · [Сборка](../internal/app/wiring.go#L37)

## 3. Repository Snapshot

Ветка feature/catalog, HEAD **b0d428a430b03a40376bd985e3e0993e75bc7608**, локальная main и merge-base **cbd066b5b113f54285a554f59c6695d4a2bd82a8**. На входе индекс и working tree чистые. В main...HEAD — 84 файла, +10 456/−498 строк. Go diff — +6 832/−235. go.mod/go.sum, shared infrastructure и CI не изменились.

Методика: физические строки отслеживаемых Go-файлов с comments и пустыми строками. Generated Go, testdata и fixtures исключены, internal/testutil отнесён к тестовой поддержке. SQL, Markdown и OpenAPI JSON не входят в Go LOC. Fixtures, написанные непосредственно в *_test.go, входят в test LOC. Пакет считается парой directory/package name, поэтому внешний test package считается отдельно. Интерфейсы — именованные production declarations, включая существующие ports. Значения в таблице показаны от main к HEAD.

| Область | Production LOC | Test LOC | Go-файлы production/test | Пакеты production / всего с test | Production interfaces |
| --- | ---: | ---: | --- | --- | ---: |
| Backend | 8 224 → 11 234 | 13 239 → 16 826 | 172/92 → 197/102 | 67/108 → 66/107 | 37 → 42 |
| Catalog | 121 → 2 667 | 81 → 2 191 | 7/3 → 27/9 | 5/8 → 4/7 | 1 → 5 |
| Images | 1 372 → 1 580 | 1 768 → 1 780 | 13/8 → 16/8 | 7/11 → 7/11 | 6 → 7 |
| App | 408 → 426 | 2 800 → 3 990 | 7/12 → 7/15 | 1/1 → 1/1 | 0 → 0 |
| Shared | 145 → 145 | 36 → 36 | 6/1 → 6/1 | 1/2 → 1/2 | 0 → 0 |
| pkg/postgres | 218 → 218 | 83 → 83 | 3/1 → 3/1 | 1/2 → 1/2 | 1 → 1 |

10 прямых dependency modules в неизменном go.mod. 34 внешних модуля в HEAD production import graph для cmd/server и cmd/migrate по go list -deps. Основной рост — фактическая реализация Catalog и E2E, меньший рост Images — транзакционный протокол, чистка и выдача. Изменения существующей app затрагивают wiring и маршруты; Auth, Accounts и Users не получили новых production зависимостей на Catalog. [Go module](../go.mod) · [Router](../internal/app/router.go#L35)

## 4. Architecture Review

Catalog владеет категориями, товарным агрегатом и ссылками product_images. Images владеет media.images и S3 и читает ссылки для lifecycle guard. Catalog обращается через Images UseCase port, не импортирует Images repository. Images не изменяет товар. AccountID/role входят через Principal; Authentication остаётся в Auth, Catalog не получает Accounts repository и не меняет Users contract. Бизнес-транзакция закрывается до HTTP success. SQL-specific types сосредоточены в repository, HTTP-specific JSON — в transport, кроме тегов промежуточных SQL projections. Циклических production imports и инфраструктурного I/O в Catalog UseCase кроме его портов нет. Транзакционный precondition через существующий pkg/postgres принят осознанно. [Images port](../internal/modules/catalog/usecase/ports.go#L40) · [Write boundary](../internal/modules/catalog/usecase/usecase.go#L28) · [Composition](../internal/app/wiring.go#L45)

## 5. Package Structure

Четыре production пакета Catalog — domain, repository, usecase и transport/http. Старый шаблон удалён. SQL files выделяют рекурсивное дерево и публичную видимость, простые запросы остаются в Go. Images/worker, Images/storage и Images/processing имеют собственных потребителей и отдельные жизненные циклы. Подходящих причин дробить эти пакеты дальше нет. Некоторые экспортированные Catalog read helpers служат только тестам (CAT-CR-03). Имена Product, Category, Gallery, ImageRepository соответствуют локальному контексту. Точку улучшения составляет prepareGallery, имя которого скрывает SQL lock I/O (CAT-CR-04). [Repository relationships](../internal/modules/catalog/repository/relationships.go#L12) · [Gallery operation](../internal/modules/catalog/usecase/images.go#L12)

## 6. Domain Review

Цена хранится в int64 копейках с положительным значением и безопасной границей JSON. КБЖУ в nullable int32 сотых, float conversion отсутствует. Unit, Product, Category, Gallery и normalize methods представляют реальные правила; отдельные value objects для каждого поля избыточны. ID создаёт PostgreSQL, transport не позволяет клиенту задать ID агрегата, UPDATE используют ID только в WHERE. Поля экспортированы как данные, getters/setters не требуются. Read projections осмысленны, хотя три поля JSON тегов в domain связывают его с SQL mapping. Изменять их ради архитектурной симметрии не нужно. Domain limit на КБЖУ строже исторической SQL схемы, что мешает исправлению через текущий PATCH. [Product](../internal/modules/catalog/domain/product.go#L19) · [Nutrition](../internal/modules/catalog/domain/nutrition.go#L20) · [Projections](../internal/modules/catalog/domain/read.go#L20)

## 7. UseCase Review

- CreateCategory нормализует вход, блокирует дерево эксклюзивно, проверяет родителя и глубину, создаёт запись и читает ответ в той же TX.
- UpdateCategory сливает три поля, проверяет циклы и глубину перемещаемого поддерева под lock, пропускает лишний UPDATE и возвращает согласованный subtree. Сейчас получение одного узла требует загрузить и собрать всё admin tree (CAT-CR-02).
- CreateProduct валидирует форму входа, при наличии категорий берёт shared tree lock, вставляет inactive product, затем блокирует Images, пишет связи и nutrition. Возврат после commit.
- Public/admin get/list тонко валидируют ID/filters и передают запрос собственному repository. ListAdminImages повторно использует pagination через ProductListFilter, что создаёт небольшую зависимость от неиспользуемых product fields. DeleteAdminImage оставляет право на root deletion в Images.

**UpdateProduct.** 1) Проверяет ID, форму tri-state и списки до lock. 2) Выводит shared tree lock из explicit activate/category replacement. 3) Под product lock читает scalars, затем admin projection с текущими связями и КБЖУ. 4) Применяет scalar PATCH, merge nutrition и проверку эффективной категории. 5) Gallery helper вычисляет замену/перестановку, берёт image locks при необходимости и проверяет итог. 6) Применяет связи, КБЖУ и scalar/touch; no-op возвращает прежнюю projection и не меняет updated_at. 7) Читает результат в той же TX и возвращает после commit. Flow читается с двумя главными переходами, в gallery и nutrition. Механическое разбиение увеличило бы навигацию. Реальный дефект — чтение admin projection валидирует старое КБЖУ раньше, чем команда может исправить значение (CAT-CR-01). [Create](../internal/modules/catalog/usecase/products.go#L12) · [Update](../internal/modules/catalog/usecase/products.go#L69) · [Category changes](../internal/modules/catalog/usecase/categories.go#L19) · [Read queries](../internal/modules/catalog/usecase/queries.go)

Tri-state — Field[T] с Present и *Value, transport field[T] адаптирует native JSON. Отсутствующие поля сохраняются, nullable null очищает значение, пустой массив заменяет связи, nil и false различаются. Patch применяется один раз. Nutrition merge копирует struct, затем подменяет указатели, не изменяя исходные значения. Присутствие и nil формы проверяются одной длинной булевой цепочкой в UpdateProductInput.validate; это увеличивает число мысленно отслеживаемых условий, но не требует framework. [PATCH validation](../internal/modules/catalog/usecase/products.go#L163) · [HTTP field](../internal/modules/catalog/transport/http/request.go#L71) · [Nutrition merge](../internal/modules/catalog/usecase/nutrition.go#L5)

## 8. Interfaces and DI

| Порт | Потребитель и реализация | Фактическая ответственность и оценка |
| --- | --- | --- |
| Catalog Repository, 22 | Catalog UseCase → Catalog PostgreSQL | SetReadCommitted, tree shared/exclusive/hierarchy, category CRUD без delete и lists, product insert/lock/update/touch, membership/gallery replace, nutrition upsert/delete и public/admin projections. Все 22 вызваны production UseCase. Размер оправдан одним aggregate orchestration |
| Catalog TransactionManager, 1 | Catalog UseCase → postgres.TxManager | WithTx. Root commit и проверка внешней TX. Узкий полезный контракт |
| Catalog Images, 3 | Catalog UseCase → Images.UseCase | LockPublicAttachments, DeletePublicReady и ListPublicReady. Разделяет inter-module responsibility, вызваны все |
| Catalog HTTP UseCase, 12 | Один Catalog Handler → Catalog.UseCase | 4 операции категорий, 6 товаров, image list/delete. Полный набор используется зарегистрированными handlers. Upload отдельно, роли у router |
| Catalog HTTP ImageUploader, 1 | Catalog HTTP → Images.UseCase | Только Upload. Разные потребительские обязанности обосновывают отдельный узкий port |
| Images ImageRepository, 11 | Images UseCase → Images PostgreSQL | SetReadCommitted, LockImages, HasReferences, MarkUnreferencedReadyDeleted, ListPublicReady, CheckObjectCleanup, ConfirmObjectDeleted, CreatePending, GetByID, MarkReady, MarkPendingDeleted. Методы используются, лишняя runtime развилка отсутствует |
| Images TransactionManager, 1 | Images UseCase → postgres.TxManager | WithTx для root ready deletion. Может совпадать по форме с Catalog port без общей библиотеки interfaces |
| Images ObjectStorage / ImageProcessor | Images UseCase → S3 adapter / Processor | Put/Get/Delete, ProcessAndUse. Порты отражают разные жизненные циклы |
| Images worker Candidates / ObjectCleanup | Cleanup worker → Images repository / UseCase | Выборка pending/deleted и purge отдельно от logical delete и cleanup. Работник отвечает за размеры batch и shutdown |
| Images HTTP UseCase | Images GET → Images.UseCase | OpenPublic. Не смешан с catalog upload или правом удаления |
| Shared DBTX | PostgreSQL helper / repositories → pool, acquired conn или pgx.Tx | Exec/Query/QueryRow. Существующий контракт shared infrastructure |

Сборка вручную передаёт явные зависимости и возвращает concrete structs. Один pool/Redis/S3 clients, один Images UseCase. Nil embeddings в тестах изолируют fault points. Реальная сборка проверяет общие клиенты до регистрации router. Constructors Catalog не проверяют каждый nil port, но production путь полный; добавлять DI framework или runtime optional bypass не нужно. Router closure с подменой image reader используется для fault tests. [Catalog ports](../internal/modules/catalog/usecase/ports.go#L11) · [HTTP ports](../internal/modules/catalog/transport/http/ports.go#L13) · [Images ports](../internal/modules/images/usecase/ports.go#L13) · [Worker](../internal/modules/images/worker/cleanup.go#L14) · [Wiring](../internal/app/wiring.go#L37)

## 9. Error Handling and Context

Ошибки каталогизируются по sentinel и errors.Is/As, queryError сохраняет исходную причину через %w, HTTP отдаёт редактированный envelope. Not found сохраняет pgx cause и domain error. Infra outage для public reads идёт через AcquireExecutor. Дополнительные repository markers используются ограниченно (CAT-CR-07). Commit error остаётся ошибкой операции без обещания, что PostgreSQL точно откатил её. Context идёт из HTTP до SQL и S3, pool affinity сохраняется. WithoutCancel используется для bounded rollback/compensation. В multipart staging Remove/Close игнорируются, это CAT-SA-02. Учитывать нужно и жизненный цикл callback таймера при panic, сохраняя server deadlines и bounded cancellation. [Repository errors](../internal/modules/catalog/repository/postgres.go#L14) · [HTTP mapping](../internal/modules/catalog/transport/http/errors.go) · [Context ownership](../pkg/postgres/tx.go#L94) · [Upload compensation](../internal/modules/images/usecase/upload.go#L68)

## 10. PostgreSQL and SQL Review

Явные столбцы, parameterized values, sort whitelist. AcquireExecutor освобождает занятое соединение и не разрывает borrowed TX. CollectRows закрывает rows и проверяет iteration error. Для scalar QueryRow ошибки сканирования возвращаются явно. Numeric обрабатывает exponent, precision, NaN и infinity без округления. Послойные checks на запись оправданы для сохранения инварианта. Проблема CAT-CR-01 относится к старым представимым данным и преждевременной validation при чтении для repair.

Recursive CTE ограничивает public depth и guarding path, выбирает effective ancestry. Admin/public lists используют SQL filtering перед LIMIT/OFFSET, UUID tie-breaker и EXISTS от дубликатов. Projection list и detail читаются согласованно одним statement. Read helpers не требуют ORM или generic repository. Выбор child list и lock-select order остаются прозрачными в SQL. [Visibility CTE](../internal/modules/catalog/repository/sql/visible_products.sql#L1) · [Category tree](../internal/modules/catalog/repository/sql/category_tree.sql#L1) · [List SQL](../internal/modules/catalog/repository/queries.go#L46) · [Numeric](../internal/modules/catalog/repository/nutrition.go#L90)

### CAT-SA-01 — predicates из production кода

| Путь | ready/public | upload_completed | MIME и размер |
| --- | --- | --- | --- |
| Catalog visible_products | Да | Нет | Нет |
| Catalog main image | Да | Нет | Нет |
| Catalog detail gallery | Да для public, admin показывает весь связанный набор | Нет | Нет |
| Images attach guard | Да | Да | Image.Validate, допустимы JPEG/PNG и положительный размер |
| Images admin library | Да | Да | SQL полагается на storage constraints: ready требует непустой MIME и положительный size. Whitelist MIME не применяется |
| Images OpenPublic | Да | Нет | Image.Validate плюс фактический MIME/size из storage должен совпасть с metadata |
| Images domain validation | Проверяет допустимость status/visibility, public policy относится к потребителю | Запрещает completed для pending, ready без completed разрешён | Для ready требует JPEG/PNG и положительный размер |

Минимальный план — согласовать явное правило **готов к публичной выдаче** для state, completed, MIME и size. Применить его последовательно в Image usecase и SQL projections. В Catalog объединить однотипные SQL условия локально, только если это упрощает обновление predicate. Images library и attach должны проверять ту же гарантию. Административная галерея сохраняет возможность увидеть историческую связь для отвязки. Доступность физического S3 объекта по-прежнему проверяет только выдача. [Catalog predicates](../internal/modules/catalog/repository/queries.go#L30) · [Gallery](../internal/modules/catalog/repository/queries.go#L137) · [Image guard](../internal/modules/images/usecase/attachments.go#L28) · [Library](../internal/modules/images/repository/attachments.go#L86) · [OpenPublic](../internal/modules/images/usecase/usecase.go#L26) · [Domain](../internal/modules/images/domain/image.go#L57)

### Query performance

Повторён TestCatalogPostgres на одноразовой PostgreSQL из test fixture postgres:18-alpine. В небольшом EXPLAIN (ANALYZE, BUFFERS) категория, literal search, дерево, detail и admin list заняли соответственно 2,769 / 0,773 / 0,872 / 1,255 / 2,189 мс execution time. План public списка включает recursive union, bitmap scan categories_parent_idx, PK lookup начальной категории, hash/seq scan по небольшим вложенным выборкам и sort перед LIMIT. Recursive CTE не умножает число SQL round trips. На fixture +600 товаров, по восемь вызовов, среднее 37,09 мс public list, 56,72 мс admin list, 33,39 мс дерево. Каждый вызов — один SQL statement, LIMIT 100, OFFSET 100 у list. Локальный срез показывает, что cost зависит от объёма и повторных вложенных вычислений. Он не подтверждает необходимость нового индекса и не измеряет contention категории под exclusive lock. [EXPLAIN fixture](../internal/modules/catalog/repository/tests/postgres_test.go#L486) · [Trace fixture](../internal/modules/catalog/repository/tests/performance_test.go)

## 11. Transactions and Concurrency

Catalog отклоняет внешнюю TX, открывает root TX и ставит READ COMMITTED до первого рабочего SQL. Tree advisory lock предшествует Product lock, Image rows идут в возрастающем UUID order. Catalog берёт shared tree lock при публикации и смене memberships, а tree mutations — exclusive. Из shared в exclusive не переходит. Вставка нового товара создаёт строку внутри TX до image locks. Repository использует executor из текущего pool, а S3/Redis I/O вне transaction path. После ожидания lock следующий READ COMMITTED statement видит committed state. Delete Images берёт image lock и затем проверяет свежие ссылки; Product lock в этом потоке не нужен. Lookup и update не разделены внешним HTTP callback. [Catalog write](../internal/modules/catalog/usecase/usecase.go#L28) · [Tree locks](../internal/modules/catalog/repository/categories.go#L31) · [Image ordering](../internal/modules/images/repository/attachments.go#L33) · [Shared transaction](../pkg/postgres/tx.go#L49)

Общий transport limiter и processor limiter защищают разные ресурсы, соответственно чтение multipart и обработку/Put. Очередь processor bounded. Cleanup worker имеет cancellable context и явное ожидание завершения. Fuzz/race и PostgreSQL schedules важны для гарантии; ревью не обещает отсутствие всех interleavings. [Upload admission](../internal/modules/catalog/transport/http/images.go#L73) · [Processor](../internal/modules/images/processing/processor.go#L107) · [Worker lifecycle](../internal/app/images.go)

## 12. Images Integration

Upload принимает Principal ID и public policy, Catalog не назначает object_key, не читает S3 metadata напрямую. Attach/detach/reorder меняют Catalog product_images, Images владеет ready metadata и storage. Чистый reorder сохраняет membership, product row lock удерживает aggregate consistency. ListAdminImages использует Images projection и локальную pagination, DeleteAdminImage оставляет Images выбор допустимого перехода и проверку ссылок. Cleanup работает с committed deleted и upload_completed, делает повторный reference check. Future Chat writer обязан брать тот же image row lock перед записью ссылки. UI-SA-03 сохраняет Partially Fixed. Distributed saga или outbox в текущем flow не нужны. [Catalog Images](../internal/modules/catalog/usecase/images.go#L12) · [Images deletion](../internal/modules/images/usecase/attachments.go#L44) · [Cleanup guard](../internal/modules/images/repository/cleanup.go#L54)

## 13. HTTP and Multipart Review

Один Handler, отдельные public/admin projections, endpoint registration и middleware roles читаются последовательно. Бизнес-валидация агрегата находится в UseCase. DTO выполняют transport conversion, единый error mapper сохраняет 26 операций, правила Origin/CSRF и форматы. Явные projected DTO полезны для защиты границ. Ключи request DTO ведутся отдельно в parser allowlist (CAT-CR-05). Протокольный JSON cap и multipart overhead — локальные constants, бизнес limits — domain, размеры файлов и concurrency — typed config. Повторять каждый предел отдельной ENV переменной не требуется. [Routes](../internal/modules/catalog/transport/http/handler.go#L22) · [Request DTO](../internal/modules/catalog/transport/http/dto.go#L15) · [Router](../internal/app/router.go#L36)

CAT-SA-02. Admission происходит до первого чтения. os.CreateTemp создаёт уникальные приватные файлы, client filename не участвует в пути. File/body budgets и проверка последней части действуют до S3. Обычный cancellation подтверждён в 26.10.1, defer закрывает и удаляет файл при возврате и unwind. Текущие Close/Remove игнорируются; аварийное завершение не исполняет defer. Таймер чтения стоит останавливать на всех выходах из staging, в том числе unwind, чтобы поздний callback не переживал запрос. [Upload and timeout](../internal/modules/catalog/transport/http/images.go#L73) · [Staging](../internal/modules/catalog/transport/http/images.go#L120) · [Evidence](catalog-security-audit.md#23-new-catalog-findings)

| Вариант CAT-SA-02 | Гарантия и ограничения | Рекомендация |
| --- | --- | --- |
| A. Выделенная temp директория и deployment lifecycle | Изолирует имена и права. Нужны механизм очистки под ownership instance и измеренный объём | Базовая предпосылка B или C |
| B. Quota-bound ephemeral storage на instance | Ограничивает выделяемый диск и удаляет файлы при пересоздании volume. Restart процесса в том же volume может сохранить остаток | Предпочтительно для текущего deployment, проверить restart/recreate отдельно |
| C. Application cleanup | Может пережить process restart, но нужен доказанный lifecycle ownership, отказ от живых экземпляров и безопасная инвентаризация | Только если инфраструктура не обеспечивает нужную политику остатков |
| D. Корректная диагностика Close/Remove в коде | Показывает ошибки штатного удаления, не покрывает process crash | Минимальная кодовая часть вместе с A/B |

Код отвечает за bounds, приватность, Close/Remove, bounded deadlines и безопасную диагностику; deployment — за quota, изоляцию volume и правила restart. Общий /tmp и файлы живых instances не входят в область автоматической очистки.

## 14. Shared Infrastructure

pkg/postgres и internal/shared совпадают с main. В Catalog переиспользованы AcquireExecutor и root TxManager. В internal/app один composition root создаёт repositories и UseCases из уже собранных shared clients, worker управляется app lifecycle, HTTP прекращает приём запросов перед завершением workers. Shared decoder/middleware не несут Catalog-specific правил. Генератор internal/docs строит OpenAPI отдельно от production route wiring, parity и уникальность IDs проверяются тестами. Новые utils или factories не нужны. [Shared clients](../internal/shared/shared.go) · [App wiring](../internal/app/wiring.go#L37) · [Catalog OpenAPI](../internal/docs/catalog.go) · [Parity](../internal/app/routes_test.go)

## 15. AI-generated Slop Review

Происхождение кода по форме не определяется. Реальные издержки сопровождения здесь — сохранившийся batch GalleryMetadata без production caller, избыточные repository markers в одной ветке обработки, allowlist keys в нескольких местах и слишком общее имя prepareGallery. Тонкий DeleteAdminImage удерживает HTTP contract Catalog и delegation ownership Images, поэтому его польза отличается от тестового диагностического read helper. Comparator для nullable pointers и Field[T] оправданы двумя локальными use cases, generic repository и reflection нигде не нужны. Пояснения про fresh SQL statements, lock order и S3 uncertain outcomes стоит сохранить. [Relationships](../internal/modules/catalog/repository/relationships.go#L63) · [Errors](../internal/modules/catalog/repository/postgres.go#L32) · [DTO](../internal/modules/catalog/transport/http/dto.go#L15) · [Delete delegation](../internal/modules/catalog/usecase/images.go#L79)

## 16. Test Quality

Domain tables проверяют границы, repository tests — реальные SQL constraints и locks, UseCase tests — rollback/state transitions. HTTP unit tests проверяют локальный parser/DTO/status. E2E подключают действительные PostgreSQL, Redis и S3. Гонки синхронизируются каналами и lock observation через pg_blocking_pids. HTTP overlap принимает оба законных serial outcomes. Fixture writes намеренно моделируют legacy, два уровня тестов имеют разные гарантии. Nil embedded interfaces в unit fake допустимы для fail-fast неожиданных вызовов, но затрудняют поиск ожидаемого шага по panic stack (CAT-CR-06). Большие E2E suites размечены под-сценариями и не должны выноситься в generic harness. [HTTP fixtures](../internal/modules/catalog/transport/http/handler_test.go#L26) · [Rollback injection](../internal/modules/catalog/usecase/tests/postgres_test.go#L310) · [Lock observation](../internal/modules/catalog/usecase/tests/images_test.go#L63) · [HTTP concurrency](../internal/app/catalog_concurrency_e2e_test.go)

Combined coverage 26.9: domain 100%, repository 88,7%, UseCase 88,0%, HTTP 87,8%. Coverage — не цель ремедиации. Наиболее ценные догарантии: repair legacy nutrition, одинаковые public predicates, ошибочный staging cleanup, root TX/commit/no-op для любых изменений mutation snapshot. Session fail-closed и отмена multipart во время чтения проверены probe 26.10.1, однако нет постоянного regression fixture именно для обоих audit probes. [Coverage 26.9](catalog-test-report.md#21-coverage-results) · [Audit probes](catalog-security-audit.md#24-verification-results)

## 17. Code Review Findings

### CAT-CR-01 · P1 · Корректировка исторического КБЖУ блокируется до применения PATCH

Старая SQL схема допускает, например, protein=101.00, а Catalog domain ограничивает каждый macro 100.00. UpdateProduct под правильным row lock читает GetAdminProductDetails. Эта projection вызывает decodeNutrition, которая валидирует старые значения и возвращает ErrInvalidNumeric. До mergeNutrition, где явный null удаляет nutrition, поток не доходит. Probe на одноразовой PostgreSQL создал допустимое для исторического CHECK значение, вызвал UpdateProduct с явным null и подтвердил ErrInvalidNumeric при неизменённом SQL значении 101.00. Это подтверждённое ограничение ремонта, а не предположение о наличии таких данных в production.

Для выбранной remediate policy дать write path под product lock доступ к **представимому** сохранённому nutrition до проверки доменного диапазона. Строгий read projection и запись валидных данных сохранить. Явное удаление или полная коррекция должны пройти; PATCH, оставляющий итог вне диапазона, должен вернуть понятную ошибку и сохранить atomicity. Отдельно определить policy для исторических значений в read-only preflight. Не переписывать данные автоматически. Польза — существующая команда сможет исправлять старые строки штатно. Сложность средняя, риск средний для TX snapshot, timestamps/no-op, ошибочных статусов и SQL round trips. Нужны PostgreSQL regression для удаления и замены, частичный PATCH с ещё не исправленным полем и rollback, admin HTTP contract, no-op на корректных данных. Auth/Accounts/Users/Images API не меняются; Orders будущий потребитель должен видеть проверенное nutrition либо безопасную read ошибку. [Старый CHECK](../migrations/20261221201317_sloy_catalog.sql#L60) · [Текущий domain](../internal/modules/catalog/domain/nutrition.go#L20) · [Write read-before-merge](../internal/modules/catalog/usecase/products.go#L84) · [Projection decode](../internal/modules/catalog/repository/queries.go#L149) · [Numeric guard](../internal/modules/catalog/repository/nutrition.go#L72)

### CAT-CR-02 · P2 · Сборка полного admin tree при изменении одного узла

CreateCategory и UpdateCategory читают ListCategories, строят tree и ищут нужный узел внутри exclusive tree lock. Стоимость ответа растёт от всего дерева, и ошибку на несвязанной legacy ветви можно получить уже после своей записи до commit. Это частный случай существующей fail-closed policy, а не дефект транзакции. Дальше измерить время под lock. Если существенен рост, добавить явную projection subtree с ancestry для effective flags, сохранив согласованный результат и отдельно приняв решение о валидации чужих ветвей. Польза — меньшая работа под exclusive lock, без выхода из текущей TX. Риск средний для ответа PATCH, sorting, effective visibility и fail-closed поведения. Сложность средняя. Тесты — глубина, move, rollback, subtree ordering и конкурентная смена parent; Auth/Users и Images API не меняются. [Category result path](../internal/modules/catalog/usecase/categories.go#L39) · [Full tree reconstruction](../internal/modules/catalog/usecase/categories.go#L144)

### CAT-CR-03 · P2 · Экспортированная диагностическая галерея без production caller

GalleryMetadata и domain.GalleryMetadata читаются только в repository test. GetProduct, GetNutrition и ProductCategoryIDs также используются тестами, но отдельно проверяют полезные границы scalar/child storage. Для GalleryMetadata заменить assertion на production AdminProductDetails и удалить helper, если companion assertion всё ещё проверяет порядок и видимость. Остальные методы убирать только после проверки сохранённой диагностической ценности. Польза — меньше публичной площади и конкурирующих image projections. Риск низкий для модуля, потенциальный риск потери assertions; сложность небольшая. Нужны repository order, public private filtering и retention checks. [Диагностический read](../internal/modules/catalog/repository/relationships.go#L63) · [Результат домена](../internal/modules/catalog/domain/read.go#L59) · [Текущий тест](../internal/modules/catalog/repository/tests/postgres_test.go#L348)

### CAT-CR-04 · P2 · prepareGallery скрывает boundary получения row locks

Метод с названием подготовки и двумя bool вычисляет галерею, проверяет activation и вызывает внешний lock port. Из call site сложно отличить явную публикацию и итоговый active. Предпочтительно уточнить имя и имена флагов, оставить вычисление и получение lock рядом, добавить краткое пояснение о чистой перестановке. Польза — ясный lock order при чтении UpdateProduct. Риск низкий для naming-only patch, высокий если переставлять lock относительно проверок. Сложность небольшая. Тесты — pure reorder/activate, removed invalid row, reverse IDs/attach vs delete. [Gallery decision](../internal/modules/catalog/usecase/images.go#L12) · [Call site](../internal/modules/catalog/usecase/products.go#L113)

### CAT-CR-05 · P2 · Transport keys и структура DTO изменяются в нескольких местах

Строгость parser оправдана, но productFields, route-specific is_active, nutrition/category key lists и JSON tags можно развести случайно. Предпочтительно добавить contract test, который проверяет намеренные различия create/PATCH и exact keys на runtime и schema. Lint или reflection framework не нужен. Польза — меньше незамеченного API drift при добавлении поля. Сложность небольшая. Риск средний, если переписать parser, низкий для test-only guard. Тесты — duplicate/case/unknown, trailing, absent/null/value и OpenAPI parity. Shared Auth/Users decoder оставить отдельным. [Decoder](../internal/modules/catalog/transport/http/request.go#L41) · [DTO keys](../internal/modules/catalog/transport/http/dto.go#L15) · [OpenAPI generation](../internal/docs/catalog_schemas.go)

### CAT-CR-06 · P3 · Нулевой embedded port в некоторых doubles делает диагностику неявной

Непредусмотренный вызов с nil embedded interface падает общим panic, когда тест должен назвать неожиданный шаг. Это не замечание к реальным tests и не повод строить fake framework. В сложных сценариях явно подставлять нужные hooks/fixture implementation или падать с именем нарушенного шага, если такая диагностика понадобится. Сложность небольшая, production risk отсутствует. Сохранить fault-injection и реальные PostgreSQL/Redis/S3 tests. [Catalog fixture](../internal/modules/catalog/transport/http/handler_test.go#L26) · [Write fault](../internal/modules/catalog/usecase/tests/postgres_test.go#L310)

### CAT-CR-07 · P3 · Repository error tag без production consumer

ErrUnavailable добавляется через errors.Join, но HTTP mapper снова проверяет postgres.ConnectionUnavailable по первопричине. ErrConstraint нужен текущим repository assertions, прямой production policy по marker отсутствует. При следующей работе над error mapping оставить один полезный контракт классификации без потери original %w и SQLSTATE. Вынос в shared пока не нужен. Сложность небольшая, риск низкий при сохранённых errors.Is/As и 503 contract. Тесты — closed pool, FK/constraint, not found и безопасное HTTP тело. [Wrapper](../internal/modules/catalog/repository/postgres.go#L32) · [Mapper](../internal/modules/catalog/transport/http/errors.go#L25)

## 18. Code Examples

**CAT-CR-01, before**, сокращённый фактический фрагмент UpdateProduct:

```go
before, err := u.repo.GetAdminProductDetails(ctx, id)
if err != nil {
    return err
}
```

На этой строке legacy nutrition уже может вернуть ошибку, хотя дальше команда должна его очистить.

**After**, эскиз точки изменения. Имя операции условное; mutation snapshot декодирует представимые значения, итог валидирует существующий merge, публичная projection остаётся строгой:

```go
before, err := u.repo.ProductForMutation(ctx, id)
if err != nil {
    return err
}
nutrition, err := mergeNutrition(before.Nutrition, in.Nutrition)
if err != nil {
    return err
}
```

Сохранить область product lock. Реализация должна также явно валидировать итог при unchanged nutrition, если snapshot позволяет читать значения вне domain range: текущий merge при absent возвращает прежнее значение без проверки.

**CAT-CR-04, before** из текущего call site:

```go
gallery, galleryChanged, err := u.prepareGallery(ctx, before.Images, in.ImageIDs, activate, next.IsActive)
```

**After**, naming-only пример с тем же порядком проверок и lock:

```go
gallery, galleryChanged, err := u.lockAndCheckGallery(ctx, before.Images, in.ImageIDs, activate, next.IsActive)
```

## 19. Quality Assessment

Экспертная оценка по шкале 1–10. Баллы отражают читаемость и риски изменения, отдельно от числа строк и зелёных тестов.

| Критерий | Балл | Обоснование |
| --- | ---: | --- |
| Architecture | 8 | Чёткая ответственность Catalog/Images; mutation read использует клиентскую projection |
| Idiomatic Go | 8 | Context-first, ошибки по типам, typed DTO, ручная сборка |
| Readability | 7 | Основные сценарии читаемы, блокировки частично скрыты helper |
| Naming | 8 | Имена предметные, prepareGallery скрывает I/O |
| Package structure | 8 | Четыре production слоя с понятными обязанностями, тестовые exports остались |
| Domain modeling | 8 | Точные деньги/КБЖУ, tri-state; legacy constraints требуют отдельного repair |
| Interfaces | 8 | Порты у потребителя, 22-методный repository оправдан реальными вызовами |
| Dependency injection | 9 | Прямая ручная композиция и общие clients |
| Error handling | 7 | Уверенная redaction и wrapping, staging errors игнорируются |
| Context usage | 8 | TX и storage context ownership явные, timeout callback стоит проверить на unwind |
| Transaction management | 9 | Root commit, pool affinity, атомарный aggregate, понятный rollback |
| Concurrency | 8 | Глобальный порядок locks и strong fixture evidence; tree response увеличивает critical section |
| SQL quality | 8 | Explicit SQL, детерминизм, один statement на projection; readiness predicates расходятся |
| HTTP transport | 8 | DTO отделены, auth в router; допустимые ключи повторяются |
| Test quality | 8 | Реальные fixtures, meaningful scheduling, отдельные nil embeds затрудняют диагностику |
| Maintainability | 8 | Локальные изменения возможны без переписывания модуля, repair требует работы со snapshot |
| Absence of overengineering | 8 | ORM, DI framework и generic repository отсутствуют, диагностические exports стоит сократить |

## 20. Remediation Plan

1. **CAT-CR-01 и CAT-SA-01 — проверка чтения и исправления исторических данных.** На изолированной БД закрепить тесты repair КБЖУ и согласовать legacy preflight без изменения данных. Выровнять readiness в SQL/read guards. Проверить fail-closed для private/pending/deleted, malformed MIME и incomplete upload; сохранённую возможность отвязки; attach/delete rollback и ordering. Сохранить DTO, error envelope и OpenAPI.
2. **CAT-SA-02 — staging.** Выделить deployment temp volume и quota, провести restart/recreate проверку. В коде безопасно диагностировать Close/Remove и обеспечить lifecycle таймера. Проверить отмену при чтении, admission reuse, отказ Upload и отсутствие temp остатка при штатных выходах. Crash residue проверять в одноразовом deployment fixture.
3. **CAT-CR P2/P3.** Включать только при доказанной пользе и отдельной оценке. На 26.10.3 допустим локальный naming adjustment, если одновременно затрагивается gallery. Измерение tree lock и очистку диагностических reads можно выполнять отдельно. Изменения DNS, DB schemas, migrations, OpenAPI routes, Auth/Accounts/Users lifecycle и future writers в эту работу не включать.
4. **26.10.4.** Полный regression/race с PostgreSQL, Redis и S3, неизменность 26 API операций и migrations. Сравнить plan/round trips для изменений read path, сохранить tests unknown commit, uncertain Put, и lock order.

## 21. Verification Results

| Статус | Проверка |
| --- | --- |
| Passed | Go 1.26.12, make ci, go mod verify, git diff --check |
| Passed | TestCatalogPostgres с race в одноразовой PostgreSQL, EXPLAIN small dataset и fixture +600 товаров |
| Passed | Временный overlay для legacy nutrition в TestCatalogUseCasePostgres. Тест подтвердил blocker ремонта; файлы репозитория и база приложения не менялись |
| Failed | Финальные целевые команды завершились без падений |
| Skipped | Интеграционные сценарии без флагов пропускаются в make ci. PostgreSQL целевого scope повторён отдельно |
| Not executed | Полный integration regression этапа 26.10.4, production load, lock contention benchmark для category tree и deployment crash lifecycle |

## 22. Final Verdict

**Ready for Remediation.** Исправить CAT-CR-01, CAT-SA-01 и CAT-SA-02 в 26.10.3 и подтвердить regression в 26.10.4. Текущие модульные границы и transactional lock protocol стоит сохранить.

## Статус после 26.10.3

CAT-CR-01 закрыт узкой mutation projection под product row lock и проверкой итогового КБЖУ. Strict reads сохранены. CAT-CR-03/04/05 закрыты локальными изменениями тестовой проекции, именования gallery lock и проверки ключей DTO. CAT-CR-02/06/07 остаются отложенными; исторические оценки ревью выше не пересчитывались. [Ремедиация](catalog-remediation.md)
