# Catalog Analysis · 26.1

## 1. Executive Summary

Пять таблиц Catalog уже поддерживают товары, дерево категорий, частичное КБЖУ и связи с изображениями. Go-модуль и frontend остаются заготовками. Перед утверждением контрактов требуются решения о видимости категорий, публикации товара, валюте и единице цены. Для конкурентных перемещений категорий и привязок изображений нужны два разных транзакционных протокола.

## 2. Repository Baseline

- `feature/catalog`, HEAD и merge-base с локальной `main` — `cbd066b5b113f54285a554f59c6695d4a2bd82a8`. Рабочее дерево и индекс были чистыми.
- Backend содержит `cmd/server`, `cmd/migrate`, `internal/{app,config,docs,modules,shared,transport,testutil}`, `pkg`, `migrations` и `docs`. Активная сборка включает Auth, Accounts, Users и Images. Catalog, Basket, Orders, Chat и Notifications остаются заготовками. [README](../README.md#структура-и-зависимости) · [Wiring](../internal/app/wiring.go#L34) · [Правила](../AGENTS.md) · [Go Style Guide](go-style-guide.md) · [Предыдущая проверка](backend-final-verification.md)
- Отслеживаемого ERD или DBML в репозитории не найдено. Сопоставление ERD с DDL остаётся непроверенным. Для frontend доступны React-прототип и отдельный [HTML-макет](../../sloy-responsive-v3.html). Источник структуры БД — все goose Up в `migrations`. Анализ статический, база и приложение не запускались.

## 3. Current Catalog Implementation

| Файл или группа | Фактическое состояние |
| --- | --- |
| [module.go](../internal/modules/catalog/module.go#L1), [repository/postgres.go](../internal/modules/catalog/repository/postgres.go#L1) | Только объявления пакетов. |
| [domain/item.go](../internal/modules/catalog/domain/item.go#L9), [domain tests](../internal/modules/catalog/domain/tests/item_test.go#L1) | Шаблонный Item с проверкой имени; модели Product и Category отсутствуют. |
| [usecase/repository.go](../internal/modules/catalog/usecase/repository.go#L9), [usecase.go](../internal/modules/catalog/usecase/usecase.go#L9), [usecase tests](../internal/modules/catalog/usecase/tests/usecase_test.go#L1) | Шаблонные Create/List и тестовые подмены. |
| [handler.go](../internal/modules/catalog/transport/http/handler.go#L11), [dto.go](../internal/modules/catalog/transport/http/dto.go#L1), [HTTP tests](../internal/modules/catalog/transport/http/tests/handler_test.go#L1) | Шаблонные обработчики Item и DTO; не зарегистрированы в [router](../internal/app/router.go#L35). |

Исполняемая реализация Catalog на этом этапе представлена DDL, ограничениями и индексами. В OpenAPI операции Catalog отсутствуют. [OpenAPI](openapi.json)

## 4. Database Schema

`?` означает nullable. Остальные поля обязательны. При отсутствии знака `=` явного default нет. PK и UNIQUE создают одноимённые B-tree индексы; дополнительные индексы названы отдельно. Все указанные FK имеют `ON DELETE RESTRICT`. Общие отметки `created_at` и `updated_at` — `timestamptz = now()`. Обновление отметки после INSERT выполняет приложение. После первоначального DDL таблицы Catalog дополнены индексами, а последующие ALTER затрагивают смежные сущности. [Catalog DDL](../migrations/20261221201317_sloy_catalog.sql#L2) · [Индексы](../migrations/20261221201320_sloy_indexes.sql#L10)

| Таблица и назначение | Поля | Ключи, CHECK и ссылки |
| --- | --- | --- |
| [catalog.products](../migrations/20261221201317_sloy_catalog.sql#L2), текущая позиция | `id uuid = uuidv7()`, `title text`, `description text?`, `price bigint`, `unit text`, `weight_grams integer?`, `is_active boolean = false`, обе отметки времени | PK id; title содержит непробельный символ; price ≥ 0; unit ∈ piece/set; вес > 0 при наличии. Входящие nutrition_facts, product_categories, product_images, orders.order_items. Других FK, UNIQUE или индексов нет. |
| [catalog.categories](../migrations/20261221201317_sloy_catalog.sql#L23), дерево adjacency list | `id uuid = uuidv7()`, `parent_id uuid?`, `title text`, обе отметки | PK id; FK parent_id → categories.id; входящие дети и product_categories; непустой title, parent_id ≠ id; `categories_parent_idx(parent_id)`. Уникальности имени нет. |
| [catalog.nutrition_facts](../migrations/20261221201317_sloy_catalog.sql#L40), необязательное КБЖУ | `product_id uuid`; `calories, protein, fat, carbohydrates numeric(7,2)?`; обе отметки | PK и FK product_id → products; строка содержит хотя бы одно заполненное значение; каждое заполненное значение ≥ 0 и отлично от NaN. Входящих FK и других индексов нет. |
| [catalog.product_categories](../migrations/20261221201317_sloy_catalog.sql#L74), M:N | `product_id uuid`, `category_id uuid`, `created_at` | PK (product_id, category_id); FK к products и categories; `product_categories_category_idx(category_id, product_id)`. Других CHECK, UNIQUE и входящих FK нет. |
| [catalog.product_images](../migrations/20261221201317_sloy_catalog.sql#L88), M:N галерея | `product_id uuid`, `image_id uuid`, `sort_order integer = 0`, `created_at` | PK (product_id, image_id); FK к products и media.images; sort_order ≥ 0; `product_images_image_idx(image_id)`. Позиция не уникальна. Входящих FK нет. |

| Смежная таблица | Поля | Ограничения и ссылки |
| --- | --- | --- |
| [media.images](../migrations/20261221201316_sloy_images.sql#L2), metadata объекта | `id uuid = uuidv7()`, `uploaded_by uuid`, `object_key text`, `content_type text?`, `size_bytes bigint?`, `visibility text`, `status text = 'pending'`, обе отметки; позже `deleted_at timestamptz?`, `object_deleted_at timestamptz?`, `upload_completed boolean = false` | PK id; UNIQUE object_key; FK uploaded_by → auth.accounts; входящие product_images и message_attachments. Непробельные key и MIME при наличии; размер > 0 при наличии; visibility public/private, status pending/ready/deleted; ready требует MIME и размера. Deleted iff deleted_at задан; подтверждение удаления требует deleted, upload_completed и timestamp ≥ deleted_at; upload_completed допускается для ready/deleted. Индексы uploaded_by и три partial: (deleted_at,id) для completed deleted без подтверждения, (object_deleted_at,id) для подтверждённых deleted, (updated_at,id) для pending. Backfill ready → completed, legacy deleted → deleted_at=updated_at. [ALTER](../migrations/20261229180000_sloy_image_cleanup.sql#L2) |
| [orders.order_items](../migrations/20261221201318_sloy_orders.sql#L110), снимок позиции | `id uuid = uuidv7()`, `order_id uuid`, `product_id uuid`, `product_title text`, `unit_price bigint`, `quantity integer`, `unit text`, `created_at` | PK id, UNIQUE(order_id, product_id), FK к orders.orders и catalog.products; nonblank title, unit_price ≥ 0, quantity > 0, piece/set. `order_items_product_idx(product_id)`. Входящих FK нет. |
| [chat.message_attachments](../migrations/20261221201319_sloy_chat.sql#L41), соседний владелец ссылок | `message_id uuid`, `image_id uuid`, `sort_order integer = 0`, `created_at` | PK(message_id,image_id), FK к chat.messages и media.images, sort_order ≥ 0, `message_attachments_image_idx(image_id)`. Входящих FK нет. |

Следующий уровень связей: orders.orders владеет типом заказа, ценовыми итогами, доставкой и данными получателя; связан с auth.accounts и принимается order_items, order_status_history и chat.chats. chat.messages принадлежит chat.chats и ссылается на auth.accounts. auth.accounts хранит роль и статус, авторизует автора Upload; последующие миграции добавили `auth_version`, убрали фиксированное окно анонимизации из DB CHECK и добавили partial index очереди. users.users связан с auth.accounts, получив nullable имена в отдельной миграции; прямой связи с Catalog нет. [Orders](../migrations/20261221201318_sloy_orders.sql#L2) · [Chat](../migrations/20261221201319_sloy_chat.sql#L2) · [Accounts](../migrations/20261221201314_sloy_accounts.sql#L2) · [auth_version](../migrations/20261225120000_sloy_account_auth_version.sql) · [Grace period](../migrations/20261225130000_sloy_anonymization_configurable_grace_period.sql) · [Очередь](../migrations/20261225130100_sloy_pending_account_anonymization_index.sql) · [Users nullable](../migrations/20261224090000_sloy_nullable_profile_names.sql)

## 5. Database Design Review

- **Целостность.** PK связей запрещают дубликаты пар, но допускают одно изображение для нескольких товаров и несколько категорий у товара. FK защищают запись PostgreSQL, текущая схема допускает связать pending/deleted изображение. Для S3 нужна отдельная проверка lifecycle под lock.
- **Дерево.** CHECK отклоняет self-parent, FK — неизвестного родителя. Цикл из нескольких категорий допустим DDL. Проверка ancestry и запись под READ COMMITTED без общей сериализации допускают встречные перемещения после независимых проверок. Варианты: одна транзакционная блокировка на мутации дерева для MVP либо SERIALIZABLE с повтором всей операции. Блокировки только пары перемещаемых строк не покрывают произвольного изменения пути. Recursive CTE чтения должен защищаться от уже повреждённых циклов. [DDL](../migrations/20261221201317_sloy_catalog.sql#L23)
- **Деньги и вес.** Цена — целое, отрицательное значение запрещено, ноль допустим; валюта и масштаб в DDL отсутствуют. Целый вес > 0 при наличии, верхняя бизнес-граница и вес штуки внутри набора отсутствуют. Нужна явная семантика цены за единицу продажи, округления на API-границе и безопасного умножения на quantity в Orders. UI показывает ₽ как подпись макета. [DDL](../migrations/20261221201317_sloy_catalog.sql#L6) · [Форма](../../frontend/src/pages/admin/product-form-page.tsx#L29)
- **КБЖУ.** Фиксированная точность с двумя дробными знаками, nullable, неотрицательные значения без NaN. Значения граммов выше 100, сумма макронутриентов выше 100 и несогласованность с калориями не проверяются. Это пределы модели; обязательность и допустимые округления требуют продуктового решения. База не хранит basis; на 100 г — согласованное значение контракта. [Nutrition DDL](../migrations/20261221201317_sloy_catalog.sql#L40)
- **Доступность и история.** is_active есть только у товара. Деактивация категории и наследование статуса не представлены. Для товара нет slug, inventory, расписания, draft или отдельного timestamp публикации. `updated_at` не обновляется DDL-триггером; при изменении товара или его дочерних данных следует договориться, отражает ли время версию всего агрегата. Orders хранит снимок названия, цены и unit, поэтому изменение Catalog их не меняет. FK ограничивает hard delete товара. [Products](../migrations/20261221201317_sloy_catalog.sql#L2) · [Order items](../migrations/20261221201318_sloy_orders.sql#L110)

## 6. MVP Requirements

| Требование | Соответствие |
| --- | --- |
| Производство под заказ, каталог готовых позиций | Модель хранит предложение, а не остаток. `is_active` подходит для доступности к выбору. Производственный SLA и наличие по датам в Catalog не описаны. |
| Индивидуальный торт отдельным сценарием | Orders различает catalog/custom и имеет отдельные поля custom. Каталожный продукт для custom не требуется. [Orders](../migrations/20261221201318_sloy_orders.sql#L49) |
| Иерархия и КБЖУ на 100 г | parent_id и nullable nutrition поддерживают данные; граф и basis обеспечиваются контрактом. |
| Целиком или набором | CHECK piece/set; количество покупаемых единиц относится к Basket/Orders. |
| Управление admin, Basket/Orders отдельно | Auth уже различает роли. Catalog HTTP отсутствует. Order snapshot имеет собственные поля, отдельной таблицы корзины в миграциях нет. Orders уже хранит basket_revision и cleanup_pending для координации checkout. [Роли](../migrations/20261221201314_sloy_accounts.sql#L23) · [Схемы](../migrations/20261221201313_sloy_schemas.sql) |

## 7. Frontend Requirements

React router содержит `/`, `/catalog`, `/catalog/:id`, `/admin/catalog`, `/admin/catalog/create`, `/admin/catalog/:id/edit`, `/admin/categories`. Маршруты и wireframe демонстрируют намерения интерфейса. [Router](../../frontend/src/app/router/index.tsx#L30) · [Wireframe](../../frontend/src/shared/ui/wireframe.tsx)

| Экран | Данные и действия | Поддержка / расхождение |
| --- | --- | --- |
| Home | Просмотр карточек, переход к товару и отдельному сценарию торта | Для карточек доступны название, цена, unit и изображения. Критерий подборки Home отсутствует; используется CatalogSection с skeleton. [Home](../../frontend/src/pages/home-page.tsx#L1) · [Карточки](../../frontend/src/widgets/catalog-section.tsx#L25) |
| Catalog | Просмотр сетки, фильтрация и переход к карточке | БД поддерживает связи категорий и активность. Фильтры, количество карточек, числовые ссылки и controls в макете не задают API. [Catalog](../../frontend/src/pages/catalog-page.tsx#L1) · [Сетка](../../frontend/src/widgets/catalog-section.tsx#L25) |
| Product Detail | Хлебные крошки, галерея, цена/единица, описание, КБЖУ, количество и корзина | Основные данные есть; при нескольких категориях канонической цепочки нет. Информационный блок и количество — placeholders, переход в корзину не создаёт позицию. [Detail](../../frontend/src/pages/product-page.tsx#L10) |
| Admin Catalog | Список: миниатюра, название, категория, цена, единица, статус, переход к create/edit | Данные представлены БД; выбор миниатюры и выдача нескольких категорий требуют правила отображения. Восемь строк и числовые ID имитируют данные. [Список](../../frontend/src/pages/admin/products-page.tsx#L10) |
| Admin Categories | Дерево, создание/редактирование имени и родителя | Parent FK есть. Кнопки открывают модальный макет, сохранение закрывает диалог. Флаг активности и порядок отсутствуют. [Дерево](../../frontend/src/pages/admin/category-tree.tsx) · [Диалог](../../frontend/src/pages/admin/category-editor-dialog.tsx#L13) |
| Admin Product Management | Создание/редактирование имени, описания, цены, unit, категорий, веса, КБЖУ и фото | Есть поля и связи, описание nullable вопреки звёздочке в макете. Количество фотографий, checkbox, сохранение, загрузка и reorder пока не определяют контракт. [Форма](../../frontend/src/pages/admin/product-form-page.tsx#L16) |

## 8. Category Lifecycle

Создание корня использует NULL parent_id; создание дочерней — существующего родителя. Переименование и перемещение возможны через UPDATE, для перемещения обязательны проверка цикла и конкурентная сериализация. Дерево читается recursive CTE либо одной выборкой с построением дерева в памяти для небольшого каталога. Дети по parent_id обслуживаются индексом, прямые товары — через обратный индекс связи. Деактивация и реактивация отсутствуют в схеме. Hard delete родителя с детьми или категории со связями блокируется FK. [Категории](../migrations/20261221201317_sloy_catalog.sql#L23) · [Связи](../migrations/20261221201317_sloy_catalog.sql#L74) · [Индексы](../migrations/20261221201320_sloy_indexes.sql#L10)

## 9. Product Lifecycle

Товар создаётся с title, price и unit, по умолчанию inactive. Описание, вес, КБЖУ, категории и изображения можно добавить позже. Возможны изменение цены, полей и memberships, привязка images, изменение sort_order и переключение is_active. Схема допускает активный товар без изображений и категорий. Публикационные предусловия пока не выбраны. Двухсостоянийная модель допускает использование inactive для подготовки и снятия с витрины; самостоятельного draft нет. Предварительно public list/detail фильтруют active, admin читает оба состояния; правила категорий и публикации уточняются. Исторические order snapshots остаются независимы. [Товар](../migrations/20261221201317_sloy_catalog.sql#L2) · [Галерея](../migrations/20261221201317_sloy_catalog.sql#L88) · [Order snapshot](../migrations/20261221201318_sloy_orders.sql#L110)

## 10. Images Integration

Images владеет таблицей, ключами и объектами. `Upload` отклоняет вызов внутри TX, а `ProcessAndUse` держит слот через обработку, pending insert, S3 Put, MarkReady и компенсацию. При неопределённом MarkReady выполняется перечитывание; удаление допустимо после подтверждённого условного pending → deleted. Поздний Put может оставить объект вне автоматической очистки. `PublicImage` передаёт поток, MIME и размер после сверки metadata для public ready; вызывающий закрывает поток. Текущий публичный GET private не обслуживает. Существующий `UseCase.Delete` не удаляет ready. Worker использует два курсора, retention и обе таблицы ссылок. [Domain](../internal/modules/images/domain/image.go) · [Upload](../internal/modules/images/usecase/upload.go#L20) · [Processor](../internal/modules/images/processing/processor.go#L50) · [S3](../internal/modules/images/storage/s3.go#L31) · [PublicImage](../internal/modules/images/usecase/usecase.go#L43) · [Worker](../internal/modules/images/worker/cleanup.go#L56) · [Read API](users-images-api.md#images)

**Вариант A, предварительно предпочтительный.** Catalog владеет изменением галереи. В короткой общей TX сначала блокирует товар, после чего обращается к будущей команде Images на проверку и блокировку строк изображений. При нескольких ID используется стабильный порядок UUID. Images проверяет ready и согласованную visibility; Catalog записывает или удаляет только свои связи. Reorder сериализуется блокировкой товара, валидирует membership и меняет позиции атомарно; равные позиции обходятся стабильным ключом `sort_order, image_id`, пока другая семантика не утверждена. Images владеет отдельным переходом ready → deleted: блокирует image, в следующем SQL statement под READ COMMITTED читает обе таблицы ссылок, отклоняет операцию при ссылке и фиксирует deleted. Путь удаления не должен брать блокировку товара после image lock. S3 Delete запускается после commit через существующий worker. Chat должен использовать ту же проверку под image lock для будущих ссылок. [TxManager](../pkg/postgres/tx.go#L82) · [Cleanup checks](../internal/modules/images/repository/cleanup.go#L54)

**Вариант B.** Catalog и Chat берут image locks через Images до блокировки собственных агрегатов, сортируя все ID; после блокировки агрегата повторно проверяют фактический набор связей. Это задаёт единый глобальный порядок, но требует предварительного чтения и повторной проверки при изменении набора. Для обоих вариантов Catalog не вызывает Images repository напрямую. Держать TX во время S3 операций нельзя.

| Гонка | Условие согласованности |
| --- | --- |
| Attach vs delete / cleanup | Если attach первым фиксирует ссылку, delete под тем же lock её увидит; если delete первым фиксирует deleted, новый attach отклонится. Cleanup может освободить lock до S3 только при запрете новых ссылок на deleted всеми писателями. |
| Detach vs attach / product update vs delete | Все изменения membership сериализуются на товаре; для изменения ссылок берётся image lock. Отвязка не удаляет объект автоматически. Замена — атомарные remove/add под упорядоченными locks; использованный другой ссылкой объект остаётся цел. |
| Два reorder | Сериализация по товару исключает смешивание отдельных позиций. Политика stale editor — последнее полное изменение либо явный conflict/version — открыта. |
| Upload успешен, Catalog UPDATE падает | Upload фиксируется отдельно; откат Catalog не отменяет ready. Можно вернуть image ID для повтора, либо отдельная операция с подтверждённым отсутствием всех ссылок. Слепая компенсация и TTL по возрасту ready небезопасны. |

UI-SA-02 частично закрыт fail-safe, reconciliation открыт. UI-SA-03 открыт до совместного протокола. UI-SA-04 требует решения по versioning/Object Lock и физическому удалению. UI-SA-05 требует аттестации private bucket, TLS и least privilege; public visibility относится к API. UI-SA-07 закрыт для внутреннего Upload; внешний admin endpoint потребует лимитов ingress/body/concurrency до обработки и политики накопления orphan. Отдельно учесть отсутствие публичного upload API и возможность повторного использования только после подтверждения правил области доступа. [Security audit](users-images-security-audit.md#status-after-25191) · [Контракт Images](users-images.md#координация-upload-catalog-и-chat)

## 11. Authorization

Public read может использовать текущий шаблон Images route без обязательного Principal. Для admin read требуется `Authenticate → RequireRole(admin)`; для browser writes применяется существующий Origin guard, затем authentication, роль и RequireCSRF. AccountID для Upload берётся из Principal. JSON endpoints используют общий decoder, а потенциальный multipart требует собственной проверки media type и bounded body с теми же auth guards. UI-маршрут /admin не является серверной проверкой роли. Вопрос строгой сериализации уже авторизованной admin-операции с отзывом роли/аккаунта следует определить отдельно; Users демонстрирует доступный паттерн проверки версии в TX. [Router](../internal/app/router.go#L35) · [Principal](../internal/modules/auth/domain/principal.go#L8) · [Role](../internal/transport/http/middleware/role.go#L10) · [CSRF](../internal/transport/http/middleware/csrf.go#L18) · [Origin](../internal/transport/http/middleware/origin.go#L12) · [Users guard](../internal/modules/accounts/usecase/profile_update.go#L11)

## 12. Public Catalog Queries

Ниже кандидаты на контракт; условия публичности категорий уточняются в §17. Pagination применяется к товарам до загрузки дочерних коллекций, чтобы JOIN не делил один товар между страницами.

| Чтение | Таблицы, фильтры и JOIN | Индексы и риск |
| --- | --- | --- |
| Корни / дети | categories WHERE parent_id IS NULL / = :id; стабильный ORDER BY с ID | categories_parent_idx; порядок по title потребует сортировки выборки. |
| Дерево | Recursive CTE categories, anchor roots или root ID, join child.parent_id = parent.id. Защита от циклов | PK и parent index; один запрос, без N+1. Полный обход зависит от размера дерева. |
| Список | products WHERE is_active; необязательный LEFT JOIN nutrition по PK, карточка получает первую public ready картинку через bounded lateral или пакетную выборку по ID страницы | PK продуктов и префикс PK product_images по product_id. Индекса по активности/сорту нет. Сначала измерить запрос. |
| Детали | products WHERE id = :id AND is_active; nutrition по FK/PK; категории и изображения через таблицы связей, галерея сортируется по sort_order,id | PK и индексы связей; отдельно агрегировать коллекторы, чтобы не перемножать категории × изображения. Медиапроекцию согласовать с Images; карточки не открывают S3-потоки. |
| Категория | product_categories WHERE category_id = :id, join products и is_active; для поддерева сначала recursive CTE и EXISTS, чтобы товар не дублировался | (category_id,product_id), parent index, PK. JOIN по нескольким категориям одного дерева без EXISTS/дедупликации создаёт повтор. |
| Название | products WHERE is_active AND title ILIKE :pattern с параметрами и определённой семантикой wildcard | Нынешнего индекса title нет; для малого MVP допустим scan. Case folding, collation и prefix/substring выбираются до добавления индекса. |
| Сортировка / страницы | Фиксированный whitelist sort, например title/id, price/id, created_at/id; стабильный уникальный tie-breaker | Составной partial index для active имеет смысл после EXPLAIN на реалистичных данных и выбора порядка. Для галереи индекс (product_id,sort_order,image_id) нужен только при подтверждённой стоимости сортировки. |

Offset прост для номерных страниц и произвольного перехода, но глубокая страница дорогая, а параллельная вставка сдвигает результаты. Cursor применим к стабильному составному order, эффективнее при индексном seek, но требует непрозрачного курсора, согласованного с сортировкой и фильтрами. Изменение сортируемой цены или title может сдвинуть запись и при cursor. Для карточек разумен bounded limit; без измерений не нужен Redis cache, полнотекстовый движок или дополнительный сервис. [Индексы](../migrations/20261221201320_sloy_indexes.sql#L10) · [DDL](../migrations/20261221201317_sloy_catalog.sql#L2)

## 13. Cross-module Contracts

- **Catalog → Images.** UseCase-команды для Upload вне SQL TX и проверки/блокировки во время attach. Публичный Catalog возвращает ссылки или ID, которыми пользуется существующий Images GET. Пакетные read projections возможны по согласованному контракту; перенос Images SQL в Catalog repository для изменения чужого lifecycle не нужен. [Images API](users-images-api.md#images)
- **Basket → Catalog.** Нужны ID, активность, актуальная цена за unit, title и по необходимости display metadata. Количество и выбранные позиции принадлежат Basket. Цена или активность могут меняться между добавлением и checkout, поэтому проверка при добавлении не заменяет повторную проверку.
- **Orders → Catalog.** На checkout получает согласованный набор продаваемых позиций и значений, решает политику изменения цены и фиксирует снимок внутри создания заказа. Текущий DDL хранит ID, title, unit price, unit, quantity и итоги заказа. Описание, вес, КБЖУ, фото, категория и комплектация в snapshot не хранятся. Если них требует история продажи, нужно отдельное решение. При необходимости строгой сериализации с admin update согласовать проверку/блокировку товара под тем же TxManager. [Order items](../migrations/20261221201318_sloy_orders.sql#L110) · [Orders](../migrations/20261221201318_sloy_orders.sql#L2)

## 14. Proposed Architecture

- **domain:** Product, Category, опциональное Nutrition и отношения галереи; предметные типы unit и ошибки. Валидация значений отделена от проверки наличия ссылок и дерева.
- **repository:** явные SQL и сканирование схемы Catalog, batch listing, операции агрегатов и блокировки. Использовать shared pool, `Executor` для участия в TX, `AcquireExecutor` там, где требуется явное владение соединением. Межмодульная координация принадлежит usecase. [Postgres](../pkg/postgres/tx.go#L49)
- **usecase:** сценарии admin/public, границы транзакций, координация с Images, проверки доступности. Узкие порты рядом с потребителем после появления реальных вызовов. Без отдельных универсальных CRUD-сервисов.
- **transport/http:** Principal, ввод и DTO, общий JSON decoder и error mapping, регистрация в существующем wiring. После утверждения HTTP-контрактов использовать существующую генерацию OpenAPI и тест route parity. [Wiring](../internal/app/wiring.go#L34) · [JSON](../internal/transport/httprequest/request.go#L11) · [OpenAPI](../internal/docs/docs.go) · [Fixture](../internal/app/e2e_fixture_test.go)

## 15. Testing Strategy

| Уровень | Критические сценарии и ожидаемый invariant |
| --- | --- |
| Domain unit | Blank title, закрытый набор unit, границы цены/веса/nutrition, nullable поля; неверные данные не проходят нормализацию. |
| Usecase | Создание по согласованным defaults, обновление без частичного эффекта, корректное переключение видимости; сбой связи откатывает товарный TX. |
| PostgreSQL | FK/PK/CHECK, nullable mapping, pricing и snapshot, одинаковые sort positions, детерминированный обход страниц, rollback. Изменение цены не меняет Order snapshot. |
| Конкуренция категорий | Встречные и многоуровневые перемещения: зафиксированное дерево остаётся ацикличным, операция конфликтует или повторяется по правилам выбранного протокола. |
| Конкуренция товаров | Reorder/reorder и replace/detach: запись атомарна, порядок целостен, FK и pair uniqueness соблюдены; stale update согласно согласованной политике. |
| Images PostgreSQL + S3 | Attach/delete/cleanup, повторное использование, referenced image не удалён, deleted не получает ссылку, rollback attach сохраняет пригодный к повтору ID, неопределённый Put остаётся fail-safe. |
| HTTP и E2E | Public видит только доступные позиции; customer не управляет; admin write требует Origin/CSRF и валидной сессии; порядок и nullable соответствуют DTO. Реальный router, PostgreSQL, Redis, S3 через существующие fixtures. |
| Миграции при необходимости | Fresh up, upgrade с историческими данными и rollback по применимости. Новые checks/indexes проверять на существующих данных. [Migration tests](../migrations/tests/migrations_test.go#L22) |

## 16. Findings

- **Подтверждённый пробел целостности:** DDL отвергает self-parent, но допускает длинные циклы. Комментарий явно делегирует проверку приложению, которое пока отсутствует. Нужна атомарная конкурентная проверка до публичного дерева. [Категории](../migrations/20261221201317_sloy_catalog.sql#L23)
- **Подтверждённый интеграционный блокер:** FK не проверяет статус/видимость Images и не защищает объект S3 от удаления. Согласовать протокол до attach/удаления ready. [FK](../migrations/20261221201317_sloy_catalog.sql#L88) · [UI-SA-03](users-images-security-audit.md#ui-sa-03--согласованность-привязок-после-коммита-проверки)
- **Ограничения текущей модели:** нет деактивации категорий, явного порядка категорий, обязательной галереи, inventory и продуктовых версий. Нулевая цена, пустые категории, равные позиции фото и частичное КБЖУ допустимы. Они требуют политики только при соответствующем MVP-требовании.
- **Расхождения макетов с DDL:** числовые placeholder ID против UUID, звёздочка Описание против nullable, один заголовок «Категория» при M:N. Это сигналы для контракта UI, не основание для миграции. [Форма](../../frontend/src/pages/admin/product-form-page.tsx#L25) · [Список](../../frontend/src/pages/admin/products-page.tsx#L20)
- **Необязательные улучшения:** partial listing index, name search index, sort index галереи, optimistic version. Сначала выбрать фактический запрос и измерить план либо подтвердить пользовательский конфликт редактирования.

## 17. Open Questions

Рекомендации предварительные. Варианты ниже требуют согласования; принятые решения о piece/set, КБЖУ на 100 г и отдельных Checkout/Orders сохраняются.

| Решение | Варианты и компромисс | Рекомендация и влияние |
| --- | --- | --- |
| Цена, валюта, ноль | Цена в копейках поддерживает дробный рубль; рубли проще для целых цен, но ограничивают точность. Ноль удобен для бесплатной позиции, может быть ошибкой при публикации. | Явно утвердить RUB minor units и правило нуля. БД BIGINT подходит; API должен описать масштаб и безопасный диапазон сериализации; Orders использует ту же единицу. |
| Активность категории и дети | Исключить операцию из MVP; ввести флаг и скрывать ветку; каскадно обновлять детей. Скрытие через ancestry обратимо, но усложняет выдачу и принадлежность к нескольким веткам. | Если деактивация входит в MVP, согласовать флаг и вычисляемую видимость без каскадной потери состояния. Уточнить продукт с активной альтернативной категорией и товар только из скрытой ветки. Потребуются DDL и правила public/admin API; иначе оставить фильтр по товарам. |
| Глубина, пустые категории и порядок | Неограниченная глубина проще модели, bounded depth предсказуемее в UI; пустые можно показывать или скрывать при чтении; ручной порядок требует данных. | Разрешить пустые admin-категории и начать со стабильного title/id. Утвердить публичный вид пустых категорий и лимит глубины, если он действительно нужен. Ручная сортировка потребует DDL/API; ограничения глубины можно обеспечить usecase. |
| Публикация и галерея | Достаточно данных обязательных в БД; либо требовать категорию, public ready фото и/или описание. Строгий вариант убирает неполные карточки, но усложняет загрузку и снятие последнего фото. | Оставить inactive для подготовки; согласовать требования при reactivation и редактировании активного товара. При достаточном usecase-контроле DDL не нужен; API должен вернуть ошибки публикации. |
| Доступ, reuse и orphan | Public на загрузке проще, но доступ определяется UUID независимо от активности товара; private до публикации требует отдельного перехода и защищённой выдачи. Reuse снижает дублирование, усложняет жизненный цикл. | Утвердить момент публичности и политика «один владелец / общий ресурс», кто удаляет и как админ видит неопубликованное. Нужны контракт Images и release budget; отдельное поле БД только при подтверждённом требовании. |
| КБЖУ и вес | Частичные факты приемлемы, обязательный полный набор улучшает согласованность. Верхние границы и проверки суммы затрагивают округление и исходные данные. | Сохранить nullable на первом этапе; подтвердить допустимые пределы, смысл веса набора и правила округления. При обязательном лимите согласовать validator и необходимость DB CHECK. |
| Категория фильтра и breadcrumbs | Только прямые связи или всё поддерево; выбор основной категории либо контекст перехода. Поддерево включает больше результатов, требует дедупликации. | Для дерева согласовать фильтр по потомкам, для хлебных крошек — контекст перехода или нейтральный путь. Нужен query/UI контракт; отдельный primary_category только если действительно нужен. |
| Поиск, sort и pagination | Prefix/substring, offset/cursor, default sort и Home reuse/ручная витрина. Cursor требует стабильной сортировки; подборка Home требует модели управления. | Для малого MVP начать с общего list и стабильной bounded pagination, уточнить требования к номерам страниц и поиску. Индексы и curated Home отложить до подтверждения. |
| Конфликт admin edits и checkout | Последнее изменение, optimistic conflict или блокировка во время checkout. Снимок по текущему DDL не охватывает характеристики и состав. | Утвердить поведение при смене цены, stale reorder и состав исторического snapshot. API conflict/version и миграция только по подтверждённой необходимости. |

## 18. Proposed Implementation Plan

1. Утвердить правила денег, дерева, публикации и публичности изображений; отдельно согласовать внешний upload и будущий Catalog/Chat lock contract.
2. После согласования заменить шаблон scoped domain/repository и проверить DDL на интеграционных сценариях. Внести только обоснованные миграции, если выбранные требования выходят за уже доступную схему.
3. Реализовать admin category/product UseCase с транзакционными границами и public reads с ограниченными, стабильными выборками. Добавить HTTP, роли и OpenAPI после утверждения DTO.
4. Подключить галерею через Images с проверками конкурентности на PostgreSQL и S3. Проверить потери ответа, orphan и отказ доступа.
5. Отдельно согласовать потребителей Basket/Orders, политику checkout и snapshot. Подтвердить требования frontend по рабочим данным, сохранив различие между wireframe и контрактом.
