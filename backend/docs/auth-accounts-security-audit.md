# Security Audit Auth и Accounts

Ветка `feature/auth-accounts`, 25 декабря 2026 года. Проверен текущий рабочий снимок, включая исправление отключаемого IP-лимита из предыдущего прогона. Аудит охватывает исходный код, SQL, все Lua-скрипты Auth, шаблон конфигурации, Compose, контракт HTTP и штатные тесты. Производственная инфраструктура и внешние почтовые сервисы не тестировались. Production code, миграции и зависимости не изменялись.

## Итоговый аудит от 27 декабря 2026 года

Проверен `feature/auth-accounts` на коммите `a1f4813`. До обновления отчёта рабочее дерево было чистым. Сопоставлены изменения с `origin/main` и два локальных коммита поверх `origin/feature/auth-accounts`. В репозитории основная ветка называется `main`. Предыдущий [отчёт о тестировании](auth-accounts-test-report.md) использован как перечень сценариев. Текущие результаты проверок приведены ниже. Исторический аудит сохранён для сравнения.

### Статусы первичных findings

Previous Status отражает первый аудит. Текущий статус опирается на код, проверки и условия развёртывания. Из 16 исходных findings 5 закрыты, 2 исправлены частично, 9 открыты. Риски от имени владельца проекта не приняты. Предложения об отложенных задачах перечислены отдельно.

| ID | Severity | Previous Status | Current Status | Evidence | Release Blocker | Next Action |
| --- | --- | --- | --- | --- | --- | --- |
| SA-01 | High | Open | Partially Resolved | Lua атомарно резервирует global/IP/email и cooldown. Production запрещает отключение IP/global. Resolver привязан к доверенному TCP peer. Redis и HTTP E2E проверяют независимость IP-бюджетов. Реальный proxy и входное ограничение не проверены. | Да, на стороне развёртывания | Проверить заголовки, прямой доступ, edge limits и политику IPv6. [Redis](../internal/modules/auth/repository/redis/rate_limit_test.go), [E2E](../internal/app/auth_e2e_test.go) |
| SA-02 | Medium | Open | Resolved | Verify и ConfirmDelete разделяют атомарные global/IP/email budgets. Неизвестные и истёкшие ID расходуют global/IP, новый challenge не сбрасывает лимит email. Внешний ответ на исчерпание email-бюджета нейтрален. | Нет | Наблюдать глобальные отказы и работу fail-closed. [Verify tests](../internal/modules/auth/repository/redis/verify_budget_test.go) |
| SA-03 | Medium | Open | Open | Нейтральная ветка возвращает успешный DTO, реальная ветка зависит от записи challenge и синхронной доставки. Отказ доставки различим по HTTP. Почтовый timing в production не измерен. | В рамках SA-07 | Проверить единообразие ответов и задержек с production-провайдером. [Выдача OTP](../internal/modules/auth/usecase/issue_otp.go) |
| SA-04 | Medium | Open | Resolved | Один bounded batch, без обхода всего индекса или цикла в Go. Реальный Redis проверяет 1000 legacy-записей, TTL и сохранение новой версии. Legacy admission выделен в SA-17. | Нет | Измерить задержки под реальной нагрузкой и наблюдать остаток. [Redis limits tests](../internal/modules/auth/repository/redis/session_limits_test.go) |
| SA-05 | Medium | Open | Open | Ротация сохраняет `created_at` и продлевает expiration. Абсолютной границы срока сессии нет. | Нет | Согласовать абсолютный срок и требования повторной аутентификации. [Refresh](../internal/modules/auth/usecase/refresh.go) |
| SA-06 | High | Open | Open | Compose публикует порты на loopback, но профиль разработки оставляет Redis без аутентификации на общей сети. Реальные TLS, ACL, сетевые границы и отдельные права хранилищ не проверены. | Да | Проверить отдельную production-топологию с секретами, TLS, ACL и изоляцией. [Compose](../compose.yaml), [Redis client](../pkg/redis/redis.go) |
| SA-07 | High | Open | Open | Config запрещает LogProvider вне development/test. Composition Root создаёт только LogProvider, поэтому production startup блокируется. | Да | Подключить реальную доставку и проверить запуск, обработку отказов и логи. [Config](../internal/config/mail.go), [Provider](../internal/app/mail.go) |
| SA-08 | Low | Open | Open | Декодер ограничивает тело, отклоняет неизвестные поля и лишний JSON, но отдельной проверки на повторяющиеся ключи нет. | Нет | Отклонять дубликаты ключей до вызова usecase. [DecodeJSON](../internal/transport/httprequest/request.go) |
| SA-09 | Low | Open | Open | Redis и E2E проверяют reuse и гонку Refresh/Logout. При потере ответа или смене порядка `Set-Cookie` остаётся риск повторного входа. | Нет | Проверить поведение нескольких вкладок и потерю ответа. [Logout](../internal/modules/auth/usecase/logout.go), [HTTP rotation](../internal/modules/auth/transport/http/session.go) |
| SA-10 | Medium | Open | Open | LogProvider выводит письмо с OTP и email. Ограничение сред проверено, конфигурация внешнего сбора логов недоступна. | Нет при изоляции dev/test | Изолировать журналы OTP и запретить экспорт тестовых писем. [LogProvider](../pkg/mail/mail.go) |
| SA-11 | Medium | Open | Open | Профиль и email очищаются, история заказов, переписки и изображений сохраняется. Integration подтверждает такие границы анонимизации. | До согласования политики хранения | Согласовать сроки и обязательства по данным остальных модулей. [Анонимизация](../internal/modules/accounts/usecase/anonymize.go), [Integration](../internal/modules/accounts/repository/tests/auth_verify_test.go) |
| SA-12 | Low | Open | Open | Delete/Anonymization чистят Redis после COMMIT. При ошибке или остановке процесса устойчивая очередь отсутствует. Проверка версии блокирует оставшиеся записи, в том числе после Restore. | Нет | Оценить необходимость отдельной фоновой очистки и метрик. [Delete](../internal/modules/auth/usecase/confirm_delete.go), [Анонимизация](../internal/modules/accounts/usecase/anonymize.go) |
| SA-13 | High | Open | Resolved | `pgx/v5 v5.9.2`, GO-2026-5004 отсутствует в свежих исходном и binary scans. PostgreSQL integration прошёл. | Нет | Сохранять скан в release-процессе. [go.mod](../go.mod), [GO-2026-5004](https://pkg.go.dev/vuln/GO-2026-5004) |
| SA-14 | Medium | Open | Resolved | `x/text v0.41.0`, GO-2026-6629 и GO-2026-5970 отсутствуют в свежих исходном и binary scans. | Нет | Отслеживать обновления транзитивных зависимостей. [go.mod](../go.mod), [GO-2026-6629](https://pkg.go.dev/vuln/GO-2026-6629), [GO-2026-5970](https://pkg.go.dev/vuln/GO-2026-5970) |
| SA-15 | Low | Open | Partially Resolved | Скрипты предварительно проверяют счётчики, индекс и просмотренные записи. Redis Lua не откатывает уже выполненные записи при runtime error. Тесты повреждённых записей есть, сбои ACL и отдельных записей после первой мутации не проверялись. | Нет при проверенном профиле Redis | Проверить повреждённые типы и частичные отказы под реальным ACL. [Session script](../internal/modules/auth/repository/redis/scripts/create_session.lua), [Redis tests](../internal/modules/auth/repository/redis/session_test.go) |
| SA-16 | Low | Open | Resolved | ENV и `.env` возвращают безопасные ошибки. Маркер в ошибочном вводе отсутствует в диагностике regression tests. Некорректный DSN отбрасывается без исходной строки. | Нет | Сохранять проверки при расширении startup. [Config](../internal/config/config.go), [Redaction tests](../internal/config/hardening_test.go) |

### Новые findings и сессии

**SA-17 · Medium · Open · условный блокер rollout.** При размере legacy-индекса выше `max + batch` по непросроченным score `Create` возвращает ошибку, отображаемую как 503. По умолчанию граница равна 110. Это подтверждённая деградация доступа для уже существующего oversized-аккаунта. Refresh может отдалять естественную очистку. Verify потребляет OTP до записи сессии. При Restore состояние аккаунта уже может быть зафиксировано к моменту отказа выдачи сессии. Условие требует большого существующего индекса. Текущий штатный Create с лимитом 10 сам такой индекс не наращивает. Перед раскаткой на существующие данные нужно проверить размер индексов и согласовать ограниченную процедуру их очистки. [Session limits](../internal/modules/auth/repository/redis/session_limits_test.go), [Verify](../internal/modules/auth/usecase/verify.go), [Create Lua](../internal/modules/auth/repository/redis/scripts/create_session.lua)

Новых подтверждённых путей обхода аутентификации, повторной активации старых сессий или межаккаунтного доступа не обнаружено. Новых Critical, High и Low findings нет.

- Create проверяет состояние и атомарно обновляет hash и Sorted Set. Вытеснение по `created_at` сохраняет порядок после Refresh. Равные timestamps упорядочены по UUID. Lua читает до `max + batch` непросроченных записей и до `batch` истёкших. Это 110 + 100 по умолчанию и 600 + 500 при максимальной конфигурации. Фактическое состояние ключей проверено в тестах конкурентной выдачи, вытеснения и TTL. [Create Lua](../internal/modules/auth/repository/redis/scripts/create_session.lua), [Tests](../internal/modules/auth/repository/redis/session_limits_test.go)
- RevokeAll проверяет до 100 членов по умолчанию и до 500 при максимальной настройке. Delete и Worker вызывают один batch на аккаунт с таймаутом 5 секунд и контекстом родителя. Клиент Redis может повторить сетевую команду. Go не обходит индекс циклом. Rotate и Logout обновляют только затронутую запись и TTL индекса без глобальной чистки. Новые версии пропускаются. Если они занимают начало индекса, устаревшие ключи дальше по индексу могут дожить до TTL. [Revoke Lua](../internal/modules/auth/repository/redis/scripts/revoke_all_sessions.lua), [Rotate Lua](../internal/modules/auth/repository/redis/scripts/rotate_session.lua)
- В гонке Refresh/Logout Lua проверяет текущий хеш и CSRF. Для Delete/Restore PostgreSQL условно повышает версию, Auth повторно сверяет её после выпуска сессии или Refresh. Redis-отзыв использует старую границу. Integration проверяет отдельные гонки и фактическую доступность восстановленной сессии после запоздалой очистки. [Integration](../internal/modules/accounts/repository/tests/auth_verify_test.go), [Redis races](../internal/modules/auth/repository/redis/session_test.go)
- Production guards проверяют Secure, SameSite, явные HTTPS origins, секреты и OTP-бюджеты. У прокси проверяется доверенный TCP peer и доверенный суффикс XFF. Широкий allowlist или ошибочный ingress всё ещё разрушат границу доверия. Доступность под распределённой нагрузкой и исчерпание общего бюджета относятся к развёртыванию. [Config tests](../internal/config/auth_test.go), [IP resolver tests](../internal/transport/httprequest/client_ip_test.go)

### Проверки и актуальные advisory

`make lint` (0 issues), `go vet ./...`, `go mod verify`, `git diff --check` и `make test-e2e` прошли. Счётчики включают тесты и подтесты.

| Прогон | Прошли | Упали | Пропущены |
| --- | ---: | ---: | ---: |
| Базовый `go test -race -count=1 ./...` | 598 | 0 | 10 |
| Полный race suite, PostgreSQL + Redis + HTTP E2E | 684 | 0 | 0 |

Для полного suite установлены `SLOY_MIGRATION_TEST=1`, `SLOY_REDIS_TEST=1`, `SLOY_E2E_TEST=1`.

`govulncheck` v1.8.0 использовал актуальную Go Vulnerability Database. Docker build выполнен с `--no-cache`. `go version -m` подтвердил Go 1.26.12, `linux/amd64`, `CGO_ENABLED=0` и `-trimpath` для `server` и `migrate`. Все сканы завершились с кодом 0. Повторный скан подтвердил отсутствие прежних stdlib findings. Часть тех же ID относится отдельно к модулю `golang.org/x/net`.

| Артефакт | Затронутые символы | Пакеты | Модули |
| --- | ---: | ---: | ---: |
| Исходники на Go 1.26.12 | 0 | 8 | 38 |
| Свежий Docker `server` | 0 | 8 | 37 |
| Свежий Docker `migrate` | 0 | 0 | 0 |

Пакетные advisory совпали у исходников и `server`.

| Advisory | Условие применимости |
| --- | --- |
| [GO-2026-7051](https://pkg.go.dev/vuln/GO-2026-7051), [GO-2026-5026](https://pkg.go.dev/vuln/GO-2026-5026) | Вызов затронутой обработки IDNA/Punycode для внешнего имени. Скан не показал вызывающий путь SLOY. |
| [GO-2026-6824](https://pkg.go.dev/vuln/GO-2026-6824) | Использование Chi `SuppressNotFound`. Текущий router его не подключает. |
| [GO-2026-5777](https://pkg.go.dev/vuln/GO-2026-5777), [GO-2026-5775](https://pkg.go.dev/vuln/GO-2026-5775), [GO-2026-5774](https://pkg.go.dev/vuln/GO-2026-5774) | Использование Chi `RealIP`. Router подключает собственный resolver доверенного proxy. |
| [GO-2026-4316](https://pkg.go.dev/vuln/GO-2026-4316) | Использование Chi `RedirectSlashes`. В текущем router middleware отсутствует. |
| [GO-2026-5841](https://pkg.go.dev/vuln/GO-2026-5841) | Вызов затронутого декодирования S2. Присутствие зависимости не подтверждает путь декодирования внешнего ввода в Auth/Accounts. |

Остаток на уровне модулей перечислен ниже. Для применимости нужен затронутый пакет и его условия вызова. Перед включением новых middleware, обработки HTTP/2 и имён, компрессии, SSH/PKI или низкоуровневых API выполнить повторную проверку вызывающих путей.

| Модуль | Исходники и Docker `server`, если не указано иначе |
| --- | --- |
| `golang.org/x/net` | `GO-2026-7052`, `GO-2026-6866`, `GO-2026-6860`, `GO-2026-6617`, `GO-2026-6612`, `GO-2026-6611`, `GO-2026-6610`, `GO-2026-6603`, `GO-2026-5942`, `GO-2026-5030`, `GO-2026-5029`, `GO-2026-5028`, `GO-2026-5027`, `GO-2026-5025`, `GO-2026-4918`, `GO-2026-4441`, `GO-2026-4440` |
| `github.com/klauspost/compress` | `GO-2026-6865` |
| `golang.org/x/crypto` | `GO-2026-6355`, `GO-2026-6354`, `GO-2026-6303`, `GO-2026-5932`, `GO-2026-5033`, `GO-2026-5021`, `GO-2026-5020`, `GO-2026-5019`, `GO-2026-5018`, `GO-2026-5017`, `GO-2026-5016`, `GO-2026-5015`, `GO-2026-5014`, `GO-2026-5013`, `GO-2026-5006`, `GO-2026-5005`, `GO-2025-4135`, `GO-2025-4134`, `GO-2025-4116` |
| `golang.org/x/sys` | `GO-2026-5024` (только исходники) |

### Готовность и ограничения

| Этап | Решение |
| --- | --- |
| Local Development | Готов для изолированной среды с тестовыми данными, loopback и ограниченным доступом к логам. |
| Merge to master | По результатам локального аудита блокеров merge в `main` не выявлено. Требуются штатный review и зелёный CI на фактическом merge-кандидате. Условие SA-17 применяется к rollout на существующие данные. |
| Production Release | Заблокирован SA-06, SA-07 и эксплуатационной частью SA-01. До запуска подтвердить политику хранения SA-11 и проверить наличие oversized legacy-индексов по SA-17. |

Архитектурные компромиссы — sliding TTL, strict rotation, общий бюджет OTP, атомарность PostgreSQL и Redis в отдельных операциях, best-effort физическая очистка и однокомпонентный Redis-профиль разработки. Предлагаемые отдельные задачи — абсолютный TTL, обработка запоздавших cookies, строгая проверка повторяющихся JSON-полей, наблюдаемость лимитов и устойчивая cleanup при подтверждённой необходимости. Решение о принятии этих рисков остаётся за владельцем проекта.

Аудит охватывает исходники, читаемый Git diff, тестовые PostgreSQL/Redis и локально собранные Docker-бинарники по текущему Dockerfile. Production CI, внешний Mail Provider, TLS/ACL на инфраструктуре, нагрузка, сетевые сбои между Redis и PostgreSQL, браузерный порядок ответов, системные пакеты Alpine и полный secret scan не проверялись. Статический анализ зависимостей ограничен отчётами Go Vulnerability Database и видимостью вызовов/символов.

### Release backlog

| Срок | Findings | Условие завершения |
| --- | --- | --- |
| До production | SA-01, SA-06 | Проверить ingress, передачу клиентского IP и ограничения нагрузки, сетевую изоляцию, TLS и ACL хранилищ. |
| До production | SA-03, SA-07 | Проверить реальный почтовый провайдер, startup, нейтральность внешних ошибок, время ответа и вывод в логи. |
| До production | SA-11 | Согласовать политику хранения заказов, переписки и медиа, проверить обязательства по анонимизации. |
| До rollout на существующие данные | SA-17 | Проверить размеры legacy-индексов. При превышении предела подготовить ограниченную процедуру очистки. |
| Отдельное решение по сессиям | SA-05, SA-09, SA-12 | Определить абсолютный TTL, поведение клиента при ротации и потере ответа, требования к повторной физической очистке. |
| Контроль входных данных и эксплуатации | SA-08, SA-10, SA-15 | Проверить дубликаты JSON-полей, изоляцию журналов OTP и сценарии частичных отказов Redis. |

## Исторический аудит и ремедиации

## Ремедиация SA-01 и SA-02

Исторические выводы и счётчики аудита ниже сохраняются как снимок до исправления. В текущем коде
**SA-01 исправлен** в части бюджетов приложения: Redis атомарно резервирует выдачу по global, IP,
нормализованному email и cooldown для всех purposes. Production отклоняет отключённые IP и global бюджеты.
Backend поддерживает явный список доверенных прокси. E2E с реальным Redis подтвердил независимые IP-бюджеты для выдачи и проверки, включая отказ при подмене левой части X-Forwarded-For. Настройка реального proxy и входных лимитов остаётся задачей развёртывания.

**SA-02 исправлен** в части общего бюджета Verify и ConfirmDelete. Global и IP ограничивают также запросы с неизвестным и
истёкшим challenge. Общий email-бюджет применяется к живым challenges в Lua до сравнения кода.
Новый challenge не сбрасывает счётчик email. Публичный `429 rate_limit_exceeded` зависит только от global/IP,
а исчерпание email-бюджета даёт обычный `invalid_otp`, чтобы не раскрыть существование challenge.
Лимиты выдачи продолжают возвращать прежний `429 rate_limited`.

Регрессии проверены в [Redis issuance](../internal/modules/auth/repository/redis/rate_limit_test.go),
[Redis Verify](../internal/modules/auth/repository/redis/verify_budget_test.go),
[config](../internal/config/auth_test.go) и [HTTP E2E](../internal/app/auth_e2e_test.go).
Полный прогон с PostgreSQL, Redis и HTTP E2E под race detector завершился с 655 успешными тестами
и подтестами, 0 падений, 0 пропусков. Остальные findings этим изменением не закрыты.

## Решение о выпуске

**Development** пригоден для изолированной среды с тестовыми данными, ограниченным доступом к сервисам и закрытыми логами. **Production** не готов. Блокируют выпуск отсутствие production Mail Provider, открытые бюджеты нагрузки Auth при текущих настройках, неограниченная синхронная обработка индекса сессий, отсутствие проверенного защищённого профиля хранилищ и обновления зависимостей.

| Severity | Всего |
| --- | ---: |
| Critical | 0 |
| High | 4 |
| Medium | 7 |
| Low | 5 |
| Informational | 0 |

Всего 16 findings, из них 7 release blockers: SA-01, SA-02, SA-04, SA-06, SA-07, SA-13, SA-14. Severity отражает риск для SLOY, а не CVSS поставщика. Дефект в контроле или достижимый символ зависимости сам по себе не подтверждает захват аккаунта, SQL injection через HTTP или измеримый отказ в обслуживании.

## Подтверждённые дефекты и пробелы контроля

### SA-01 — Нет обязательного бюджета выдачи OTP для публичного развёртывания

- **Severity** High. **Confidence** High. **Category** abuse и availability. **Release Blocker** Yes.
- **File** [config/auth.go](../internal/config/auth.go#L14-L31), [проверка конфигурации](../internal/config/auth.go#L58-L66), [rate_limit.go](../internal/modules/auth/repository/redis/rate_limit.go#L39-L58), [reserve_otp.lua](../internal/modules/auth/repository/redis/scripts/reserve_otp.lua#L1-L23), [ClientIP](../internal/transport/httprequest/request.go#L30-L36).
- **Description и preconditions** Production допускает оба IP-параметра равными нулю. При включённом лимите счётчик использует IP соединения целиком. За reverse proxy это обычно адрес прокси. Общего бюджета отправок или потребления ресурсов на уровне приложения не видно.
- **Impact и evidence** Отдельные нормализованные адреса расходуют отдельные бюджеты. Даже нейтральная выдача сначала создаёт Redis-счётчик и cooldown, после чего выполняется поиск аккаунта. При подходящем аккаунте добавляется отправка письма. Точное сравнение Origin защищает браузерный контекст, но не идентифицирует небраузерного клиента. Для IPv4-mapped IPv6 есть `Unmap`; для обычного IPv6 объединения по префиксу нет. Смена формата написания того же IP сама по себе нового бюджета не создаёт.
- **Recommended Fix и Regression Test** Обязать production иметь проверенный входной лимит и общий бюджет на отправки, определить доверенные прокси и политику IPv6. Проверить бюджеты на нескольких тестовых адресах, работу прямого и проксированного клиента, сохранение fail-closed при отказе Redis. Массовую нагрузку в этом аудите не запускали.

### SA-02 — Verify ограничивает попытки на challenge, общего бюджета проверок нет

- **Severity** Medium. **Confidence** High. **Category** OTP и availability. **Release Blocker** Yes.
- **File** [verify.go](../internal/modules/auth/usecase/verify.go#L13-L31), [verify_otp.lua](../internal/modules/auth/repository/redis/scripts/verify_otp.lua#L18-L36), [issue_otp.go](../internal/modules/auth/usecase/issue_otp.go#L47-L78), [reserve_otp.lua](../internal/modules/auth/repository/redis/scripts/reserve_otp.lua#L17-L23), [routes.go](../internal/modules/auth/transport/http/routes.go#L8-L16).
- **Description и preconditions** При публичном Verify любой корректно сформированный запрос доходит до Redis независимо от существования challenge. Повторная выдача создаёт новый ключ и не инвалидирует старый. При стандартных 5 минутах TTL и 60 секундах cooldown возможны до пяти одновременно действующих challenge на email, каждый с пятью попытками.
- **Impact и evidence** Лимит одного challenge сохраняется, но общий бюджет проверок адреса может достигать 25 попыток вместо пяти в этом окне. Rate limit выдачи ограничивает число новых challenge, а не число Verify для отсутствующих ID. Это снижение устойчивости и разрыв в защите от нагрузки. Захват аккаунта подбором не демонстрировался.
- **Recommended Fix и Regression Test** Ввести бюджет Verify на источнике и на нормализованной идентичности/назначении. Определить, заменяет ли resend предыдущий challenge, и гарантировать атомарность этой политики. Проверить, что выпуск нового challenge не восстанавливает исчерпанный общий бюджет, а проверки отсутствующих ID ограничиваются до обращения к рабочему хранилищу.

### SA-04 — Неограниченный синхронный RevokeAll (закрыт)

- **Severity** Medium. **Confidence** High. **Category** availability и Redis. **Release Blocker** Yes.
- **File** [create_session.go](../internal/modules/auth/usecase/create_session.go#L17-L48), [create_session.lua](../internal/modules/auth/repository/redis/scripts/create_session.lua#L1-L12), [revoke_all_sessions.lua](../internal/modules/auth/repository/redis/scripts/revoke_all_sessions.lua#L1-L25), [session_index.lua](../internal/modules/auth/repository/redis/scripts/session_index.lua#L14-L21).
- **Description и preconditions** Для аккаунта нет лимита числа одновременно действующих сессий. Нужен большой индекс активных или устаревших записей. RevokeAll читает индекс целиком, проверяет владельцев и затем удаляет выбранные записи в одном скрипте.
- **Impact и evidence** Работа и промежуточный объём данных растут с индексом; синхронный Lua блокирует обработку других команд Redis на время выполнения. Удаление просроченных членов в других скриптах также зависит от их количества. Время блокировки и порог проблемной нагрузки не измерены.
- **Recommended Fix и Regression Test** Ограничить активные сессии, ввести ограниченную пакетную очистку после фиксации границы auth_version и метрики длины скриптов. Проверить верхнюю границу индекса, сохранение новых версий при пакетной очистке и задержки запросов к другим аккаунтам при обработке крупного тестового индекса.

### SA-08 — JSON-декодер допускает повторяющиеся поля

- **Severity** Low. **Confidence** High. **Category** HTTP input validation. **Release Blocker** No.
- **File** [httprequest/request.go](../internal/transport/httprequest/request.go#L12-L19), [HTTP DTO](../internal/transport/httpdto/auth_accounts.go#L32-L62).
- **Description и preconditions** При обработке JSON используется `encoding/json` с отказом на неизвестных полях и лишнем документе. Уникальность полей в объекте отдельно не проверяется.
- **Impact и evidence** Обычный декодер допускает повторное известное поле, что создаёт неоднозначность у HTTP-компонентов с другим правилом разбора. В текущем приложении нет доказательства обхода CSRF, OTP или RBAC через этот пробел.
- **Recommended Fix и Regression Test** Отклонять повторяющиеся ключи в Auth DTO. Зафиксировать `400` для повторяющихся email, challenge ID и code, при этом usecase не вызывается.

### SA-16 — Ошибки разбора конфигурации могут раскрывать данные в стартовых логах

- **Severity** Low. **Confidence** High для пути логирования. **Category** secrets и logging. **Release Blocker** No.
- **File** [config/config.go](../internal/config/config.go#L13-L18), [Config.Read](../internal/config/config.go#L34-L44), [cmd/server/main.go](../cmd/server/main.go#L25-L30), [pgx initialization](../pkg/postgres/postgres.go#L22-L36), `godotenv@v1.5.1/parser.go:103–106,189`.
- **Description и preconditions** При синтаксической ошибке в локальном env-файле библиотека может включить фрагмент входа в сообщение ошибки. Сервер логирует возвращённую ошибку старта целиком. Для влияния требуется ошибочная конфигурация и доступ к логам.
- **Impact и evidence** Фрагмент ошибочного значения или строки может быть виден оператору логов и системе их сбора. Реальные credentials не использовались и не выводились. Ошибки конфигурации не попадают в HTTP-ответы.
- **Recommended Fix и Regression Test** Возвращать безопасные сообщения по этапу и полю без исходного значения и необработанного DSN. Запустить стартер с синтетическим маркером в ошибочной конфигурации и проверить, что маркера нет в логах.

**Ремедиация SA-16.** Ошибки разбора ENV и `.env` больше не передают исходное значение в ошибку запуска. Регрессионные тесты и запуск собранного сервера с ошибочными ENV и `.env` подтвердили отсутствие синтетического маркера в диагностике. Ошибка разбора PostgreSQL DSN уже возвращается без исходной строки.

## Потенциальные риски и зависимости

### SA-03 — Различимый путь выдачи OTP при ошибке доставки и потенциальный timing signal

- **Severity** Medium. **Confidence** High для ветвления, Medium для наблюдаемости в развёртывании. **Category** account enumeration. **Release Blocker** No.
- **File** [register.go](../internal/modules/auth/usecase/register.go#L10-L22), [login.go](../internal/modules/auth/usecase/login.go#L12-L30), [restore.go](../internal/modules/auth/usecase/restore.go#L14-L33), [issue_otp.go](../internal/modules/auth/usecase/issue_otp.go#L35-L78), [HTTP error mapping](../internal/modules/auth/transport/http/errors.go#L14-L29).
- **Description и preconditions** Неподходящий сценарий возвращает нейтральный DTO. Подходящий дополнительно выполняет запись Redis и синхронную доставку. Если только этот шаг откажет, возможен `503` там, где нейтральная ветка того же endpoint возвращает успех.
- **Impact и evidence** По успешным ответам тело и заголовки одинаковой формы, кроме случайного ID; Register/Login дают 200, Restore даёт 202 независимо от пригодности внутри операции. Rate limit резервируется перед lookup, поэтому Retry-After следует бюджету, а не результату поиска. Различие во времени и надёжность классификации аккаунтов внешним наблюдателем не измерялись. Текущий LogProvider не имеет внешнего транспорта.
- **Recommended Fix и Regression Test** Согласовать обработку зависимых от пригодности ошибок перед внедрением production mail. Проверить одинаковую публичную семантику с тестовым provider при отказах и измерить распределения задержек на эквивалентных наборах запросов в изолированной среде.

### SA-06 — Compose изолирует порт хоста, Redis остаётся доверенным сервисом внутри сети

- **Severity** High. **Confidence** High для конфигурации, Medium для экспозиции конкретного развёртывания. **Category** infrastructure security. **Release Blocker** Yes.
- **File** [compose.yaml](../compose.yaml#L5-L33), [профиль API](../compose.yaml#L40-L53), [Redis client](../pkg/redis/redis.go#L5-L15), [Postgres SSL mode](../internal/config/postgres.go#L12-L19).
- **Description и preconditions** Порты опубликованы на loopback. У Redis в Compose нет серверной аутентификации, API переопределяет пароль пустым. Redis-клиент не настраивает TLS. PostgreSQL по умолчанию использует `sslmode=disable`; Compose отключает S3 TLS и передаёт серверные MinIO credentials приложению.
- **Impact и evidence** Для локальных процессов и компонентов с доступом к сети Redis граница доступа определяется сетью. Состояние OTP, CSRF, счётчиков и сессий чувствительно к чтению и изменению. Этот снимок не доказывает публичную доступность портов или компрометацию хранилища. Значения credentials не выводились.
- **Recommended Fix и Regression Test** Отдельный production-профиль с TLS, ACL, сетевой изоляцией, least privilege для PostgreSQL/MinIO и отдельными миграционными полномочиями. В тесте развёртывания проверить отказ подключения без выданных credentials и проверку сертификатов по внутренним каналам.

### Ремедиация SA-13 и SA-14

Оба finding закрыты. `govulncheck` v1.8.0 проверил исходники на Go 1.27.4 и бинарники из текущего Dockerfile на Go 1.25.14. Строка `go 1.25.5` в `go.mod`, настройки CI и Dockerfile сохранены. Docker собрал `server` и `migrate` для `linux/amd64` с `CGO_ENABLED=0`, `-trimpath` и без дополнительных build tags.

| Finding | Зависимость до → после | Затронутый пакет и первая исправленная версия | Символы из baseline проекта |
| --- | --- | --- | --- |
| SA-13 | `github.com/jackc/pgx/v5` v5.7.6 → v5.9.2 | `pgx/v5/internal/sanitize` до v5.9.2, исправление в v5.9.2 | `sanitize.SanitizeSQL` на пути из `Accounts.GetByEmail`. Advisory также перечисляет `Query.Sanitize`. [GO-2026-5004](https://pkg.go.dev/vuln/GO-2026-5004) |
| SA-14 | `golang.org/x/text` v0.27.0 → v0.41.0 | `x/text/secure/precis` до v0.41.0, исправление в v0.41.0 | `precis.Profile.Bytes` на пути создания PostgreSQL pool. [GO-2026-6629](https://pkg.go.dev/vuln/GO-2026-6629) |
| SA-14 | `golang.org/x/text` v0.27.0 → v0.41.0 | `x/text/unicode/norm` до v0.39.0, исправление в v0.39.0 | `norm.Form.Properties`, `norm.Form.Span`, `norm.Form.Transform` на пути создания PostgreSQL pool. [GO-2026-5970](https://pkg.go.dev/vuln/GO-2026-5970) |

`x/text` требует `x/sync` v0.22.0 вместо v0.16.0. Модуль pgx требует `testify` v1.11.1 вместо v1.11.0, изменение отражено в `go.sum`. Других изменений версий в `go.mod` и `go.sum` нет. Нормализация email использует `net/mail` и `strings`.

| Сканирование | Символы | Импортируемые пакеты | Модули |
| --- | ---: | ---: | ---: |
| Исходники до обновления | 3 | 10 | 38 |
| Исходники после обновления | 0 | 8 | 38 |
| Docker `server` после обновления | 12 | 12 | 33 |
| Docker `migrate` после обновления | 2 | 0 | 17 |

После обновления три целевых advisory отсутствуют во всех результатах. Сравнение сканов исходников не выявило новых advisory. По импортируемым пакетам остались GO-2026-7051, GO-2026-6824, GO-2026-5841, GO-2026-5777, GO-2026-5775, GO-2026-5774, GO-2026-5026 и GO-2026-4316 без найденного вызывающего пути.

Предыдущий binary scan Go 1.25.14 выявил отдельный блокер production-релиза. Для `server` сканер нашёл символы по GO-2026-7052, GO-2026-7039, GO-2026-7037, GO-2026-6859, GO-2026-6809, GO-2026-6617, GO-2026-6613, GO-2026-6612, GO-2026-6611, GO-2026-6608, GO-2026-6607 и GO-2026-6603. Для `migrate` найдены GO-2026-6809 и GO-2026-6607. Binary scan проверяет наличие символов и не восстанавливает вызывающие пути. Для закрытия блокера требуется отдельное обновление production toolchain и повторное сканирование.

`go mod tidy`, `go mod verify`, `git diff --check`, `make fmt-check`, `go vet ./...`, race suite и `make test-e2e` прошли. Полный race-прогон с PostgreSQL и Redis — 679 прошли, 0 упали, 0 пропущены. Прогон покрыл пул, транзакции, Accounts и Users repositories, обработку PostgreSQL-ошибок, UUID и nullable-поля.

### Стандартная библиотека Go в production-сборке

На момент повторной проверки Go поддерживал ветки 1.26 и 1.27. Минимальный поддерживаемый релиз, закрывающий все 12 advisory из предыдущего binary scan, — Go 1.26.12. Go 1.27.5 содержит те же исправления. [Поддерживаемые релизы Go](https://go.dev/dl/)

| Первая исправленная версия в Go 1.26 | Advisory из предыдущего скана |
| --- | --- |
| 1.26.12 | [GO-2026-7052](https://pkg.go.dev/vuln/GO-2026-7052), [GO-2026-7039](https://pkg.go.dev/vuln/GO-2026-7039), [GO-2026-7037](https://pkg.go.dev/vuln/GO-2026-7037) |
| 1.26.11 | [GO-2026-6859](https://pkg.go.dev/vuln/GO-2026-6859) |
| 1.26.10 | [GO-2026-6809](https://pkg.go.dev/vuln/GO-2026-6809) |
| 1.26.9 | [GO-2026-6617](https://pkg.go.dev/vuln/GO-2026-6617), [GO-2026-6613](https://pkg.go.dev/vuln/GO-2026-6613), [GO-2026-6612](https://pkg.go.dev/vuln/GO-2026-6612), [GO-2026-6611](https://pkg.go.dev/vuln/GO-2026-6611), [GO-2026-6608](https://pkg.go.dev/vuln/GO-2026-6608), [GO-2026-6607](https://pkg.go.dev/vuln/GO-2026-6607), [GO-2026-6603](https://pkg.go.dev/vuln/GO-2026-6603) |

Docker builder и GitHub Actions закреплены на Go 1.26.12 с `GOTOOLCHAIN=local`. Минимум модуля `go 1.25.5` сохранён.

`go version -m` подтвердил Go 1.26.12 для обоих Docker-бинарников (`linux/amd64`, `CGO_ENABLED=0`, `-trimpath`). Повторные сканы `govulncheck` v1.8.0 завершились с кодом 0.

| Скан после обновления | Найденные затронутые символы | Пакеты | Модули |
| --- | ---: | ---: | ---: |
| Исходники на Go 1.26.12 | 0 | 8 | 38 |
| Docker `server` | 0 | 8 | 37 |
| Docker `migrate` | 0 | 0 | 0 |

Блокер Go stdlib закрыт. В отчётах исходников и `server` пять ID из таблицы сохранились только в записях для отдельного модуля `golang.org/x/net` v0.42.0: GO-2026-7052, GO-2026-6617, GO-2026-6612, GO-2026-6611 и GO-2026-6603. Остальные блокеры проекта — SA-06 и SA-07.

На Go 1.26.12 прошли `make lint`, `go vet ./...`, `go mod verify`, базовый race-прогон (598 прошли, 9 пропущены), полный race-прогон с PostgreSQL и Redis (679 прошли, 0 упали, 0 пропущены) и `make test-e2e`. Docker build и smoke test прошли. `migrate up` применил миграции к временной PostgreSQL, `server` ответил на `/health/live` и `/health/ready`, экспорт OpenAPI содержал маршрут Auth.


### SA-13 — Уязвимая версия pgx (закрыт)

- **Severity** High. **Confidence** High для зависимости и достижимого символа, Low для HTTP-эксплуатации в SLOY. **Category** dependency security. **Release Blocker** Yes.
- **File** [go.mod](../go.mod#L10), [Accounts repository](../internal/modules/accounts/repository/postgres.go#L96-L104), [get_by_email.sql](../internal/modules/accounts/repository/sql/get_by_email.sql#L1-L3).
- **Description и preconditions** `govulncheck` сообщил GO-2026-5004 в pgx v5.7.6. Advisory применим при нестандартном simple protocol и специфической форме SQL. В проверенных запросах Accounts используются статические параметризованные шаблоны, уязвимая форма SQL не найдена. Производственный DSN не проверен.
- **Impact и evidence** Reachable trace до санитайзера pgx подтверждён инструментом. SQL injection через HTTP SLOY не подтверждён. [GO-2026-5004](https://pkg.go.dev/vuln/GO-2026-5004)
- **Recommended Fix и Regression Test** Обновить pgx до v5.9.2 или выше после согласования. Зафиксировать разрешённый режим соединения в production. Перепроверить параметры в запросах Accounts, PostgreSQL integration и govulncheck.

### SA-14 — Два advisory в golang.org/x/text (закрыт)

- **Severity** Medium. **Confidence** High для версии и symbol reachability, Low для управляемости входа клиентом HTTP. **Category** dependency security и availability. **Release Blocker** Yes.
- **File** [go.mod](../go.mod#L41), [pkg/postgres/postgres.go](../pkg/postgres/postgres.go#L28-L36).
- **Description и preconditions** GO-2026-6629 и GO-2026-5970 обнаружены в v0.27.0 на пути через pgx. Advisory требуют специальных условий обработки входных данных.
- **Impact и evidence** Возможны panic или зависание при выполнении условий advisory. Инструмент нашёл вызовы из пути создания PostgreSQL pool. Доступность условий из публичных запросов Auth не подтверждена. [GO-2026-6629](https://pkg.go.dev/vuln/GO-2026-6629), [GO-2026-5970](https://pkg.go.dev/vuln/GO-2026-5970)
- **Recommended Fix и Regression Test** Согласованно поднять x/text до v0.41.0 или выше и проверить минимальную версию Go. Перезапустить сканер, PostgreSQL startup и integration тесты на целевом toolchain.

### SA-15 — Повреждённые Redis-данные прерывают часть операций, rollback Lua отсутствует

- **Severity** Low. **Confidence** High для поведения кода. **Category** storage robustness. **Release Blocker** No.
- **File** [verify_otp.lua](../internal/modules/auth/repository/redis/scripts/verify_otp.lua#L18-L36), [reserve_otp.lua](../internal/modules/auth/repository/redis/scripts/reserve_otp.lua#L1-L23), [session_index.lua](../internal/modules/auth/repository/redis/scripts/session_index.lua#L6-L21), [create_session.lua](../internal/modules/auth/repository/redis/scripts/create_session.lua#L4-L11).
- **Description и preconditions** Нужны повреждённые значения, неправильные типы ключей, нестандартные права Redis или внутренний сбой исполнения. Verify OTP предполагает наличие числовых полей и хеша после проверки назначения. Некоторые проверки индекса проверяют верхнюю запись, а не все поля.
- **Impact и evidence** Неверные типы и неполные записи могут дать 5xx без выдачи доступа. Runtime error в Lua не откатывает уже выполненные записи. Состояние после ошибок отдельных команд не подтверждено fault injection. Случай обычного неверного OTP проходит отдельную ветку без выдачи сессии.
- **Recommended Fix и Regression Test** Валидировать обязательные поля, размеры и типы до первой записи, проверять сценарии отказа Redis ACL, несовместимых ключей и ошибок исполнения. Тест должен проверять остаточные данные и отказ аутентификации, а не только HTTP-статус. [Redis scripting](https://redis.io/docs/latest/develop/programmability/eval-intro/)

## Архитектурные компромиссы

**Ремедиация SA-04.** Lua ограничивает выдачу 10 сессиями на аккаунт по умолчанию и вытесняет их по `created_at`. Delete и Anonymization выполняют один batch очистки на вызов: до 100 членов индекса по умолчанию, до 500 при максимальной конфигурации. Физически удаляются только записи до зафиксированной границы `auth_version`, отсутствующие и недействительные legacy-записи. Restore опирается на атомарное повышение версии в PostgreSQL. Новые версии переживают запоздавший batch, а остаток старых сессий больше не даёт доступ и истекает по TTL.

Регрессии с Redis проверили 11-ю сессию, сохранение порядка после Refresh, конкурентную выдачу, TTL, повторные batches и индекс из 1000 старых записей. При batch 100 первый и второй вызовы удалили по 99 старых hash, сохранив более новую сессию в начале индекса. PostgreSQL/Redis-прогон проверил Delete, Restore, конкурентный Refresh и запоздавшую очистку. Полный race-прогон — 684 прошли, 0 упали, 0 пропущены. `make lint`, `go vet ./...`, `git diff --check` и `make test-e2e` прошли. Тесты проверяют предел обработанных записей. Задержка при production-нагрузке отдельно не измерялась.

### SA-05 — Sliding expiration без абсолютного срока

- **Severity** Medium. **Confidence** High. **Category** session policy. **Release Blocker** No.
- **File** [config/auth.go](../internal/config/auth.go#L23-L25), [refresh.go](../internal/modules/auth/usecase/refresh.go#L61-L105), [rotate_session.lua](../internal/modules/auth/repository/redis/scripts/rotate_session.lua#L34-L39).
- **Description и preconditions** Пока пользователь или владелец действующих refresh и CSRF регулярно ротирует сессию, дедлайн сдвигается. Нет абсолютного срока от первоначального создания.
- **Impact и evidence** Долгоживущий доступ ограничен отзывом и изменением auth_version, но не общим сроком жизни. Один украденный устаревший refresh не даёт бесконечного доступа после штатной ротации.
- **Recommended Fix и Regression Test** Добавить максимальный срок от исходного `created_at` и повторную аутентификацию для рискованных операций. Проверить достижение границы при последовательных refresh.

### SA-09 — Strict rotation и порядок сетевых ответов

- **Severity** Low. **Confidence** High для семантики, Medium для реального браузерного порядка доставки. **Category** session availability. **Release Blocker** No.
- **File** [rotate_session.lua](../internal/modules/auth/repository/redis/scripts/rotate_session.lua#L20-L39), [refresh.go](../internal/modules/auth/usecase/refresh.go#L81-L105), [session.go](../internal/modules/auth/transport/http/session.go#L12-L39), [logout.go](../internal/modules/auth/usecase/logout.go#L36-L59).
- **Description и preconditions** Потеря HTTP-ответа после успешной ротации оставляет клиенту старую cookie. Потеря ответа Redis создаёт неоднозначность исполнения. При нескольких вкладках запросы и ответы могут прийти в разном порядке, в том числе запоздавший успешный Logout после нового входа.
- **Impact и evidence** Повтор старого refresh с корректным CSRF отзывает соответствующую сессию. При неожиданной ошибке rotation сервер пытается отозвать сессию. Ошибки refresh не очищают cookies. Успешный Logout может очистить cookies, выданные более новой операцией; это риск повторного входа, не продления чужого доступа. Lua проверяет CSRF до ветки отзыва на mismatch.
- **Recommended Fix и Regression Test** Сериализовать refresh и завершение сессии между вкладками, определить UX повторного входа при неоднозначном результате. Проверить потерю ответа после записи Redis и запоздавшее применение Set-Cookie. Не вводить окно повторного использования без отдельного анализа replay. [RFC 9700 §4.14](https://www.rfc-editor.org/rfc/rfc9700.html#section-4.14)

## Технический долг и эксплуатационные ограничения

### SA-07 — Production Mail Provider отсутствует

- **Severity** High. **Confidence** High. **Category** operational availability. **Release Blocker** Yes.
- **File** [app/mail.go](../internal/app/mail.go#L12-L17), [config/mail.go](../internal/config/mail.go#L12-L20), [app startup](../internal/app/app.go#L34-L39).
- **Description и preconditions** Запуск с production-конфигурацией. Конфигурация запрещает LogProvider вне development/test; Composition Root умеет создавать только LogProvider.
- **Impact и evidence** При production приложение не доходит до запуска HTTP. Переключение среды на development ради доставки раскроет OTP в логах и уберёт проверку обязательного Secure.
- **Recommended Fix и Regression Test** Реализовать production-провайдер, секреты и доставку без записи OTP в логи. Проверить реальный production startup, ошибки доставки, нейтральность внешних ответов и отсутствие plaintext OTP в логах.

### SA-10 — Development LogProvider содержит OTP и адрес получателя

- **Severity** Medium. **Confidence** High. **Category** development security и privacy. **Release Blocker** No.
- **File** [pkg/mail/mail.go](../pkg/mail/mail.go#L22-L27), [auth mail template](../internal/modules/auth/mail/otp.go#L23-L41), [app/mail.go](../internal/app/mail.go#L12-L17), [default APP_ENV](../internal/config/config.go#L21-L24).
- **Description и preconditions** В development/test содержимое письма и адрес логируются. Риск требует доступа к журналам и применимости OTP в контексте соответствующего challenge. Если среда не задана, используется development.
- **Impact и evidence** OTP и email попадают в локальный лог и могут попасть во внешний сборщик. Тестовый E2E использует ровно этот вывод для перехвата писем в памяти. В production этот провайдер не запускается.
- **Recommended Fix и Regression Test** Изолировать тестовую почту от общих логов, явно задавать среду развёртывания. Проверить, что production не пишет OTP даже при ошибке доставки, а тестовые логи не экспортируются.

### SA-11 — Анонимизация Accounts не удаляет все связанные персональные данные

- **Severity** Medium. **Confidence** High. **Category** privacy и retention. **Release Blocker** No, при отсутствии обещания полного удаления и наличии согласованной политики хранения.
- **File** [Accounts Anonymize](../internal/modules/accounts/usecase/anonymize.go#L48-L76), [Orders](../migrations/20261221201318_sloy_orders.sql#L2-L37), [Chat](../migrations/20261221201319_sloy_chat.sql#L15-L53), [Images](../migrations/20261221201316_sloy_images.sql#L2-L17).
- **Description и preconditions** Анонимизация освобождает email и удаляет профиль Users. Операция не очищает Redis Basket, MinIO, контакты и адреса в заказах, содержимое и вложения Chat.
- **Impact и evidence** Данные сохраняются после анонимизации аккаунта. Исторические связи привязаны к прежнему UUID; новая регистрация не получает прежнюю историю по email. Это риск хранения, а не доказанная утечка.
- **Recommended Fix и Regression Test** Определить правила хранения и обработки отдельных полей, реализовать очистку только для данных с подтверждённым владельцем. Проверить сохранение необходимых ссылок и удаление данных, подпадающих под политику.

### SA-12 — Отзыв после PostgreSQL COMMIT остаётся best-effort

- **Severity** Low. **Confidence** High. **Category** operational consistency. **Release Blocker** No.
- **File** [confirm_delete.go](../internal/modules/auth/usecase/confirm_delete.go#L53-L62), [anonymize.go](../internal/modules/accounts/usecase/anonymize.go#L67-L76), [worker](../internal/modules/accounts/worker/anonymization.go#L52-L78), [проверка auth_version](../internal/modules/auth/usecase/authenticate.go#L64-L87).
- **Description и preconditions** Redis недоступен или процесс завершается после COMMIT. Код не ставит повторный отзыв в устойчивую очередь.
- **Impact и evidence** Ключи старых сессий могут сохраниться до TTL. Удалённый аккаунт и несовпадающая версия отклоняются при аутентификации, включая после Restore. Это остаточные данные, а не подтверждённая активация старой сессии.
- **Recommended Fix и Regression Test** При необходимости добавить устойчивую повторную очистку с версионной границей и наблюдаемостью. Проверить остановку процесса после COMMIT, восстановление очистки и сохранение более новых сессий.

## Результаты контрольных проверок

| Область | Результат |
| --- | --- |
| Генерация OTP и хранение | `crypto/rand`, rejection sampling для равномерных шести цифр, отдельный OTP key и HMAC-SHA256 с ID challenge. Redis хранит хеш, email, назначение, привязки и TTL; открытый OTP есть в почтовом сообщении, не в Redis. Код проверяется и потребляется атомарно. Delete OTP связан с аккаунтом, сессией и версией; public Verify его не принимает. [Генератор](../internal/modules/auth/otp/generator.go#L11-L31), [HMAC](../internal/modules/auth/otp/hasher.go#L18-L32), [Redis OTP](../internal/modules/auth/repository/redis/scripts/verify_otp.lua#L1-L36) |
| Нормализация и лимиты | ASCII, trim и lower-case до резервирования. Общие cooldown и счётчик email обновляются в Lua. Retry-After округляется вверх, приложение не продолжает выдачу после ошибки лимитера. Заголовки X-Forwarded-For не участвуют. Риски независимых бюджетов, адреса прокси и нескольких challenge описаны отдельно. [Нормализация](../internal/modules/auth/usecase/issue_otp.go#L17-L32), [Retry-After](../internal/transport/httpresponse/json.go#L29-L36) |
| JWT | Приложение использует библиотечную проверку подписи с allowlist HS256, отдельные access/refresh ключи, обязательные exp, iat, issuer и audience, проверку nbf при наличии. Manager проверяет тип, UUID sub и sid, ненулевой jti для refresh и допустимую роль для access. Срок exp позже iat. Claims применяются после проверки; в текущих маршрутах типы JWT не взаимозаменяемы. Конфиг проверяет длину и различие секретов, реальную энтропию обеспечивает их генерация. [Проверка JWT](../pkg/jwt/jwt.go#L23-L60), [Claims](../internal/modules/auth/token/claims.go#L18-L29), [Manager](../internal/modules/auth/token/manager.go#L73-L112) |
| Сессии и CSRF | SessionID генерируется случайным UUID, CSRF — из 32 случайных байт. Refresh хранится как хеш. Сверяются владелец, версия, TTL и состояние аккаунта. Refresh и Logout используют refresh cookie и CSRF; Go и Lua сравнивают секреты без раннего выхода по содержимому. GET CSRF через refresh проверяет текущий хеш, аккаунт и сессию; отозванной сессии токен не выдаётся. [Сессия](../internal/modules/auth/usecase/create_session.go#L17-L48), [CSRF](../internal/modules/auth/usecase/csrf.go#L14-L72), [Lua comparison](../internal/modules/auth/repository/redis/scripts/session_index.lua#L24-L30) |
| Cookie и HTTP | Jwt cookies HttpOnly, host-only и имеют отдельные Path. Secure обязателен в production и при SameSite=None. Expires и Max-Age выводятся из JWT exp; SetTokens сначала проверяет оба значения. Дубликаты cookie отвергаются, JWT только в cookie, Auth/Accounts HTTP-ответы помечены no-store. Тело JSON ограничено 4096 байтами, неизвестные поля и лишний документ отклоняются. Есть стандартные HTTP timeouts и Recoverer, отдельного execution deadline для каждого маршрута нет. [Cookie Manager](../internal/transport/http/cookies/manager.go#L35-L125), [JSON](../internal/transport/httprequest/request.go#L12-L28), [HTTP server](../internal/app/router.go#L17-L60) |
| State-changing routes | Register, Login, Verify, Restore требуют Origin и JSON. Refresh и Logout требуют Origin и CSRF, Authenticate им не нужен. RequestDelete и ConfirmDelete требуют Origin, Authenticate, роль customer/admin и CSRF, ConfirmDelete также требует JSON. Правила JSON не отменяют CSRF. Origin сравнивается по точному значению scheme/host/port, null и отсутствие обоих заголовков отклоняются. Referer применяется только без Origin; Host и proxy headers не используются. Credentialed wildcard CORS в проверенном сервере отсутствует. [Router](../internal/app/router.go#L31-L47), [Origin](../internal/transport/http/middleware/origin.go#L12-L59), [Auth routes](../internal/modules/auth/transport/http/routes.go#L8-L16), [Accounts routes](../internal/modules/accounts/transport/http/routes.go#L8-L16), [OWASP CSRF](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html) |
| RBAC и IDOR | AccountID и SessionID берутся из Principal после проверки middleware. Актуальная роль читается из PostgreSQL. Публичный payload не задаёт роль или целевой AccountID; регистрация проверяет роль customer. Blocked, deleted, anonymized и ошибка хранилища не дают защищённый доступ. В проанализированных маршрутах Auth/Accounts не найден путь самоназначения admin или IDOR. [Authenticate](../internal/modules/auth/usecase/authenticate.go#L44-L87), [Me](../internal/modules/accounts/transport/http/me.go#L14-L26), [ConfirmDelete handler](../internal/modules/accounts/transport/http/confirm_delete.go#L13-L31), [Register transaction](../internal/modules/auth/usecase/verify.go#L56-L81) |
| Lifecycle, PostgreSQL и гонки | Уникальность email контролирует PostgreSQL, профиль создаётся с аккаунтом в одной транзакции. Анонимизация блокирует строку и удаляет профиль в транзакции. Redis-отзыв выполняется вне PostgreSQL transaction; операции MinIO внутри них отсутствуют. SoftDelete/Restore требуют ожидаемую версию в UPDATE. Если старый Login OTP прочитан до удаления, но аккаунт перечитан после Restore, версия challenge уже не подходит. Если прочитан старый снимок, createSession сохраняет его версию и повторно её сверяет; аутентификация тоже требует совпадения. Старый ConfirmDelete передаёт версию в SQL, старый Restore — версию challenge. Старая операция не получает новую версию. [Verify](../internal/modules/auth/usecase/verify.go#L33-L53), [createSession](../internal/modules/auth/usecase/create_session.go#L46-L62), [SoftDelete SQL](../internal/modules/accounts/repository/sql/soft_delete.sql#L1-L4), [Restore SQL](../internal/modules/accounts/repository/sql/restore.sql#L1-L4), [Transaction Manager](../pkg/postgres/tx.go) |
| Логи и Git | Штатный HTTP-слой не логирует тела Auth запросов или заголовки Cookie/Set-Cookie. Тип Secret редактирует slog/форматирование; обёрнутые ошибки проверялись с учётом их выводимых полей. Есть структурный журнал ошибок отзыва с ID аккаунта. Точечный поиск характерных ключей в отслеживаемых файлах и имён .env/key/pem в доступной истории не обнаружил совпадений; это не полный secret scan и не проверка действующих секретов. `.env` исключён из Git и Docker build context. Подробности об исключениях в SA-10 и SA-16. [Секреты](../internal/modules/auth/domain/secret.go), [ConfirmDelete logging](../internal/modules/auth/usecase/confirm_delete.go#L57-L61), [Docker exclusions](../.dockerignore) |

### Проверка Lua

Проверены все девять скриптов.

| Скрипт | Граница и наблюдение |
| --- | --- |
| `reserve_otp` | Читает TTL и проверяет лимиты до записи; счётчики имеют фиксированное окно. IP key передаётся только при включённом IP-лимите. |
| `create_otp` | Проверяет коллизию и дедлайн; TTL ограничен дедлайном challenge и заданной длительностью. |
| `verify_otp` | Проверяет назначение, привязку, TTL и бюджет; увеличивает счётчик либо удаляет ключ за один вызов. |
| `create_session` | Проверяет коллизию, дедлайн и индекс; записывает hash, TTL и член индекса. Верхней границы числа членов нет. |
| `rotate_session` | Проверяет владельца, версию, числовые поля и CSRF до обновления или отзыва. Сверка версии строковая, без потери точности Lua number. |
| `revoke_authenticated_session` | Повторно проверяет владельца, срок, CSRF и текущий hash перед удалением. Отсутствие сессии обрабатывается идемпотентно. |
| `revoke_session` | Проверяет владельца до удаления и поддерживает индекс. |
| `revoke_all_sessions` | Проверяет владельцев перед удалением, сохраняет более новые версии; полный проход синхронный. Отсутствующий индекс даёт пустой результат и не ищет записи по всей базе. |
| `session_index` | Общие проверки и очистка по сроку, TTL индекса привязан к максимальному сроку членов. Ошибку между несколькими командами Redis не откатывает. |

## Инструменты и непроверенные сценарии

- Контрольный прогон с `SLOY_MIGRATION_TEST=1`, `SLOY_REDIS_TEST=1`, `SLOY_E2E_TEST=1`, `-race -count=1`: **644 passed, 0 failed, 0 skipped**, включая сценарии PostgreSQL/Redis и HTTP E2E. Показатели покрытия 84,8% Auth и 89,6% Accounts относятся к [предыдущему полному прогону с coverage](auth-accounts-test-report.md).
- `govulncheck` v1.8.0 запущен через `go run …@v1.8.0 ./...` отдельно от зависимостей проекта. Сканер завершился со статусом 3 и сообщил 3 advisory с достижимыми символами из 2 модулей. Дополнительно он указал 10 в импортируемых пакетах и 38 в требуемых модулях без показанного вызывающего пути. Прогон выполнен на локальном Go 1.27.4; Dockerfile собирает через Go 1.25, поэтому production-артефакт и контейнерные образы требуют отдельного скана. [Go Vulnerability Management](https://go.dev/doc/security/vuln/)
- Не измерялись timing-различия успешных веток, устойчивость под большой нагрузкой, потеря Redis/HTTP-ответа после фактического исполнения команды, поведение реального production mail и порядок ответов нескольких вкладок в настоящем браузере. Входные данные для advisory и сценарии эксплуатации не воспроизводились.
- Не проверены реальные ACL, сетевые политики, TLS termination и политики хранения журналов production. Проверка репозитория не подтверждает отсутствие исторических секретов произвольного формата. Архитектура с email OTP не заявляет соответствие уровням аутентификации NIST. [NIST SP 800-63B-4](https://pages.nist.gov/800-63-4/sp800-63b.html)

## Очерёдность исправлений

1. Закрыть блокеры выдачи и Verify OTP, определить production-профиль хранения, доверенный proxy и почтовый провайдер.
2. Обновить pgx и x/text после согласования. Повторить скан на точном production toolchain и проверяемом образе.
3. Ограничить число сессий и длительность Redis-операций. Проверить guardrails и задержки под контролируемой нагрузкой.
4. Уточнить политику resend, проверить нейтральность с реальным провайдером и оценить timing, затем закрыть требования по хранению данных, журналам и внешней очистке.
