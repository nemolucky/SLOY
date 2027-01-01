# Basket Final Verification · 27.11

## Repository and scope

Branch `feature/basket`, tested HEAD `84f04304bf853319b6aaaab1d830233c73000ccd`. Local main, origin/main, remote main observed via `git ls-remote` and merge base all point to `fd4f6b7b1e86f5d34aeadb6cc606fcb2fdd28e06`. Main is an ancestor. The branch starts 11 commits ahead and 0 behind, with a clean index and working tree. This stage adds this report and updates the README. GitHub CI on a PR was not checked.

Committed delta against main covers 67 paths, +8,168/−318 lines. Production Go and Lua account for +1,596/−104, Go tests and test fixtures for +3,664/−123. The remainder is documentation and generated OpenAPI. The branch adds zero dependencies, migrations, environment settings or CI changes. The adjacent changes are Catalog projection, app and shared client wiring, OpenAPI, and reuse of the disposable Redis fixture in Auth tests. The diff review found no unrelated production changes, debug output, abandoned Basket scaffold or accidental generated files. The existing local backend .env is Git-ignored and was outside the branch diff.

Reviewed the repository instructions, Go guide, and the Basket analysis, architecture, API, verification, audit, code review and remediation reports. Analysis and original audit preserve their historical snapshots. The remediation and this report record later behavior. [Approved architecture](basket-architecture.md) · [HTTP contract](basket-api.md) · [Remediation](basket-audit-remediation.md)

## Architecture and invariants

| Boundary | Implementation and evidence |
|---|---|
| Domain | Basket, Item, Snapshot, Mutation, CleanupResult and sentinel errors. UUID and quantity bounds, maximum 50 distinct items, 99 each and 4,950 total. Snapshot copies its slice. No HTTP or Redis SDK imports. |
| UseCase | Concrete constructor accepts consumer-owned Repository and CatalogReader. Public view operations, checked integer kopeck arithmetic up to 2^53−1, deterministic checkout blockers, and internal snapshot/cleanup methods. No concrete Redis repository, Redis SDK or SQL dependency. |
| Redis | One Hash per account under a canonical UUID key. Embedded Lua checks state and CAS before no-op or expected writes. Successful mutations return the resulting snapshot from the same script. The 30-day TTL renews on effective writes. Reads, no-ops and validation failures preserve expiry. Final removal and Clear delete the key. |
| Catalog | App maps Catalog's batch contract to Basket's projection. One parameterized PostgreSQL statement uses the shared public visibility predicate and deterministic main image expression. Input is bounded, with zero S3 reads and no per-item query. Missing or unavailable products remain in the Basket without restricted metadata. Catalog errors propagate. Current price, title, product/category availability can change the view independently of Redis revision and TTL. |
| Wiring | Production router wires the concrete handler with its narrow consumer interface. Shared startup owns the separate mutation client and closes it on startup failure and shutdown. The client has MaxRetries=-1, RESP2, one dial attempt setting, four active connections and context timeouts. Basket operations are bounded at 300 ms. Auth Redis options and the shared read client's construction match main. |

Revision is a canonical nonzero UUID for stored state. HTTP uses literal `empty` for absence. Sessions for one account share state. Separate accounts use distinct keys. Lua enforces storage invariants at the atomic boundary, while Go handles HTTP/domain validation and view arithmetic. The package graph builds acyclically. Exported application contracts include the five HTTP operations on the UseCase, the three internal operations below, Catalog's batch read, and the consumer ports and DTO/domain types used by those paths. [Domain](../internal/modules/basket/domain/basket.go) · [Lua](../internal/modules/basket/repository/scripts/basket.lua) · [Wiring](../internal/app/wiring.go) · [Catalog query](../internal/modules/catalog/repository/queries.go) · [Redis client](../pkg/redis/redis.go)

## HTTP and OpenAPI

| Method | Path | Admission |
|---|---|---|
| GET | /api/v1/basket | Access Cookie |
| POST | /api/v1/basket/items | Origin, Access Cookie, CSRF, X-Basket-Revision |
| PATCH | /api/v1/basket/items/{product_id} | Origin, Access Cookie, CSRF, X-Basket-Revision |
| DELETE | /api/v1/basket/items/{product_id} | Origin, Access Cookie, CSRF, X-Basket-Revision |
| DELETE | /api/v1/basket | Origin, Access Cookie, CSRF, X-Basket-Revision |

Principal supplies account ID. Body JSON is strict with a 1 KiB bound, and invalid revision inputs are rejected. The response uses no-store, empty arrays for empty collections and nullable values for absent totals/metadata. The 503 `basket_mutation_outcome_unknown` requires reread before another deliberate mutation. In `basket_mutation_committed_view_unavailable`, Redis has already committed and enrichment failed. [Router](../internal/app/router.go) · [HTTP tests](../internal/app/basket_routes_test.go) · [Fault E2E](../internal/app/basket_failures_e2e_test.go)

OpenAPI 3.0.3 has 31 versioned operations, including all five Basket routes, and two health operations. All 26 versioned main operations and main components are preserved. Compared with the pre-remediation revision, only GET and Clear examples differ, with all components preserved. Local references resolve. Tests check route parity, security, revision header, numeric bounds, nullable fields and reachable examples. Generation matches HEAD byte-for-byte. SHA-256 `1441a6213d33ecef890c46d8c3d015c0c98a722b2111fd5a4985140deb34642f`. [OpenAPI](openapi.json) · [Contract tests](../internal/docs/tests/docs_test.go)

## Audit remediation

| Finding | Status | Source and regression evidence | Remaining limitation |
|---|---|---|---|
| BSK-SA-01 | Deferred | Shared PostgreSQL/Redis paths in wiring and Catalog lookup. Real fixtures exercise behavior, with production capacity still unmeasured. | Ingress admission, per-account/IP budgets and dependency capacity require production rollout evidence. |
| BSK-SA-02 | Partially Fixed | Lua checks length before UUID and quantity patterns. Redis corruption and HTTP corrupted-hash cases check rejection, no repair, unchanged data/expiry and sanitized errors. | HLEN bounds cardinality. HGETALL materializes bytes first. ACL, writer ownership and import validation remain necessary. |
| BSK-SA-03 | Fixed | Catalog projects trimmed titles and reuses title normalization. Basket bounds UTF-8 to 200 runes and 800 bytes. Catalog parity E2E checks historically padded raw titles and unchanged visibility. UseCase rejects oversized projections. | Budget covers decoded title bytes. JSON encoding, item count and other fields determine total response size. Read-only legacy preflight was prepared for operational use. |
| BSK-SA-04 | Fixed | HTTP failure mapper logs static categories and server-generated request IDs. Handler tests cover sampling, redaction, status preservation and expected business failures. | One warning per second per handler can suppress individual failures. Deployment owns aggregation and dedicated client permission/pool signals. Readiness remains read-only. |
| BSK-CR-01 | Fixed | OpenAPI GET has empty, available, unavailable and overflow examples, with account-only 403. Clear shows empty success and reachable failures. Docs tests assert examples. | Examples describe route behavior. |
| BSK-CR-02 | Fixed | Domain owns Mutation and CleanupResult. Go package imports and app wiring confirm ownership. UseCase cleanup and Redis integration tests use domain types. | Redis causes and serialization remain adapter concerns. |
| BSK-CR-03 | Fixed | Guard subtests register scoped cleanup directly after successful mutation, with independent five-second context and reported cleanup errors. Catalog visibility uses dedicated fixtures. | A hard test-process termination relies on disposable service cleanup. |

[Redis regressions](../internal/modules/basket/repository/redis_integration_test.go) · [Basket E2E](../internal/app/basket_scenarios_e2e_test.go) · [Diagnostic tests](../internal/modules/basket/transport/http/handler_test.go) · [Original audit](basket-security-audit.md)

## Orders and Accounts handoff

```go
GetSnapshot(ctx context.Context, accountID, expected uuid.UUID) (domain.Snapshot, error)
ClearIfRevision(ctx context.Context, accountID, revision uuid.UUID) (domain.CleanupResult, error)
DeleteAnonymizedAccountBasket(ctx context.Context, accountID uuid.UUID) error
```

Snapshot validates nonzero IDs, rejects an empty Basket with `usecase.ErrEmptyBasket` and stale revisions with `domain.ErrRevisionConflict`. Invalid IDs return `domain.ErrInvalidArguments`. Repository failures preserve typed causes. The snapshot owns an independent copy of account ID, revision and items. Conditional cleanup returns `domain.Cleared`, `domain.AlreadyEmpty` or `domain.RevisionMismatch` on successful observation, and preserves infrastructure failures.

Orders must capture a snapshot, validate current Catalog price and availability, create the order and persist `cleanup_pending` in the PostgreSQL transaction, confirm the commit, then call ClearIfRevision with the original revision and resolve the durable cleanup obligation. Reconcile an unknown commit before cleanup. Reconcile request hash against the idempotency key. Existing uniqueness is on `(user_id, idempotency_key)` and `(user_id, basket_revision)`; `request_hash` is nonblank and Basket-origin orders require a revision. An already-empty or different Basket can resolve the obligation once the order commit is known. Redis failure preserves the obligation for retry. [UseCase](../internal/modules/basket/usecase/usecase.go) · [Orders migration](../migrations/20261221201318_sloy_orders.sql)

Accounts cleanup has a 300 ms repository timeout, succeeds on repeated deletion and can discard corrupted state. It propagates infrastructure failure. Auth rejects subsequent requests after account soft deletion, while Basket persists within TTL and is visible after restore under the same UUID. Re-registration after anonymization uses a separate UUID. Accounts worker wiring is pending. A process crash before cleanup, Redis failure or a late admitted mutation can leave or recreate a key. TTL is the current fallback. [Redis adapter](../internal/modules/basket/repository/redis.go) · [Accounts and Basket E2E](../internal/app/basket_scenarios_e2e_test.go)

## Verification

Go 1.26.12 with matching gofmt, disposable PostgreSQL 18.7, Redis 7.4.12 and both S3 implementations. The full suite uses all three opt-in flags and `go test -race -count=1 -json ./...`. Silo adds combined Basket coverage. MinIO RELEASE.2025-09-07T16-13-09Z uses a temporary external overlay changing only the pinned image, with the current signed readiness check. An initial MinIO run also passed using the older overlay, whose readiness check differed. The result below uses the rerun with only the image replaced.

| Check | Passed top-level | Passed subtests | Failed | Skipped tests |
|---|---:|---:|---:|---:|
| 27.10 baseline | 216 | 1,261 | 0 | 0 |
| Silo full race | 217 | 1,290 | 0 | 0 |
| MinIO full race | 217 | 1,290 | 0 | 0 |
| HTTP targeted five runs | 10 | 65 | 0 | 0 |
| Basket Redis package five runs | 60 | 270 | 0 | 0 |

Each full run passed 53 packages with tests. Go also marked 50 packages without test files as skipped at package level. Full suites cover Auth, Accounts, Users, Images, Catalog, Basket, shared infrastructure, app composition, middleware, migrations and OpenAPI. The remediation cases account for the increased test counts. Both runs include fresh disposable database migrations and Catalog/Orders schema compatibility checks through unchanged migration tests and the real Catalog batch tests.

Five HTTP repetitions include concurrent Add, SetQuantity, Add vs Clear, Add vs Remove, separate sessions, revision conflicts, Catalog price/title/availability parity, Redis reply loss, failed enrichment after commit and lost HTTP response. Assertions verify one CAS winner without assuming which request wins, consistent persisted state and stable classification. Redis repetitions include cold fallback, warm/cold lost replies, Clear after execution, restart and recovery. The warm fault observes one EVALSHA and zero EVAL, and the cold fault one EVALSHA plus one EVAL after NOSCRIPT. Neither replays after Clear. Raw Go JSON and coverage artifacts were kept outside the repository.

| Basket statement coverage | 27.9 | 27.11 |
|---|---:|---:|
| Domain | 100.0% | 29/29 · 100.0% |
| Repository | 90.5% | 105/116 · 90.5% |
| UseCase | 96.2% | 154/160 · 96.3% |
| HTTP transport | 94.6% | 175/184 · 95.1% |
| Total | 94.5% | 463/489 · 94.7% |

Go statement coverage does not measure Lua branches. Real Redis integration and observed command attempts supply independent evidence.

| Build and scan | Result |
|---|---|
| Formatting, vet, module verification, `make ci` | Passed. Local lint reported zero issues. |
| `make test-e2e`, `make docs`, `git diff --check` | Passed. Explicit Basket E2E coverage comes from the full and repeated runs. |
| `make docker-check`, `make docker-build` | Passed. The local API image built successfully. |
| govulncheck v1.8.0 source scan | 0 reachable, 8 imported-package matches, 37 module-only matches. Matches the previous baseline. |
| Gitleaks v8.24.2 | 0 findings in 11 commits and final working diff. Redacted offline scans, with a read-only history mount. Staged diff empty. Ignored local .env stayed outside tracked changes. |
| Migration, manifest and CI diff | Empty relative to main. No new migrations or dependencies. |

## Release gates

- **Merge** — No known source-level merge blocker. Local and remote readiness are assessed separately. GitHub CI awaits the eventual PR.
- **Production capacity** — BSK-SA-01 stays open. Require ingress concurrency/admission, per-account and IP budgets, Catalog deadlines, PostgreSQL pool budget, Redis capacity/eviction/persistence, ACL and network isolation. Measure Auth latency with representative concurrent Basket traffic.
- **Production data and diagnostics** — BSK-SA-02 requires storage ownership and import bounds. Validate dedicated mutation client observability and permissions, alerting, redaction and fleet log budgets. Verify mail provider and secrets handling.
- **S3 and deployment** — Private bucket, disabled anonymous access, TLS, least privilege, versioning/Object Lock policy, uncertain upload reconciliation, staging quota/restart policy and rollout/rollback validation remain inherited gates.
- **Future integration** — Orders must own durable cleanup after confirmed commit. Accounts must wire after-commit cleanup with an explicit retry and late-write policy before claiming automatic deletion. Catalog/Chat image attachment must use the shared image reference locking protocol. Confirm these contracts before their respective release scopes.
- **Accepted limitations** — Entry-time authentication for in-flight writes, explicit empty-state ABA, cross-storage Catalog freshness and unknown network outcomes. Read before another deliberate mutation after loss or uncertainty. The system offers CAS and disabled mutation replay, with no exactly-once guarantee.

**Merge readiness — Ready with Limitations. Production readiness — Not Ready.** Local technical verification passed and remote main matches the tested base. GitHub CI and reviewer checks belong to the eventual PR.

## PR draft

**Title** — feat(backend): complete Basket module

### Summary

Complete the authenticated Basket module and its Catalog integration, with verified contracts for the future Orders and Accounts consumers.

### Implementation

Store one Basket per account in Redis. Lua applies atomic basket-wide CAS, validates quantities and renews the 30-day TTL on effective writes. A single Catalog batch supplies live availability, integer kopeck prices and main images. Checked arithmetic guards monetary overflow and reports deterministic checkout blockers.

### API

Expose five authenticated Basket REST operations. Writes require Origin, CSRF and the expected revision. Generated OpenAPI contains 31 versioned operations and preserves the previous 26 contracts.

### Testing

Full Go 1.26.12 race suites passed on disposable PostgreSQL and Redis with both Silo and MinIO. Each passed 217 top-level tests and 1,290 subtests. Five-run concurrency and fault regressions, local CI, Docker build and documentation generation passed.

### Security

Authentication supplies account identity and isolates accounts. Dedicated Redis mutation connections disable automatic replay. Lost-reply fault tests verify actual command attempts. Audit remediation adds defensive Redis validation, bounded title projection and rate-limited redacted diagnostics. Source advisory and secret scans found zero reachable vulnerabilities and zero secret findings.

### Known Limitations

Explicit empty-state ABA, entry-time authorization and Catalog freshness follow the documented Basket contract. Unknown results require a reload. Redis Hash cardinality limits leave an out-of-band stored-byte risk. Production rollout remains gated on capacity and ingress budgets, Redis isolation and data policy, operational diagnostics, and inherited mail, S3 and staging requirements.

### Follow-up Tasks

Integrate Orders using GetSnapshot and ClearIfRevision after a confirmed database commit, with durable cleanup reconciliation. Define and wire Accounts anonymization cleanup with retry and late-write semantics. Validate production deployment gates before public rollout.
