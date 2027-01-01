# Basket Code Review · 27.10

## Scope and verdict

Reviewed `feature/basket` at `05189f8efcd754280c890d906d3114c2cd5cbf54` against merge-base `fd4f6b7b1e86f5d34aeadb6cc606fcb2fdd28e06`. Scope is Basket production code and tests, Catalog batch SQL and adapter, app/shared wiring, middleware and fixtures used by Basket, and OpenAPI. [AGENTS](../AGENTS.md) · [Go style](go-style-guide.md) · [Security audit](basket-security-audit.md)

**Merge readiness — Ready with Limitations.** No P0 or P1 code finding. Three P2 improvements can follow separately. Preserve domain limits, atomic Lua CAS, fixed SQL predicate and failure classification.

## Architecture and Go quality

The HTTP handler has one consumer-owned port and maps input, view and errors. UseCase owns availability, enrichment, arithmetic and checkout readiness. The repository owns serialization, command execution and uncertain outcomes. Catalog owns its projection and SQL. The app adapter converts five fields and propagates the cause. No back-edge Catalog → Basket, Redis SDK types in UseCase ports, or SQL in Basket. Constructor checks defend split clients and operation timeouts, and startup/shutdown keep one owner for each pool. [HTTP handler](../internal/modules/basket/transport/http/handler.go) · [UseCase ports](../internal/modules/basket/usecase/ports.go) · [Composition root](../internal/app/wiring.go#L64) · [Shared lifecycle](../internal/shared/shared.go#L22)

`Basket` and `Snapshot` hold business data without JSON or storage fields. Snapshot clones the item slice and copies the UUID. The mutation view copies the revision. Pointer types represent absence without conflating nil and a zero UUID. Go 1.26 loop-local variables supply independent per-line pointers. Map and slice allocations are proportional to validated item count. There is no evidence to justify pooling, generic serialization or splitting the handler. [Domain](../internal/modules/basket/domain/basket.go) · [Enrichment](../internal/modules/basket/usecase/queries.go#L53)

HTTP and UseCase validate distinct entry points. Lua checks authoritative stored data, and repository decode distinguishes store corruption. Keep trust-boundary validation. Two storage-neutral result types still live in the concrete adapter package, discussed below.

## Concurrency, Redis and SQL

- Set's preliminary Get determines if Catalog must be checked before writing. Redis still checks CAS with the original expected revision for no-op and effective mutations. Rejected writes skip enrichment. Successful write enrichment consumes the atomic Redis result. Unknown and confirmed-but-unavailable outcomes remain distinct. [Mutations](../internal/modules/basket/usecase/mutations.go#L25)
- One Lua script handles scoped read and mutations. Validation, CAS, change and TTL update happen in one Redis execution. Runtime errors do not guarantee rollback. The dedicated client and warm/cold real fault checks justify the no-driver-replay guarantee within tested conditions. [Lua](../internal/modules/basket/repository/scripts/basket.lua) · [Redis adapter](../internal/modules/basket/repository/redis.go#L112)
- One parameterized Catalog statement uses a UUID array and one PostgreSQL snapshot. Query rows and connection have explicit lifetimes. The lateral probe is scoped by candidate ID and response columns omit gallery and nutrition. Planner used product, membership and image-link PKs. Recursive category work depends on tree size. Timing and availability limits are in the security report. [Catalog query](../internal/modules/catalog/repository/queries.go#L39)
- The application holds no additional SQL transaction across Redis operations, starts no business goroutines or background retries, and retains the defined account lifecycle boundaries.

## Test and OpenAPI quality

Real Redis and migrated PostgreSQL back integration tests. SQL parity compares with public list/detail instead of copying its predicate. TLS E2E uses actual middleware and OTP. Concurrency barriers permit any winner and verify both returned and stored state. TTL uses absolute expiry or bounded PTTL. Redis fault injection checks underlying state and attempt counters. The HTTP response-loss scenario closes the socket after the real router completes. [Test report](basket-test-report.md) · [Catalog parity](../internal/modules/catalog/repository/tests/available_products_test.go) · [HTTP faults](../internal/app/basket_failures_e2e_test.go)

The fresh full race run uses all required opt-in flags. Default CI alone does not run opted-in E2E. No test instability was observed. Redis fault instrumentation depends on current client command framing and is backed by a separate observed-write assertion. Re-check it when upgrading go-redis. OpenAPI 3.0.3 references, numeric/null rules, and accessCookie AND csrfToken requirements match runtime. One drift in example reachability remains. [Spec tests](../internal/docs/tests/docs_test.go#L506) · [HTTP validation tests](../internal/modules/basket/transport/http/handler_test.go)

## Findings

| ID | Priority | Problem | Change |
|---|---|---|---|
| BSK-CR-01 | P2 | OpenAPI examples include outcomes that cannot occur for those operations | Select route-specific examples |
| BSK-CR-02 | P2 | Application contracts name types from the Redis implementation package | Move storage-neutral outcomes when adding the next consumer |
| BSK-CR-03 | P2 | Some E2E cases restore shared fixture state only after assertions | Register cleanup with the destructive fixture change |

### BSK-CR-01 · Example reachability

Clear can only return empty Basket on success. The generator also shows available, unavailable and overflow responses. It also advertises committed-with-view-failure for Clear, whose empty result does not invoke Catalog. GET uses a shared 403 example set that includes Origin and CSRF though its only middleware is Auth. Schemas and actual responses work. Consumers reading the examples could implement unreachable flows. Scope examples per operation and assert that Clear only shows empty success and GET excludes mutation policy examples. [Generator](../internal/docs/basket.go#L23) · [503 examples](../internal/docs/basket.go#L107) · [Clear flow](../internal/modules/basket/usecase/mutations.go#L75) · [Router](../internal/app/router.go#L37)

### BSK-CR-02 · Result ownership

The consumer-owned port spells results as `repository.Mutation` and `repository.CleanupResult`. The latter also appears in the application cleanup method. Both are storage-neutral in content and no SDK type leaks, but a future Orders consumer would still name an adapter package for a business outcome. When Orders consumes the port, move those results into a Basket-owned neutral package without introducing a storage abstraction or duplicating outcomes. [Port](../internal/modules/basket/usecase/ports.go#L12) · [Results](../internal/modules/basket/repository/redis.go#L47) · [Application cleanup](../internal/modules/basket/usecase/usecase.go#L46)

### BSK-CR-03 · E2E fixture restoration

Guard tests rename a session key and change account status, then restore state after assertions. A fatal assertion can skip restoration. The Catalog scenario can leave a shared root inactive before the subsequent money case. This affects failure diagnosis in a disposable test instance. Scope temporary changes to subtests and register cleanup immediately after the change. Give Catalog visibility its own category tree or restore the shared root on failure. Keep the real services and assertions. [Guard and Catalog scenarios](../internal/app/basket_scenarios_e2e_test.go) · [Shared fixture](../internal/app/basket_e2e_test.go#L199)

## Priority and next work

P0 0 · P1 0 · P2 3 · P3 0. Align operation examples and isolate temporary fixture state first. Move neutral results with the next real consumer. Resource budgets and operational diagnostics are tracked separately in the security audit. No implementation changes were made.

## Remediation · 27.10.1

BSK-CR-01, BSK-CR-02 and BSK-CR-03 are Fixed. Operation-specific examples, domain-owned results and scoped fixture cleanup are recorded in the remediation report. The original review above is preserved. [Remediation evidence](basket-audit-remediation.md)
