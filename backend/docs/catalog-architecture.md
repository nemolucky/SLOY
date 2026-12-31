# Catalog Architecture & Business Rules · 26.2

## 1. Executive Summary

Catalog остаётся модулем монолита с одним UseCase, PostgreSQL repository и HTTP Handler. Для MVP нужны две правки схемы: активность категории и строго положительная цена. Публичная видимость вычисляется из состояния товара, активной цепочки категорий и наличия public ready фото. Дерево сериализуется транзакционной advisory-блокировкой. Галерея и удаление изображений согласуются через row locks. Upload и attach имеют отдельные границы.

Архитектура описывает целевое поведение. В `feature/catalog` пока действуют исходные определения схемы, Catalog остаётся шаблоном, готового контракта блокировки ready images нет. [Анализ 26.1](catalog-analysis.md) · [Backend verification](backend-final-verification.md) · [Правила](../AGENTS.md) · [Go Style Guide](go-style-guide.md)

## 2. Approved Business Decisions

| № | Решение |
| --- | --- |
| 1–2 | Цена хранится в копейках и строго больше нуля. |
| 3–4 | Категории получают is_active; выключенная категория скрывает поддерево. |
| 5–7 | Максимум три уровня, корень — первый. Публичное дерево скрывает пустые ветки. Сортировка категорий по названию. |
| 8–9 | Товар может состоять в нескольких категориях. Публикация требует корректного названия, положительной цены, unit, хотя бы одной доступной категории и готового фото. В данной архитектуре публикационный снимок учитывает public ready фото. |
| 10–12 | До пяти изображений на товар. Изображение можно переиспользовать. Успешно загруженное изображение публично по UUID сразу. |
| 13 | Pagination — offset/limit. |

## 3. Proposed Defaults

RUB как единая валюта MVP. Вес — общий вес продаваемой единицы, включая набор. Вес, описание и частичное КБЖУ необязательны; КБЖУ на 100 г, БЖУ 0..100. Поиск — case-insensitive substring; фильтр категории включает видимых потомков. Сортировки: название, цена, новизна. По умолчанию 20 товаров, максимум 100; Home использует общий list. Стратегия редакторов — last successful write wins; hard delete продукта и категории вне MVP. Канонические позиции галереи, decimal wire format, пределы размеров и политика неопубликованных фото уточнены как предложения ниже. [Frontend](../../frontend/src/pages/admin/product-form-page.tsx#L25)

## 4. Module Boundaries

Catalog владеет categories, products, nutrition_facts, product_categories, product_images. Он отвечает за дерево, цену, unit, характеристики, публикацию, галерею и admin/public сценарии. Images владеет media.images и S3. Auth/Accounts отвечают за вход, роли и account lifecycle. Количество принадлежит Basket, снимки Orders; оплата, производственный календарь, индивидуальный торт и Chat остаются за границей Catalog. С этапа 27.7 Basket потребляет внутреннюю проекцию Catalog через адаптер composition root. [Catalog DDL](../migrations/20261221201317_sloy_catalog.sql#L2) · [Images DDL](../migrations/20261221201316_sloy_images.sql#L2) · [Wiring](../internal/app/wiring.go#L34)

```mermaid
flowchart LR
  HTTP[HTTP public / admin] --> Catalog
  HTTP --> Auth[Auth / Accounts guards]
  Catalog --> Images
  Images --> S3[Private S3 bucket]
  Basket --> Catalog
  Orders -. future .-> Catalog
  Chat -. future reference protocol .-> Images
```

## 5. Database Changes

| Изменение | План |
| --- | --- |
| categories | Новая миграция добавляет `is_active boolean NOT NULL DEFAULT true`. Существующие категории получают true, состояние дерева сохраняется. |
| products | Заменить действующий `products_price_ck` (`price >= 0`) на CHECK `price > 0`. До миграции инвентаризировать `price <= 0` по ID, включая inactive. При наличии строк остановить rollout и предоставить список владельцу. Выбор исправления цены или вывода записи из данных с учётом FK — отдельное решение. Деактивация сама по себе CHECK не удовлетворяет. До добавления CHECK повторить проверку под DDL lock или с отключёнными писателями. |

Fresh up применяет обе правки после исходной схемы. Upgrade проверяется с точного baseline main и с историческими данными. Для дерева провести read-only preflight на циклы и глубину свыше трёх; проблемные записи разбирает владелец. Check и добавление колонки могут блокировать обращения к таблицам через DDL lock, а валидируемый CHECK может сканировать таблицу. Оценить размер таблицы и окно блокировки, задать bounded lock timeout для deployment. При подтверждённой необходимости можно разделить добавление CHECK и фоновую валидацию; для малого каталога предпочтительна одна атомарная миграция. Обновить writers одновременно: новый код ожидает колонку, старые writers могут отправлять нулевую цену и обходить инварианты дерева. Down возвращает CHECK `price >= 0` и удаляет колонку, теряя сохранённые флаги категорий. Для восстановления флагов нужна заранее зафиксированная копия; повторный up задаст true. Исторические миграции сохраняются. [Текущий DDL](../migrations/20261221201317_sloy_catalog.sql#L2) · [Migration fixtures](../migrations/tests/migrations_test.go#L22)

Сохраняются все пять таблиц, FK и PK. Slug, primary_category_id, category sort_order, inventory, draft, product version, deleted_at и новые таблицы не требуются. Индексы рассматриваются по планам конкретных запросов (§18). Предлагаемые границы КБЖУ применяются в UseCase; отдельные DB CHECK имеют смысл только после утверждения и проверки исторических значений.

### Реализация 26.4

Миграция `20261230102037_sloy_catalog_activation_price.sql` следует за baseline main `20261229180000`. Goose применяет её атомарно. `products_price_ck` сохраняет имя и проверяет `price > 0`. `categories.is_active` обязательно с default true. Down восстанавливает прежний CHECK и удаляет флаги активности. Повторный Up восстанавливает default, а не прежние значения флагов. [Миграция](../migrations/20261230102037_sloy_catalog_activation_price.sql) · [Тесты](../migrations/tests/catalog_test.go)

Выполнить read-only preflight до rollout. Каждая строка содержит ID проблемной записи; при любом результате остановить rollout и согласовать исправление. SQL-миграция сама останавливается при прежних нулевых ценах. Циклы, глубина и повреждённые связи проверяются перед rollout, без автоматического исправления. В 26.4 запущенный локальный PostgreSQL Compose не обнаружен; development данные не проверялись.

```sql
BEGIN TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL statement_timeout = '30s';

WITH RECURSIVE ancestry(origin, id, parent_id, depth, path, cycle) AS (
    SELECT id, id, parent_id, 1, ARRAY[id], false FROM catalog.categories
    UNION ALL
    SELECT a.origin, c.id, c.parent_id, a.depth + 1, a.path || c.id, c.id = ANY(a.path)
    FROM ancestry a JOIN catalog.categories c ON c.id = a.parent_id
    WHERE NOT a.cycle
),
issues(issue, id, related_id) AS (
    SELECT 'nonpositive_price', id, NULL::uuid FROM catalog.products WHERE price <= 0
    UNION SELECT 'category_cycle', origin, id FROM ancestry WHERE cycle
    UNION SELECT 'category_depth', origin, id FROM ancestry WHERE parent_id IS NULL AND depth > 3
    UNION SELECT 'missing_parent', c.id, c.parent_id FROM catalog.categories c
      WHERE c.parent_id IS NOT NULL
        AND NOT EXISTS (SELECT 1 FROM catalog.categories p WHERE p.id = c.parent_id)
    UNION SELECT 'orphan_nutrition', n.product_id, NULL FROM catalog.nutrition_facts n
      WHERE NOT EXISTS (SELECT 1 FROM catalog.products p WHERE p.id = n.product_id)
    UNION SELECT 'orphan_product_category', l.product_id, l.category_id FROM catalog.product_categories l
      WHERE NOT EXISTS (SELECT 1 FROM catalog.products p WHERE p.id = l.product_id)
         OR NOT EXISTS (SELECT 1 FROM catalog.categories c WHERE c.id = l.category_id)
    UNION SELECT 'orphan_product_image', l.product_id, l.image_id FROM catalog.product_images l
      WHERE NOT EXISTS (SELECT 1 FROM catalog.products p WHERE p.id = l.product_id)
         OR NOT EXISTS (SELECT 1 FROM media.images i WHERE i.id = l.image_id)
    UNION SELECT 'ineligible_product_image', l.product_id, l.image_id
      FROM catalog.product_images l JOIN media.images i ON i.id = l.image_id
      WHERE i.status <> 'ready' OR i.visibility <> 'public'
    UNION SELECT 'orphan_order_product', i.id, i.product_id FROM orders.order_items i
      WHERE NOT EXISTS (SELECT 1 FROM catalog.products p WHERE p.id = i.product_id)
)
SELECT issue, id, related_id FROM issues ORDER BY issue, id, related_id;
ROLLBACK;
```

## 6. Category Model

`Category{ID uuid.UUID, ParentID *uuid.UUID, Title string, IsActive bool, CreatedAt time.Time, UpdatedAt time.Time}`. Root создаётся с NULL parent и depth=1. Create child требует известного родителя, rename — непустого после trim title, move — корректного дерева. Activate/deactivate меняют только собственный флаг. Администратор может создать пустую или скрытую ветку и получить её в admin tree. Hard delete вне предлагаемых границ MVP. [DDL](../migrations/20261221201317_sloy_catalog.sql#L23)

## 7. Category Visibility

Stored is_active — локальное состояние. Effective active требует активных предков до корня. Публичное дерево включает эффективные категории с доступным товаром в самой категории или любом видимом потомке. Деактивация не меняет состояние детей и товаров, реактивация вычисляет видимость заново. Admin tree показывает всё. Siblings сортируются `title ASC, id ASC`. DDL и Compose collation явно не задают. Фактическая сортировка на инсталляции определяется collation базы/колонки. Перед внедрением проверить `pg_database.datcollate`, provider и реальный порядок русских строк; лингвистический порядок Ё/Е и регистра пока не гарантируется. [DDL](../migrations/20261221201317_sloy_catalog.sql#L23) · [Compose](../compose.yaml#L5)

```mermaid
flowchart TD
 C[Категория] --> A{Активна сама и все предки?}
 A -- нет --> H[Скрыта публично]
 A -- да --> P{Есть доступный товар здесь или в видимом потомке?}
 P -- нет --> H
 P -- да --> V[В публичном дереве]
 C --> D[В admin tree]
```

## 8. Category Concurrency

Один зарезервированный двухкомпонентный ключ PostgreSQL для Catalog: namespace `1397509977` (SLOY, 0x534C4F59), key `1` (дерево Catalog). Использовать `pg_advisory_xact_lock(namespace,key)` для create/move/activate/deactivate и будущего hard delete. Товарные операции, зависящие от effective category, берут тот же ключ в shared-режиме `pg_advisory_xact_lock_shared` сразу при входе. Повышение shared → exclusive в той же TX запрещено протоколом. Оба режима отдаются при commit/rollback и работают на executor текущей TX. После получения lock в отдельном READ COMMITTED statement читаются ancestry/descendants. Cancellation прерывает ожидание, операция завершается rollback. [TxManager](../pkg/postgres/tx.go#L94)

Для move запретить self-parent, неизвестный parent, достижение собственного потомка и существующий цикл на затронутом пути. Формула: `newRootDepth + subtreeHeight - 1 <= 3`. Для root newRootDepth=1; для child depth(parent)+1. Create проверяет глубину после получения lock. Две встречные мутации и изменение предка сериализуются. Recursive read хранит visited path и ограничивает глубину; публичное чтение исключает повреждённые ветки, admin диагностика обозначает проблему. Прямые writers обязаны соблюдать тот же протокол.

```mermaid
sequenceDiagram
 participant C as Catalog
 participant D as PostgreSQL
 C->>D: BEGIN READ COMMITTED
 C->>D: Advisory xact lock exclusive
 D-->>C: Lock получен
 C->>D: Прочитать предков и поддерево
 alt Родитель допустим, глубина до 3
 C->>D: UPDATE parent_id, updated_at; COMMIT
 else Ошибка или отмена
 C->>D: ROLLBACK
 end
```

## 9. Product Model

`Product` содержит ID, Title, nullable Description, Price `int64`, Unit (piece/set), nullable WeightGrams `int32`, IsActive, CreatedAt, UpdatedAt. Цена в копейках за целую позицию/набор, без float64. Для числового JSON базовый верхний предел — `2^53-1` копеек, чтобы сохранить целое в JavaScript. Перед будущим расчётом quantity × price Orders отдельно проверяет переполнение и границы общей цены. Более низкий бизнес-максимум цены не задан. Если нужен весь диапазон bigint, 26.3 должен утвердить строковое wire-представление.

Вес положительный, потолок типа — PostgreSQL integer; меньший фактический предел требует данных производства. Для title и description достаточно nonblank title, trim на уровне формы/ввода и общего bounded JSON payload. Бизнес-лимиты символов пока не утверждены: согласовать объём реальных описаний до введения отдельных чисел. Максимум категорий не вытекает из DDL; ограничить размер запроса и массовую проверку, отдельную квоту вводить по подтверждённому UX/ресурсному требованию. [Products](../migrations/20261221201317_sloy_catalog.sql#L2) · [Общий JSON decoder](../internal/transport/httprequest/request.go#L11)

## 10. Product Lifecycle

Create сохраняет inactive. Update fields/price, nutrition, категории и галерея выполняются через UseCase. Activate требует валидных title/price/unit, хотя бы одной effective category и public ready image при общем лимите пяти. Description, вес и КБЖУ необязательны. Deactivate снимает флаг; admin читает оба состояния. Stored active выражает намерение публикации. Effective visible заново проверяет публикационные условия и категории.

Предлагаемая политика прямого редактирования active: mandatory fields всегда валидны, при замене категорий сохраняется хотя бы одна effective category, при изменении галереи остаётся public ready фото. У операции есть только относящиеся к ней проверки: standalone изменение цены/питания не требует проверки дерева; category replacement и activation используют shared tree lock. Отдельная деактивация категории может скрыть active товар; прямые правки других подсистем его не реактивируют. Чтобы намеренно сохранить неполный товар, сначала убрать stored active. [DDL](../migrations/20261221201317_sloy_catalog.sql#L2)

```mermaid
stateDiagram-v2
 [*] --> Inactive: Create
 Inactive --> Active: Activate с проверкой условий
 Active --> Inactive: Deactivate
 Active --> Active: Изменения с проверками
 note right of Active
   Effective visibility вычисляется
   из актуальных данных
 end note
```

## 11. Product Categories

M:N сохраняется. Replace валидирует все UUID, неизвестные ID и повторы отклоняются до записи, связи меняются одной TX. Скрытая категория не исключает товар при другой видимой связи. Фильтр использует EXISTS по выбранной effective категории и её effective потомкам. Breadcrumbs использует проверенный контекст перехода, который соответствует видимой связанной категории или её предку. Fallback — первая эффективная связанная категория по title/id и её тропа до корня; для admin без доступной цепочки допустим нейтральный путь. [Связи](../migrations/20261221201317_sloy_catalog.sql#L74)

## 12. Nutrition Facts

Четыре nullable `numeric(7,2)`, precision=7, scale=2. В Go хранить сотые как целые с nullable указателями. На границе pgx преобразовать через `pgtype.Numeric` (Int/Exp, Valid, finite); pgx не попадает в domain. Проверить точную представимость, отвергать более двух дробных разрядов до SQL; PostgreSQL иначе мог бы округлить. Для API предложены десятичные строки фиксированной точности и null; wire-format подтверждается в 26.3. Calories 0..99999.99 из precision, БЖУ предлагается 0..100 включительно, NaN и бесконечность запрещены. Отсутствующее поле в частичном изменении сохраняется, null очищает. Если все поля очищены, строка удаляется в TX товара; полностью NULL строка запрещена DDL. Сумма БЖУ и формула калорий остаются без дополнительной проверки: неполные данные и разные правила округления делают такую проверку самостоятельным бизнес-требованием. [Nutrition DDL](../migrations/20261221201317_sloy_catalog.sql#L40) · [pgx version](../go.mod)

## 13. Product Gallery

Максимум пять для любого is_active. Уникальность пары даёт PK. Предлагаемый write API принимает полный упорядоченный набор при replace/reorder и записывает позиции 0..N-1; attach и detach формируют новый список из состояния под product row lock. Изображение переиспользуемо. Чтение `sort_order ASC, image_id ASC`, первая позиция — главное фото. Product row lock и одна TX достаточны для согласованности при соблюдении всеми писателями. Уникальный индекс позиции не требуется; он усложнил бы перестановку и не заменил проверку max count. Для reorder вход должен совпадать по membership с существующей галереей. При равных старых позициях tie-breaker сохраняет стабильность. Отвязка меняет только Catalog и не удаляет S3. [Галерея](../migrations/20261221201317_sloy_catalog.sql#L88)

## 14. Images Integration

Текущий Upload держит слот ProcessAndUse через S3 Put, MarkReady и компенсацию. OpenPublic возвращает PublicImage (Body, ContentType, SizeBytes), проверяет public ready и сверяет metadata, вызывающий закрывает Body. Существующий Delete разрешает только pending, а worker работает с завершёнными deleted и повторно проверяет ссылки. Требуемые команды Images: Upload вне TX, проверить/заблокировать public ready в TX вызывающего, отдельно логически удалить ready без ссылок. Catalog не обращается к Images repository. [Upload](../internal/modules/images/usecase/upload.go#L20) · [OpenPublic и Delete](../internal/modules/images/usecase/usecase.go#L43) · [Processor](../internal/modules/images/processing/processor.go#L50) · [Cleanup](../internal/modules/images/repository/cleanup.go#L54)

Attach/replace: BEGIN READ COMMITTED, tree lock при затрагивании категорий, product row lock, затем Images блокирует строки затронутых объектов по стабильному UUID order. Для добавляемых и сохраняемых ссылок проверяются ready/public, для снимаемых достаточно блокировки существующей строки. Catalog проверяет max/duplicates/order, записывает связи и COMMIT. Pure reorder с неизменным membership достаточно сериализовать по товару: ссылки защищают объект от логического удаления. При формировании нового списка блокируется объединение старых и новых ID. Повторный attach в другую позицию трактуется как duplicate; reorder — отдельное намерение.

Images delete: BEGIN READ COMMITTED, lock image, отдельным свежим statement проверить обе таблицы ссылок, conflict при наличии, иначе условный ready → deleted, COMMIT. Версия `upload_completed` сохраняется, worker удаляет объект позже. Протокол повторяют будущие writers Chat. Images delete не берёт product lock. FK защищает строку БД, а безопасность S3 зависит от запрета новых ссылок на deleted. [FK](../migrations/20261221201317_sloy_catalog.sql#L88) · [Chat FK](../migrations/20261221201319_sloy_chat.sql#L41) · [Cleanup lifecycle](users-images.md#cleanup-worker)

| Сценарий | Результат |
| --- | --- |
| Attach / reuse vs delete | Первый lock определяет исход: коммит attach оставляет ссылку и delete получает conflict; коммит delete делает attach недопустимым. |
| Attach vs cleanup | Cleanup допускает только deleted, attach требует ready под тем же lock. После commit cleanup-check новые ссылки к объекту запрещены. |
| Detach vs delete | До detach commit ссылка блокирует delete. После commit удаление возможно при отсутствии всех остальных ссылок. При rollback прежняя ссылка сохраняется. |
| Два товара с одним образом | Независимые product locks и общая image row lock сериализуют проверку; обе допустимые связи сохраняются. |
| Concurrent replacement | Product lock исключает смешивание списков. Предлагается last successful write wins; проверка относится к фактическому состоянию после lock. |
| Cancellation/rollback | Вся mutation откатывается до commit и освобождает locks. При неопределённом результате commit состояние читается повторно. Готовый объект, загруженный отдельно, этим откатом не затрагивается. |

```mermaid
sequenceDiagram
 participant C as Catalog attach
 participant I as Images delete
 participant D as PostgreSQL
 par Attach transaction
 C->>D: Lock product, затем Images lock image
 and Delete transaction
 I->>D: Lock image
 end
 alt Attach фиксируется первым
 C->>D: Записать ссылку и COMMIT
 I->>D: Свежая проверка Catalog и Chat references
 D-->>I: Ссылка найдена, conflict
 else Delete фиксируется первым
 I->>D: Проверка ссылок, ready → deleted, COMMIT
 D-->>C: Статус deleted, attach отклонён
 end
```

## 15. Upload Lifecycle

Admin upload — отдельный маршрут будущего API: Origin, Authenticate, RequireRole(admin), RequireCSRF, затем bounded multipart и AccountID только из Principal. Приложение резервирует ограниченный upload slot до чтения body; конечный бюджет и поведение при перегрузке согласуются до включения маршрута. Ограничить полный body с multipart overhead и отдельный файл существующим Images MaxSizeBytes, число частей и время чтения. Для MVP предложен один файл на запрос. Reject до накопления body, учитывать cancellation и ownership временных ресурсов. Общее HTTP read timeout и отдельный S3 operation timeout имеют разные задачи. Сеть и обработка изображения вне SQL TX. [Images config](../internal/config/images.go) · [HTTP server](../internal/app/router.go#L62) · [Storage](../internal/modules/images/storage/s3.go#L31)

Успешный Upload public возвращает ready image ID. UUID доступен по Images API сразу и независимо от товара; S3 bucket остаётся private. Если attach провалился, изображение пригодно для повтора. Для admin cleanup предложить ограниченную отчётную выборку ready без связей с age/owner, без автоматического delete; это подсказка, а не гарантия отсутствия ссылок. Ручной delete повторно проверяет ссылки под lock, worker обрабатывает S3 и purge. Retention orphan ready, бюджет накопления и право удаления shared ресурсов требуют решения. Отслеживать объём, число orphan, pending/unknown возраст и ошибки. Ошибки S3 возвращают категорию инфраструктуры без SDK деталей; неопределённый Put сохраняет fail-safe и требует reconciliation. [Images API](users-images-api.md#images) · [Риски](users-images-security-audit.md#status-after-25191)

```mermaid
sequenceDiagram
 participant A as Admin
 participant H as Upload handler
 participant I as Images
 participant S as S3
 participant C as Catalog
 A->>H: Guarded bounded multipart
 H->>I: Upload public, Principal.AccountID
 I->>I: Process и короткая запись pending
 I->>S: PutObject вне SQL TX
 I->>I: MarkReady
 I-->>A: Ready image UUID
 A->>C: Отдельный attach
 C->>I: Lock и проверить public ready в TX Catalog
 C-->>A: Галерея либо ошибка, UUID сохраняется
```

## 16. Transaction Boundaries

UseCase владеет TX; репозитории используют общий pool и `Executor`/DBTX. `AcquireExecutor` используется для явного владения standalone connection; заимствованная TX освобождается только владельцем. Вызов Images при attach получает тот же context с TX; Images logical delete владеет root TX перед передачей работы воркеру. Ни один network S3/Redis вызов и ни одно чтение multipart не входят в SQL TX. [Postgres](../pkg/postgres/tx.go#L49) · [Cleanup UseCase](../internal/modules/images/usecase/cleanup.go#L11)

| Операция | Владелец | Блокировки и атомарная запись |
| --- | --- | --- |
| Category create / move | Catalog | Exclusive tree → проверка ancestry и subtree → insert/update. |
| Category activate / deactivate | Catalog | Exclusive tree → изменить собственный флаг и время. |
| Category rename | Catalog | UPDATE строки категории; без tree lock, поскольку граф и effective active не меняются. |
| Product create | Catalog | Inactive insert; если команда принимает категории, shared tree берётся до insert; если фото, затем image locks. Вся начальная конфигурация в одной TX. |
| Product update / price | Catalog | Product lock, atomic change. При наличии category replacement в той же команде — shared tree сначала; галерея после product lock. |
| Nutrition update / clear | Catalog | Product lock → upsert или delete nutrition → bump product timestamp. |
| Category replacement | Catalog | Shared tree → product → проверка полного списка и последней эффективной категории у active. |
| Gallery replacement / attach / detach | Catalog | Product → Images locks → запись всех связей и позиций. При совмещении с категориями shared tree идёт первым. |
| Pure reorder | Catalog | Product → проверка прежнего membership → запись позиций и timestamp. |
| Product activation | Catalog | Shared tree → product → image locks → проверка prerequisites и публикация. |
| Product deactivation | Catalog | Product → сброс флага и обновление timestamp. |
| Upload | Images | Собственные короткие записи pending/ready вокруг S3. |
| Logical image deletion | Images | Image row → свежая проверка ссылок → переход и commit; S3 выполняется воркером вне TX. |

Предлагаемый `products.updated_at` отражает последнее сохранённое изменение полей, nutrition, memberships, gallery и activation. Он меняется один раз в той же TX после фактической мутации, включая очистку nutrition; rejected/no-op не меняют его. Момент брать после ожидания lock, чтобы поздняя транзакция не записала ранний transaction-start timestamp. Скрытие из-за предка не мутирует Product, поэтому timestamp не отражает внешнюю смену видимости. Timestamp не служит версией записи.

## 17. Lock Order

**Tree advisory lock → product row lock → image row locks по UUID.** Любая команда, которая потенциально меняет категории или публикует товар, выбирает shared tree до product lock. Category writers берут exclusive tree и не обходят товарные строки. Image delete/cleanup берёт только image lock, затем читает ссылки без product row lock; attach/retain не получает tree после product. Чистое чтение и операции, чьи проверки не зависят от категорий, не занимают tree lock. Порядок не требует новых pool или lock manager. Если в будущем вводится повторный account guard под TX, Accounts lock должен предшествовать всей цепочке; смешивать его с текущим контрактом без отдельного решения не требуется.

## 18. Public Queries

- **Category tree:** recursive effective categories от корней, guarded path и трёхуровневый предел. Оставить узлы, имеющие доступный товар непосредственно или через видимых потомков. Сортировать siblings title/id. Admin query возвращает дерево целиком с локальным флагом.
- **Product card:** ID/title/price/unit, опциональный вес и первая подходящая фотография; **details:** поля товара, nullable nutrition, видимые категории и галерея; **gallery projection:** image UUID, order и только метаданные для выдачи. Public predicate общий для list/detail/tree: active, валидные обязательные поля, хотя бы одна effective категория, хотя бы одно public ready image и соблюдённый лимит галереи. При повреждённых данных скрывать, admin сохраняет доступ для ремонта.
- Сначала отфильтровать и пагинировать уникальные products через EXISTS; затем пакетно получить связи/nutrition/gallery или bounded lateral. Согласованную видимость и projection желательно вычислять в одном SQL statement. Если используются независимые пакетные запросы и требуется единый снимок, выполнять их в короткой read-only REPEATABLE READ TX. S3 Stat/Get на карточках отсутствует; скачивание выполняет Images API.
- Для SQL visibility предпочтительна узкая, согласованная read-only проекция public ready media metadata, через JOIN/EXISTS на текущем общем PostgreSQL. Images остаётся владельцем схемы/правил. Альтернатива — пакетный Images read port в той же TX, но eligibility должна проверяться до limit/offset; фильтрация страницы в памяти даёт неполные страницы и неверный has_more. Запись media.images через Catalog исключена. [Схема и индексы](catalog-analysis.md#4-database-schema) · [Images API](users-images-api.md#images)

Baseline indexes: categories(parent_id), product_categories(category_id,product_id), PK обеих связей, product_images(image_id) и PK images/products. После выбора hot sort проверить EXPLAIN для partial active index, для поиска сначала измерить ILIKE scan; при лимите галереи пять индекс по сортировке фото преждевременен. Полнотекстовый движок и cache вне MVP.

## 19. Search and Pagination

Предлагаемый HTTP контракт 26.3: offset по умолчанию 0, отрицательные значения отклоняются. Начальный maximum offset 10 000 как потолок глубокой страницы для нагрузочной проверки, согласовать с объёмом каталога. Limit по умолчанию 20; допустимо 1..100, ноль, отрицательные и превышение отклоняются. Fetch limit+1 после применения фильтров даёт has_more; total count не нужен до подтверждения UI, при появлении считать тем же predicate и снимком. Перед сложением и преобразованиями валидировать диапазон.

Whitelist sorts: newest `created_at DESC, id DESC`; title asc/desc и price asc/desc с id в том же направлении. Newest предлагается по умолчанию. Поиск literal substring через параметризованный `ILIKE`: экранировать сам escape-символ, затем `%` и `_`, окружить результат wildcard и указать тот же escape в SQL. Case folding зависит от collation. Stable order внутри одного снимка не предотвращает пропуски и повторы между запросами при insert/delete/смене цены. Home использует этот же list; отдельный featured набор отсутствует. [Query baseline](catalog-analysis.md#12-public-catalog-queries)

## 20. Authorization

Public reads анонимны. Admin reads используют Authenticate → RequireRole(admin). Admin writes используют Origin → Authenticate → RequireRole(admin) → RequireCSRF. Один Principal, actor Upload только Principal.AccountID. Не передавать account ID из body. Для JSON использовать общий strict decoder, для multipart — отдельные лимиты §15. [Router](../internal/app/router.go#L35) · [Principal](../internal/modules/auth/domain/principal.go#L8) · [Middleware](../internal/transport/http/middleware)

Первоначальный контракт — проверка на входе. Уже начатая операция может завершиться после отзыва роли, сессии или удаления аккаунта. При строгом требовании отзыв нужно сериализовать отдельно: Accounts guard для состояния/версии служит образцом, но он не проверяет admin и сам по себе не подтверждает отзыв отдельной Redis-сессии в SQL. Повторная проверка роли/auth_version под Accounts lock может защитить SQL mutation при соответствующих правилах обновления роли; policy для in-flight Upload и индивидуального revoke требует отдельного установления границы. Redis/S3 вызовы внутри SQL lock ради этой проверки не добавляются. [Accounts guard](../internal/modules/accounts/usecase/profile_update.go#L11) · [Auth version](../internal/modules/auth/usecase/authenticate.go)

## 21. Future Module Contracts

Catalog → Images вызывает Upload, lock/validate и логическое удаление через UseCase contract соответствующей команды. Basket → Catalog получает product ID, effective availability, current title/price/unit, display metadata. Orders → Catalog при checkout заново проверяет доступность и получает согласованный набор текущих позиций; заказ сохраняет существующие snapshot title/unit price/unit и quantity. Правило реакции на смену цены между Basket и Checkout остаётся решением Orders. Catalog не зависит от Basket и Orders. Basket использует внутренний batch lookup с этапа 27.7. [Order snapshot](../migrations/20261221201318_sloy_orders.sql#L110)

### Batch-проекция для Basket · 27.7

`GetAvailableProducts(ctx, ids)` возвращает `[]domain.AvailableProduct` с ID, title, price, unit и main image ID. Пустой набор не обращается к PostgreSQL. Нулевые UUID, дубли и более 50 ID возвращают `ErrInvalidProductBatch`. Один параметризованный statement проверяет `ANY($1::uuid[])` и применяет общий `visible_products` через ограниченный LATERAL probe для каждого кандидата. Выбор main image использует выражение ProductCard с порядком `sort_order, image_id`.

Локальный `EXPLAIN (ANALYZE, BUFFERS)` на PostgreSQL 18.7 в одноразовом Docker-контейнере. Добавлено 6 000 товаров с одной ссылкой на изображение и 12 000 связей с категориями. Измерения относятся к одному выполнению statement на размер batch и сделаны в рамках интеграционного race-прогона.

| Запрошенные ID | SQL-запросы | Planning | Execution |
|---:|---:|---:|---:|
| 1 | 1 | 2,938 мс | 0,555 мс |
| 10 | 1 | 3,051 мс | 2,639 мс |
| 50 | 1 | 1,753 мс | 6,672 мс |

План использовал `products_pk`, `product_categories_pk` и `product_images_pk`. Для 50 ID LATERAL убрал наблюдавшийся полный проход с агрегацией `product_images`. Остались рекурсивный CTE категорий, проверки галереи на кандидата и последовательное чтение небольшой тестовой таблицы images. Замер не характеризует production-нагрузку. Новых индексов нет.

Parity-тест сравнивает набор и главные изображения с public list и detail. В покрытие вошли неактивные товары и категории, скрытый предок, несколько memberships, отсутствующее и неподходящее изображение, tie-breaker и чрезмерная галерея. Неизвестный MIME и незавершённый upload допустимы в DDL и проверены. Ready с NULL или неположительным размером запрещён ограничениями и в fixtures не создавался. Интеграция Basket с PostgreSQL и Redis проверила обновление цены при прежних revision/TTL, видимость при деактивации и сохранность подтверждённой мутации при отказе Catalog. [SQL](../internal/modules/catalog/repository/queries.go) · [Планы и parity](../internal/modules/catalog/repository/tests/available_products_test.go) · [Basket integration](../internal/app/basket_test.go)

## 22. Error Model

Ошибки проверки: invalid input, invalid price/unit, invalid parent, cycle, depth exceeded, publication requirements not met, image not ready/invalid visibility, image limit exceeded и invalid gallery order. Ошибки отсутствия: category/product/image not found. Конфликт: image already attached, image referenced, другие конкурентные state conflicts. Отмену сохранять как context error, недоступность инфраструктуры классифицировать по причине с errors.Is/errors.As. HTTP использует общий JSON error envelope и локальный mapping. Окончательные HTTP statuses, codes и DTO относятся к 26.3. Публичное чтение скрытой позиции использует ту же категорию отсутствия, что и неизвестная. [HTTP helpers](../internal/transport/httpresponse) · [Модель Images](users-images-api.md#ошибки)

## 23. Go Architecture

`catalog/domain` — модели и validation; `catalog/repository` — один concrete Postgres и явные SQL; `catalog/usecase` — один UseCase, транзакции и узкие consumer-side contracts; `catalog/transport/http` — один Handler и DTO. Файлы можно разделить по категориям, товарам и галерее. Concrete constructors, explicit DI, context первым, ошибки оборачиваются с сохранением причины. Существующий wiring, shared clients, TxManager, JSON и OpenAPI generator переиспользуются. SQL управляет границами связей, Go управляет инвариантами агрегата. Scaffold сохраняется до начала реализации. [Wiring](../internal/app/wiring.go#L34) · [AGENTS](../AGENTS.md) · [Go Style Guide](go-style-guide.md)

## 24. Testing Strategy

| Слой | Сценарии и проверяемый инвариант |
| --- | --- |
| Category unit / PostgreSQL | Root и child, допустимая depth=3, отказ depth=4, move всего поддерева, отказ self/descendant parent, неизвестный parent. Встречные операции и изменение предка сохраняют ацикличность. Cancellation while waiting и rollback освобождают advisory lock. |
| Category query | Деактивация предка скрывает потомков, реактивация сохраняет их локальные флаги, пустое публичное дерево не содержит пустых ветвей; доступный товар в дочерней категории удерживает видимым путь предков. Admin видит hidden/empty. |
| Product unit / PostgreSQL | Positive price, piece/set, nullable description/weight, partial и clear-all nutrition, inactive create, prerequisites, несколько категорий, скрытая категория с видимой альтернативой. Дубликаты отклоняются, rollback не сохраняет частичные связи. Active update сохраняет относящиеся к нему prerequisites. |
| Gallery | ≤5, duplicates запрещены, shared image сохраняет ссылки, reorder/replace/detach атомарны. Последнее фото active защищено, parallel replacements не смешивают порядок. Attach/delete/cleanup и detach/delete дают только допустимые исходы; два товара могут ссылаться на один public ready. |
| Upload / S3 | Bounded body, concurrency, cancellation, private rejection для attach, orphan ready остаётся доступен после failed attachment; uncertain Put не становится автоматически очищенным. Проверить admin cleanup только при отсутствии обеих групп ссылок. |
| Query | Public/admin, скрытые предки, subtree фильтр, отсутствие дубликатов, экранирование wildcard и устойчивый порядок в снимке, границы limit/offset. Число запросов на страницу ограничено числом проекций, а не числом товаров; S3 обращения отсутствуют. |
| HTTP/security | Анонимные читают public, анонимный/customer admin отклоняется, проверяются session, CSRF, Origin, actor из Principal и входные лимиты. |
| Migration/integration | Fresh up, upgrade из main, исторические товары и дерево, abort при zero-price, откат и повторный up, порядок tree/product/image locks, cancellation, rollback и реальные SQL/S3 гарантии. |

Использовать существующие fixtures с PostgreSQL, Redis и S3, включая стандартную сборку router после появления Catalog HTTP. На этапе документации прогоны не выполняются. [PostgreSQL fixture](../internal/testutil/postgres.go) · [E2E fixture](../internal/app/e2e_fixture_test.go) · [Images concurrency tests](../internal/app/images_e2e_test.go)

## 25. Security Findings

| Finding | Что требуется для закрытия в расширенном scope |
| --- | --- |
| UI-SA-02 | Открытая reconciliation для позднего Put: сначала доказать завершение или изоляцию записи, затем подтвердить безопасное физическое удаление. Наблюдение не заменяет доказательство. |
| UI-SA-03 | Реализовать операции Images и общий row-lock протокол всех Catalog/Chat writers, включая delete и проверку обеих таблиц; интеграционные тесты гонок на реальных БД/S3. |
| UI-SA-04 | Проверить production versioning, Object Lock и фактическое удаление нужных версий согласно retention. |
| UI-SA-05 | Аттестовать приватность bucket, TLS, запрет anonymous access и least privilege. Публичный API не делает bucket публичным. |
| UI-SA-07 | Внутренний процессор уже имеет bounded slot через Upload. Для будущего внешнего endpoint проверить body/part/time/ingress budgets, admission до чтения, нагрузку с медленными клиентами и storage. |

Статусы действующего аудита сохраняются. [Users & Images Security Audit](users-images-security-audit.md#status-after-25191)

## 26. Remaining Questions

1. Подтвердить wire-типы цены и КБЖУ, лимиты title/description и ограничения веса, категорий, offset. Максимум JSON-safe для цены и precision decimal — технические пределы; меньшие продуктовые пределы требуют данных.
2. Подтвердить прямые правила редактирования active товара, включая изменение его категории после внешнего скрытия ветки. Предлагается требовать эффективную категорию при прямой замене списка, сохраняя возможность обычных правок скрытого active товара.
3. Согласовать фактическую collation и ожидания русского алфавита, поиска и сортировки. При необходимости отдельной collation и индексов измерить план.
4. Утвердить объём/конкурентность admin upload, таймауты и retention ручного orphan cleanup, admin права на удаление и reuse. Public ready сразу после загрузки остаётся утверждённым, даже если товар inactive.
5. Согласовать гарантию in-flight admin mutations после отзыва роли/сессии и реакцию Checkout на изменение цены. Последний вопрос относится к Orders.
6. Принять решения по выявленным историческим нулевым ценам или повреждённому дереву, если preflight обнаружит такие данные.

## 27. Implementation Plan

1. На 26.3 согласовать HTTP DTO, paths/status/codes, поля page response и ограничения входа. Отдельно подтвердить вопросы, влияющие на блокировки и публикацию.
2. Выполнить preflight и создать отдельную минимальную миграцию categories/product CHECK. Проверить fresh/main upgrade/down-up.
3. Заменить шаблон Catalog реализацией domain/repository/UseCase. Сначала дерево и корректные конкурентные move, затем товарный агрегат, nutrition и public queries.
4. Ввести Images contract и тесты блокировок до подключения gallery writes и admin upload. Подтвердить retention, quotas и операционные проверки S3.
5. Подключить guards, общий wiring, OpenAPI и интеграционные E2E. Frontend и потребители Basket/Orders остаются отдельными этапами. Перед реализацией будущих Chat writers передать закреплённый протокол ссылок.

### Реализация repository · 26.5

Один concrete `Postgres` получает общий `*pgxpool.Pool`. Все операции используют `postgres.Executor`: читают и записывают через переданную TX либо pool. Соединение под advisory lock отдельно не приобретается. SQL lock-примитивы, `GetProductForUpdate`, замена связей и `TouchProduct` требуют TX. DB-мэппинг различает отсутствие записи, нарушение CHECK/FK/UNIQUE/NOT NULL и сбой соединения, сохраняя первопричину. [Repository](../internal/modules/catalog/repository/postgres.go)

| Методы | Контракт для будущего UseCase |
| --- | --- |
| `CreateCategory`, `GetCategory`, `UpdateCategory` | Скалярные операции с явными колонками и RETURNING. Create берёт default true из БД. Update меняет только указанную строку. Проверки move/activation и их TX принадлежат вызывающему. |
| `LockCategoryTree`, `LockCategoryTreeShared`, `CategoryHierarchy` | Отдельное ожидание advisory xact lock на ключе (1397509977,1). Следующий statement под READ COMMITTED уже видит состояние после коммита блокирующего writer. Hierarchy возвращает путь от узла к корню, потомков, depth, subtree height и effective active. Цикл и обрыв пути дают ErrInvalidTree. При исторической глубине >3 возвращаются рассчитанные depth/height и ErrInvalidTree. Корневой запрос о несуществующем ID возвращает ErrCategoryNotFound. |
| `ListCategories`, `CategoriesByID`, `PublicCategories` | Плоский набор, SQL-сортировка title/id; будущий UseCase группирует siblings. Batch возвращает совпавшие ID, полное наличие проверяет вызывающий. Admin tree возвращает ErrInvalidTree при узлах, недостижимых в корректном дереве глубины ≤3. Public layer исключает недоступные и пустые ветки. |
| `CreateProduct`, `GetProduct`, `GetProductForUpdate`, `UpdateProduct`, `TouchProduct` | Create всегда inactive. SELECT FOR UPDATE возвращает данные строки и требует TX. Для комбинированного изменения UseCase вызывает UpdateProduct один раз после дочерних записей. Для child-only изменения используется TouchProduct. Время берётся через clock_timestamp(), после того как вызывающий получил product lock. Это не optimistic version. |
| `GetNutrition`, `UpsertNutrition`, `DeleteNutrition` | Отсутствующая строка — nil. Upsert полным итоговым набором сохраняет NULL/0 и отклоняет all-null. Удаление идемпотентно. Точный numeric пересчитывается по Int и Exp, проверяются остаток, знак, special values, диапазон SQL и локальные пределы КБЖУ. |
| `ProductCategoryIDs`, `ReplaceProductCategories`, `ProductGallery`, `GalleryMetadata`, `ReplaceProductGallery` | Чтение UUID и batch media metadata без S3. Обе замены требуют product lock вызывающего, атомарно удаляют лишние и добавляют новые связи, сохраняют created_at для оставшихся, включая reorder фото. Empty заменяет на пустой набор. Gallery mutation не проверяет ready/public и не меняет media.images. |
| `ListPublicProducts`, `ListAdminProducts`, `GetPublicProductDetails`, `GetAdminProductDetails` | Один statement на read model, поэтому predicate, count-free pagination и вложенные данные используют один snapshot. Передаётся нормализованный Limit 1..100, Offset 0..10000; отсутствующий sort означает newest. Admin видит inactive и hidden memberships, public visibility вычисляется на том же SQL predicate, что и дерево. |

Дерево public, list и detail делят CTE effective categories и visible products. Набор eligibility проверяется до limit + 1. Вложенные коллекции агрегируются отдельно после выбора товара или страницы; клиентских N+1 запросов нет. Admin фильтр категории обходит полное поддерево с visited path; для public кандидаты должны входить в effective ветку. Media projection использует только ID, позиции, состояние видимости и технические metadata. При нескольких отдельных вызовах caller, которому нужен единый snapshot, сам создаёт read-only REPEATABLE READ TX. Для writer path после ожидания lock требуется READ COMMITTED. [Queries](../internal/modules/catalog/repository/queries.go) · [Public predicate](../internal/modules/catalog/repository/sql/visible_products.sql)

`EXPLAIN (ANALYZE, BUFFERS)` запускается на изолированной тестовой PostgreSQL 18 через реальные SQL и параметры repository. Fixture чтения добавляет 7 товаров, 5 категорий, 4 изображения и связи поверх данных тестов сохранения. На первом успешном прогоне execution time составил около 1,37 мс для public list с категорией, 0,82 мс для public list с поиском, 0,94 мс для public tree, 1,16 мс для detail и 2,31 мс для admin list. Recursive CTE использовал worktable, корни использовали bitmap scan по categories_parent_idx. Малые таблицы читались также sequential scan, детали и memberships использовали PK. Планы содержат повторные внутренние проверки eligibility и сортировку; это SQL-работа внутри statement, а не запросы по одному товару. Репрезентативная нагрузка и большие offset не измерялись, оснований добавлять индексы нет. [Интеграционный fixture и EXPLAIN](../internal/modules/catalog/repository/tests/postgres_test.go)

26.6 должен собрать move/publication и агрегатные изменения вокруг явного lock plan. Gallery persistence доступен только как внутренний примитив; безопасная привязка и запрет новых ссылок после logical delete требуют контракта Images и сценариев 26.7. UI-SA-03 остаётся открытым. HTTP, OpenAPI и wiring Catalog на этапе 26.5 отсутствуют.

### Реализация UseCase · 26.6

Один `UseCase` принимает `Repository` и `TransactionManager`. Первый описывает нужные Catalog операции PostgreSQL, второй предоставляет `WithTx`. Результат мутации возвращается после собственного commit. Вызов внутри уже открытой PostgreSQL-транзакции отклоняется. Первым SQL statement выставляется READ COMMITTED, чтобы чтение после ожидания блокировки видело состояние, записанное предыдущим writer. [UseCase](../internal/modules/catalog/usecase/usecase.go) · [Ports](../internal/modules/catalog/usecase/ports.go)

| Методы | Поведение |
| --- | --- |
| `CreateCategory`, `UpdateCategory` | Эксклюзивная блокировка дерева перед чтением и записью. При перемещении проверяются новый родитель, циклы и максимальная глубина всего поддерева. Деактивация меняет одну строку и влияет на эффективную доступность потомков. |
| `ListPublicCategories`, `ListAdminCategories` | Собирают дерево из плоской SQL-проекции, сохраняя порядок siblings. Публичное дерево фильтруется в SQL. Некорректная структура возвращает доменную ошибку. |
| `CreateProduct`, `UpdateProduct` | Новый товар создаётся inactive. PATCH различает отсутствие, NULL и значение. Скалярные поля, nutrition и memberships изменяются атомарно. Отсутствующий PATCH отклоняется, фактический no-op сохраняет timestamp, изменение только дочерних данных обновляет timestamp один раз. |
| `ListPublicProducts`, `ListAdminProducts`, `GetPublicProduct`, `GetAdminProduct` | Используют соответствующие SQL-проекции, с нормализацией входных фильтров и границ страницы. Товар и его вложенные данные читаются одним SQL statement. |

Порядок блокировок для товара начинается с shared category tree lock, если сценарий меняет категории или проверяет публикацию. Затем блокируется строка товара, и актуальный агрегат читается для слияния PATCH. Изменения только скалярных полей или nutrition используют блокировку строки товара. Будущие блокировки изображений должны браться после блокировки товара. S3 и HTTP в транзакции отсутствуют. [Categories](../internal/modules/catalog/usecase/categories.go) · [Products](../internal/modules/catalog/usecase/products.go)

Для nutrition NULL всего объекта удаляет строку. Вложенные поля сливаются с текущими значениями, явный NULL очищает поле, ноль сохраняется. Результат из одних NULL удаляет строку. Значения передаются в точном целочисленном представлении домена. Для memberships пустой список очищает набор, если это допустимо для состояния товара. При прямой замене memberships active товара требуется эффективная категория. Изменения прочих полей возможны после внешнего скрытия ветки. [Inputs](../internal/modules/catalog/usecase/input.go) · [Nutrition](../internal/modules/catalog/usecase/nutrition.go)

Публикация проверяет доменные поля, эффективные категории и наблюдаемые metadata галереи. Даже при прохождении этих проверок активация возвращает `ErrImagesProtocolRequired`. PATCH галереи и создание с непустой галереей также отклоняются. Для открытия этих операций на этапе 26.7 нужны блокировки строк Images, проверка ready/public после блокировки и согласованный протокол записи ссылок и удаления для Catalog и Chat. UI-SA-03 остаётся открытым. [PostgreSQL tests](../internal/modules/catalog/usecase/tests/postgres_test.go)

### Интеграция Catalog и Images · 26.7

`Catalog.New(repo, tx, images)` принимает интерфейс `Images` на стороне Catalog. `LockPublicAttachments(ctx, affected, retained)` использует транзакцию вызывающего. `affected` содержит объединение прежней и новой галерей. `retained` содержит итоговые ссылки, включая добавляемые. Для снятых ссылок проверяется наличие строки и берётся блокировка. Проверка public, ready, upload_completed и metadata выполняется для итоговых ссылок под блокировкой. Images возвращает ошибки своей domain модели. Context cancellation и ошибка принадлежности TX другому pool передаются вызывающему. [Контракт Catalog](../internal/modules/catalog/usecase/ports.go) · [Реализация Images](../internal/modules/images/usecase/attachments.go)

- Порядок записи при изменении категорий или явной активации — shared tree advisory lock → product row lock или insert → image row locks. Gallery-only PATCH начинает с product row lock. Images блокирует одним запросом `ORDER BY id FOR UPDATE`, независимо от входного порядка.
- Create с галереей по-прежнему создаёт inactive товар. PATCH с `image_ids` принимает полную упорядоченную замену до пяти UUID, `[]` очищает связи, `null` отклоняется. Чистая перестановка сериализуется блокировкой товара. При совмещении с активацией Images повторно проверяет сохранённые ссылки. `created_at` оставшихся строк сохраняется. Фактическое изменение галереи обновляет timestamp агрегата один раз.
- Для явной активации проверяется итоговый агрегат. Активный товар сохраняет необходимое фото. Деактивация с очисткой галереи и категорий выполняется атомарно. Detach удаляет только связь. Одно изображение может быть в нескольких галереях.
- `ListAdminImages` возвращает страницу public ready completed по `created_at DESC, id DESC`; `unused_only` проверяет обе таблицы связей. Это снимок для интерфейса администратора. `DeleteAdminImage` передаёт владение commit в `Images.DeletePublicReady`, который использует корневую READ COMMITTED TX и после row lock выполняет отдельный SQL statement с проверкой ссылок. Ошибка коммита возвращается вызывающему. S3 обслуживает существующий cleanup после подтверждённого коммита.
- Будущий Catalog upload передаёт authenticated account ID и public visibility в существующий `Images.Upload` вне товарной TX. Будущий Chat writer берёт тот же image row lock, проверяет статус и собственную visibility policy и создаёт ссылку в той же TX. FK защищает метаданные от физического удаления, а защита объекта S3 зависит от соблюдения протокола всеми writers.

[Галерея и страницы](../internal/modules/catalog/usecase/images.go) · [SQL Images](../internal/modules/images/repository/attachments.go) · [PostgreSQL concurrency](../internal/modules/catalog/usecase/tests/images_test.go) · [S3 lifecycle](../internal/app/images_pipeline_e2e_test.go)

Проверки на Go 1.26.12: полный race-прогон с интеграционными флагами PostgreSQL, Redis и S3 — 1106 тестов и подтестов прошли, 0 failures, 0 test skips. PostgreSQL подтвердил ожидание блокировки в обоих порядках attach/delete, rollback обеих операций, отмену ожидающего запроса, готовность повторной записи после отмены, порядок UUID при обратном входе, сериализацию замены галереи и активацию после конкурентного изменения категории. S3 E2E на Silo подтвердил, что объект остаётся доступен после failed create, переживает конфликт удаления, после detach переходит в deleted и очищается worker после повторной попытки. Публичный GET после logical delete возвращает 404. `make ci`, `make test-e2e`, `go mod verify` и `git diff --check` прошли. Отдельный MinIO-сервер в этом прогоне не использовался.

### HTTP · 26.8

Один Catalog Handler использует потребительские порты Catalog UseCase и Images.Upload. Composition root передаёт тот же Images UseCase, что обслуживает выдачу изображений и cleanup, и использует общий PostgreSQL pool. Публичная группа не читает auth cookie; admin read использует Authenticate и RequireRole(admin), admin write дополнительно проверяет Origin и CSRF в порядке существующих middleware. Catalog использует проверку прав на входе, поэтому уже допущенная мутация может завершиться после отзыва доступа.

Multipart staging ограничен на входе и по числу запросов. Images вызывается только после проверки всего тела. Используется штатный lifecycle Images без Catalog TX на время upload. DB и S3 согласуются по протоколу этапа 26.7. UI-SA-02 остаётся частично исправленным, UI-SA-03 — частично исправленным до Chat writers, ingress и production S3 проверяются перед rollout. [REST API](catalog-api.md) · [Security audit](users-images-security-audit.md)

Go 1.26.12: 24 Catalog HTTP unit tests/subtests и 1142 теста/подтеста в полном race-прогоне с PostgreSQL, Redis и Silo прошли, failures и test skips отсутствуют. Штатный E2E покрывает вход администратора, изменения роли/статуса/auth_version, отозванную сессию и истёкший access, Origin и CSRF, загрузку JPEG/PNG/WebP, активацию, выдачу, конфликт удаления и отвязку. `make ci`, `make test-e2e`, `make docs`, `go mod verify` и `git diff --check` прошли. Роутер и OpenAPI содержат 26 операций под `/api/v1`, прежние 13 операций и их компоненты совпадают с baseline.

### Ремедиация 26.10.3

В транзакции product PATCH snapshot допускает представимое историческое КБЖУ. Итоговая валидация обязательна даже при отсутствующем nutrition. Strict projections и чтение результата до commit сохранены. Ready metadata для публичного дерева, списка, detail и is_visible используют общий локальный CTE. Для admin историческую связь можно прочитать и отвязать, Images проверяет новые и retained attachments. [Ремедиация](catalog-remediation.md) · [Read-only preflight](catalog-legacy-preflight.sql)
