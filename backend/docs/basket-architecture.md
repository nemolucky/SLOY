# Basket Architecture — этап 27.2

## 1. Executive Summary

Basket хранит количества в одном Redis Hash на аккаунт. Атомарные Lua-операции сравнивают ревизию всей корзины. Catalog предоставляет актуальные данные одним ограниченным запросом. После SQL commit Orders сможет удалить корзину только при совпадении с ревизией заказа.

Этап 27.4 заменил scaffold Basket доменом и Redis-декодером. На 27.5 добавлены Redis-адаптер и отдельный клиент мутаций. Orders пока содержит scaffold. Redis, Catalog, Auth middleware, сборка приложения и DDL Orders уже существуют. Этот документ фиксирует проектируемые контракты. Решения владельца из §2 и согласованный протокол очистки имеют приоритет перед вариантами этапа 27.1 и вычитанием количеств в локальном задании к ERD. [Анализ](basket-analysis.md) · [Локальная ERD и требования](../dev-docs/SLOY-Codex-migrations.md#L313) · [Catalog verification](catalog-final-verification.md)

## 2. Approved Business Rules

| Область | Правило |
|---|---|
| Доступ и хранение | Только авторизованный аккаунт. Один Redis Hash на account ID. До 50 разных товаров. |
| Количество | Целые значения 1–99, единицы продажи `piece` и `set`. Badge равен сумме количеств, до 4 950. |
| Операции | Add увеличивает quantity, Set устанавливает абсолютное значение существующей позиции, Remove удаляет позицию, Clear очищает корзину. |
| Версия | UUID и обязательный CAS. Пустая корзина не хранится, её ревизия `null`. |
| TTL | 30 суток, продление только при фактическом изменении сохраняемой корзины. GET, no-op, conflict и отклонённая мутация срок не меняют. |
| Catalog | Цена и доступность актуальны на момент чтения Catalog. Недоступные позиции сохраняются и блокируют Checkout. |
| Checkout | Оформляется вся корзина. Новая цена требует переподтверждения. После commit выполняется compare-and-delete по ревизии заказа. |
| Отказ | Недоступность Redis даёт HTTP 503. |

## 3. Module Boundaries

`internal/modules/basket/domain` содержит модели и правила. `repository/redis.go` и `repository/scripts/` реализуют Redis-операции. `usecase/usecase.go` и `ports.go` определяют один UseCase и его узкие порты. `transport/http/` содержит один Handler и его потребительский интерфейс. Конструкторы возвращают конкретные типы и принимают зависимости явно. При реализации шаблонные Item/Create/List и неподключённый HTTP-код заменяются целевым модулем.

| Потребитель | Поставщик |
|---|---|
| Basket HTTP | Basket UseCase, Auth Principal и существующие middleware, общий HTTP error envelope. |
| Basket UseCase | Один Redis Repository и ограниченная проекция Catalog application layer через интерфейс Basket. |
| Redis Repository | Общий `Shared.Redis` для чтения и выделенный mutation client с `MaxRetries: -1` для записей в тот же Redis server и database. Приложение владеет lifecycle обоих клиентов. |
| Accounts anonymizer | Прикладная операция Basket для post-commit cleanup по account ID. |
| Будущий Orders | Прикладные операции захвата снимка и условной очистки Basket, отдельное чтение Catalog. |

Composition root связывает конкретные адаптеры и оставляет Catalog единственным владельцем SQL видимости. Используются текущий lifecycle и fixtures модульного монолита. [AGENTS](../AGENTS.md) · [Go style](go-style-guide.md) · [Composition root](../internal/app/wiring.go) · [Shared clients](../internal/shared/shared.go)

## 4. Domain Model

| Модель | Состав |
|---|---|
| BasketRevision | Непрозрачный ненулевой UUID, nullable на уровне снимка и представления пустой корзины. |
| BasketItem | ProductID UUID и Quantity, целый Go `int` с границами 1–99. |
| Basket | Revision и список BasketItem. Пустое состояние — nil revision и пустой список. |
| BasketSnapshot | AccountID UUID, ненулевая Revision и копия списка BasketItem. Снимок отделён от дальнейших изменений Redis. |
| Прикладное представление | ProductID, quantity, availability, nullable title/unit/unit price/main image ID/line total. Суммы — `int64` в копейках. Дополнительно subtotal, badge и can_checkout. |

UUID внутри Go — `uuid.UUID`. Нулевой UUID отклоняется. Срезы возвращаются по возрастанию канонического UUID, что соответствует порядку байтов UUID. Внешний пустой список представляется как `[]`. В Redis хранятся только revision, product IDs и quantities. Нет timestamps или item generations. Тип представления принадлежит прикладному слою Basket, полные сущности Catalog и HTTP DTO в него не переносятся.

## 5. Redis Data Model

Ключ `basket:<account_uuid>`, где UUID в lowercase canonical form из Auth Principal. Внутренние Accounts/Orders операции получают доверенный ненулевой account ID через прикладной контракт. Тип ключа — Hash. Единственное зарезервированное поле — `_revision`, его значение канонический lowercase UUID. Товарные поля — канонические UUID. Количество — ASCII decimal 1–99, без знака, пробелов и ведущих нулей.

```text
basket:747a0f48-7888-4ee8-9f18-afdd914cbbaa
_revision = 4e30b845-2b44-4e74-9e3a-bab7abcf1824
619933b6-404f-4ec8-85ca-9867375d93b3 = 2
```

Существующий Hash имеет 2–51 поле и положительный срок жизни, за исключением наблюдаемого `PTTL=0` на границе истечения. Email, контакты, auth tokens, цены, названия, единицы и данные изображений остаются вне ключа.

## 6. Revision and CAS

В непустом состоянии expected должна точно совпасть с текущим UUID. Для отсутствующего ключа expected обязана быть `null`. Отсутствие обязательной precondition во входе — отдельная ошибка валидации. Нулевой UUID не означает `null`.

Для каждой команды, способной оставить непустой изменённый Hash, приложение заранее генерирует candidate UUID. Повтор той же транспортной попытки использует исходную expected и ту же candidate. Совпадение candidate с expected отклоняется. Effective write публикует candidate вместе с изменением. Последнее удаление и Clear возвращают `null`. Следующее создание получает новый UUID. GET, no-op, конфликт, отказ и изменение Catalog версию не меняют.

UUID не задаёт порядок, время, цену, версию Catalog или идентификатор заказа. Для непустых версий новый UUID предотвращает обычное повторное совпадение после пересоздания. `null` одинаков для первоначально пустой корзины и последовательности «создали, затем удалили или дождались expiry». CAS пустого состояния не различает эту ABA-последовательность.

## 7. Atomic Operations

Один встроенный `scripts/basket.lua` обслуживает Get и CAS-операции. Get выполняется через `RunRO`, мутации через `Run` на клиенте без повторов. Результат включает outcome и значения Hash в пределах того же атомарного вызова. После записи отдельный Get не нужен. Внутренний `Delete` для анонимизации выполняет идемпотентный DEL, включая повреждённый ключ. У всех Lua-операций `KEYS[1]` — один вычисленный ключ, других ключей нет. `Get` имеет пустой `ARGV` и возвращает один согласованный stored snapshot. Проверки типа, TTL, размера и полей выполняются в том же вызове. Для существующего ключа HLEN проверяется перед HGETALL, чтобы не перечислять повреждённый Hash с лишними позициями.

Условное обозначение аргументов. `expected` — UUID или пустая строка как внутреннее представление null, `next` — candidate UUID, `ttl` — проверенное число `2592000000` миллисекунд. Порядок на Redis-границе одинаковый.

1. Проверить число ключей и аргументов, канонические форматы, UUID и допустимые числа. TTL и флаг доступности имеют точный формат.
2. Прочитать и проверить текущее состояние, включая type, HLEN, TTL и значения полей. Для checkout cleanup отсутствие ключа даёт AlreadyEmpty.
3. Сравнить expected с текущей ревизией. CAS предшествует проверке отсутствующей позиции и no-op.
4. Проверить ограничения конкретной операции. Выбрать исход и целиком вычислить изменения до первой записи.
5. Сохранить новое поле количества и ревизию, обновить TTL, либо выполнить DEL для пустого результата. При Remove непоследней позиции нужны HDEL, новая ревизия и TTL. Ответ содержит исход и resulting revision для обычной успешной мутации. Где для HTTP нужен снимок, его можно вернуть из того же вызова, без повторного чтения между write и ответом.

| Операция | ARGV по порядку | Дополнительные проверки и исходы после CAS |
|---|---|---|
| Add | expected, next, product UUID, delta, ttl | Перед Redis UseCase требует доступность товара в Catalog. Delta 1–99. Для нового товара проверить лимит 50, для существующего проверить `delta <= 99-current`. Затем записать сумму. Исходы Changed, ProductLimit, QuantityLimit. |
| SetQuantity | expected, next, product UUID, target, ttl | Target 1–99. Отсутствующая позиция — ItemNotFound. Равное количество — NoOp. Уменьшение недоступной позиции разрешено, увеличение требует доступности. UseCase читает количество на той же expected revision и проверяет Catalog только при увеличении. Lua подтверждает expected revision и пишет абсолютное количество. Исходы Redis Changed, NoOp и ItemNotFound. ProductUnavailable возвращает UseCase до записи. |
| Remove | expected, next, product UUID, ttl | Отсутствующая позиция при совпавшей ревизии — NoOp. Непоследняя удаляется с новой ревизией и TTL, последняя удаляет ключ. Исходы Changed, NoOp. |
| Clear | expected | Совпавшая непустая корзина удаляется. Отсутствующий ключ при expected null — NoOp. Исходы Changed, NoOp. |
| ClearIfRevision | ordered UUID | Ожидается ненулевой UUID, null недопустим. Совпадение удаляет ключ. Исходы Cleared, AlreadyEmpty, RevisionMismatch, InfrastructureError. Ошибка чтения или повреждённый Hash дают ошибку, пригодную для диагностики, без подтверждения cleanup. |

Общие исходы ordinary mutations — InvalidArguments, RevisionConflict, CorruptedBasket и техническая ошибка. Get возвращает Empty, Snapshot либо ошибку. Повтор Remove/Clear со старой непустой expected даёт conflict после первой успешной операции. При новой актуальной precondition отсутствующая позиция или пустая корзина дают NoOp. Ноль в SetQuantity — invalid quantity. Недоступный товар при Add отклоняется до отправки мутации даже при валидных Redis-аргументах.

Lua сериализует команды на Redis, но runtime error не откатывает уже выполненные записи. Входные проверки и лимиты закрывают предсказуемые отказы до записи. Проверку ACL для всех нужных команд и сбои на реальном Redis включить в интеграцию. Межпроцессная гарантия строится на Redis CAS, без locks и обхода keyspace.

## 8. TTL and Lifecycle

`30 × 24h = 2 592 000 s`. Первое чтение отсутствующего ключа возвращает пустое состояние без создания. Первый Add и каждое сохраняемое эффективное изменение устанавливают полный TTL вместе с ревизией. Последний Remove, Clear и успешный ClearIfRevision удаляют ключ. По истечении срока ключ считается отсутствующим. GET, no-op, отклонённые аргументы, бизнес-отказ и конфликт не продлевают его.

Некорректный тип, revision отсутствует или неканонична, нулевой UUID, неизвестное поле, невалидное quantity, больше 51 поля, Hash без товарных строк и существующий ключ с PTTL=-1 означают CorruptedBasket. PTTL=-2 при отсутствии возвращает пустой результат. Проверка PTTL=0 допускает пограничное состояние существующего ключа. Повреждённые данные остаются для операционной диагностики. Публичный ответ не имитирует пустую корзину. Инфраструктурный сбой после отправки команды требует отдельной трактовки, поскольку запись и продление уже могли произойти.

## 9. Retry and Failure Semantics

В проекте `go-redis/v9 v9.17.2`. `pkg/redis.New` включает `ContextTimeoutEnabled` и оставляет SDK defaults. MaxRetries нормализуется до 3 повторов после первой попытки. Dial timeout 5 s, read/write по 3 s, pool timeout 4 s. Base client может повторять EOF, unexpected EOF, pool timeout, некоторые сетевые timeout и Redis ошибки, например LOADING, READONLY и TRYAGAIN. `context.Canceled` и `context.DeadlineExceeded` сами по себе не повторяются. Отмена после отправки не отменяет уже выполняемый Lua. `Script.Run` вызывает EVALSHA, при NOSCRIPT выполняет EVAL с теми же аргументами. NOSCRIPT означает, что конкретный вызов не нашёл скрипт, но ответ сам по себе не доказывает историю предыдущих транспортных попыток. [Go module](../go.mod) · [Redis client](../pkg/redis/redis.go) · [Аудит Auth retries](auth-accounts-security-audit.md)

| Сценарий | Последствие и действие |
|---|---|
| Redis выполнил Add A → B, ответ потерян, корзина осталась B | Повтор с expected A не инкрементирует. Наблюдение B можно использовать для reconciliation с candidate той попытки. Сам Redis CAS возвращает conflict при несовпадении. |
| Последовала мутация B → C | Повтор с A безопасно конфликтует. Чтение C не доказывает, выполнилась ли исходная попытка. |
| Expiry и новый непустой Hash | Новая ревизия не совпадает с прежней ненулевой expected. Повтор с null также конфликтует, пока сохраняется непустая корзина. |
| Успешный Clear или последний Remove, ответ пропал | Повтор с прежним UUID конфликтует даже на пустом ключе. Пустота не подтверждает исполнителя и порядок прежних действий. |
| Add с expected=null, ответ потерян, корзина снова отсутствует | Повтор может заново создать корзину. Candidate UUID исчез вместе с ключом. Это ABA, в том числе для скрытого SDK replay. |

На 27.5 чтения используют общий `Shared.Redis`, мутации — `Shared.BasketMutations` к тому же серверу и базе. Выделенный клиент использует RESP2, `MaxRetries: -1`, одну попытку dial и пул до четырёх соединений. `Shared` создаёт его один раз, закрывает после shutdown и при ошибке инициализации S3. Конфигурация Auth прежняя. Repository ограничивает вызов переданным operation timeout. На 27.7 UseCase собран в composition root, на 27.8 подключён к одному HTTP Handler. EVALSHA → EVAL допускается только после NOSCRIPT. Fault injection на Redis 7 подтвердил отсутствие повторной отправки после потери ответа EVALSHA и EVAL, включая конкурентный Clear после Add с expected null. [Redis Retry Safety](basket-api.md#14-redis-retry-safety)

После неоднозначного результата вернуть категорию uncertain outcome, сохранить исходную причину для диагностики и предложить UI перечитать корзину. Следующее явно подтверждённое действие использует свежую ревизию и новый candidate. Автоматический повтор Add пользователем или HTTP-клиентом с новой expected запрещён. Exactly-once не гарантируется.

## 10. Catalog Integration

Basket владеет портом `CatalogReader.LookupAvailable(ctx, ids)`. Адаптер `basketCatalog` в `internal/app` вызывает `Catalog.GetAvailableProducts(ctx, ids)`, сохраняет ошибку и преобразует `catalog/domain.AvailableProduct` в проекцию Basket. Вызов с пустым набором возвращает пустой результат без SQL. Нулевой UUID, дубли и набор больше 50 элементов отклоняются до обращения к PostgreSQL. Propagated infrastructure errors не считаются отсутствием отдельных товаров.

Непустой batch выполняет один параметризованный SQL statement и получает один PostgreSQL snapshot. Запрос использует `ANY($1::uuid[])`, тот же встроенный CTE `visible_products.sql`, дерево `category_tree.sql` и выражение `mainImage` из ProductCard. LATERAL probe применяет CTE к запрошенным кандидатам. В ответе только ID, title, price, unit и main image ID, упорядоченные по ID. S3 и кэш в lookup не участвуют.

Composition root создаёт Basket на существующих `Shared.Redis` и `Shared.BasketMutations`, с таймаутом Redis-операции 300 ms, и передаёт Catalog adapter. На 27.8 Router подключает пять Basket endpoints. Accounts cleanup и Orders остаются будущими потребителями. Add и увеличение Set могут сделать один batch до Redis и ещё один при обогащении непустого результата после Redis. Это разные снимки Catalog. [Адаптер](../internal/app/basket.go) · [Wiring](../internal/app/wiring.go) · [Catalog queries](../internal/modules/catalog/repository/queries.go) · [Visibility](../internal/modules/catalog/repository/sql/visible_products.sql)

## 11. Basket Enriched View

1. Получить согласованный Redis snapshot.
2. Если корзина пуста, вернуть empty view без Catalog lookup. Badge и subtotal равны 0, can_checkout=false.
3. Запросить один batch Catalog по IDs из снимка, сопоставить проекции.
4. Сохранить каждую строку, отсортировать по UUID, вычислить badge, суммы и can_checkout.

У недоступной строки сохраняются ID и quantity, `is_available=false`, title, unit, unit price, image ID и line total равны null. Доступная строка получает актуальные значения проекции. Basket не скрывает недоступную позицию и не использует клиентские или прежние цены. Отказ Catalog возвращает инфраструктурную ошибку. При наличии недоступной позиции subtotal равен null, а Checkout заблокирован.

## 12. Monetary Calculations

Цена Catalog положительна и не превосходит `9 007 199 254 740 991 = 2^53−1` копеек. Количества ограничены 1–99, badge не выше 4 950. Теоретический максимальный line total `891 712 726 219 358 109` помещается в int64, но превышает границу точного JavaScript integer. До 50 таких строк суммарно дают `44 585 636 310 967 905 450`, что выходит также за int64.

Перед умножением проверить `price <= MaxInt64 / quantity`. Перед сложением проверить `line <= MaxInt64 - subtotal`. Проверить предел `2^53−1` для каждой публикуемой суммы. Поскольку значения неотрицательны, можно применять меньшую границу непосредственно в проверках деления и вычитания. Денежные вычисления только целочисленные.

Предложение для согласования. Если есть unavailable, subtotal=null и can_checkout=false согласно проекту HTTP-контракта этапа 27.3. При непредставимой строке её line total и общий subtotal равны null. Если превышен только предел общего итога, строки сохраняют точные суммы, subtotal=null. View сохраняет возможность уменьшить количество или удалить позиции, маркирует причину amount overflow и блокирует Checkout. Мутация количеством может пройти, поскольку цена меняется независимо от Redis. Точные DTO и код причины — этап 27.3.

## 13. Concurrency Guarantees

| Гонка | Гарантия |
|---|---|
| Add/Add, Add/Set, Set/Set | Для двух эффективных операций с одной ревизией первая принятая меняет ревизию, вторая конфликтует. No-op не потребляет ревизию. |
| Разные позиции | CAS общий, поэтому конфликт возможен даже на разных товарах. Item-level revisions отсутствуют. |
| Remove/Set | После успешного Remove старая expected конфликтует. Set с актуальной expected не создаёт отсутствующую позицию. |
| Clear/Add | Операции исполняются в порядке Redis. После Clear старый ненулевой expected отвергается. Команда с null действует по правилам ABA. |
| Expiry/mutation | Если ключ уже истёк, ненулевая ожидаемая версия конфликтует. First Add с null создаёт новую версию. |
| Вкладки | При конфликте обновить состояние, показать актуальные количества и дать пользователю повторить своё действие. |
| GET/mutation | Получаем один целостный Redis snapshot. Во время Catalog enrichment уже может появиться новая версия. Snapshot сохраняет свою исходную ревизию. |
| Потеря ответа | Правила §9. Новая ревизия из перечитанного состояния не используется для автоматического повтора инкремента. |

### Basket UseCase · 27.6

`New(repo Repository, catalog CatalogReader) *UseCase` принимает порты Basket. Репозиторий отдаёт доменный снимок и исход операции, Catalog — ограниченную проекцию по UUID. Входной batch содержит уникальные идентификаторы проверенного снимка. Дубликаты, лишние ID, некорректные unit/price и отсутствие title или main image дают `ErrInvalidProjection`. Отсутствие проекции после успешного lookup означает unavailable. С этапа 27.7 порт подключён к Catalog UseCase через адаптер в composition root.

`View` отделён от `domain.Basket` и HTTP DTO. Умножение и сложение проверяют меньшую денежную границу `2^53−1` до операции, поэтому покрывают также int64 overflow. Blockers идут в порядке empty, unavailable, overflow. Вычисления суммы выполняются и для доступных строк в корзине с unavailable, чтобы одновременно выявить overflow, но subtotal такой корзины остаётся null.

Успешная мутация использует возвращённый repository snapshot. При ошибке обогащения после подтверждённой записи `CommittedError` содержит результирующую ревизию и сохраняет исходную ошибку через `Unwrap`. Подтверждённый no-op получает обычную ошибку чтения Catalog. `GetSnapshot` копирует slice позиций и ревизию без Catalog. `ClearIfRevision` и `DeleteAnonymizedAccountBasket` делегируют операции хранилищу в переданном context с его operation timeout. [Basket UseCase](../internal/modules/basket/usecase)

## 14. Cross-Storage Consistency

PostgreSQL Catalog и Redis Basket не имеют общей транзакции. Между проверкой доступности Add и записью Redis администратор может деактивировать товар. Такая позиция допустима для MVP, следующее чтение покажет unavailable, Checkout перепроверит Catalog. Аналогично Basket не фиксирует цену до SQL commit. Catalog query и блокировки завершаются до Redis I/O. Гарантия атомарности относится к Redis snapshot и мутациям своего Hash, SQL snapshot относится к одному Catalog statement.

## 15. Checkout Snapshot

Orders передаёт внутреннему контракту Basket account ID из Principal и подтверждённую ненулевую ревизию клиента. Basket одним чтением захватывает revision, IDs и quantities всей корзины. Пустая корзина не оформляется. Несовпадение на захвате — stale revision, UI обновляет условия до создания заказа. Мутация после успешного захвата не инвалидирует сохранённый снимок. Orders может завершить транзакцию по снимку, а cleanup проверит исходную ревизию.

## 16. Price Confirmation

Пользователю показываются актуальные условия всей корзины. Будущему Checkout нужны revision и подтверждённые наблюдавшиеся значения по строкам, как минимум ID и unit price, с quantity и unit для однозначного сравнения условий. Полнота набора проверяется по серверному снимку. Как представлять подтверждение в API, определяет этап Orders. Клиентские значения используются для сравнения, суммы заказа вычисляются из повторного авторитетного чтения Catalog и серверных quantities. Смена цены требует предъявить новые условия и получить подтверждение перед созданием заказа, недоступная позиция блокирует Checkout. Ревизия корзины цены не подтверждает. Точка окончательной проверки относительно commit и согласование единиц продажи относятся к Orders.

## 17. Conditional Cleanup

После подтверждённого SQL commit Orders вызывает `ClearIfRevision(accountID, orderedRevision)`. Исход Cleared означает, что совпавший ключ удалён. AlreadyEmpty означает, что ключа нет. RevisionMismatch сохраняет текущую корзину целиком, включая позиции, уже вошедшие в заказ. InfrastructureError сохраняет необходимость повторной попытки. Повтор не может удалить новую непустую корзину с другим UUID даже при expiry/recreate или потере исходного ответа. До commit cleanup не выполняется. Нет вычитания quantities или поколений позиций.

```mermaid
sequenceDiagram
    participant O as Orders
    participant P as PostgreSQL
    participant B as Basket
    O->>B: Захватить снимок ревизии A
    B-->>O: Снимок A
    O->>P: Записать заказ и cleanup_pending
    P-->>O: Commit
    O->>B: ClearIfRevision(A)
    alt Ревизия A
        B-->>O: Cleared
    else Корзина изменилась на B
        B-->>O: RevisionMismatch, B сохранена
    else Redis недоступен
        B-->>O: InfrastructureError
        Note over O,P: cleanup_pending остаётся true для повтора
    end
```

## 18. Orders Reconciliation

Фактическая миграция содержит `basket_revision UUID` для catalog, `UNIQUE(user_id, basket_revision)`, `cleanup_pending BOOLEAN NOT NULL DEFAULT FALSE`, `idempotency_key`, `request_hash` и уникальность ключа идемпотентности по user ID. `order_items` сохраняет title, unit price, quantity и unit на момент заказа. Снимки должны оставаться историческими по прикладному контракту Orders. DDL фиксирует состав и constraints, но не запрещает произвольный UPDATE через отдельный SQL-доступ. [Orders migration](../migrations/20261221201318_sloy_orders.sql)

1. Захватить Basket snapshot и проверить актуальность условий Catalog.
2. В одной SQL-транзакции записать заказ и order_items, выставить cleanup_pending=true. Уникальность revision и request idempotency решают разные задачи.
3. После commit выполнить условную очистку. При неопределённом commit сначала подтвердить существование заказа по устойчивому идентификатору.
4. После Cleared, AlreadyEmpty или RevisionMismatch установить cleanup_pending=false. При mismatch сообщить frontend, что изменённая корзина сохранена и может содержать уже оформленные строки.
5. При сбое очистки или записи её результата оставить флаг для повторной обработки. Потеря ответа может превратить Cleared в AlreadyEmpty или mismatch на повторе, оба исхода безопасны. Обработку флага и долговременное хранение пользовательского уведомления проектирует Orders.

## 19. Account Lifecycle

При soft delete новые запросы отклоняются Auth, basket key сохраняется до обычного expiry. Restore по умолчанию доступен в течение 168 часов, срок настраивается. Восстановленный аккаунт получает актуальную авторизацию с тем же UUID, корзина доступна, если TTL не истёк. [Auth/Accounts](auth-accounts.md) · [Auth audit](auth-accounts-security-audit.md) · [Accounts config](../internal/config/accounts.go)

При анонимизации после SQL commit Accounts вызывает узкую прикладную операцию Basket для cleanup по account ID. Это отдельная lifecycle-операция, отличная от Checkout cleanup. Accounts repository не получает доступ к ключам Redis. Текущий Anonymizer после commit отзывает Auth sessions через потребительский порт. Basket cleanup проектируется с независимой обработкой результата, чтобы сбой отзыва сессий не отменял попытку очистки. [Anonymizer](../internal/modules/accounts/usecase/anonymize.go)

Для MVP принят best effort, ограниченный timeout, диагностируемый сбой и TTL fallback с entry-time authorization. Этого достаточно для изоляции новых запросов в текущем Auth-контракте, но недостаточно для строгого срока физической очистки. Redis outage и crash после commit оставляют ключ до expiry. Уже допущенный запрос может выполнить late write после cleanup и начать новый 30-дневный TTL. Повторная регистрация освобождённого email получает новый account UUID и другой ключ.

Если требуется гарантированная очистка при сбоях, нужен durable retry после commit. Он сокращает последствия crash, но сам по себе не запрещает late write. Строгая защита потребует отдельного согласования механизма, который сериализует допуск Redis-мутации с актуальной версией аккаунта, включая сбой публикации и Restore. Redis fences, tombstones и новые таблицы в этом этапе не определяются.

## 20. HTTP Architecture

| Метод | Маршрут | Защита |
|---|---|---|
| GET | `/api/v1/basket` | Authenticate |
| POST | `/api/v1/basket/items` | Origin → Authenticate → CSRF |
| PATCH | `/api/v1/basket/items/{product_id}` | Origin → Authenticate → CSRF |
| DELETE | `/api/v1/basket/items/{product_id}` | Origin → Authenticate → CSRF |
| DELETE | `/api/v1/basket` | Origin → Authenticate → CSRF |

Account ID исключительно из Principal. Роли текущей схемы — customer и admin, оба проходят действующий аутентифицированный пользовательский контур. Ограничение customer-only не согласовано и не требуется для account isolation. Используются существующие Access Cookie, Origin allowlist и CSRF. Ответы с корзиной рекомендуется отдавать с `Cache-Control: no-store`. [Router](../internal/app/router.go) · [Auth/Accounts API](auth-accounts-api.md) · [Accounts roles](../migrations/20261221201314_sloy_accounts.sql)

Предложение на 27.3 — обязательный заголовок `X-Basket-Revision` на всех мутациях, одно значение UUID либо явный литерал `empty`, который передаёт expected null. Отсутствие, пустое значение, повтор и wildcard отклоняются. Это применимо к DELETE без тела. После конфликта клиент перечитывает GET. Wire DTO, заголовок, предел тела и статусы описаны в [Basket API](basket-api.md).

## 21. Error Model

| Категория | Действие |
|---|---|
| Некорректный UUID, expected или quantity | Ошибка входа. Invalid quantity относится к диапазону входного значения, quantity limit — к сумме действующего количества и Add. |
| Product limit, quantity limit, product unavailable, item not found | Ожидаемый бизнес-отказ без мутации. Item not found применяется к Set. |
| Revision conflict | Клиент получает различимый конфликт и перечитывает snapshot. |
| Amount overflow | Блокирует Checkout. Проектируемый GET сохраняет редактируемое представление с nullable суммами. |
| Corrupted basket | Внутренняя ошибка с безопасной операционной диагностикой. |
| Redis или Catalog unavailable | Инфраструктурная ошибка, Redis unavailable — 503. Ошибка Catalog отличается от отсутствующих ID. |
| Context cancellation / deadline | Сохранять причину. Если запись уже могла уйти, результат неопределён. |
| Uncertain mutation outcome | Дать клиенту различимый сигнал перечитать корзину без автоповтора записи. |

Использовать `httpresponse.Error` с JSON `code/message`, причины сохранять через `errors.Is/As`. Без Redis key, backend addresses, токенов или текста Lua errors в публичном ответе. Остальные HTTP mappings относятся к 27.3. [Формат ошибок](auth-accounts-api.md#ошибки)

## 22. Resource Budgets

| Метрика | Оценка |
|---|---|
| Raw Hash payload | До `50 × (36 + 2) + 9 + 36 = 1 945` байт полей и значений. Имя ключа — 43 байта. |
| HGETALL | На корректном максимальном Hash около 2 614 байт RESP2 bulk pairs с заголовком массива, без внешнего Lua envelope. Это оценка wire payload, не памяти Redis. |
| Lua | Один ключ, HLEN до HGETALL, до 51 проверяемого поля для валидных данных. Время линейно по ограниченному размеру. Повреждённые значения могут превышать ожидаемый размер отдельного поля, поэтому замеры и ACL важны отдельно. |
| Catalog | До 50 входных UUID и 50 результатов, один SQL statement. |
| HTTP | При title до 200 Unicode-рун оценка JSON около 60–80 KiB на 50 строк с экранированием и служебными полями. Это ориентир для типового компактного DTO. SQL видимость проверяет длину после trim, legacy title с внешними пробелами и окончательная JSON-схема требуют отдельной проверки границы ответа. Запросы мутации малы, согласованный локальный предел JSON body 1 KiB. |
| Time budget | Предложение для нагрузочных проверок — общий deadline Basket 2 s, Redis-операция до 300 ms на весь вызов с общим deadline и Catalog batch до 1 s. Учитывать Auth, пулы и отмену родительского запроса. Текущий readiness budget не определяет бизнес-timeout. |

Локальный замер на Redis 7.4.12 в одноразовом Docker-контейнере. Quantity=99 для замера payload. На каждой корзине по 100 последовательных Get и эффективных Set. Время — среднее серверное из Redis SLOWLOG, без сети и Go-декодирования.

| Позиций | MEMORY USAGE | Hash payload | Lua Get | Lua Set |
|---:|---:|---:|---:|---:|
| 1 | 184 B | 83 B | 94 µs | 148 µs |
| 10 | 600 B | 425 B | 155 µs | 212 µs |
| 50 | 2648 B | 1945 B | 354 µs | 470 µs |

Фактическая память зависит от Hash encoding, аллокатора, ключа и TTL overhead. Это не production load test. Параллельная нагрузка с Auth, eviction policy и HTTP payload остаются отдельными проверками. Production требует бюджет памяти на число активных аккаунтов и Auth, проверенную eviction policy с явным режимом отказа при исчерпании, persistence policy, сетевую изоляцию, ACL по namespace/командам и ingress rate limits. Эти требования не меняют текущий Compose или CI. [Развёртывание](../README.md) · [Auth infrastructure audit](auth-accounts-security-audit.md)

## 23. Security

Проверять авторизацию через существующий Auth middleware, брать ID только из ненулевого Principal, валидировать UUID и quantity до Lua и на границе хранения. Ограничивать запросы, вход batch, аргументы скрипта и количество полей. Redis outage даёт отказ, включая случаи, когда запрос не проходит проверку серверной сессии. Мутации защищены Origin и CSRF. Authenticated роли сохраняют доступ только к собственной корзине.

Проверять stored state до записи, денежные границы до умножения и сложения, удалять скрытые метаданные из view. CAS ограничивает обычный replay, а ABA и transport uncertainty обрабатываются правилами §9. Account lifecycle не гарантирует атомарной блокировки уже допущенных Redis-мутаций. Логи содержат имя операции, класс ошибки и request ID. Исключить данные payload, Redis keys, cookies и контакты. [Auth audit](auth-accounts-security-audit.md) · [Auth middleware wiring](../internal/app/auth.go)

## 24. Testing Strategy

| Контур | Будущие проверки |
|---|---|
| Unit | Quantity 0/1/99/100, distinct 49/50/51, UUID/null, пустое состояние, unavailable metadata, badge, безопасные границы line/subtotal и JSON-safe integer. |
| Реальный Redis | Все атомарные операции, order of validation, CAS перед no-op, TTL и expiry, повреждения type/revision/quantity/TTL/размера, concurrent Add/Set, Remove/Set, Clear/Add, потери ответа и NOSCRIPT fallback, ABA с null, повтор условной очистки. |
| PostgreSQL + Redis | Один Catalog batch, свежие цены, деактивация, скрытый предок категории, отсутствующий товар, отсутствие hidden metadata, Catalog outage и гонка после Catalog availability check. |
| HTTP E2E | Access, Origin, CSRF, account isolation, полный lifecycle, CAS conflict, Redis outage и recovery, soft delete/Restore, отсутствие доступа к ключу нового аккаунта с прежним email. |
| Будущий Orders | Согласованный снимок, stale before snapshot, mutation after snapshot, цена и подтверждение, commit/rollback, повтор cleanup, expiry/recreate, потеря ответа и crash между commit и очисткой. |

Переиспользовать одноразовые Redis fixtures и существующий app composition root. Сценарии потери ответа и истечения ключа проверять управляемой доставкой и барьерами, без зависимости от случайного порядка горутин. [Redis fixtures](../internal/modules/auth/repository/redis/otp_test.go) · [HTTP E2E fixture](../internal/app/e2e_fixture_test.go)

## 25. Known Limitations

- Одна ревизия вызывает конфликты даже для разных товаров. Пустое состояние подвержено ABA.
- Redis и PostgreSQL согласованы только в рамках собственных снимков. Catalog prices и availability могут измениться без новой basket revision.
- После RevisionMismatch в корзине могут остаться заказанные позиции. Гарантия сохранения новых изменений важнее автоматического удаления.
- Неопределённая запись требует перечитывания. Сетевые тесты подтвердили отсутствие replay при потерянном ответе. При неопределённом результате всё равно требуется перечитать Basket. Exactly-once не гарантируется.
- Best-effort anonymization cleanup допускает остаток до TTL и late write. Redis durability и memory capacity зависят от production политики.

## 26. Implementation Plan

1. На 27.3 зафиксировать API, представление precondition, ошибки и UI recovery.
2. Реализовать домен, замену scaffold, Redis adapter и Lua, затем проверить CAS/TTL и проверить fault injection отсутствие replay у выделенного mutation client до подключения HTTP. Выполнено на 27.5.
3. Подключить batch projection Catalog, enrichment и денежные проверки. Покрыть bounded SQL, недоступность и ошибки PostgreSQL.
4. Подключить Auth middleware и HTTP через composition root. Добавить OpenAPI и E2E, проверить эксплуатационные бюджеты и account lifecycle cleanup.
5. На этапе Orders добавить повторную проверку условий, SQL snapshots, after-commit cleanup и reconciliation.

## 27. Remaining Decisions

- Проверить предложения HTTP-контракта 27.3 по expected revision, error codes и nullable subtotal. [Basket API](basket-api.md)
- При подключении UseCase выбрать итоговый request budget и timeout репозитория. Локальные замеры Redis не заменяют проверку production topology и нагрузки.
- Строгий срок очистки аккаунта сверх согласованного best-effort с TTL fallback потребует отдельного privacy-контракта.
- На этапе Orders согласовать форму подтверждения цены и единицы, точку повторной проверки, исполнителя reconciliation и устойчивость уведомления при RevisionMismatch.

### Result ownership · 27.10.1

Basket domain owns mutation snapshots, cleanup outcomes and storage outcome sentinels. The UseCase port no longer names the concrete Redis adapter. The adapter remains responsible for Lua serialization and mapping protocol errors while preserving the original cause. Catalog owns normalized product titles. Basket validates the agreed 200-rune and 800-byte projection limit. [Remediation](basket-audit-remediation.md)
