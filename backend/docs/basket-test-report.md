# Basket Integration & E2E · 27.9

## Scope and baseline

Branch `feature/basket`, baseline HEAD `4f5c5499ca189eb7e8240528b529cd2ec437d2dc`, with the stage 27.9 test changes in the working tree. Five Basket endpoints are registered. OpenAPI contains 31 API operations and two health routes.

Linux x86-64, Go and gofmt 1.26.12. Disposable Docker services used PostgreSQL **18.7**, Redis **7.4.12**, and Silo **RELEASE.2026-12-16T00-00-00Z** pinned at `sha256:e4c99e238f95c277084ff4ea3d1767cda5cd53739d1405d86f5bb6cfa5022d8f`. PostgreSQL applied all project migrations through `20261230102037`. The TLS httptest server uses the production composition root and chi router. Customers and admin use Email OTP from the existing log mail fixture and independent CookieJars. Auth, CSRF, Origin, Basket and Catalog all run through their real application services. [TLS and OTP fixture](../internal/app/e2e_fixture_test.go) · [S3 fixture](../internal/app/s3_e2e_test.go)

Catalog categories, ordinary products, uploads, activation and price edits use the existing admin HTTP fixtures. Direct SQL sets the fixture admin role, seeds 51 valid products for cardinality tests, sets legacy visibility without an image, changes account state for guard checks and backdates one deletion for anonymization. Corruption fixtures write only to disposable Basket keys. Schema constraints stayed enabled. The expired-token case uses an intentionally backdated JWT via the existing token manager. Ordinary sessions use OTP. The TTL tests shorten the key expiry through Redis and assert absolute expiry or bounded PTTL rather than wait for expiry.

## Executed commands

```bash
gofmt -w <changed Go test and fixture files>
go vet ./...
go mod verify
make ci
make test-e2e
make docs
git diff --check

SLOY_MIGRATION_TEST=1 SLOY_REDIS_TEST=1 SLOY_E2E_TEST=1 \
  go test -race -count=1 -json -coverpkg=./internal/modules/basket/... \
  -coverprofile=/tmp/sloy-279-coverage.out ./...

SLOY_E2E_TEST=1 go test -race -count=5 -json \
  -run '^(TestBasketHTTPE2E|TestBasketHTTPFaultE2E)$/^(revision_conflicts|concurrent_mutations|Redis_response_loss|Catalog_failure_after_commit)$' \
  ./internal/app

SLOY_REDIS_TEST=1 go test -race -count=5 -json \
  -run '^TestRedis(LostReplyEmptyABA|Concurrency)$' \
  ./internal/modules/basket/repository
```

`make ci` passed, including formatting, vet, full default race run, builds, and lint with 0 findings. That target skips integrations behind opt-in flags by default. The full flagged run below executed those integrations, including Basket HTTP E2E and the existing Catalog, Auth/Accounts, Users and Images suites. The unmodified `make test-e2e` target passed for its existing Auth/Accounts, Catalog and Images/S3 selection. The two Basket HTTP E2E suites are covered by the full flagged run and the targeted repeat command.

## Results

| Run | Passed top-level | Passed subtests | Failed | Skipped |
|---|---:|---:|---:|---:|
| Full instrumented backend race run | 216 | 1261 | 0 | 0 |
| Basket HTTP E2E, subset of full run | 2 | 26 | 0 | 0 |
| Five targeted HTTP repetitions, execution counts | 10 | 45 | 0 | 0 |
| Five Redis concurrency and reply-loss repetitions, execution counts | 10 | 45 | 0 | 0 |

Counts are Go JSON test events with a test name. Package events and commands that intentionally select a subset are excluded from full-suite counts. The E2E subset is included in the full totals. Repetitions are separate execution counts. The full race run took about 69 seconds. No race detector findings were reported.

## Requirements and evidence

| Area | Result | Evidence |
|---|---|---|
| Lifecycle and DTO | Passed | Empty read, first and subsequent Add, absolute Set, two-stage Remove, Clear, and explicit Add after Clear. On each transition assert DTO, revision, quantities, price, checkout state, Redis fields and no-store. |
| CAS and TTL | Passed | Stale Add/Set/Remove/Clear including no-op and missing position, empty-vs-existing preconditions, refresh on change, exact preserved expiration on rejected writes and reads, real expiry/recreation. |
| Concurrency | Passed | Barrier starts real TLS requests from two sessions. Add/Add, Set/Set, Add/Remove, Add/Clear and two first Adds check one success, one conflict and a final view matching the winning response. |
| Account isolation | Passed | Independent carts and TTLs, rejected owner body/query/path and ignored owner header. Separate sessions share Basket, logout preserves it, restore retains the key, re-registration gets a new UUID and empty Basket. |
| Auth and mutation guards | Passed | All routes reject missing/invalid/expired access, revoked session, blocked and deleted accounts. Four mutations verify missing, wrong and foreign CSRF, missing or untrusted/invalid Origin, and allowed Referer. No rejected request changes Redis. |
| Limits and monetary boundaries | Passed | Quantity rejects values outside 1–99 and non-integers. Fifty lines and quantity 4950 are accepted, fifty-first line rejected, existing line increment still allowed. Exact JSON integer maximum, line/subtotal overflow, combined blockers and subsequent edits verified. |
| Catalog parity and updates | Passed | Public detail and Basket agree for active/missing/inactive rows, disabled categories and ancestors, image-less product, and multiple memberships. Current price, title, unit and main image update without Redis write. Existing SQL parity suite also covers private, pending, deleted, unsupported MIME and oversized galleries. |
| Corruption | Passed | Eight malformed Redis cases return sanitized `basket_corrupted`, preserving the raw key and expiry. |
| Orders and account contracts | Passed | Direct calls exercise independent snapshot ownership, stale/empty rejection, conditional cleanup outcomes and failure, plus repeated internal account Delete. |
| External production load and automatic anonymization cleanup | Not tested | No production services used. Accounts has no automatic Basket cleanup wiring. |

[Lifecycle and fixtures](../internal/app/basket_e2e_test.go) · [HTTP scenarios](../internal/app/basket_scenarios_e2e_test.go) · [Catalog parity](../internal/modules/catalog/repository/tests/available_products_test.go)

## Fault injection

- A shared Redis command hook returns a connection failure at Auth session lookup. After Auth succeeds, the same test injects failure on Basket's read script and verifies the distinct 503 envelope. This checks the dependency boundary inside a real router and is not a service shutdown experiment.
- PostgreSQL account lookup is made to fail with a temporary column rename in the disposable database. For the Catalog case, an after-command hook runs once after a real Redis write and renames a Catalog column. The response reports `basket_mutation_committed_view_unavailable`. A read while Catalog is broken reports `basket_catalog_unavailable`. After schema restoration GET returns the committed revision and exactly one increment. The typed `CommittedError` revision and cause are also checked in the Basket/Catalog integration test.
- Shared test-only TCP connection hook drops the Redis EVALSHA acknowledgement after observing the committed state through an independent client. HTTP returns `basket_mutation_outcome_unknown`. Independent GET verifies one increment. Repository tests separately cover warm EVALSHA and cold NOSCRIPT → EVAL with concurrent Clear, proving no replay after reaching the empty state again.
- A TLS test server runs the original router to completion and closes the HTTP socket before writing the captured response. Reconnected GET observes the committed revision and quantity. This schedule is separate from Redis response loss.

**Retry safety blocker remains closed** for the tested standalone Redis topology and the dedicated mutation client. Explicit submission with `empty` after Clear remains valid. HTTP delivery and mutation outcome are distinct. Exactly-once is not a contract. [HTTP fault tests](../internal/app/basket_failures_e2e_test.go) · [Redis test](../internal/modules/basket/repository/redis_fault_test.go) · [Shared fault hook](../internal/testutil/redis_reply.go)

## Statement coverage

Merged Go coverage from the full flagged race run, counting unique statement blocks across all test binaries.

| Basket package | Covered / total | Coverage |
|---|---:|---:|
| domain | 29 / 29 | 100.0% |
| repository | 105 / 116 | 90.5% |
| usecase | 151 / 157 | 96.2% |
| transport/http | 158 / 167 | 94.6% |
| **Total** | **443 / 469** | **94.5%** |

Go statement coverage does not instrument Lua branches. Redis integration outcomes and deterministic network faults provide separate evidence for script behavior.

## OpenAPI, defects and remaining work

Repeated `make docs` produced the same SHA-256, `7b4b8c92ebc1017b29df2e6d3ff1b6f4cd5b144e898e71e2d80ea2459018c585`, matching HEAD. Operations and shared components, migrations, dependencies, frontend and CI were preserved. No production defect was reproduced in the covered scenarios. Test-fixture compilation issues during development were corrected before verification.

Orders and Accounts remain future consumers of the internal Basket contracts. Anonymization leaves the old key until internal deletion or TTL expiration, and re-registration does not see it. Strict cleanup durability and the entry-time authorization race remain outside this stage. Production topology, resource limits and security review are separate tasks. [API semantics](basket-api.md) · [Basket architecture](basket-architecture.md)

## Remediation regression · 27.10.1

The 27.9 baseline above is preserved. Added small corrupted Hash cases, a Catalog legacy-title/visibility test, safe logging coverage and operation-specific OpenAPI assertions. Guard fixtures restore state through scoped, timed cleanup. The full opt-in race suite passed with 217 tests and 1290 subtests, 0 failed and 0 skipped. The repeated Redis and HTTP fault suites passed five runs each. [Remediation verification](basket-audit-remediation.md#verification)
