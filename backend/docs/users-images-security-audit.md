# Users & Images Security Audit

## Executive Summary

Проверена ветка `feature/users-images` на `8d515e4` относительно локальной `main` на `97d6d32`. Подтверждённый обход доступа к чужим профилям или закрытым изображениям при ревью не обнаружен. Текущая поверхность состоит из Users GET/PATCH, публичного GET Images, внутренних вызовов Upload и ограниченной фоновой очистки.

Основные ограничения касаются эксплуатации. Публичный GET не имеет собственного бюджета нагрузки. Неопределённые Put безопасно исключаются из Cleanup, но могут оставлять объекты и строки без конечного срока. Изоляция S3 и настоящая физическая очистка зависят от политики bucket. Каталог и чат пока не обеспечивают согласованный протокол привязки. Аудит не меняет приложение, миграции или зависимости.

## Audit Scope

Сопоставлены `main...HEAD`, оба модуля, пути Auth/Accounts, конфигурация, HTTP middleware, PostgreSQL и MinIO adapters, DDL и FK, Compose/Dockerfile, CI, генератор OpenAPI и отчёты этапов 25.9 и 25.18. База сравнения локальная. CI на фактическом merge commit, production ingress, политики реального bucket, масштабные нагрузочные прогоны и реальные учётные записи вне этого аудита. Динамические проверки проводились на изолированных fixtures. Сценарии findings ниже описывают условия, которые следует проверять в контролируемой среде.

## Architecture Review

- По одному UseCase на модуль. Users принимает UUID из transport, валидирует доменную копию, передаёт patch в repository. Колонки профиля отображаются в отдельный HTTP DTO без полей Accounts. Auth и Accounts используют профиль через порты своих сценариев.
- Images разделяет домен, декодирование, S3, SQL, HTTP и планирование Cleanup. Consumer-side порты используются в transport, UseCase и worker. Объектные метаданные и результат обработки имеют по одному типу. Implied транзакция передаётся через общий executor. Upload запрещает внешнюю транзакцию, а Cleanup завершает проверочную транзакцию до S3 Delete.
- Нет циклических импортов. Общие PostgreSQL pool и MinIO client создаются один раз. Images SQL читает таблицы связей Catalog/Chat через FK-проверки, без вызовов чужих repositories. Стоимость такого решения — зависимость Images от их SQL-схемы и протокола записи. Импорты concrete `processing.Result`, `storage.Metadata` и `repository.CleanupCursor` связывают orchestration с типами адаптеров, хотя позволяют избежать дублирования моделей. Существенного выигрыша от выделения дополнительного слоя сейчас не видно.
- Декодирование распознаёт сигнатуру, затем валидирует структуру. APNG и WebP-анимация проверяются по контейнеру, WebP сверяет холст с кадром. Ограничения входа, пикселей и выхода применяются до крупных аллокаций или на записи. Серверный MIME берётся из кодировщика. Исходный payload, имя и метаданные не передаются в S3. Перекодирование уменьшает риск сохранения polyglot и метаданных, но сохраняет поверхность уязвимостей декодера. EXIF orientation удаляется без поворота пикселей, поэтому некоторые снимки отображаются повёрнутыми.

## Security Findings

| ID | Severity | Category | Статус | Merge blocker | Production release blocker |
| --- | --- | --- | --- | --- | --- |
| UI-SA-01 | High | Availability | Подтверждено чтением кода | Нет при изолированном rollout | Да для публичного ingress |
| UI-SA-02 | High | Distributed cleanup | Поведение подтверждено E2E | Нет для текущего ограниченного контракта | Да для автоматического жизненного цикла загрузок |
| UI-SA-03 | High | Referential integrity | Риск при будущем писателе или прямом SQL | Нет при текущем запрете UseCase | Да для удаления связанных ready |
| UI-SA-04 | Medium | S3 retention | Подтверждена зависимость от конфигурации | Нет | Да для versioned bucket без согласованной очистки |
| UI-SA-05 | High | S3 access boundary | Риск конфигурации | Нет | Да до проверки приватности и прав bucket |
| UI-SA-06 | Medium | Users lifecycle | Окно подтверждено чтением кода | Нет | Условно, если требуется жёсткая граница отзыва |
| UI-SA-07 | Medium | Upload resource management | Подтверждена граница текущего лимита | Нет | Да перед подключением внешних upload endpoint |
| UI-SA-08 | Medium | Rollout compatibility | Подтверждено по SQL и версии клиента | Нет | Да для смешанного rollout без плана миграции |
| UI-SA-09 | Low | PATCH parsing | Подтверждено по контракту Go JSON | Нет | Нет |
| UI-SA-10 | Medium | Health and observability | Подтверждено чтением кода | Нет | Условно, если единый readiness используется для маршрутизации Images |

### UI-SA-01 · Публичное чтение без бюджета нагрузки

У публичного маршрута нет rate limit или ограничителя активных потоков. Воспроизводимое условие — параллельное чтение легитимного публичного изображения. Запросы расходуют PostgreSQL lookup, S3 Stat/Get, сетевой трафик и время соединения. Отдельные таймауты, ограниченный размер объекта, потоковая передача и освобождение PostgreSQL-соединения после lookup ограничивают стоимость одного запроса. Общего бюджета они не задают. Перед внешним rollout нужен проверяемый ingress limit по запросам, конкурентным потокам и пропускной способности. Стоит проверить влияние на общие PostgreSQL/S3 и HTTP ресурсы при контролируемой нагрузке. [Роутер](../internal/app/router.go#L37) · [Handler](../internal/modules/images/transport/http/handler.go#L57) · [S3](../internal/modules/images/storage/s3.go#L48)

### UI-SA-02 · Неопределённые загрузки остаются вне очистки

Сценарий — Put завершается поздно после отмены или после успешного компенсационного Delete. В E2E поздний Put исполнен на реальном S3, а последовательность отказа смоделирована fixture. Строка остаётся `deleted` без подтверждения или остаётся `pending`, если переход не состоялся. Worker только считает stale pending и исключает строки без `upload_completed`. Поэтому для штатной реализации **не подтверждён** сценарий, где поздний Put происходит после записи `object_deleted_at` или purge той же неопределённой загрузки. Фактический ущерб — потенциально бессрочное хранение и рост количества записей. Lock или lease не отменяют уже отправленный Put при потере соединения, падении процесса или истечении времени. Нужен доказуемый протокол завершения либо изоляции поздней записи, политика reconciliation и проверка повторной уборки. Аналогично следует классифицировать исторические `deleted`. [Upload](../internal/modules/images/usecase/upload.go#L47) · [Выборка](../internal/modules/images/repository/cleanup.go#L26) · [Worker](../internal/modules/images/worker/cleanup.go#L57) · [Поздний Put](../internal/app/images_e2e_test.go#L107)

### UI-SA-03 · Согласованность привязок после коммита проверки

Транзакция Cleanup блокирует изображение, затем читает обе таблицы ссылок в свежем READ COMMITTED statement. После коммита S3 Delete выполняется без SQL lock. Если новый писатель обходит проверку статуса, FK допускает привязку к существующей строке `deleted`. Тогда последующие проверки могут сохранить метаданные, а объект уже исчезнет. Сценарий требует прямого SQL или будущего несогласованного писателя. Текущий Images UseCase блокирует удаление `ready`. FK RESTRICT защищают строку, но не S3. Обязательны общий row lock и проверка `ready` при вставке ссылки, а при логическом удалении — тот же lock и проверка обеих таблиц. До подключения этого контракта проверка E2E моделирует только согласованного клиента. [Проверка Cleanup](../internal/modules/images/repository/cleanup.go#L53) · [Граница S3](../internal/modules/images/usecase/cleanup.go#L11) · [Delete](../internal/modules/images/usecase/usecase.go#L61)

### UI-SA-04 · Versioned bucket меняет смысл подтверждения удаления

Адаптер отправляет RemoveObject без VersionID, затем worker считает успешный ответ физическим удалением. При включённом S3 versioning такой вызов может установить delete marker и оставить предыдущие версии. После retention метаданные будут очищены при сохранившихся байтах. Это подтверждается контрактом S3 и кодом, версионированный fixture в этом прогоне не проверялся. Для non-versioned bucket штатная идемпотентность корректна. Для production нужен явный контракт о настройке версий или проверяемая очистка всех предусмотренных версий с учётом retention и Object Lock. [S3 Delete](../internal/modules/images/storage/s3.go#L82) · [Подтверждение](../internal/modules/images/usecase/cleanup.go#L16) · [AWS S3 version deletion](https://docs.aws.amazon.com/AmazonS3/latest/userguide/DeletingObjectVersions.html)

### UI-SA-05 · Проверяется существование bucket, а приватность зависит от provisioning

Сценарий — production запускается с заранее созданным bucket, где политика разрешает внешнее чтение. BucketExists с credential приложения проходит. Любой объект, доступный по такой политике, минует API-проверки видимости. Код требует TLS, запрещает auto-create в production и сам не публикует ACL. Политику, versioning и минимальные права credential он не аттестует. Перед выпуском нужна проверка secret delivery, ограниченных credentials и фактического отказа anonymous access на тестовом объекте целевого bucket. [S3 config](../internal/config/storage.go#L25) · [Bucket initialization](../pkg/minio/bucket.go#L14) · [Compose development](../compose.yaml#L26)

### UI-SA-06 · Отзыв доступа не сериализован с изменением профиля

Запрос может пройти Access, проверку версии аккаунта и CSRF до soft delete, а выполнить UPDATE после изменения состояния аккаунта. В SQL UPDATE есть только UUID профиля, а soft delete намеренно сохраняет строку. Аналогичное окно существует для позднего чтения после авторизации. Новые запросы проверяют актуальную сессию и состояние, поэтому это не обход для неавторизованного клиента. После физического удаления профиля UPDATE не может восстановить его. Если требуется жёсткая граница отзыва для уже начатых операций, следует согласовать блокировку аккаунта или атомарную проверку состояния и версии в операции профиля. Направленный гонковый тест этой границы отсутствует. [Auth](../internal/modules/auth/usecase/authenticate.go#L72) · [Users PATCH](../internal/modules/users/transport/http/handler.go#L53) · [SQL](../internal/modules/users/repository/sql/update_profile.sql#L1)

### UI-SA-07 · Лимит процессора не охватывает загрузку и все буферы

После Process слот освобождается, но Upload продолжает держать выходной буфер до завершения S3 Put. Будущие конкурентные вызовы с медленным storage могут накапливать завершённые результаты независимо от двух активных слотов декодера. Контекст проверяется между чтениями, но произвольный блокирующий Reader и уже запущенный декодер принудительно не прерываются. Входные, пиксельные и выходные лимиты, ограниченная очередь и operation timeout защищают отдельные этапы. Внешнего HTTP upload сейчас нет. Перед введением upload нужен сквозной бюджет активных операций, буферов и времени чтения реального транспортного тела. [Process](../internal/modules/images/processing/processor.go#L48) · [Upload](../internal/modules/images/usecase/upload.go#L25)

### UI-SA-08 · Cleanup DDL требует согласованного rollout

При Upgrade старые бинарники, которые ещё вызывают прежний MarkDeleted, не передают `deleted_at` и получают CHECK violation. При запуске нового клиента до Up новые SELECT/RETURNING получают ошибку отсутствующего столбца. Одноразовая транзакция ALTER, backfill и CREATE INDEX может блокировать записи на большом `media.images`. На fixtures проверены Up/Down/Up и консервативный backfill, не смешанный rollout и не долгие блокировки на production объёме. Нужен порядок rollout и rollback с остановкой несовместимых писателей и оценкой времени миграции. Down теряет новые отметки, поэтому последующий Up может снова консервативно исключить старые deleted. [Миграция](../migrations/20261229180000_sloy_image_cleanup.sql#L1) · [Текущий SQL удаления](../internal/modules/images/repository/attachments.go)

### UI-SA-09 · неоднозначные имена ключей PATCH

Go JSON принимает варианты регистра известных полей и повторные ключи, применяя более позднюю запись. `DisallowUnknownFields` не устраняет эту неоднозначность. Валидатор также принимает замену непарного UTF-16 surrogate на U+FFFD в имени после декодирования строки, хотя проверяет байтовый UTF-8 до декодирования. Это влияет на интероперабельность строгих клиентов и прокси, без доступа к полям вне DTO. Сейчас body ограничен 4096 байтами, nullable-семантика сохранена, валидируется итоговое значение и все обновления атомарны. Зафиксировать ожидаемый контракт для повторных ключей и суррогатов. Если контракт строгий, отклонять их до применения Patch. [Decoder](../internal/transport/httprequest/request.go#L11) · [DTO](../internal/modules/users/transport/http/dto.go#L17) · [Go JSON security considerations](https://pkg.go.dev/encoding/json#hdr-Security_Considerations)

### UI-SA-10 · Readiness не отражает S3 и Redis

После успешного старта можно потерять S3 или Redis, а глобальный `/health/ready` всё ещё возвращает 200 при живом PostgreSQL. Это важно для ingress, который считает readiness признаком работоспособности Images и Auth. Startup проверяет bucket, API отказывает на ошибках зависимостей, Worker имеет таймауты и завершение по контексту. Определить эксплуатационный контракт readiness и отдельные dependency probes или SLI. Не добавлять дорогую сетевую проверку в горячий путь каждого запроса. [Wiring](../internal/app/app.go#L71) · [Readiness](../internal/app/router.go#L26)

## Consistency and Concurrency

| Граница | Фактическая реакция |
| --- | --- |
| Process ошибся | Строка и объект не создаются. |
| CreatePending не подтвердился | Put не начинается. Если INSERT успел сохраниться, pending остаётся для диагностики. |
| Put сообщил ошибку, в том числе после загрузки | Компенсация переводит только pending. При подтверждённом переходе пытается удалить объект, исходная ошибка сохраняется. Поздний Put остаётся возможным, но не подтверждается worker. |
| Put успешен, MarkReady не подтвердился | Проверка статуса в отдельном контексте. При ready или неизвестном состоянии S3 Delete не выполняется. При pending атомарный переход определяет, допустима ли компенсация. |
| Потерян ответ MarkReady после коммита | Клиент получает ошибку, ready и объект сохраняются. Новый Upload генерирует новый UUID, поэтому слепой повтор может создать дубликат. |
| Контекст отменён | Текущие операции получают cancellation. Компенсация использует отдельный таймаут 5 секунд. Ошибка компенсации добавляется к исходной. |
| Процесс упал между INSERT, Put и MarkReady | Возможна pending-строка с объектом или без него. Новый worker не удаляет неопределённый объект по одному cutoff. |
| Процесс упал между S3 Delete и подтверждением | Worker повторяет идемпотентный Delete, затем условно фиксирует отметку. При потере ответа на успешный UPDATE запись исчезает из списка кандидатов. |
| Два worker | Могут повторить S3 Delete на том же ключе. Только один условный UPDATE записывает timestamp. Purge повторяет условия непосредственно в DELETE. |
| Ready без объекта | Возможен при внешнем удалении или нарушении lifecycle. API возвращает 500 для missing object или несовпадения metadata. |
| Восстановление deleted или повтор ключа | MarkReady допускает только pending. Ключ формируется из UUIDv7, в БД есть UNIQUE. Worker рассчитывает на неизменяемость и отсутствие внешней перезаписи ключей. После purge SQL уже не хранит историю ключа. |

Общие частичные индексы соответствуют трём текущим фильтрам и упорядочиванию. Существующие индексы по `image_id` подходят для двух проверок ссылок. LIMIT ограничивает возвращаемые строки, но не гарантирует объём работы плана. Nullable cursor через OR может снижать эффективность seek с generic plan. Это предмет `EXPLAIN (ANALYZE, BUFFERS)` на репрезентативных данных, оснований для ещё одного индекса не найдено. Worker продвигает курсор после ошибки строки, поэтому одна проблемная запись не блокирует следующие в проходе. Абсолютная гарантия отсутствия starvation при постоянно растущем backlog и объёме выше пропускной способности не доказана. [SQL Cleanup](../internal/modules/images/repository/cleanup.go#L26) · [Индексы](../migrations/20261229180000_sloy_image_cleanup.sql#L17) · [Курсор worker](../internal/modules/images/worker/cleanup.go#L69)

## Code Quality Review

- PATCH параметризован, сохраняет отсутствующие поля через CASE, различает NULL и изменение, возвращает строку через RETURNING. В reviewed SQL пользовательские значения не включаются в текст запроса. UUID из Principal используется и для чтения, и для записи. Профиль ограничен пятью nullable полями с проверкой имён, телефона, Telegram, UTF-8 и управляющих символов. JSON-ошибки не возвращают PII. Регистрация использует транзакцию создания Accounts/Users, soft delete и restore сохраняют профиль, а анонимизация удаляет его под транзакцией Accounts.
- Binary handler доверяет UseCase в вопросе доступа и проверяет MIME и положительный размер на транспортной границе. Копирование ограничено Content-Length, premature EOF обрывает ответ через `http.ErrAbortHandler`, stream закрывается и cancellation передаётся в S3. Raw storage errors и ключи не пишутся в HTTP или error log этого handler. UUIDv7 содержит время и случайную составляющую. Сам UUID не заменяет модель доступа, а одинаковый 404 скрывает закрытые статусы по коду и телу. Проверка времени ответа как строгого side-channel не проводилась.
- S3 wrapper сохраняет `errors.Is/As` и безопасный текст ошибки. Поскольку исходная ошибка доступна через Unwrap, будущий логгер не должен печатать SDK payload напрямую. S3 timeout и HTTP write timeout ограничивают зависание сети и медленного клиента. Отдельного лимита количества сетевых goroutine нет. В рассмотренных путях stream и транзакции закрываются, безусловных retry loops не найдено. Readiness и shutdown используют общий composition root.
- `ListDeleted` с прежним `DeletedCursor` используется только тестами, а worker уже использует `ListObjectsToDelete` и `ListMetadataToPurge`. После проверки внешних потребителей можно убрать старый API. Классификация ошибки подключения PG повторяется в Accounts, Users и Images, но действует одинаково в основных путях. Возможная консолидация оправдана при следующем изменении адаптеров. Конкретные тестовые fixtures стали крупными, разделение по сценариям улучшит диагностику, без общей тестовой платформы. [Старый list API](../internal/modules/images/repository/postgres.go#L114)

## Test Review

Изолированные fixtures поднимают реальные PostgreSQL, Redis и S3, применяют goose, используют TLS, cookies и production router. Silo штатного Compose и MinIO проверены раздельно. Fault injection в Upload расположен вокруг настоящих adapters и проверяет итог обеих систем. HTTP cancellation задерживает тестовый reader после получения настоящего S3 stream. TCP refusal и закрытие PG pool проверяют реальные технические ошибки, а staged lost response и crash являются имитациями.

Race-тесты подтверждают наблюдаемые инварианты, а не все расписания. В частности, существующий тест привязки моделирует будущий протокол, который реальным Catalog/Chat ещё предстоит внедрить. Fuzz corpus покрывает malformed JPEG/PNG/WebP и лимиты, отдельный длительный fuzz и исчерпывающая проверка декодеров не входят в повторный аудит. Прошлое измерение памяти на одноцветном PNG не является оценкой предельной нагрузки. Нет production-тестов ingress, сетевых политик, versioned bucket, миграционных блокировок на больших таблицах или длительного накопления pending.

## Dependency Audit

Относительно main добавлен `golang.org/x/image v0.45.0` и повышен косвенный `x/sys` до `v0.47.0`. Docker и CI используют Go `1.26.12`, текущая локальная проверка выполнена на `go1.27.4-X:nodwarf5`. Runtime Docker работает непривилегированным UID. Compose публикует сервисы на loopback, использует Silo с закреплённым digest и dev endpoint без TLS. Это development-конфигурация. Отдельные production-проверки сетей, IAM и attestations образов не выполнялись.

Git-скан Gitleaks с редактированием вывода проверил диапазон `main..HEAD` и не нашёл утечек. Это ограниченная проверка ветки, не аттестация всего git history, runtime ENV или secret store. Production ENV проверяет TLS и запрет auto-create, локальный Compose оставляет локальные Redis и S3 dev-настройки.

По [предыдущему Auth/Accounts аудиту](auth-accounts-security-audit.md) остаются открыты эксплуатационные проверки ingress, ACL/TLS и storage isolation, production mail provider, retention истории и legacy oversized session indexes. Изменение Accounts вынесло классификацию сетевых ошибок в `pkg/postgres`. Защита Auth/Accounts, маршруты и regression tests пройдены. Производственные ограничения предыдущего аудита не закрываются реализацией Images.

## Verification Results

| Прогон | Passed | Failed | Skipped |
| --- | ---: | ---: | ---: |
| Стандартный race | 806 | 0 | 14 |
| Полный race, PostgreSQL / Redis / Silo | 946 | 0 | 0 |
| Полный race, PostgreSQL / Redis / MinIO | 946 | 0 | 0 |

Подсчёт по именованным событиям `go test -json` включает родительские тесты и подтесты. Стандартный прогон не включает сценарии за Docker flags. Полные прогоны включали `SLOY_MIGRATION_TEST=1 SLOY_REDIS_TEST=1 SLOY_E2E_TEST=1`, режим `-race -count=1`. MinIO использован через временный test overlay закреплённого образа `RELEASE.2025-09-07T16-13-09Z`.

- `git diff --check main...HEAD`, `git diff --check`, `make lint` (0 замечаний), `go vet ./...`, `go mod verify` прошли.
- `make test-e2e` и `make docker-check` прошли. Compose проверен на синтаксис и интерполяцию, без production deployment.
- `TestGeneratedSpecIsCurrent` и `TestImagesBinaryOpenAPI` прошли. Полный race включает сверку router/OpenAPI на 13 API-операциях.
- Оба полных прогона включают migration up/down/up, backfill исторического deleted и проверки FK/CHECK на временной PostgreSQL.
- `govulncheck ./...` через v1.8.0 завершился успешно. Достижимых известных уязвимостей не обнаружено. Сканер указал 8 находок в импортируемых пакетах и 37 в требуемых модулях вне обнаруженных путей вызова. Это результат анализа символов на локальном Go, не сканирование runtime образов или всех конфигураций.
- Gitleaks v8.24.2 с redaction проверил 14 коммитов диапазона `main..HEAD`, утечек не обнаружил.

## Merge Blockers

Для merge ограниченной реализации в `main` подтверждённых блокеров не обнаружено. Merge-кандидат должен пройти штатный CI. Вывод не распространяется на автоматический внешний rollout или смешанный deployment старого и нового бинарника. Перед таким rollout применяется UI-SA-08.

## Production Release Blockers

- Проверить внешнее ограничение нагрузки и отказ при исчерпании бюджета публичного GET. UI-SA-01.
- Согласовать закрытую S3-топологию, права приложений, versioning, Object Lock и семантику физического удаления. UI-SA-04, UI-SA-05.
- Закрыть восстановление неопределённых uploads, включая поздний Put, прежде чем заявлять автоматический полный cleanup. UI-SA-02.
- Внедрить и проверить протокол привязки в Catalog/Chat до удаления связанных готовых изображений. UI-SA-03.
- Ограничить сквозную конкуренцию и память до внешнего upload, отработать rollout миграции и закрыть применимые эксплуатационные блокеры Auth/Accounts. UI-SA-07, UI-SA-08.

## Deferred Improvements

Уточнить требование для in-flight Users после отзыва, строгий PATCH JSON, сигнал readiness и границы SLI. При появлении данных о размере таблиц измерить cleanup query plans, throughput worker и рост backlog. Проверить EXIF orientation как отдельно согласованный продуктовый контракт. Оценить возможность удаления неиспользуемого ListDeleted.

## Status after 25.19.1

Исходные findings выше сохраняют условия, обнаруженные при аудите. Текущий статус и доказательства приведены здесь.

| ID | Текущий статус | Изменения и доказательства |
| --- | --- | --- |
| UI-SA-01 | Open | Ingress-бюджет закреплён как условие rollout. Реальная конфигурация и нагрузочная проверка остаются открытыми. [Эксплуатация](users-images.md#эксплуатационные-условия) |
| UI-SA-02 | Partially Fixed | Fail-safe сохранён. Добавлены безопасный лог ошибки компенсации и read-only запрос количества и возраста. E2E сохраняет late Put и исключает purge. Надёжная автоматическая reconciliation остаётся открытой. [Upload](../internal/modules/images/usecase/upload.go) · [Диагностика](users-images.md#диагностика-и-reconciliation-неопределённых-загрузок) |
| UI-SA-03 | Open | Обязательный транзакционный контракт зафиксирован. Будущие Catalog и Chat ещё должны его реализовать и проверить. [Эксплуатация](users-images.md#эксплуатационные-условия) |
| UI-SA-04 | Open | Для production прописано требование согласовать versioning, Object Lock и фактическое физическое удаление. Политика целевого bucket и очистка версий не подтверждены. [Эксплуатация](users-images.md#эксплуатационные-условия) |
| UI-SA-05 | Open | Закреплены private bucket, TLS, минимальные права и проверка отказа anonymous access. Production provisioning ещё не аттестован. [Эксплуатация](users-images.md#эксплуатационные-условия) |
| UI-SA-06 | Fixed | PATCH сериализован по строке Accounts. Principal несёт уже проверенный `auth_version`. E2E приостанавливает записи после аутентификации и проверяет отказ после soft delete и после delete → restore. GET сохраняет границу аутентификации при входе. [Accounts guard](../internal/modules/accounts/usecase/profile_update.go) · [Users PATCH](../internal/modules/users/usecase/profile.go) · [E2E](../internal/app/auth_e2e_test.go) |
| UI-SA-07 | Fixed | Один слот процессора удерживается через обработку, S3 Put, фиксацию результата и компенсацию. Тест задерживает Put и Delete, проверяет отмену ожидающего вызова без чтения и освобождение слота при ошибке. Бюджеты будущего HTTP upload относятся к его rollout. [Processor](../internal/modules/images/processing/processor.go) · [Тест](../internal/modules/images/usecase/tests/upload_slots_test.go) |
| UI-SA-08 | Open | Задокументирован порядок migration/deployment и rollback без смешанных писателей. План для целевого окружения и время DDL ещё предстоит проверить. [Эксплуатация](users-images.md#эксплуатационные-условия) |
| UI-SA-09 | Deferred | Строгий локальный обход через JSON tokens может выявить дубликаты и регистр, но выявление непарных surrogate требует отдельной работы с исходными строками. Shared decoder не менялся. Фактическая семантика зафиксирована. [HTTP-контракт](users-images-api.md#users) |
| UI-SA-10 | Fixed | Readiness проверяет PostgreSQL, Redis и bucket под общим таймаутом. E2E проверяет 503, неизменный liveness и восстановление после возврата bucket. Redis и PostgreSQL также проверены на отказ. [Ready](../internal/shared/readiness.go) · [E2E](../internal/app/auth_e2e_test.go) |

Минимальное изменение контракта Auth — одно поле Principal из аккаунта, который уже прошёл сверку версии с Redis-сессией. Accounts остаётся владельцем чтения с блокировкой. Users открывает транзакцию существующим менеджером и обновляет профиль под блокировкой аккаунта. Регистрация и анонимизация удерживают порядок Accounts → Users. PATCH не обращается к Redis внутри транзакции. После начала чтения GET ответ может быть доставлен даже при последующем отзыве.

### Blockers after 25.19.1

- **Merge:** подтверждённых блокеров для контролируемого merge нет при зелёных проверках. Смешанный rollout остаётся отдельным условием UI-SA-08.
- **Catalog/Chat integration:** обязательны транзакционный протокол привязки и удаления, бизнес-права для private и сквозные лимиты будущего HTTP upload. UI-SA-03 и эксплуатационные условия UI-SA-01/UI-SA-07.
- **Production:** нужны ingress budget, аттестация S3, безопасный rollout миграции и применимые меры из Auth/Accounts audit. Автоматическую очистку неопределённых загрузок и удаление связанных ready нельзя заявлять готовыми до закрытия UI-SA-02 и UI-SA-03.

### Verification after 25.19.1

На Go 1.26.12 прошли `gofmt` / `make fmt-check`, `git diff --check`, `make lint` с 0 замечаний, `go vet ./...`, `go mod verify`, `make docs` и `make test-e2e` со штатным Silo. `govulncheck ./...` сообщил о 0 достижимых уязвимостях.

| Прогон | Passed | Failed | Skipped |
| --- | ---: | ---: | ---: |
| Стандартный race | 808 | 0 | 14 |
| Полный race, PostgreSQL, Redis и MinIO | 949 | 0 | 0 |

Полный прогон использовал те же интеграционные флаги и временный MinIO overlay, что и первоначальный аудит.

## Final Verdict

| Область | Вердикт | Обоснование |
| --- | --- | --- |
| Merge в main | Ready with limitations | Текущие контракты fail closed для private и ready delete. Нужны обычный CI и согласованный rollout DDL. |
| Интеграция Catalog и Chat | Not Ready | Внутренний Upload пригоден для разработки ограниченных сценариев. Полная интеграция требует авторизации private, протокола привязки и безопасного удаления. |
| Production | Not Ready | Открыты гарантии cleanup, границы storage и публичного ingress, а также применимые эксплуатационные вопросы Auth/Accounts. |


## Статус после 26.7

| Finding | Статус | Покрытие и остаточный риск |
| --- | --- | --- |
| UI-SA-02 | Partially Fixed | Fail-safe для uncertain Put сохранён. Поздняя запись по-прежнему требует отдельной reconciliation. |
| UI-SA-03 | Partially Fixed | Catalog writer и Images delete используют общий UUID-ordered row-lock протокол, а cleanup работает с committed deleted. PostgreSQL-сценарии покрывают оба исхода attach/delete, rollback, отмену и одновременную привязку. SQL fixtures для Chat доказывают обнаружение ссылок. Будущие Chat writers обязаны реализовать и проверить протокол. Прямой SQL вне протокола остаётся риском. |
| UI-SA-04 | Open | Версионирование и Object Lock production bucket требуют аттестации. |
| UI-SA-05 | Open | Приватность production bucket и фактические права доступа требуют аттестации. |
| UI-SA-07 | Fixed | Сквозной лимит существующего Upload сохраняется. До внешнего HTTP upload требуется проверить ingress budget под нагрузкой. |

[PostgreSQL-тесты](../internal/modules/catalog/usecase/tests/images_test.go) · [S3 E2E](../internal/app/images_pipeline_e2e_test.go) · [Контракт и порядок блокировок](catalog-architecture.md)

## Статус после 26.9

| Finding | Статус | Доказательства и оставшийся риск |
| --- | --- | --- |
| UI-SA-01 | Open | Проверены бинарный streaming GET и заголовки. Нужен production ingress budget для публичного чтения. |
| UI-SA-02 | Partially Fixed | Регрессия late Put и uncertain compensation сохраняет fail-safe. Автоматическая reconciliation остаётся открытой. |
| UI-SA-03 | Partially Fixed | Реальный Catalog HTTP attach/delete сохраняет ссылки и состояние агрегата. Детерминированные PostgreSQL schedules проверяют оба победителя, rollback и UUID lock order. Chat проверяется SQL fixtures. Production Chat writer и writers вне протокола остаются за границей гарантии. |
| UI-SA-04 | Open | Silo и MinIO lifecycle fixtures не аттестуют production versioning, Object Lock и очистку отдельных версий. |
| UI-SA-05 | Open | Тестовый приватный bucket и auth checks не подтверждают production provisioning и least privilege. |
| UI-SA-07 | Fixed | Проверены multipart admission, ограничения файла/тела, временный staging и Images processor limits. Production ingress и ёмкость временного хранилища требуют проверки под нагрузкой. |
| UI-SA-08 | Open | Fresh, upgrade и rollback/up прошли в тестовой PostgreSQL. Смешанный deployment, блокировки на production объёме и порядок production rollout отдельно не проверялись. |

[Отчёт Catalog 26.9](catalog-test-report.md) · [Auth/Accounts audit](auth-accounts-security-audit.md)

## Статус после 26.10.3

Граница UI-SA-03 остаётся **Partially Fixed**. Readiness predicate уточнён без изменения протокола блокировок и uncertain Put handling. Для CAT-SA-02 штатный cleanup и timer lifecycle проверены на уровне приложения, эксплуатационная quota и изоляция staging требуют подтверждения отдельно. Production findings сохраняют прежние статусы. [Ремедиация Catalog](catalog-remediation.md)
