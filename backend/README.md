# backend

HTTP-сервис на Go 1.25.5+ и chi. Модуль: `github.com/nemolucky/SLOY/backend`.
Для локальной разработки нужны Go и GNU Make, для зависимостей — Docker Compose v2.
Race-тесты требуют C-компилятор.

Docker и CI используют Go `1.26.12` с `GOTOOLCHAIN=local`. Для воспроизведения проверок CI локально используйте Go `1.26.12`. Строка `go 1.25.5` в `go.mod` задаёт минимальную версию для модуля, а не версию production-сборки.

## Запуск

Все команды ниже выполняются из `backend`:

```bash
make init
# Заполните AUTH_*_SECRET, AUTH_ALLOWED_ORIGINS и локальные пароли в .env
make up
make migrate-up
make run
```

`make init` копирует `.env.example` в `.env` с правами 0600, если файл отсутствует.
Существующий `.env` сохраняется и не попадает в Git. Сервер по умолчанию слушает `127.0.0.1:8080`.

```bash
curl -i http://127.0.0.1:8080/health/live
curl -i http://127.0.0.1:8080/health/ready
```

`/health/live` возвращает 200, пока HTTP-сервер обрабатывает запросы.
`/health/ready` проверяет PostgreSQL, Redis и настроенный S3 bucket с общим таймаутом 2 секунды.
Ответ `503` сообщает о недоступности обязательной зависимости без внутренних деталей. Bucket также проверяется при запуске API.
Маршруты Auth, Accounts, Users, Images, Catalog и Basket доступны под `/api/v1`. Catalog разделён на публичную группу `/catalog` и административную `/admin/catalog`. [Контракт Catalog](docs/catalog-api.md) · [Финальная проверка Catalog](docs/catalog-final-verification.md)

Basket доступен аутентифицированным пользователям под `/api/v1/basket`. [Контракт Basket](docs/basket-api.md) · [Финальная проверка Basket](docs/basket-final-verification.md)

## Структура и зависимости

```text
cmd/server         — точка входа, сигналы завершения, экспорт OpenAPI
cmd/migrate        — команды миграций Goose
internal/config    — чтение .env, env-теги и валидация
internal/app       — запуск HTTP-сервера и подключение маршрутов
internal/shared    — общие экземпляры PostgreSQL, Redis и MinIO
internal/docs      — генерация OpenAPI и HTML-шаблон документации
internal/modules   — модули приложения
pkg                — конструкторы postgres, redis, minio и logger
```

`config.Read()` читает настройки один раз через `caarlos0/env/v11`.
Переменные окружения процесса имеют приоритет над `.env`.
`pkg` принимает собственные структуры настроек и не импортирует `internal/config`.
`internal/shared` преобразует настройки приложения, создаёт клиенты и проверяет PostgreSQL через Ping
в пределах `STARTUP_TIMEOUT`. При ошибке созданные ресурсы освобождаются.
`app.Run()` создаёт логгер и общие клиенты, вызывает `assembleApplication`, запускает workers и HTTP-сервер. E2E использует ту же сборку. При завершении HTTP останавливается первым, затем приложение ждёт workers и закрывает Redis и пул PostgreSQL.

В `shared.Shared` доступны `Postgres`, `Redis` и `Minio`.
Модули должны получать эти экземпляры извне и использовать один общий пул PostgreSQL.
В `internal/app/router.go` подключаются health-маршруты и группы API под `/api/v1`.
Модули регистрируют методы handlers в своих пакетах `transport/http`. Общие cookies и middleware находятся в `internal/transport/http`.

## Конфигурация

Полный шаблон находится в `.env.example`. Длительности задаются в формате Go: `5s`, `30m`.
HTTP-таймауты, `STARTUP_TIMEOUT` и обе длительности PostgreSQL должны быть строго положительными.
Ноль и отрицательные длительности PostgreSQL отклоняются как при чтении env, так и в `pkg/postgres.New`.

| Переменная | По умолчанию | Назначение |
| --- | --- | --- |
| HTTP_ADDR | 127.0.0.1:8080 | Адрес HTTP-сервера |
| HTTP_TRUSTED_PROXIES | пусто | Доверенные IP и CIDR reverse proxy |
| HTTP_MAX_HEADER_BYTES | 16384 | Лимит заголовков HTTP |
| HTTP_READ_HEADER_TIMEOUT | 5s | Чтение заголовков |
| HTTP_READ_TIMEOUT | 10s | Чтение запроса |
| HTTP_WRITE_TIMEOUT | 10s | Запись ответа |
| HTTP_IDLE_TIMEOUT | 60s | Ожидание следующего запроса |
| HTTP_SHUTDOWN_TIMEOUT | 10s | Завершение HTTP-сервера |
| STARTUP_TIMEOUT | 6s | Проверка PostgreSQL при запуске |
| POSTGRES_MAX_CONNS | 20 | Максимум соединений на экземпляр API |
| POSTGRES_MIN_IDLE_CONNS | 2 | Минимальный запас свободных соединений |
| POSTGRES_CONN_MAX_LIFETIME | 30m | Время жизни соединения |
| POSTGRES_CONN_MAX_IDLE_TIME | 5m | Максимальное время простоя соединения |
| LOG_LEVEL | info | Уровень debug, info, warn или error |
| LOG_FORMAT | json | Формат json или text |
| LOG_ADD_SOURCE | false | Добавлять место вызова в лог |

`POSTGRES_MAX_CONNS` — положительное целое, `POSTGRES_MIN_IDLE_CONNS` — от нуля до `POSTGRES_MAX_CONNS`.
Пулы нескольких экземпляров API суммируются.

PostgreSQL использует нативный `pgxpool`. `POSTGRES_DSN` имеет приоритет над полями
`POSTGRES_HOST`, `POSTGRES_PORT`, `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB`, `POSTGRES_SSL_MODE`.
Команда миграций читает только настройки PostgreSQL через `ReadPostgres()` и использует отдельное подключение
через `pgx/stdlib`, поскольку Goose требует `database/sql`.

Для Redis задаются `REDIS_ADDR` и `REDIS_PASSWORD`.
Логгер пишет в stderr и устанавливается как стандартный `slog.Logger` до создания общих зависимостей.

## Настройки S3

| Переменная | По умолчанию | Назначение |
| --- | --- | --- |
| `S3_ENDPOINT` | `localhost:9000` | Хост с необязательным портом, без схемы и пути |
| `S3_ACCESS_KEY`, `S3_SECRET_KEY` | Обязательны | Credentials S3 |
| `S3_TLS` | `false` | HTTPS, обязательно в production |
| `S3_BUCKET` | `sloy-images` | Приватный bucket |
| `S3_AUTO_CREATE_BUCKET` | `false` | Создание отсутствующего bucket при запуске |
| `S3_OPERATION_TIMEOUT` | `15s` | Общий таймаут проверки, возможного создания и повторной проверки bucket |

В development скопируйте `.env.example` в `.env` либо добавьте в существующий файл недостающие S3-настройки. В примере `S3_AUTO_CREATE_BUCKET=true`. При запуске Go на хосте используйте `localhost:9000`, а Compose задаёт API адрес `minio:9000`. Данные Silo сохраняются в томе `objects`.

В production заранее создайте приватный bucket и выдайте credentials с правом проверки его доступности. Установите `APP_ENV=production`, `S3_TLS=true` и `S3_AUTO_CREATE_BUCKET=false`. Используйте endpoint TLS-хранилища с доверенным сертификатом. Compose-профиль для локальной разработки задаёт S3 без TLS.

До запуска HTTP-сервера приложение проверяет, что bucket доступен. При разрешённом auto-create оно создаёт отсутствующий bucket и проверяет его снова, в том числе при конкурентном создании другим экземпляром. При ошибке доступа, недоступном S3 или отсутствии bucket при выключенном auto-create запуск завершается ошибкой. Таймаут S3 применяется отдельно от `STARTUP_TIMEOUT` PostgreSQL. Политика доступа bucket сохраняется.

## Настройки Auth и Accounts

[Архитектура Auth и Accounts](docs/auth-accounts.md): границы модулей, OTP, сессии, CSRF и жизненный цикл аккаунта.
[REST-контракты](docs/auth-accounts-api.md): DTO, HTTP errors, cookies и security requirements.

Auth и Accounts используют OTP, JWT и Redis-сессии. В development письма доставляются в локальный лог.
`APP_ENV` задаёт окружение: `development` (по умолчанию), `test`, `staging` или `production`.
В production `AUTH_COOKIE_SECURE` должен быть `true`, а `MAIL_PROVIDER` не может быть `log`.
Compose передаёт эти настройки через существующий `env_file: .env`; дублировать их в `environment` не нужно.

| Переменная | По умолчанию | Назначение |
| --- | --- | --- |
| AUTH_ACCESS_SECRET | нет | Отдельный секрет access-токенов |
| AUTH_REFRESH_SECRET | нет | Отдельный секрет refresh-токенов |
| AUTH_OTP_SECRET | нет | Отдельный секрет OTP |
| AUTH_JWT_ISSUER | sloy | Ожидаемый издатель обоих JWT |
| AUTH_JWT_AUDIENCE | sloy-api | Ожидаемая аудитория обоих JWT |
| AUTH_ACCESS_TTL | 15m | Срок жизни access-токена |
| AUTH_REFRESH_TTL | 720h | Срок жизни refresh-токена |
| AUTH_SESSION_MAX_PER_ACCOUNT | 10 | Максимум сессий на аккаунт, от 1 до 100 |
| AUTH_SESSION_REVOKE_BATCH_SIZE | 100 | Размер пакета отзыва сессий, от 1 до 500 |
| AUTH_OTP_TTL | 5m | Срок жизни OTP |
| AUTH_OTP_LENGTH | 6 | Длина OTP, допускается только 6 |
| AUTH_OTP_MAX_ATTEMPTS | 5 | Положительное число попыток |
| AUTH_OTP_RESEND_INTERVAL | 60s | Положительный интервал повторной отправки |
| AUTH_OTP_MAX_SENDS_PER_HOUR | 5 | Положительный лимит отправок за час |
| AUTH_OTP_IP_MAX / AUTH_OTP_IP_WINDOW | 20 / 1h | Бюджет выдачи OTP по IP |
| AUTH_OTP_GLOBAL_MAX / AUTH_OTP_GLOBAL_WINDOW | 300 / 1h | Общий бюджет выдачи OTP |
| AUTH_VERIFY_EMAIL_MAX / AUTH_VERIFY_EMAIL_WINDOW | 15 / 15m | Бюджет проверки OTP по email |
| AUTH_VERIFY_IP_MAX / AUTH_VERIFY_IP_WINDOW | 60 / 15m | Бюджет проверки OTP по IP |
| AUTH_VERIFY_GLOBAL_MAX / AUTH_VERIFY_GLOBAL_WINDOW | 3000 / 15m | Общий бюджет проверки OTP |
| AUTH_COOKIE_SECURE | false | Cookie только по HTTPS |
| AUTH_COOKIE_SAME_SITE | lax | lax, strict или none |
| AUTH_ALLOWED_ORIGINS | пусто | Точные HTTP(S) origins через запятую, например `http://localhost:5173`. Пустой список запрещает изменяющие запросы с проверкой Origin. |
| ACCOUNTS_DELETION_GRACE_PERIOD | 168h | Положительный срок отсрочки удаления |
| ACCOUNTS_ANONYMIZATION_ENABLED | true | Запускает фоновую анонимизацию |
| ACCOUNTS_ANONYMIZATION_INTERVAL | 1h | Интервал обработки пакетов |
| ACCOUNTS_ANONYMIZATION_BATCH_SIZE | 100 | Максимум кандидатов за итерацию |
| MAIL_PROVIDER | log | Локальный провайдер для development и test |

Для браузерных запросов укажите точный Origin клиента в `AUTH_ALLOWED_ORIGINS`, например
`http://localhost:5173`. В development и test IP-бюджет можно отключить, установив `MAX=0` и `WINDOW=0s`
в соответствующей паре. Production требует включённых бюджетов и явного списка HTTPS origins.
За reverse proxy настройте `HTTP_TRUSTED_PROXIES` по [документации Auth и Accounts](docs/auth-accounts.md#развёртывание).

TTL JWT должен быть не меньше секунды, TTL OTP — строго положительным. SameSite `none` требует Secure даже вне production.
`MAIL_PROVIDER=log` доступен в development и test. При запуске сервер отклоняет неизвестные провайдеры. Для запуска в staging и production требуется добавить почтовый адаптер.

Перед запуском заполните три секрета в локальном `.env`: каждый — независимое значение в стандартном Base64
из минимум 32 криптографически случайных байт. Для каждого секрета отдельно выполните:

```bash
openssl rand -base64 32
```

Скопируйте результаты в `AUTH_ACCESS_SECRET`, `AUTH_REFRESH_SECRET` и `AUTH_OTP_SECRET` локального `.env`.
Не переиспользуйте результаты и не сохраняйте их в `.env.example`, Git или логах.
При пустом, слишком коротком, некорректном, состоящем из одинаковых байт или повторяющемся секрете запуск отклоняется.
Валидация проверяет формат и минимальную длину, но не может доказать случайность: используйте криптографический генератор.
Сообщения валидации содержат имена параметров без значений секретов.

## Транзакции PostgreSQL

`pkg/postgres.TxManager` задаёт границы транзакции. При подключении первого
usecase, которому нужна транзакция, `internal/app` создаёт менеджер из общего
`deps.Postgres` и передаёт его в конструктор usecase. Порт `TransactionManager`
с методом `WithTx(context.Context, func(context.Context) error) error` объявляется
в `usecase/ports.go` потребителя. Usecase зависит от порта и стандартного `context`.

Вызывайте repository с контекстом, полученным в callback `WithTx`.
Репозиторий Accounts вызывает `postgres.Executor(ctx, pool)`, который выбирает
транзакцию того же пула либо пул при отсутствии транзакции. Транзакция другого
пула приводит к ошибке.

Вложенный `WithTx` переиспользует транзакцию без savepoint и retry.
Границы принадлежат внешнему вызову. Пробрасывайте ошибки callback наружу,
чтобы внешний вызов выполнил rollback. Транзакция PostgreSQL не включает Redis.

## Миграции

```bash
make migrate-create NAME=add_example
# Заполните секции Up и Down созданного SQL-файла
make migrate-up
make migrate-status
make migrate-version
```

`make migrate-down` откатывает последнюю миграцию и может удалить данные.
Проверяйте целевую базу перед применением команд.

Изолированная проверка миграций создаёт собственный временный PostgreSQL 18 в Docker:

```bash
SLOY_MIGRATION_TEST=1 go test -v ./migrations/tests
```

Без этой переменной интеграционный тест миграций пропускается.

## Документация API

```bash
make docs
```

Экспорт сохраняет `docs/openapi.json` без подключения к сервисам.
Генератор находится в `internal/docs/docs.go`; спецификация описывает два health-маршрута и 31 операцию Auth, Accounts, Users, Images, Catalog и Basket. Тесты сверяют пути и HTTP-методы с роутером.
HTML-шаблон сохранён в `internal/docs/docs.html`. HTTP-маршруты `/docs` и `/openapi.json` пока не подключены.

## Проверки

```bash
make fmt-check
make vet
make test
make test-race
make build
```

`make fmt` форматирует код. `make fmt-check` проверяет `cmd`, `internal` и `pkg`.
`make ci` также запускает golangci-lint; первый запуск скачивает линтер.
GitHub Actions выполняет `make ci` при push и pull request. Контейнерные интеграционные тесты, E2E и Docker build запускаются отдельными командами ниже. `make help` выводит команды.

## Docker

```bash
make docker-check
make docker-up
make ps
make logs
make down
```

`make docker-up` собирает образ, запускает PostgreSQL, Redis и MinIO, применяет миграции
через одноразовый контейнер и запускает API с проверкой `/health/ready`.
В контейнере API слушает `:8080`, зависимости доступны по именам сервисов.
`POSTGRES_DSN` сбрасывается, используются параметры контейнерного PostgreSQL.
`make down` сохраняет именованные тома.

Порты опубликованы на `127.0.0.1`: API — 8080, PostgreSQL — `POSTGRES_PORT`, Redis — 6379,
S3 — 9000, консоль MinIO — 9001. Локальный Redis работает без пароля и постоянного тома.
Для S3 используется Silo, сервис в Compose называется `minio`. Вход в консоль — по `S3_ACCESS_KEY` и `S3_SECRET_KEY`.

После инициализации PostgreSQL меняйте пароль в самой БД и `.env` согласованно.
`make db-shell` открывает psql в контейнере.

### Интеграционные тесты и Auth/Accounts E2E

Тесты с реальными PostgreSQL и Redis запускаются в одноразовых Docker-контейнерах
и применяют миграции из `migrations`. HTTP E2E поднимает TLS-сервер через `httptest`,
использует реальный роутер и сохраняет локальные OTP-письма в памяти теста.

```bash
SLOY_MIGRATION_TEST=1 SLOY_REDIS_TEST=1 go test -race -count=1 ./...
make test-e2e
SLOY_MIGRATION_TEST=1 SLOY_REDIS_TEST=1 SLOY_E2E_TEST=1 go test -race -count=1 \
  -coverpkg=./internal/modules/auth/...,./internal/modules/accounts/... -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```
