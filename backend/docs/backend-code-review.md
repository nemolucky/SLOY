# Deep Go Code Review · 25.19.2.1

Ветка `feature/users-images`, база `db8e4f8`. Ревью охватывает текущее дерево Go, включая сборку, конфигурацию, общий transport, библиотеки и тестовую инфраструктуру. Пять шаблонных модулей учтены при оценке структуры и подсчёте интерфейсов. Security findings остаются в отдельном [аудите](users-images-security-audit.md). Оценки отражают стоимость понимания и сопровождения. Результаты предыдущего прогона приведены в [отчёте рефакторинга](backend-refactoring-report.md). Для этого ревью тесты повторно не запускались.

## 25.19.2.2 · Auth Refactoring

**CR-01 — исправлен.** Раньше `New(accounts, limiter, challenges, mailer, generate, hash, config, verification)` возвращал частично собранный сервис. Теперь обязательные порты и функции заданы именованными полями `Dependencies`. В `Config` находятся настройки OTP и бизнес-политика периода восстановления. Конструктор отклоняет отсутствующий порт или некорректную обязательную настройку с `ErrVerificationUnavailable` и именем поля. Проверка относится к nil-интерфейсам и функциям. Конкретные указатели должны поступать из успешной сборки адаптеров. [Конструктор](../internal/modules/auth/usecase/usecase.go)

```go
func New(deps Dependencies, config Config) (*UseCase, error)

type UseCase struct {
    deps   Dependencies
    config Config
}
```

`newAuth` преобразует настройки приложения в `usecase.Config`, собирает Redis OTP и limiter, OTP hasher, JWT manager, сессии, mailer и PostgreSQL transaction manager поверх общих клиентов. Затем создаёт usecase, cookie manager, HTTP handler и middleware. Auth обращается к Accounts через отдельные порты для поиска по email, чтения и регистрации, soft delete и restore. Прежний `VerificationAccounts` называется `AccountStore`. Пересечение `EmailExists` сохранено, поскольку операция используется и перед выдачей OTP, и в транзакции регистрации. [Composition root](../internal/app/auth.go) · [Порты](../internal/modules/auth/usecase/ports.go)

`Verify` потребляет OTP, выбирает register/login/restore через `switch` и создаёт сессию после успешного сценария. `verifyLogin` проверяет привязку challenge и версию аккаунта. Runtime guards, проверявшие только корректность сборки, перенесены в конструктор. Проверки входа, ответов адаптеров, ошибок и состояния аккаунта остались в сценариях. Порядок Redis-операций, транзакция создания аккаунта и профиля, момент создания сессии и поведение revoke сохранены. [Verify](../internal/modules/auth/usecase/verify.go)

Изменения CR-01 охватывают конструктор, порты и сценарии в `auth/usecase`, composition root, сценарные и конструкторные тесты Auth, router fixture и Auth/Accounts integration fixture. Базовая fixture предоставляет полный набор зависимостей, а сценарии подставляют используемые порты. Тест отсутствующего `ProfileCreator` теперь проверяет отказ сборки до потребления OTP, создания аккаунта и записи сессии. [Тест конструктора](../internal/modules/auth/usecase/tests/constructor_test.go) · [Тестовая сборка](../internal/testutil/auth.go) · [Router tests](../internal/app/routes_test.go) · [Интеграция Auth/Accounts](../internal/modules/accounts/repository/tests/auth_verify_test.go)

**CR-13 — исправлен.** Из `OTPRepository` удалён `GetByID`. После изменения порт состоит из `Create`, `VerifyAndConsume` и `Delete`. Отдельное чтение сохранено у Redis-адаптера для интеграционных проверок. Lua, атомарность потребления, ключи, бюджеты и TTL сохранены. [Порт](../internal/modules/auth/usecase/ports.go) · [Redis OTP](../internal/modules/auth/repository/redis/otp.go)

**Проверки на Go 1.26.12.**

| Проверка | Результат |
| --- | --- |
| `gofmt`, `make fmt-check`, `git diff --check` | Прошли |
| `make lint`, `go vet ./...` | Прошли, 0 замечаний линтера |
| `go test -race -count=1 ./...` | 826 passed, 0 failed, 14 skipped по интеграционным флагам |
| Auth/Accounts и Redis integration под race | Прошли на временных PostgreSQL и Redis |
| Полный race с `SLOY_MIGRATION_TEST=1 SLOY_REDIS_TEST=1 SLOY_E2E_TEST=1` | Прошёл на PostgreSQL, Redis и Silo |
| `make test-e2e` | Прошёл |
| `make docs` и `cmp` | OpenAPI побайтово совпадает с версией до изменений |

Прогон включает выдачу и погашение OTP, откат регистрации при сбое Users, вход, refresh rotation и replay, logout, CSRF, удаление, восстановление, `auth_version` и отзыв сессий. SHA-256 OpenAPI: `d0ed515c443b2d63a22828e45152f14245ac6f849df1babf3c957f066e204498`.

Матрица оценок и фрагменты «до» ниже относятся к исходному ревью. После 25.19.2.5 открыт CR-12, отложенный до реализации шаблонных модулей.

## 25.19.2.3 · Images Refactoring

Baseline — `feature/users-images` на `b56a5ee`. Рабочее дерево было чистым, staged и unstaged diff пусты. SHA-256 исходного OpenAPI — `d0ed515c443b2d63a22828e45152f14245ac6f849df1babf3c957f066e204498`. Baseline race на Go 1.26.12 — 826 passed, 0 failed, 14 skipped.

### CR-02 — исправлен

Раньше `batch` переиспользовал переменные запроса, курсоры и счётчики в трёх фазах. Теперь каждая фаза владеет своим запросом и таймаутами. Две фазы обхода возвращают собственный курсор и счётчики `processed/changed`. `batch` агрегирует прежние поля лога.

```go
stale := w.sampleStalePending(ctx, start.Add(-w.settings.PendingTTL))
var objectCount, metadataCount cleanupCount
if ctx.Err() == nil {
    objects, objectCount = w.cleanupObjects(ctx, objects)
}
if ctx.Err() == nil {
    metadata, metadataCount = w.purgeMetadata(ctx, start.Add(-w.settings.DeletedRetention), metadata)
}
```

Порядок фаз, cutoff относительно начала batch, batch limits и таймаут на отдельную операцию сохранены. Курсор продвигается после ошибки элемента и сбрасывается на короткой странице, поэтому ошибка одной строки не блокирует остальную выборку. После отмены следующая фаза не начинает запрос. Stale pending остаётся выборкой для диагностики. Новый тест проверяет отмену между фазами и сохранение второго курсора. PostgreSQL и E2E проверяют keyset, одинаковые timestamps, retention, ссылки и конкурентную очистку. При постоянном росте backlog сохранена прежняя зависимость от пропускной способности worker. [Worker](../internal/modules/images/worker/cleanup.go) · [Тесты worker](../internal/modules/images/worker/cleanup_test.go) · [PostgreSQL](../internal/modules/images/repository/tests/postgres_test.go)

### CR-03 — исправлен

Раньше `compensate(..., false/true)` управлял перечитыванием состояния. Теперь место вызова явно различает `compensateFailedPut` и `reconcileFailedMarkReady`. В обоих случаях один detached context с таймаутом 5 секунд охватывает все действия. `deletePendingObject` использует переданный контекст.

```go
func (u *UseCase) compensateFailedPut(ctx context.Context, id uuid.UUID, key string, original error) error
func (u *UseCase) reconcileFailedMarkReady(ctx context.Context, id uuid.UUID, key string, original error) error
func (u *UseCase) deletePendingObject(cleanup context.Context, id uuid.UUID, key string, original error) error
```

После ошибки MarkReady сверка требует pending и совпадения ключа. В обоих путях S3 Delete возможен только после успешного условного перехода с `changed=true` и сверкой удалённой записи. Причины ошибок сохраняются через `errors.Join`. Worker и компенсация прошли отдельный race до изменения HTTP. Пайплайн E2E покрывает сбои Put и MarkReady, потерю ответа после коммита и конкурентный переход. Поздний Put остаётся возможен. Неопределённая загрузка по-прежнему не получает подтверждения очистки. [Upload](../internal/modules/images/usecase/upload.go) · [Unit](../internal/modules/images/usecase/tests/usecase_test.go) · [Pipeline E2E](../internal/app/images_pipeline_e2e_test.go)

### CR-07 — исправлен

Раньше `OpenPublic` возвращал доменную запись с ключом и nullable metadata отдельно от потока. Новый результат принадлежит usecase. Прежний helper чтения публичной записи стал приватным. HTTP получает только данные для бинарного ответа.

```go
type PublicImage struct {
    Body        io.ReadCloser
    ContentType string
    SizeBytes   int64
}

func (u *UseCase) OpenPublic(ctx context.Context, id uuid.UUID) (PublicImage, error)
```

Сверка размера и MIME в PostgreSQL и S3 выполняется в usecase. При ошибке он закрывает открытый поток. При успехе `Close` становится обязанностью вызывающего. Handler проверяет поток и метаданные до записи заголовков, ограничивает копирование заявленным размером и сохраняет `http.ErrAbortHandler` при обрыве или коротком теле. Проверены одинаковый 404, missing S3 object, metadata mismatch, отмена и ошибки после заголовков. E2E проверяет отсутствие object key в публичном ответе на реальном маршруте. После начала ответа клиент всё ещё может получить статус 200 с неполным телом. [UseCase](../internal/modules/images/usecase/usecase.go) · [Handler](../internal/modules/images/transport/http/handler.go) · [HTTP tests](../internal/modules/images/transport/http/tests/handler_test.go) · [E2E](../internal/app/images_e2e_test.go) · [Внутренний контракт](users-images.md#контракты-images-usecase)

### CR-11 — исправлен

Раньше production API имел `Process`, который возвращал результат после освобождения слота, хотя его вызывали только тесты, fuzz и benchmark. Теперь работа с буфером входит в один callback-контракт. Тесты и fuzz сохранили прежние сценарии через локальный helper. Отдельный тест подтверждает передачу ошибки callback и повторное получение слота.

```go
func New(limits config.ImagesConfig) (*Processor, error)
func (p *Processor) ProcessAndUse(ctx context.Context, input io.Reader, use func(Result) error) error
```

Слот по-прежнему охватывает весь Upload, включая компенсацию. Ограничения памяти, размеров, форматов и обработка прозрачности сохранены. Декодеры по-прежнему не гарантируют прерывание уже начатого декодирования по context cancellation. [Processor](../internal/modules/images/processing/processor.go) · [Unit и fuzz](../internal/modules/images/processing/processor_test.go) · [Конкурентный Upload](../internal/modules/images/usecase/tests/upload_slots_test.go)

### Метрики Images

Физические строки Go в `internal/modules/images`, включая комментарии и пустые строки. HTTP E2E в `internal/app` не входит в эти метрики. Число тестов показывает объявления `Test…`, без subtests, fuzz и benchmark.

| Метрика | До | После |
| --- | ---: | ---: |
| Production Go LOC | 1343 | 1379 |
| Test Go LOC | 1714 | 1768 |
| Именованные production interfaces | 6 | 6 |
| Тестовые функции | 24 | 26 |

### Результаты проверок

Все прогоны выполнены на Go 1.26.12. Счётчики включают верхнеуровневые тесты и subtests из вывода `go test -json`.

| Прогон | Passed | Failed | Skipped |
| --- | ---: | ---: | ---: |
| Baseline race | 826 | 0 | 14 |
| Отдельный race для CR-02/CR-03 до HTTP | 30 | 0 | 0 |
| `go test -race -count=1 ./...` | 828 | 0 | 14 |
| Images integration и выбранный app E2E под race | 101 | 0 | 0 |
| Полный integration race с PostgreSQL, Redis и S3 (Silo) | 972 | 0 | 0 |
| `make test-e2e` | 50 | 0 | 0 |

14 пропусков в стандартных прогонах требуют интеграционных флагов. Отдельный `FuzzProcess` прошёл, 7 исходных seed и 47 856 исполнений. Прошли `gofmt`, `make fmt-check`, `git diff --check`, `make lint` (0 замечаний), `go vet ./...`, `go mod verify`, `make docs` и `make docker-check`. `cmp` подтвердил побайтовое совпадение OpenAPI с baseline. `govulncheck ./...` сообщил 0 достижимых уязвимостей. Сканер также сообщил о недостижимых совпадениях в импортируемых пакетах и зависимостях.

### Отклонённые варианты

- Общий движок пагинации скрыл бы разные фазы, условия и timestamp каждого курсора. Два явных цикла проще сравнить с их SQL.
- Автоматическая очистка stale pending и расширение retention изменили бы поведение неопределённого Put. Reconciliation остаётся отдельной задачей.
- Прослойка стриминга и буферизация ответа не нужны при `io.Copy` с существующим лимитом, проверкой длины и abort.
- Второй semaphore и воркеры обработки не нужны. Существующий callback держит слот на всей операции Upload.

## 25.19.2.4 · PostgreSQL & Users Refactoring

Baseline — `feature/users-images` на `d5de2d5`. Рабочее дерево было чистым, staged и unstaged diff пусты. Предыдущий полный integration race дал 972 passed, 0 failed, 0 skipped. SHA-256 OpenAPI до изменений — `d0ed515c443b2d63a22828e45152f14245ac6f849df1babf3c957f066e204498`.

### CR-05 — исправлен

Раньше три репозитория сами определяли, когда брать соединение и кто его освобождает. Теперь `postgres.AcquireExecutor` использует pool affinity из `Executor`. При ошибке получения соединения он сохраняет причину через `%w`, а отмену возвращает напрямую. Acquired connection освобождает вызывающий. Release заимствованной транзакции ничего не делает. `Executor` остался у прямых Exec/Query и операций с обязательным TX. Accounts и Users по-прежнему преобразуют инфраструктурные ошибки в свои категории, Images добавляет контекст операции.

```go
func AcquireExecutor(ctx context.Context, pool *pgxpool.Pool) (DBTX, func(), error) {
	db, err := Executor(ctx, pool)
	if err != nil {
		return nil, nil, err
	}
	if db != pool {
		return db, func() {}, nil
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			err = fmt.Errorf("%w: %w", ErrPoolUnavailable, err)
		}
		return nil, nil, err
	}
	return conn, conn.Release, nil
}
```

Отдельный тест на реальном PostgreSQL с `MaxConns=1` проверяет release, отсутствие второго Acquire внутри TX, no-op release, pool mismatch, cancellation, deadline и причину ошибки закрытого pool. Существующие тесты покрывают nested TX, commit, rollback и запрет вложенного root TX. **Остаточный риск.** Вызывающий отвечает за release после завершения работы с результатом запроса. [Helper](../pkg/postgres/tx.go) · [Тест](../internal/modules/accounts/repository/tests/acquire_test.go) · [Users](../internal/modules/users/repository/postgres.go) · [Images](../internal/modules/images/repository/postgres.go)

### CR-04 — исправлен

Раньше `update` принимал позиционные ошибки и добавлял ID в отдельный слайс аргументов. Теперь `queryAccount` получает аргументы в порядке SQL placeholders, а `updateResult` читает именованную политику операции.

```go
func (r *Postgres) Restore(ctx context.Context, id uuid.UUID, now, cutoff time.Time, authVersion int64) (*domain.Account, error) {
	account, err := r.queryAccount(ctx, restoreAccountSQL, id, now, cutoff, authVersion)
	return r.updateResult(ctx, id, updatePolicy{
		operation: "restore", deleted: domain.ErrRestorePeriodExpired, blocked: domain.ErrAccountBlocked,
	}, account, err)
}
```

```go
func (r *Postgres) queryAccount(ctx context.Context, query string, args ...any) (*domain.Account, error) {
	db, release, err := postgres.AcquireExecutor(ctx, r.pool)
	if err != nil {
		return nil, err
	}
	defer release()
	return scanAccount(db.QueryRow(ctx, query, args...))
}
```

`queryAccount` возвращает соединение до fallback GET. В том же TX оба запроса заимствуют одну транзакцию. Классификация по-прежнему проверяет ошибку чтения, anonymized, deleted, blocked и state conflict в этом порядке. SQL predicates, RETURNING, cutoff, auth_version и границы коммита сохранены. Добавлен сценарий с одним соединением для fallback снаружи и внутри TX и проверки отката restore. **Остаточный риск.** При конкурентном переходе вне TX классификация отражает состояние, наблюдаемое fallback GET, как и до рефакторинга. [Репозиторий](../internal/modules/accounts/repository/postgres.go) · [Accounts integration](../internal/modules/accounts/repository/tests/postgres_test.go)

### CR-06 — исправлен полностью

Раньше PATCH проверял Content-Type перед `DecodeJSON`, а затем отбрасывал пустое изменение до вызова UseCase. Теперь `ReadJSON` проверяет media type один раз и строго декодирует одно JSON-значение из тела до 4096 байт. Ошибка типа даёт прежний 415, остальные ошибки декодирования дают прежний 400. `DecodeJSON` сохраняет булеву сигнатуру и тот же контракт для Auth и Accounts. Пустой PATCH доходит до UseCase, который отклоняет его до TX, а handler по-прежнему отвечает `400 invalid_request`.

```go
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	return ReadJSON(w, r, dst) == nil
}

func ReadJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if !IsJSON(r) {
		return ErrUnsupportedMediaType
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(dst) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		return errInvalidJSON
	}
	return nil
}
```

```go
func (h *Handler) PatchMe(w http.ResponseWriter, r *http.Request) {
	principal, ok := middleware.PrincipalFromContext(r.Context())
	if !ok {
		httpresponse.AuthError(w, http.StatusUnauthorized)
		return
	}
	var input patchProfileRequest
	switch err := httprequest.ReadJSON(w, r, &input); err {
	case httprequest.ErrUnsupportedMediaType:
		httpresponse.Error(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Expected application/json")
		return
	case nil:
	default:
		httpresponse.Error(w, http.StatusBadRequest, "invalid_request", "Invalid request")
		return
	}
	update := usecase.ProfileUpdate{
		FirstName: input.FirstName.FieldUpdate, LastName: input.LastName.FieldUpdate,
		MiddleName: input.MiddleName.FieldUpdate, Phone: input.Phone.FieldUpdate,
		Telegram: input.Telegram.FieldUpdate,
	}
	profile, err := h.usecase.UpdateProfile(r.Context(), principal.AccountID, principal.AuthVersion, update)
	writeProfile(w, profile, err)
}
```

DTO missing/null/value, Principal, CSRF, Origin, состояние аккаунта, auth_version, блокировка и частичный UPDATE сохранены. Тесты проверяют отсутствующий и неподдерживаемый Content-Type, пустой и null body, malformed JSON, незнакомые поля, несколько значений и ограничение тела. **Остаточный риск.** Допущения стандартного JSON decoder о повторных ключах и регистре остались прежними. [Decoder](../internal/transport/httprequest/request.go) · [Handler](../internal/modules/users/transport/http/handler.go) · [HTTP tests](../internal/modules/users/transport/http/tests/handler_test.go) · [UseCase](../internal/modules/users/usecase/profile.go)

### Метрики

Физические Go LOC, включая комментарии и пустые строки. Строки `*_test.go` считаются отдельно. Интерфейсы — именованные production declarations. Тестовые функции — объявления `Test…` без subtests. В строках репозиториев учтены вложенные тестовые пакеты.

| Область | Production LOC | Test LOC | Interfaces | Test functions |
| --- | ---: | ---: | ---: | ---: |
| pkg/postgres | 197 → 218 | 83 → 83 | 1 → 1 | 4 → 4 |
| Accounts repository | 208 → 197 | 1561 → 1707 | 0 → 0 | 2 → 3 |
| Users repository | 113 → 99 | 140 → 140 | 0 → 0 | 1 → 1 |
| Images repository | 257 → 250 | 419 → 419 | 0 → 0 | 1 → 1 |
| httprequest | 85 → 97 | 42 → 42 | 0 → 0 | 1 → 1 |
| Users HTTP | 150 → 147 | 125 → 132 | 1 → 1 | 1 → 1 |

### Результаты проверок

Go 1.26.12. Счётчики включают верхнеуровневые тесты и subtests из `go test -json`.

| Прогон | Passed | Failed | Skipped |
| --- | ---: | ---: | ---: |
| Baseline race из чистого снимка HEAD | 828 | 0 | 14 |
| Отдельный race AcquireExecutor до CR-04 | 4 | 0 | 0 |
| `go test -race -count=1 ./...` | 829 | 0 | 15 |
| PostgreSQL, миграции, Accounts lifecycle, Users и Images repository под race | 75 | 0 | 0 |
| Полный integration race с PostgreSQL, Redis и S3 (Silo) | 978 | 0 | 0 |
| `make test-e2e` | 50 | 0 | 0 |

15 пропусков стандартного прогона относятся к выключенным интеграционным флагам. Первые integration прогоны дали 73/2/0 и 976/2/0. Новый тест оставлял soft-deleted аккаунт в выборке следующего сценария. После проверки rollback тест теперь восстанавливает свою запись, оба повтора прошли.

Прошли `gofmt`, `make fmt-check`, `git diff --check`, `make lint` (0 замечаний), `go vet ./...`, `go mod verify`, `make docs` и `make docker-check`. `cmp` подтвердил побайтовое совпадение OpenAPI с baseline. `govulncheck ./...` сообщил 0 достижимых уязвимостей.

### Отклонённые варианты

- Сплошная замена `Executor` добавила бы ручное владение соединениями там, где pgx уже управляет им.
- Generic SQL runner или callback-политики скрыли бы порядок SQL и fallback. Локальный Accounts helper и именованные ошибки оставляют оба шага видимыми.
- Публичный JSON decoder без проверки media type позволил бы случайно принять другие типы. `ReadJSON` сохраняет обязательную проверку, меняя только способ передачи причины вызывающему.
- Изменение SQL переходов и общей политики JSON выходило бы за рамки рефакторинга.

## 25.19.2.5 · App, Config & Tests Refactoring

Baseline — `feature/users-images` на `58ee7b2`. Рабочее дерево и оба diff были пустыми. Отчёт предыдущего этапа фиксирует 978 passed, 0 failed, 0 skipped в полном integration race. Стандартный baseline race из чистого снимка HEAD дал 829 passed, 0 failed, 15 skipped. SHA-256 OpenAPI — `d0ed515c443b2d63a22828e45152f14245ac6f849df1babf3c957f066e204498`.

### CR-08 — исправлен

Раньше `Run` и `newE2EAPI` повторяли сборку Accounts, Users, Auth, Images и router. Теперь `assembleApplication` принимает проверенную конфигурацию, общие клиенты, почтовый provider и логгер. Она возвращает собранные сервисы, репозиторий Images для cleanup, анонимизатор и функцию создания router. Router связана с общими Auth, Accounts, Users и readiness. В точке создания маршрута передаётся источник Images, поэтому fault injection подставляет только его.

```go
app, err := assembleApplication(*cfg, deps, provider, log)
if err != nil {
    return err
}
stopImagesCleanup := startImagesCleanup(ctx, *cfg, app.images, app.imageRepo, log)
defer stopImagesCleanup()

anonymization := worker.NewAnonymization(app.anonymizer, log, cfg.Accounts.AnonymizationInterval, cfg.Accounts.AnonymizationBatchSize)
stopAnonymization := startAnonymization(ctx, cfg.Accounts.AnonymizationEnabled, anonymization.Run, log)
defer stopAnonymization()

server := newHTTPServer(cfg.Server, app.router(app.images))
return serveHTTP(ctx, server, cfg.Server.ShutdownTimeout, log)
```

После успешной сборки первым запускается Images Cleanup, затем Anonymization, затем HTTP. Ошибка сборки теперь возвращается до запуска любого worker. Deferred остановки ждут оба worker до закрытия Redis и PostgreSQL. `shared.New` сохраняет частичную очистку при ошибке S3. `serveHTTP` сохраняет bounded shutdown и принудительное закрытие при ошибке. Тесты проверяют отсутствующие зависимости, ошибку bind и вызов shutdown при отмене. Остановка Accounts worker и прерывание Images cleanup дополнительно проверяются существующими тестами. [Сборка](../internal/app/wiring.go) · [Run](../internal/app/app.go) · [Startup tests](../internal/app/wiring_test.go) · [Accounts worker](../internal/app/workers_test.go) · [Images worker](../internal/modules/images/worker/cleanup_test.go)

E2E fixture разделяет запуск PostgreSQL/Redis/S3, миграции и конфигурацию. `newE2EAPI` подставляет mail capture, вызывает production wiring и запускает HTTPS через `httptest.NewTLSServer`. В HTTP helpers тело, raw JSON, CSRF, Origin и cookies теперь именованы. CookieJar создаётся отдельно для каждого browser client. Нестандартный Content-Type и proxy headers по-прежнему можно отправить через явный HTTP-запрос. Все имена существующих тестов, subtests, флаги и фильтры сохранены. [E2E fixture](../internal/app/e2e_fixture_test.go) · [Auth/Accounts E2E](../internal/app/auth_e2e_test.go) · [Users E2E](../internal/app/users_e2e_test.go) · [Images E2E](../internal/app/images_e2e_test.go) · [Images fault injection](../internal/app/images_pipeline_e2e_test.go)

В E2E проверены fail/recover probes на реальных PostgreSQL, Redis и S3, включая HTTP readiness для S3 и PostgreSQL и независимость liveness. **Остаточный риск.** TLS fixture запускает свой HTTP server и управляет ресурсами теста. Она проверяет production wiring, а не целиком жизненный цикл `Run`. Тест shutdown проверяет отмену и вызов shutdown hook. Дренирование активного HTTP-запроса до таймаута отдельно не измерялось.

### CR-09 — исправлен локально

Раньше `meRepository` и `sessionStub` дополняли method set через nil embedded interface. Теперь каждый неожиданный вызов возвращает ошибку с именем тестового сценария и операции.

```go
func (sessionStub) Rotate(context.Context, usecase.SessionRotation) error {
    return errors.New("Verify session stub: unexpected Rotate")
}
```

Production interfaces сохранены. Images fault doubles по-прежнему делегируют остальные операции живому repository или storage. **Остаточный риск.** Изменение production-порта потребует явного обновления этих doubles. Другие fixtures остались вне области локального исправления. [Accounts double](../internal/modules/accounts/usecase/tests/me_test.go) · [Auth double](../internal/modules/auth/usecase/tests/verify_test.go)

### CR-10 — исправлен

Удалён `internal/app/accounts.go` вместе с `newAccountsHandler`. `accountshttp.NewHandler` вызывается напрямую в `assembleApplication`. Тесты HTTP-конфигурации парсят полный `Config` тем же `parseEnv`, что и production, и проверяют актуальную валидацию. `readServer` удалён. Старый тестовый `sendJSON` объединён с `send` через поле `raw`. **Остаточный риск.** HTTP config tests проверяют parser и validator раздельно, чтобы результат проверки HTTP-конфигурации не зависел от локального `.env`. [Server config](../internal/config/server.go) · [Config tests](../internal/config/config_test.go) · [HTTP fixture](../internal/app/e2e_fixture_test.go)

### Инструкции и сохранённые границы

В корне проекта и backend действующих `AGENTS.md` не было. Добавлен короткий [backend/AGENTS.md](../AGENTS.md) со ссылкой на Style Guide и правилами архитектуры, consumer interfaces, ресурсов, транзакций, интеграционных тестов, согласования API, commit и push.

Сохранены существующие SDK adapters, `shared.Shared`, отдельные workers, transaction managers и router middleware. Общий DI-контейнер усложнил бы владение ресурсами при одном composition root. Общий worker runner скрыл бы разные точки остановки. Fluent request builder сделал бы сценарии HTTP менее явными. Шаблонные модули оставлены до CR-12. Исторические оценки относятся к исходному ревью.

### Метрики

Физические Go LOC, включая комментарии и пустые строки. Тестовые строки считаются по `*_test.go`, тесты по объявлениям `Test…` без subtests. Именованные production interfaces посчитаны отдельно.

| Область | Production LOC | Test LOC | Interfaces | Test functions |
| --- | ---: | ---: | ---: | ---: |
| Backend | 8392 → 8432 | 12863 → 13031 | 37 → 37 | 160 → 162 |
| App | 360 → 408 | 2686 → 2800 | 0 → 0 | 10 → 12 |
| Config | 634 → 626 | 683 → 695 | 0 → 0 | 22 → 22 |
| Accounts usecase | 226 → 226 | 236 → 263 | 4 → 4 | 3 → 3 |
| Auth usecase | 1154 → 1154 | 1495 → 1510 | 11 → 11 | 13 → 13 |

### Проверки

Go 1.26.12. Счётчики включают верхнеуровневые тесты и subtests из `go test -json`.

| Прогон | Passed | Failed | Skipped |
| --- | ---: | ---: | ---: |
| Чистый baseline race | 829 | 0 | 15 |
| App и Config под race | 202 | 0 | 3 |
| Config под race после уточнения assertions | 153 | 0 | 0 |
| `go test -race -count=1 ./...` | 837 | 0 | 15 |
| Полный integration race с PostgreSQL, Redis и S3 (Silo) | 986 | 0 | 0 |
| `make test-e2e` | 50 | 0 | 0 |

Пропуски относятся к выключенным интеграционным флагам. Прошли `gofmt`, `make fmt-check`, `git diff --check`, `make lint` (0 замечаний), `go vet ./...`, `go mod verify`, `make docs` и `make docker-check`. `cmp` подтвердил побайтовое совпадение OpenAPI, в котором 13 операций `/api/v1/` и два health endpoints. `govulncheck ./...` сообщил 0 достижимых уязвимостей.

## Executive summary

Backend можно принимать от самостоятельного Middle Go Developer. Users читается почти целиком сверху вниз. Accounts ясно выражает жизненный цикл и момент фиксации транзакции. Images хорошо разделяет обработку, хранение и выдачу потока. Наибольшие затраты при передаче проекта возникнут в Auth, где настройки, обязательные зависимости и сценарии собраны в одном объекте, и в Images cleanup, где один цикл управляет тремя фазами с разными правилами продолжения.

Первыми стоит сделать явным контракт сборки Auth и разделить фазы cleanup. Следом стоит выровнять получение SQL executor и место HTTP-проверок. Полезные границы транзакций, потоков и инфраструктурных адаптеров следует сохранить.

## Оценки модулей

| Область | Читаемость | Простота | Единообразие | Сопровождаемость | Идиоматичный Go | Обоснование |
| --- | ---: | ---: | ---: | ---: | ---: | --- |
| Auth | 7 | 6 | 7 | 7 | 7 | Файлы по сценариям дают хорошую точку входа. Чтобы понять допустимую сборку, приходится читать конструктор, `Verification` и несколько проверок в usecase. Go/Lua требуют параллельной навигации. |
| Accounts | 8 | 7 | 8 | 8 | 8 | Операции жизненного цикла названы предметно. Анонимизация показывает lock, TX и post-commit отдельно. Параметризация ошибок в общем UPDATE усложняет чтение. |
| Users | 9 | 8 | 8 | 9 | 9 | Короткий путь от Principal до атомарного UPDATE. Тип tri-state понятен. Список полей повторяется по слоям, проверка пустого PATCH повторяется в HTTP и usecase. |
| Images | 7 | 7 | 7 | 8 | 8 | Границы обработки, потока и хранилища ясны. Для понимания cleanup нужны курсоры, статусы и SQL. Несколько внутренних API пока видны главным образом через тесты. |
| App / Shared | 7 | 7 | 7 | 7 | 8 | Порядок shutdown читается по defer. Сборка HTTP/worker и создание сервисов смешаны в `Run`; часть wiring повторяется в E2E. |
| Config | 8 | 8 | 8 | 8 | 8 | ENV рядом с полями, проверки сгруппированы по областям. Auth непросто читать из-за количества связанных настроек, а server имеет второй путь парсинга только для тестов. |
| Transport | 8 | 8 | 7 | 8 | 8 | Штатные `net/http`, chi и понятные helpers. Общий пакет одновременно содержит инфраструктуру и предметные DTO/ошибки Auth и Accounts. |
| pkg | 8 | 8 | 8 | 8 | 8 | Тонкие адаптеры, используемые сервисами, без общего SDK поверх библиотек. Для PostgreSQL acquisition есть повторяющийся клиентский код. |

## Сквозное сравнение

- **Структура и имена.** `domain/usecase/repository/transport/http` дают узнаваемые точки входа. Разделение Auth на `otp`, `token`, `mail` и Redis оправдано различиями зависимостей и тестов. Разделение Images на processing, storage и worker оправдано разным владением ресурсами. `ports.go` удобен при нескольких портах, а короткие интерфейсы Users и Images логично читаются рядом с handler. Нет причины переносить их ради одинаковых имён файлов. `internal/app/accounts.go` и пустые package markers шаблонных модулей дают слабую навигационную подсказку.
- **Конструкторы и UseCase.** Accounts, Users и Images читаются по именованным полям и короткой сборке. Auth имеет восемь позиционных аргументов плюс девять полей `Verification`. Трём модулям нужен один и тот же узкий контракт `WithTx`, но конкретная политика вложенности задаётся при сборке. Одно определение интерфейса на потребителя здесь допустимо.
- **SQL и Redis.** Accounts, Users и Images используют параметризованный SQL, явные колонки и сканирование через pgx. Users оставляет тривиальные INSERT/DELETE inline, многоколоночные запросы читаются в `sql/`. Accounts и Images выносят условные UPDATE, пагинацию и cleanup в embedded SQL. Это полезное разделение. При ревью изменений колонок нужно сверять SELECT/RETURNING с порядком Scan. Nullable указатели в Users и Images отображают NULL без промежуточного DTO. Auth работает через Redis и скрипты, поэтому единый repository API или перенос атомарных Lua-операций в Go не упрощают код. Рекомендуется держать рядом описание входов/выходов скрипта и его декодирование, особенно для OTP и session rotation.
- **Ошибки.** Модули используют sentinel errors и `%w`, но различаются местом классификации: Accounts — `accountResult`, Users — `scanProfile` и acquire, Images — репозиторий плюс HTTP mapping инфраструктуры. Различия предметных ошибок оправданы. Видимый общий участок — получение executor и классификация pool acquisition. Маппинг отсутствующего профиля, конфликта состояния аккаунта и отсутствующего объекта должен оставаться локальным. `errors.Join` для компенсации хранит исходную ошибку и сбой cleanup, оба нужны.
- **HTTP.** Auth и Accounts делят OTP/account wire DTO и cookie helpers. Users использует локальный DTO с `UnmarshalJSON` для tri-state. Images закономерно пишет бинарный ответ напрямую. `DecodeJSON` ограничивает тело и отклоняет неизвестные поля/второе значение. Users отдельно определяет 415 и потому повторяет проверку Content-Type. Middleware остаются местом аутентификации, Origin и CSRF. Маппинг lifecycle ошибок Users отражает результат повторной проверки в TX, его нельзя заменить предположением о middleware.
- **Логирование.** Composition передаёт `*slog.Logger` worker и Images HTTP, usecase Auth/Images используют default slog для сбоев компенсации. `Run` устанавливает один default, поэтому в production выход согласован, но по конструкторам usecase не видна зависимость от глобального logger. Выносить отдельный logging-интерфейс не нужно. При следующем изменении диагностики достаточно согласовать одну точку записи на операцию и поля, по которым её ищут.
- **Startup и библиотеки.** `shared.New` держит создание и частичную очистку клиентов вместе. PostgreSQL startup, S3 init и readiness имеют собственные границы по времени. `pkg/postgres` хранит выбор транзакции и pool affinity, `pkg/minio` — bucket initialization, `pkg/jwt` — управление JWT SDK, `pkg/httporigin` — общий разбор origin. Тонкие обёртки Redis/PG/MinIO оправданы как место настройки SDK. Graceful shutdown следует читать вместе со stop-функциями worker и закрытием клиентов.
- **Тесты.** Domain и transport дают локальные assertions, реальный PostgreSQL проверяет переходы и конкуренцию, Redis проверяет атомарные операции, E2E проверяет composition и cookies. Table-driven tests удачны для матрицы ошибок, MIME и nullable полей. Сценарии с временным порядком действий лучше оставлять последовательными. Самые трудные fixtures — общая E2E-сборка, один длинный Auth/Accounts suite и подмены с embedded интерфейсами. У тестов есть диагностический контекст в именованных subtests и `expectHTTP`; для регрессий TX и cleanup полезнее показывать ожидаемую фазу и фактический результат, чем убирать assertions.

## Findings

Порядок отражает стоимость сопровождения. Фрагменты «после» иллюстрируют форму изменения. Их реализация и проверка относятся к следующему этапу.

### CR-01 · P1 · исправлен в 25.19.2.2 · У Auth неочевидна обязательность зависимостей

[Auth usecase, 11–42](../internal/modules/auth/usecase/usecase.go#L11) · [Verify, 13–59](../internal/modules/auth/usecase/verify.go#L13) · [newAuth, 26–80](../internal/app/auth.go#L26)

**До**

```go
v := r.verification
if v.Accounts == nil || v.Tokens == nil || v.Sessions == nil || v.MaxAttempts <= 0 {
    return nil, ErrVerificationUnavailable
}
```

`Verification` используется также для Authenticate, Refresh, Logout и ConfirmDelete. Название обещает меньший scope, чем фактический. Частично собранный объект удобен тестам, но разные места проверяют разный набор зависимостей. При добавлении сценария разработчик вынужден выводить правила из всех вызываемых методов. В `newAuth` одновременно собираются cookies, hasher, limiter, Redis OTP, JWT, sessions, mailer, usecase и middleware.

**После** Передавать один именованный набор зависимостей Auth с разделами OTP и sessions/account lifecycle. В production проверить обязательные зависимости при сборке. Сценарные тесты перевести на небольшой локальный fixture с валидной базовой сборкой и точечными подменами. В существующем purpose switch выделить ветку login в `verifyLogin(ctx, challenge)`, как уже сделано для register и restore.

**Выигрыш** Контракт сборки виден на одном экране, а основной сценарий Verify остаётся `consume → route by purpose → create session`. **Риск** Средний. Сохранить порядок потребления OTP, правила ошибок, account/auth version, TX регистрации и момент создания сессии. Не делать конструктор сервис-локатором.

### CR-02 · P1 · исправлен в 25.19.2.3 · В cleanup переплетены фазы, статистика и продолжение обхода

[Cleanup.batch, 51–115](../internal/modules/images/worker/cleanup.go#L51)

**До**

```go
changed, err := w.images.CleanupObject(op, image.ID)
cancel()
processed++
if changed {
    removed++
}
if err != nil {
    w.failed(ctx, "cleanup object", image.ID)
}
objects = &repository.CleanupCursor{At: *image.DeletedAt, ID: image.ID}
```

В одном методе выборка stale pending, удаление объектов и purge. Два изменяемых курсора, четыре счётчика, два похожих цикла и повторное использование `op, cancel, candidates, err` усложняют трассировку. Курсор продвигается даже при сбое элемента, что важно для обхода и легко пропустить при редактировании. Ненулевость timestamp определяется SQL-предикатом в другом пакете.

**После**

```go
stale := w.sampleStalePending(ctx, start)
objects, objectStats := w.cleanupObjects(ctx, objects)
metadata, metadataStats := w.purgeMetadata(ctx, metadata, cutoff)
```

Фазы явно возвращают продолжение и счётчики. Оставить два конкретных цикла. Дать им короткие комментарии про продвижение после ошибки и сброс в конце обхода.

**Выигрыш** Фазу можно читать независимо, а `batch` показывает порядок операций. **Риск** Средний. Сохранить отмену между фазами, обработку короткой страницы, предел времени на операцию, метрики и запрет на подтверждение uncertain Put.

### CR-03 · P2 · исправлен в 25.19.2.3 · Компенсация Upload кодирует причину числом состояний вокруг bool

[Images Upload, 54–99](../internal/modules/images/usecase/upload.go#L54)

**До**

```go
return nil, u.compensate(ctx, id, key, fmt.Errorf("mark image ready: %w", err), true)
```

`true` означает дополнительную сверку БД после сбоя записи ready. Ветвление затрагивает pending/deleted, исходную ошибку, проверку ключа, detached timeout и S3. Значение приходится восстанавливать по обоим call sites.

**После** Различить `compensateFailedPut` и `reconcileFailedMarkReady` по именам. Второй выполняет сверку и вызывает общий путь `deletePendingObject` только после подтверждения pending. Альтернативный малый diff — именованный режим вместо bool.

**Выигрыш** На call site видна причина и нужная степень уверенности. **Риск** Средний. Оставить один bounded timeout на компенсацию, защиту от гонки с ready и `errors.Join` исходной и вторичной ошибок.

### CR-04 · P2 · исправлен в 25.19.2.4 · Смысл ошибок Accounts UPDATE частично закодирован позициями

[Accounts repository, 98–108 и 152–183](../internal/modules/accounts/repository/postgres.go#L98)

**До**

```go
return r.update(ctx, "restore", id, domain.ErrRestorePeriodExpired, domain.ErrAccountBlocked,
    restoreAccountSQL, now, cutoff, authVersion)
```

Есть строка операции, пара ошибок и variadic SQL-параметры. В Anonymize передаётся `nil` для blocked. Для проверки нового вызова нужно помнить, как helper интерпретирует каждый sentinel и в каком порядке смотрит состояние. `append([]any{id}, params...)` формирует ещё один список аргументов, хотя вызов уже мог передать SQL-порядок.

**После** Передавать SQL-параметры в полном порядке, начиная с ID. Объединять только исполнение UPDATE и чтение текущего состояния. Различия soft delete, restore и anonymize выразить по имени операции или именованной структурой политики, если текущий helper сохранится.

**Выигрыш** Меньше позиционных соглашений и легче проверить SQL рядом с вызовом. **Риск** Средний. Сохранить приоритет anonymized/deleted/blocked и release соединения до fallback GET. Классификация по fallback GET — наблюдаемое состояние после неуспешного UPDATE.

### CR-05 · P2 · исправлен в 25.19.2.4 · Получение executor повторяется в трёх репозиториях

[Users, 98–113](../internal/modules/users/repository/postgres.go#L98) · [Accounts, 70–86](../internal/modules/accounts/repository/postgres.go#L70) · [Images, 101–125](../internal/modules/images/repository/postgres.go#L101)

**До**

```go
if db != r.pool {
    return db, func() {}, nil
}
conn, err := r.pool.Acquire(ctx)
```

Accounts и Users почти дословно повторяют ветку транзакции, acquire и release. Images реализует ту же границу внутри query helper, но с другим sentinel. При изменении pool/error policy приходится искать три места и помнить, какие операции используют прямой Executor.

**После** Один infrastructure helper `postgres.AcquireExecutor(ctx, pool)` возвращает executor, release и ошибку с сохранённой причиной. Репозитории добавляют собственную классификацию только там, где вызывающий её использует. Транзакционный `Executor` и прямой `Exec` остаются доступны.

**Выигрыш** Единый контракт ownership и меньше повторения, без generic repository. **Риск** Средний. Адресно проверить context canceled/deadline, pool mismatch и 500/503. Не распространить ручной Acquire на всё дерево механически.

### CR-06 · P2 · исправлен в 25.19.2.4 · HTTP Users берёт на себя повторные проверки PATCH

[Users HTTP, 55–80](../internal/modules/users/transport/http/handler.go#L55) · [DecodeJSON, 11–17](../internal/transport/httprequest/request.go#L11) · [Users usecase, 36–39](../internal/modules/users/usecase/profile.go#L36)

**До**

```go
if !httprequest.IsJSON(r) { /* 415 */ }
if !httprequest.DecodeJSON(w, r, &input) { /* 400 */ }
if update.Empty() { /* 400 */ }
```

Decoder снова вызывает `IsJSON`, а usecase снова отклоняет пустое изменение. При изменении политики появляются параллельные ветки с одинаковым результатом. Локальный unmarshal tri-state решает другую задачу и оправдан.

**После** Оставить авторитетную проверку `Empty` в usecase. Для Content-Type определиться с одним владельцем только после проверки Auth/Accounts: например, разделить проверку media type и ограниченное декодирование на внутренние шаги, чтобы endpoint с отдельным 415 мог вызвать каждый один раз.

**Выигрыш** Видны три границы: формат запроса, преобразование DTO, валидация UseCase. **Риск** Низкий для удаления дублирующего Empty, средний для общего decoder. Сохранить 400/415, лимит, strict поля и EOF. Не менять семантику Auth/Accounts вместе с локальным упрощением.

### CR-07 · P2 · исправлен в 25.19.2.3 · Публичный поток Images отдаёт HTTP слишком широкое представление

[Images usecase, 25–59](../internal/modules/images/usecase/usecase.go#L25) · [Images HTTP, 19–79](../internal/modules/images/transport/http/handler.go#L19)

**До**

```go
OpenPublic(context.Context, uuid.UUID) (*domain.Image, io.ReadCloser, error)
```

Usecase проверяет запись и сверяет S3 metadata. Handler получает всю nullable модель и повторяет проверку MIME/размера перед записью headers. Назначение переменных и условия вокруг stream/metadata усложняют чтение основного happy path. Проверка потока до заголовков оправдана, повторное разыменование domain metadata — следствие формы результата.

**После** При следующем касании usecase рассмотреть валидированный `PublicImage` с `Body io.ReadCloser`, `ContentType string` и `SizeBytes int64`. Оставить один явный guard результата и выделить классификацию обрыва только если streaming handler расширится.

**Выигрыш** Контракт показывает доступные данные и ownership, ошибочный DTO с object key невозможно вернуть случайно. **Риск** Средний. Сохранить закрытие при ошибке, request context, bounded copy, short body и `http.ErrAbortHandler`. Опциональное улучшение при касании этой границы.

### CR-08 · P2 · исправлен в 25.19.2.5 · E2E-сборка повторяет production wiring, сценарии спрятаны в одном suite

[Production Run, 53–72](../internal/app/app.go#L53) · [newE2EAPI/TestAuthAccountsE2E, 308–381](../internal/app/auth_e2e_test.go#L308) · [E2E HTTP helpers, 143–215](../internal/app/auth_e2e_test.go#L143)

**До**

```go
accountService := accounts.New(accountsrepo.NewPostgres(pool))
profiles := users.New(usersrepo.NewPostgres(pool), accountService, postgres.NewTxManager(pool))
auth, err := newAuth(cfg.Auth, cfg.Accounts, deps, provider, accountService, profiles)
```

Production выполняет те же три шага с собственными переменными, плюс повторяются сборка handler и readiness closure. Сам fixture запускает контейнеры, миграции, инфраструктуру, тестовый mail sink, HTTP и JWT; за ним следует большой suite. Пара соседних строк может относиться к разным фазам, а позиционные `csrf, origin` в request helper легко перепутать.

**После** Разделить в fixture запуск зависимостей, сборку API и HTTP-сценарии. При следующем изменении startup вынести общий конкретный блок wiring сервисов, оставив тесту явную подстановку mail и Images. Разнести крупные группы сценариев по предметным helpers, сохранив subtest имена. Общая Docker-инфраструктура остаётся общей.

**Выигрыш** Проще локализовать ошибку в setup и меньше риск дрейфа между E2E и production. **Риск** Средний. Сохранить TLS/CookieJar, изоляцию состояния, имена фильтров CI и порядок остановки. Не запускать новый набор контейнеров на каждый subtest.

### CR-09 · P2 · исправлен в 25.19.2.5 · Embedded test ports скрывают неполную реализацию

[Accounts meRepository, 14–21](../internal/modules/accounts/usecase/tests/me_test.go#L14) · [Auth sessionStub, 86–104](../internal/modules/auth/usecase/tests/verify_test.go#L86) · [Images uploadFaultRepo, 331–355](../internal/app/images_pipeline_e2e_test.go#L331)

**До**

```go
type meRepository struct {
    usecase.Repository
    // локальные данные для GetByID
}
```

У nil-встроенного интерфейса новый неожиданный вызов может закончиться panic без названия сценарной операции. При этом обёртка с реальным делегатом, как в fault E2E, полезна: меняется ровно одна операция.

**После** Для изолированных doubles, где проблема повторяется, либо явно реализовать необходимые методы и завершать тест с именем неожиданного вызова, либо сузить подтверждённо слишком широкий consumer port. Делегирующие подмены с реальным backend оставить.

**Выигрыш** Тест показывает ожидаемые вызовы и диагностирует изменение потока. **Риск** Низкий для локального fixture. Узкие порты должны отвечать разным production consumers, не каждой unit-ветке.

### CR-10 · P3 · исправлен в 25.19.2.5 · Мелкие обёртки и тестовый путь конфигурации затрудняют навигацию

`app/accounts.go:5–7` в исходном ревью · [config/server.go, 19–25](../internal/config/server.go#L19) · [config tests, 40–55](../internal/config/config_test.go#L40)

**До**

```go
func newAccountsHandler(reader accountshttp.UseCase, auth *authHTTP) *accountshttp.Handler {
    return accountshttp.NewHandler(reader, auth.usecase, auth.cookies)
}
```

Файл содержит только передачу трёх параметров. Два call sites оправдывают устранение повторения в общей сборке, отдельный файл для этого не добавляет контекста. `readServer` вызывается только из тестов, которые отдельно имитируют production parse и validate.

**После** Перенести строку сборки Accounts handler в общий блок wiring из CR-08. Тесты server defaults должны пройти тот же parse/validate, что `Read`, либо вызвать актуальные `parseEnv` и `HTTPServerConfig.validate` напрямую. Убрать `readServer` после сохранения проверок.

**Выигрыш** Меньше переходов между файлами и меньше риск, что тестируется запасной путь. **Риск** Низкий. Не потерять проверки ENV defaults и invalid values.

### CR-11 · P3 · исправлен в 25.19.2.3 · Два входа в processor обещают разные сроки владения буфером

[Processor, 48–73](../internal/modules/images/processing/processor.go#L48)

**До**

```go
err := p.ProcessAndUse(ctx, input, func(processed Result) error {
    result = processed
    return nil
})
return result, err
```

`Process` возвращает буфер после освобождения слота, а production Upload использует `ProcessAndUse` до окончания работы с буфером. Первый вход используется тестами и fuzz. При добавлении нового caller два похожих API легко спутать.

**После** Перевести сценарные tests/fuzz на production-вход с коротким test-local helper для assertions и сузить публичный API процессора до `ProcessAndUse`, если новых потребителей не появится.

**Выигрыш** Один явный контракт владения. **Риск** Низкий при сохранении покрытых сценариев и проверки concurrency. Второй semaphore или goroutine для декодера здесь не нужны.

### CR-12 · P3 · Структура шаблонных модулей создаёт ложные точки входа

[Catalog repository marker](../internal/modules/catalog/repository/postgres.go#L1) · [Catalog usecase, 9–23](../internal/modules/catalog/usecase/usecase.go#L9) · [Router, 35–58](../internal/app/router.go#L35)

**До**

```go
// internal/modules/catalog/repository/postgres.go
package repository
```

У Catalog, Basket, Orders, Notifications и Chat сохранены одинаковые Item/Create/List заготовки, из которых сервер не собирает указанные модули. Сканирование пакетов показывает полноценный backend-слой там, где файл содержит только package declaration.

**После** При реализации каждого модуля заменить заготовки его реальными точками входа. Пустые package markers можно очистить отдельным механическим diff после проверки ссылок. До начала этапа достаточно явно обозначить шаблонный статус.

**Выигрыш** По дереву проще определить активный production scope. **Риск** Низкий для пустых файлов, выше при удалении сценариев. Не сокращать тесты и не переписывать эти модули в рамках Users/Images.

### CR-13 · P2 · исправлен в 25.19.2.2 · OTP port обещает отдельное чтение, которым потребитель не пользуется

[Auth ports, 22–27](../internal/modules/auth/usecase/ports.go#L22) · [Redis OTP GetByID, 77–89](../internal/modules/auth/repository/redis/otp.go#L77)

**До**

```go
GetByID(context.Context, uuid.UUID) (*domain.OTPChallenge, error)
VerifyAndConsume(context.Context, uuid.UUID, domain.Secret, int, *OTPDeletionBinding, netip.Addr) (*domain.OTPChallenge, error)
```

Выдача использует Create/Delete, проверка — атомарный VerifyAndConsume. Отдельное чтение есть на Redis-адаптере и используется в проверках адаптера. Присутствие в consumer port маскирует минимальный контракт и расширяет подмены.

**После** Убрать `GetByID` из `OTPRepository`, сохранить метод Redis и тесты адаптера. **Выигрыш** Порт явно описывает фактические операции, включая единственный путь потребления. **Риск** Низкий. Прогнать unit и Redis integration.

## Производственные функции, которые требуют больше всего контекста

| Функция | Основная нагрузка на читателя | Что упростить |
| --- | --- | --- |
| [Cleanup.batch](../internal/modules/images/worker/cleanup.go#L51) | Два вложенных цикла, три фазы, два курсора, четыре счётчика, оконные таймауты и разные эффекты на ошибки. | CR-02. |
| [newAuth](../internal/app/auth.go#L33) | Линейная сборка с множеством зависимостей, два представления OTP key и длинные литералы политик. Порядок действий понятен после изучения конфига и портов. | CR-01. Не извлекать всё в тривиальные фабрики. |
| [Verify](../internal/modules/auth/usecase/verify.go#L13) и [ConfirmDelete](../internal/modules/auth/usecase/confirm_delete.go#L16) | OTP, account и session state, соответствие версии, разные purpose и разная компенсация. ConfirmDelete линейно отделяет cleanup после soft delete. | Упростить Verify по CR-01. В ConfirmDelete оставить этапы явно, с узкой проверкой связки session/account по мере повторного использования. |
| [Accounts update](../internal/modules/accounts/repository/postgres.go#L152) | Результат условного UPDATE, освобождение соединения, повторное чтение и упорядоченная классификация ошибок. | CR-04 и CR-05. |
| [Upload и compensate](../internal/modules/images/usecase/upload.go#L20) | Два хранилища, состояние pending/ready/deleted и неопределённый результат сетевой операции. | CR-03. |
| [Images get](../internal/modules/images/transport/http/handler.go#L36) | Два режима ответа до и после заголовков, nullable metadata, ownership и три причины обрыва. | CR-07. |
| [Processor.process](../internal/modules/images/processing/processor.go#L76) | Чтение → inspect → decode → проверка размеров → encode. Несколько одинаковых guard clauses нужны в разных точках: цена операции и факты о данных меняются. | Оставить линейный pipeline. CR-11 относится к API входа, а не к длине pipeline. |
| [Run](../internal/app/app.go#L22) | Несколько ресурсов, два worker, старт HTTP и graceful shutdown. Важно понимать defer и время фактического вызова `startImagesCleanup`. | Выделить wiring CR-08. Присвоить `stopImagesCleanup := startImagesCleanup(...)` и явно зарегистрировать defer, как для Accounts. |

## Interface inventory

37 именованных production interface declarations. Число методов указано непосредственно по объявлению. В колонке реализаций указаны используемые реализации, а не все структурно совместимые типы. Сокращения: **Auth UC**, **Accounts UC**, **Users UC**, **Images UC** — `*UseCase` соответствующего модуля; **PG** — его `*repository.Postgres`; **Tx** — `*postgres.TxManager`, включая root-вариант. Тестовые doubles перечислены по именам типов; реальные интеграционные экземпляры остаются production-реализациями. «—» означает отсутствие отдельного double или production реализации в указанной колонке.

| № | Интерфейс и объявление | Методы | Потребители | Production реализации | Тестовые реализации | Назначение и решение |
| ---: | --- | ---: | --- | --- | --- | --- |
| 1 | [Auth Accounts](../internal/modules/auth/usecase/ports.go#L13) | 2 | Register, Login, RequestRestore через email | Accounts UC | `registerDouble` | Поиск до OTP. Сохранить; оценить пересечение с №6 при CR-01. |
| 2 | [Auth OTPMailer](../internal/modules/auth/usecase/ports.go#L18) | 1 | issueOTP | `*auth/mail.OTPMailer` | `registerDouble`, `suppressOTPLog` | Отделяет доставку и её сбои. Сохранить. |
| 3 | [Auth OTPRepository](../internal/modules/auth/usecase/ports.go#L22) | 3 | issueOTP, Verify, ConfirmDelete | `*RedisOTP` | `registerDouble`, `verifyOTPStub`, `confirmOTP` | Порядок записи, удаления и атомарного потребления. Сужен по CR-13. |
| 4 | [Auth OTPRateLimiter](../internal/modules/auth/usecase/ports.go#L29) | 1 | reserveOTP | `*RedisOTPRateLimiter` | `registerDouble` | Отделяет политику выдачи от Redis. Сохранить. |
| 5 | [Auth SessionsRepository](../internal/modules/auth/usecase/ports.go#L33) | 6 | CreateSession/Verify, Authenticate, CSRF, Refresh, Logout, ConfirmDelete, RevokeAccountSessions | `*RedisSessions` | `sessionStub`, `refreshSessions`, `logoutSessions`, `confirmStore`, `sessionFixture`, `deleteRaceSessions`, `closedRevocation` | Полный реально используемый жизненный цикл. Сохранить, делить только при появлении отдельных production consumers. |
| 6 | [Auth AccountStore](../internal/modules/auth/usecase/ports.go#L43) | 3 | Verify, Authenticate, Refresh, Restore, accountForDeletion | Accounts UC | `verifyFlow`, `refreshAccounts`, `accountFixture` | Чтение account и транзакционная регистрация. Переименован по CR-01. |
| 7 | [Auth AccountSoftDeleter](../internal/modules/auth/usecase/ports.go#L49) | 1 | ConfirmDelete | Accounts UC | `confirmStore` | Переход состояния принадлежит Accounts. Сохранить. |
| 8 | [Auth AccountRestorer](../internal/modules/auth/usecase/ports.go#L53) | 1 | verifyRestore | Accounts UC | `restoreFunc` | Изолирует переход, cutoff и версию. Сохранить. |
| 9 | [Auth ProfileCreator](../internal/modules/auth/usecase/ports.go#L57) | 1 | verifyRegistration | Users UC | `verifyFlow` | Межмодульное создание в TX. Сохранить. |
| 10 | [Auth TransactionManager](../internal/modules/auth/usecase/ports.go#L61) | 1 | verifyRegistration | Tx | `verifyFlow`, `afterCommit` | Общий commit/rollback без pgx в Auth. Сохранить. |
| 11 | [Auth TokenManager](../internal/modules/auth/usecase/ports.go#L65) | 3 | Authenticate, CreateSession, Refresh, Logout, CSRF | `*token.Manager` | `failingTokens` | Выпуск и валидация пары; инъекция сбоя выпуска. Сохранить. |
| 12 | [Auth HTTP UseCase](../internal/modules/auth/transport/http/ports.go#L10) | 6 | Auth Handler | Auth UC | Auth HTTP `authStub`, `routeFixture` | Контракт шести операций. Сохранить. |
| 13 | [Accounts Repository](../internal/modules/accounts/usecase/ports.go#L16) | 8 | Accounts UC, Anonymizer | Accounts PG | `meRepository`, `emailRepositoryStub`, `anonymizationFixture` | Персистентность account lifecycle. Можно сузить зависимость Anonymizer до List/GetForUpdate/Anonymize при отдельном изменении сборки. |
| 14 | [Accounts TransactionManager](../internal/modules/accounts/usecase/anonymize.go#L18) | 1 | Anonymizer | Tx (root) | `anonymizationFixture` | Достоверная граница commit перед Redis. Сохранить. |
| 15 | [Accounts ProfileDeleter](../internal/modules/accounts/usecase/anonymize.go#L22) | 1 | Anonymizer | Users UC | `anonymizationFixture` | Удаление профиля в общей транзакции. Сохранить. |
| 16 | [Accounts SessionRevoker](../internal/modules/accounts/usecase/anonymize.go#L26) | 1 | Anonymizer | Auth UC | `anonymizationFixture` | Ограниченная post-commit операция Auth. Сохранить. |
| 17 | [Accounts HTTP UseCase](../internal/modules/accounts/transport/http/ports.go#L11) | 1 | Accounts Handler.Me, app wiring | Accounts UC | `meReaderFunc`, `routeFixture` | Один HTTP read; уже минимален. |
| 18 | [Accounts HTTP AuthUseCase](../internal/modules/accounts/transport/http/ports.go#L15) | 3 | Accounts Handler: delete/restore flows | Auth UC | Accounts HTTP `authStub`, `routeFixture` | Позволяет Accounts transport делегировать OTP Auth. Сохранить. |
| 19 | [Accounts worker Accounts](../internal/modules/accounts/worker/anonymization.go#L12) | 2 | Anonymization.Run/batch | `*accounts/usecase.Anonymizer` | `queue`, `synchronizedAnonymization` | Позволяет тестировать batch и конфликты. Сохранить. |
| 20 | [Users AccountGuard](../internal/modules/users/usecase/ports.go#L25) | 1 | UpdateProfile | Accounts UC | `profileRepo` | Проверка состояния и версии под Accounts lock. Сохранить. |
| 21 | [Users TransactionManager](../internal/modules/users/usecase/ports.go#L29) | 1 | UpdateProfile | Tx | `profileRepo` | Одна TX для lock и UPDATE. Сохранить. |
| 22 | [Users ProfileRepository](../internal/modules/users/usecase/ports.go#L33) | 4 | Users UC | Users PG | `profileRepo` | Чтение, tri-state UPDATE и профильный lifecycle. Все методы нужны. |
| 23 | [Users HTTP UseCase](../internal/modules/users/transport/http/handler.go#L20) | 2 | Users Handler | Users UC | `profiles`, `routeFixture` | GET/PATCH и передача Principal. Сохранить. |
| 24 | [Images ImageRepository](../internal/modules/images/usecase/ports.go#L13) | 6 | Upload, OpenPublic/GetPublicMetadata, Delete, CleanupObject | Images PG | `fixture`, `cleanupFixture`, `slotRepo`, `imagesRepo`, `uploadFaultRepo` | Хранение lifecycle и подтверждения cleanup. Сохранить пока consumer один; при отдельном cleanup UC выделить его два метода. |
| 25 | [Images ObjectStorage](../internal/modules/images/usecase/ports.go#L22) | 3 | Upload, OpenPublic, CleanupObject и компенсация | `*storage.S3` | `fixture`, `cleanupFixture`, `slowUploadStorage`, `uploadFaultStorage`, `cancelableImageObject` | Изоляция S3 и проверка проблем потока. Сохранить. |
| 26 | [Images ImageProcessor](../internal/modules/images/usecase/ports.go#L28) | 1 | Upload | `*processing.Processor` | `fixture` | Владение слотом через callback. Уже минимален. |
| 27 | [Images HTTP UseCase](../internal/modules/images/transport/http/handler.go#L19) | 1 | Images Handler.get | Images UC | `opener` | Открытие публичного потока. Сохранён. Результат сужен до `PublicImage` по CR-07. |
| 28 | [Images worker Candidates](../internal/modules/images/worker/cleanup.go#L14) | 4 | Cleanup.batch | Images PG | `testCleanup` | Два обхода и purge; можно отделить тип курсора от concrete repository при изменении API, методы все нужны. |
| 29 | [Images worker ObjectCleanup](../internal/modules/images/worker/cleanup.go#L21) | 1 | Cleanup.batch | Images UC | `testCleanup` | Изолирует удаление объекта и подтверждение. Уже минимален. |
| 30 | [Middleware Authenticator](../internal/transport/http/middleware/auth.go#L11) | 1 | Authenticate middleware | Auth UC | `authenticatorFunc`, `routeFixture` | Транспорт получает Principal без JWT/Redis деталей. Сохранить. |
| 31 | [Middleware CSRFValidator](../internal/transport/http/middleware/csrf.go#L12) | 1 | RequireCSRF | Auth UC | `csrfValidatorFunc`, `routeFixture` | Проверка CSRF в общей цепочке. Сохранить. |
| 32 | [Postgres DBTX](../pkg/postgres/tx.go#L14) | 3 | Executor; SQL-репозитории Accounts, Users и Images | `*pgxpool.Pool`, `*pgxpool.Conn`, реализации `pgx.Tx` | — | Общий method set для соединения и TX. Все методы нужны; сохранить. |
| 33 | [Basket Repository](../internal/modules/basket/usecase/repository.go#L9) | 2 | Basket template UC | — | Basket `stub` | Create/List заготовки. Пересмотреть при реализации модуля. |
| 34 | [Catalog Repository](../internal/modules/catalog/usecase/repository.go#L9) | 2 | Catalog template UC | — | Catalog `stub` | Create/List заготовки. Пересмотреть при реализации модуля. |
| 35 | [Chat Repository](../internal/modules/chat/usecase/repository.go#L9) | 2 | Chat template UC | — | Chat `stub` | Create/List заготовки. Пересмотреть при реализации модуля. |
| 36 | [Notifications Repository](../internal/modules/notifications/usecase/repository.go#L9) | 2 | Notifications template UC | — | Notifications `stub` | Create/List заготовки. Пересмотреть при реализации модуля. |
| 37 | [Orders Repository](../internal/modules/orders/usecase/repository.go#L9) | 2 | Orders template UC | — | Orders `stub` | Create/List заготовки. Пересмотреть при реализации модуля. |

Дополнительно за пределами 37 именованных: анонимный `Send(context.Context, mail.Message) error` в [Auth mail](../internal/modules/auth/mail/otp.go#L12) используется `OTPMailer`, реализован `*mail.LogProvider` и `senderFunc`. Одинаковая сигнатура в поле и конструкторе допустима для одного метода. Локальные type assertions `Opaque() bool` в [processor](../internal/modules/images/processing/processor.go#L153) и `Unwrap() []error` в [JWT](../pkg/jwt/jwt.go#L70) дают проверку возможности. Тестовый `routeAuth` соединяет четыре transport-порта только для fixture роутера.

## Приоритет и границы изменений

1. **Отдельные P1-изменения.** CR-01 для сборки Auth и CR-02 для фаз cleanup. Проверить инварианты интеграционными сценариями, прежде чем двигать другие части.
2. **Малые независимые изменения.** CR-13 и локальная часть CR-06. Далее CR-05 и CR-04 с проверкой классификации ошибок и поведения под TX. CR-03 выполнять отдельно от CR-02, чтобы не смешивать компенсацию Upload с фоновым обходом.
3. **При касании соседних слоёв.** CR-07 вместе с tests streaming, CR-08 с CR-10 для app/config, CR-09 в затронутых fixtures. CR-11 и CR-12 можно оставить до следующего профильного этапа.

### Ответы для передачи проекта

1. **Что уже достаточно качественно.** Users domain и атомарный PATCH, транзакционный lifecycle Accounts, инфраструктурный TxManager, bounded image processing и streaming. Интеграционные tests подтверждают условия, которые легко потерять при чисто unit подходе.
2. **Что избыточно сложно.** Сборка Auth допускает слабо выраженные полусобранные режимы. Cleanup объединяет несколько отличающихся процессов в один метод. Шаблонные пакеты и отдельные однофункциональные файлы местами показывают больше слоёв, чем реально участвует в работе приложения.
3. **Где максимальный выигрыш.** Явный контракт обязательных зависимостей Auth и выделение фаз cleanup. Из маленьких изменений — сузить OTP port и убрать повторную проверку пустого PATCH в transport.
4. **Что сохранить.** Consumer-side порты, разделение domain/transport/storage, раздельные SQL-переходы, embedded SQL для нетривиальных запросов, nullable и tri-state, порядок блокировок, commit до Redis/S3, один слот на Upload, устойчивые курсоры cleanup и контракты ответа. Не нужен generic repository, универсальный handler, DI container, общий runner для двух worker или массовая унификация layout.
5. **Уровень разработчика.** Уверенный самостоятельный Middle. Код показывает владение идиомами Go, границами I/O, транзакциями и тестами на наблюдаемое поведение. Следующий шаг в качестве — проектировать API сборки и навигацию для следующего разработчика, особенно там, где добавление очередного сценария повышает число состояний системы.
