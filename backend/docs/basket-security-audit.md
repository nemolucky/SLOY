# Basket Security Audit · 27.10

## 1. Scope and baseline

`feature/basket`, HEAD `05189f8efcd754280c890d906d3114c2cd5cbf54`, merge-base and local main `fd4f6b7b1e86f5d34aeadb6cc606fcb2fdd28e06`. Index and worktree clean on entry. The branch contains nine commits, 61 changed paths. Audit scope covers Basket, Catalog batch selection, app routing and composition, shared clients, Auth middleware and E2E support touched by Basket. Adjacent modules were reviewed at these boundaries. [Analysis](basket-analysis.md) · [Architecture](basket-architecture.md) · [HTTP contract](basket-api.md) · [Code review](basket-code-review.md)

The 27.9 report was checked against its retained Go JSON and coverage artifacts. It had 216 top-level tests and 1261 subtests passed with zero failed or skipped. Both five-run artifacts contained 10 passed top-level executions and 45 passed subtest executions each. Fresh verification below uses Go 1.26.12 on Linux amd64, disposable PostgreSQL 18.7, Redis 7.4.12 and the existing Silo fixture pinned by digest. No production services were accessed. [27.9 report](basket-test-report.md) · [Silo fixture](../internal/app/s3_e2e_test.go)

## 2. Threat model and method

| Actor or failure | Protected boundary | Assessed controls |
|---|---|---|
| Unauthenticated or expired client, revoked session, blocked or deleted account | HTTP → Auth, anonymous exposure and account lifecycle | Access cookie, validated JWT and live session/account check. Account status and auth_version checked on admission. |
| Authenticated customer or malicious customer | Account state, integrity, shared resource consumption | Principal-derived UUID, CSRF, Origin, request bounds, Redis namespace, basket-wide CAS. No Basket-specific request budget. |
| Concurrent or compromised session | Shared cart for one account, update integrity | CAS, session-bound CSRF, explicit conflict and unknown outcomes. A valid compromised session acts on that account under ordinary account permissions. |
| Malformed internal data, unavailable or misconfigured dependencies | Authorization availability, Redis and SQL integrity, confidentiality of errors | Lua validation, Catalog validation and failure propagation, safe public envelope, separate no-retry pool. Stored byte bounds and production capacity remain open. |

Method: reviewed branch diff and actual read/write paths, checked prior reports and source, ran existing real-infrastructure regressions and plans, verified manifests and generated contract, ran source advisory and redacted secret scanners. Source evidence, observed behavior and untested deployment assumptions are distinguished below.

## 3. Security findings

| ID | Title | Severity | Confidence | Release classification |
|---|---|---|---|---|
| BSK-SA-01 | Shared dependency capacity and request admission are unverified for Basket traffic | High | High for missing local controls, capacity impact unmeasured | Production blocker |
| BSK-SA-02 | Redis Hash cardinality does not bound stored bytes | Medium | High for code path, runtime impact unmeasured | Deferred with production data and ACL controls |
| BSK-SA-03 | Catalog projection can carry oversized historical titles | Low | High for schema and projection, runtime impact unmeasured | Deferred |
| BSK-SA-04 | Basket failures lack categorized operational diagnostics | Low | High, source inspection | Deferred |

### BSK-SA-01 · Shared dependency capacity

**Prerequisites and evidence.** Basket traffic uses the same Auth Redis instance and PostgreSQL pool. GET on a nonempty Basket reads Redis and performs one Catalog batch. Add checks Catalog before CAS and can make a second lookup after effective writing. A Set no-op still enriches a response. The router has authentication and mutation guards. This path has no dedicated request admission, per-account rate limit or explicit Catalog statement/pool budget. HTTP server socket deadlines apply, while the request context forwarded to PostgreSQL has no Basket-defined deadline. This is a confirmed exposure in source, not evidence of saturation at a specific traffic level. [Router](../internal/app/router.go#L37) · [HTTP budgets](../internal/config/server.go#L8) · [Add and Set](../internal/modules/basket/usecase/mutations.go#L25) · [Catalog acquisition](../internal/modules/catalog/repository/queries.go#L39)

**Impact and current mitigation.** With limited shared capacity, legitimate bursts or abusive authenticated traffic can consume resources needed for session validation, OTP, refresh and other Catalog/Auth queries. The 1 KiB body, 50 IDs, 300 ms Redis context, four-connection mutation pool and fail-closed authorization reduce scope. The pool separates client connection use and shares server memory, CPU and eviction behavior. 30-day retention scales with active accounts. Eviction can remove carts, sessions or security counters. Cart loss and session failure are availability effects. Evicted OTP/rate keys require explicit security review of the selected Redis policy.

**Remediation and verification.** Set deployment ingress concurrency and fair per-account/IP budgets, decide application admission and Catalog deadlines, then verify Auth latency and rejection behavior under a concurrent representative workload. Attest Redis memory, eviction, persistence, ACL and network isolation. The local EXPLAIN and one-key measurements are evidence of per-operation behavior, not a capacity test. No new attack workload was executed.

### BSK-SA-02 · Stored Redis byte budget

**Prerequisites and evidence.** An out-of-band writer, restore/import or corrupted store can introduce oversized field names or values. Ordinary Basket HTTP writes produce bounded values. Lua checks TYPE, HLEN and PTTL before HGETALL. HLEN bounds the number of pairs. HGETALL materializes their bytes inside Redis before field checks. For quantities the pattern match executes before the length check. Go detects corruption after Lua and cannot bound that prior work. Redis runtime limit and user reachability through normal Basket endpoints were not established. [Lua shape checks](../internal/modules/basket/repository/scripts/basket.lua#L13) · [HGETALL and field validation](../internal/modules/basket/repository/scripts/basket.lua#L33) · [Go decoder](../internal/modules/basket/repository/redis_state.go)

**Impact and current mitigation.** Bad data can increase Lua work and memory on the shared Redis instance. A request against otherwise bounded cardinality can repeatedly hit it. The Lua check rejects malformed data and leaves it untouched, so the issue does not amount to a normal API write bypass or hidden-data leak.

**Remediation and verification.** Establish keyspace ownership and a storage byte policy before rollout. Evaluate a bounded inspection strategy before materializing members and check string length before Lua patterns. Add a bounded defensive fixture for malformed internal data and verify sanitized failure, no state change and resource limits without using the real shared instance.

### BSK-SA-03 · Historical title size

**Prerequisites and evidence.** Legacy or out-of-band Catalog rows can satisfy the visibility rule for length after `btrim` even when the original title has substantial outer spaces. The SQL selects original `p.title`, and the Basket projection only checks nonblank. Ordinary Catalog writes normalize title and cap it. This is a source-level payload budget gap under malformed internal data, not a user-facing hidden metadata finding. [Visibility](../internal/modules/catalog/repository/sql/visible_products.sql#L6) · [Original title projection](../internal/modules/catalog/repository/queries.go#L62) · [Catalog normalization](../internal/modules/catalog/domain/product.go#L46) · [Projection validation](../internal/modules/basket/usecase/queries.go#L138)

**Impact and current mitigation.** The number of rows is bounded but the raw title increases SQL/Go/JSON allocation and response size. No production rows or impact were measured. Normalized writes, category/image visibility and JSON escaping still apply.

**Remediation and verification.** Perform a read-only legacy preflight and define the size invariant at the projection boundary without changing public eligibility independently. Validate the agreed response size on legacy and normal Catalog fixtures.

### BSK-SA-04 · Failure diagnostics

**Prerequisites and evidence.** Corruption, an unknown write or a committed write with failed enrichment. The handler emits distinct sanitized codes. It does not log a category, route or request ID at the boundary. Readiness pings the shared client but does not attest command permissions or behavior of the dedicated mutation path. Existing tests confirm safe response and client recovery. They do not demonstrate deployment signals. [HTTP mapping](../internal/modules/basket/transport/http/errors.go#L15) · [Readiness](../internal/shared/readiness.go) · [Fault E2E](../internal/app/basket_failures_e2e_test.go)

**Impact and current mitigation.** Troubleshooting a 503 or bad stored state can require manual correlation. Existing typed causes and request IDs are available internally and no key, cookie, credential or SQL details reach the response.

**Remediation and verification.** Add bounded and rate-limited diagnostics by operation/outcome, request ID and dependency class. Do not serialize raw wrapped causes, full keys, tokens or payloads. Validate redaction and confirm operational checks cover mutation command permissions separately from global readiness.

## 4. Boundary review

**Auth and HTTP.** Five registered routes, with Auth on GET and Origin → Authenticate → CSRF on four writes. No account selector in path/query/body. Query is rejected, unknown JSON keys are rejected and application account identity comes only from a nonzero Principal. Custom account headers are ignored. Access claims are tied to server-side account/session UUIDs and current auth_version. Missing or rejected session and soft deletion fail closed. Blocked accounts produce 403. Read-only methods do not match a mutation route. No cross-account access was observed in the existing TLS regression. [Router](../internal/app/router.go#L37) · [Principal extraction](../internal/modules/basket/transport/http/handler.go#L137) · [Auth](../internal/modules/auth/usecase/authenticate.go#L19) · [Account isolation E2E](../internal/app/basket_scenarios_e2e_test.go)

**Request parsing.** Origin uses an allowlist, Referer only if Origin is absent, and checks duplicates. CSRF checks a single token bound to the session. UUID/revision fields require canonical nonzero UUID except literal revision `empty`. Bounded UTF-8 JSON rejects decoded duplicate keys, incorrect casing, unknown fields, null, trailing documents and noninteger quantities. Bodyless routes read at most one byte for body rejection. Config defaults include 16 KiB headers and 5 s/10 s header/read timeouts. Too-deep JSON is bounded by the 1 KiB body policy. Global parse failures before the handler are standard net/http responses. [Origin](../internal/transport/http/middleware/origin.go#L43) · [CSRF](../internal/transport/http/middleware/csrf.go) · [DTO](../internal/modules/basket/transport/http/dto.go#L28) · [Config](../internal/config/server.go#L8)

**Redis and consistency.** Keys are computed from typed UUIDs in the `basket:` namespace, distinct from `auth:`. Embedded script, one fixed key and fixed commands. Set's preliminary read determines whether to check Catalog. Lua still performs the atomic CAS even for no-op. Script returns the live resulting Hash under the same execution. TTL renews only on effective write, final Remove/Clear delete the key. Incompatible stored type, shape, revision, missing expiry and invalid quantity fail without implicit cleanup. The separate internal account operation can delete an invalid key as intended. [Keys and decoder](../internal/modules/basket/repository/redis_state.go) · [Lua](../internal/modules/basket/repository/scripts/basket.lua) · [Set](../internal/modules/basket/usecase/mutations.go#L36)

**Lua review.** Lines 1–31 validate arguments and bounds. Numeric operands are small integers far below the exact Lua double limit, including the TTL passed in milliseconds. Lines 33–54 validate type, cardinality/expiry and each pair, including canonical UUIDs and quantities. Lines 56–70 handle read, cleanup, CAS, clear and terminal Remove. Lines 72–94 precheck necessary write permissions for multi-command mutations, apply limits and update revision/TTL. Required reads on existing storage occur before writes, and Add/Set precheck HGETALL before the final read. Atomic execution does not roll back a runtime error after HDEL/HSET or before the final response. No partial write was demonstrated on the tested path. Production OOM, ACL configurations and post-first-command runtime failures were not fault-injected. Treat a command exception with unknown write boundary as uncertainty. [Script](../internal/modules/basket/repository/scripts/basket.lua) · [Execution classification](../internal/modules/basket/repository/redis.go#L137)

**Retries and lifecycle.** go-redis v9.17.2 normalizes input MaxRetries=-1 to zero command retries. Dedicated client uses RESP2, one dial attempt setting, max four active connections and context timeouts. Shared Auth client preserves options. Lifecycle is process-owned, with cleanup on S3 startup failure and shutdown. Read-only retries leave state unchanged. RESP command fallback is EVALSHA → EVAL only on NOSCRIPT. Repeated existing warm/cold lost-reply tests record the command count and a concurrent Clear. Application code adds no replay wrapper. Socket cancellation does not imply server rollback. [Client](../pkg/redis/redis.go#L18) · [Shared lifecycle](../internal/shared/shared.go#L22) · [Fault regression](../internal/modules/basket/repository/redis_fault_test.go)

**Catalog, arithmetic and responses.** Query filters a typed UUID array and reuses the public visibility CTE and main image expression. Active ancestry, eligible ready/public/completed image metadata and gallery count match public behavior in tested cases. One statement snapshot, no dynamic user SQL or S3 I/O in lookup. An omitted unavailable projection does not expose its metadata. Wrong projections fail without a false empty or unavailable result. int64 multiplication and sums are checked against the tighter JSON-safe `2^53−1` before arithmetic. Missing totals become null with deterministic blockers. Failure mapping checks CommittedError and ErrMutationUnknown before wrapped causes. All matched Basket responses use JSON and no-store, with public fixed text. Deployment cache configuration was not verified. [SQL](../internal/modules/catalog/repository/queries.go#L39) · [Arithmetic](../internal/modules/basket/usecase/pricing.go) · [Failure mapping](../internal/modules/basket/transport/http/errors.go#L15) · [Response helper](../internal/transport/httpresponse/json.go)

## 5. Lifecycle, accepted limitations and integrations

- **Empty-state ABA.** An explicit Add using `empty` can apply once the key is empty again. A delayed explicit request has the same limitation. Tested client-library behavior avoids replay after loss. Frontend must refetch on conflicts, uncertainty and lost HTTP responses before making a new deliberate mutation. Exactly-once is outside the contract.
- **Cross-storage freshness.** Catalog can change after the precheck, between write and enrichment or after response. Accepted. Redis CAS covers basket items and revision. It does not guarantee price, stock or metadata. A changed or unavailable Catalog response can produce a changed DTO without changing revision. No compensation or distributed transaction is required.
- **Account lifecycle.** Auth evaluates current state at admission. An operation already admitted before revocation, block or deletion can finish. There is no inter-store auth_version CAS for Basket. Soft deletion keeps the key, successful restore can re-open the same basket within the TTL. Registration after anonymization uses a new account UUID and does not inherit the key. No Accounts worker wiring exists for Basket cleanup. Internal Delete is bounded and idempotent, removes corrupt data when explicitly invoked and reports Redis failure. A future after-commit cleanup can be missed on crash, and late admitted writes can recreate the key and restart its TTL. These limitations are accepted for current wiring. Any strict privacy guarantee requires an explicit lifecycle protocol and durable retry.
- **Future Orders.** Snapshot owns a copied item slice and rejects empty or stale revisions. Validate authoritative price and availability separately at checkout. SQL uniqueness over account/idempotency key and account/basket revision must complement request hash validation. Persist cleanup_pending with the order. Do not clear before known successful commit, and reconcile an uncertain commit before cleanup. ClearIfRevision handles match, absence and mismatch without deleting a newer revision. On Redis failure keep the durable cleanup obligation. After lost cleanup acknowledgement, retry with the same original revision. Expiry yields AlreadyEmpty or mismatch if a new basket exists. [Basket usecase](../internal/modules/basket/usecase/usecase.go) · [Orders DDL](../migrations/20261221201318_sloy_orders.sql#L31)

## 6. Inherited risks

| Previous findings | Disposition for Basket |
|---|---|
| SA-01 and UI-SA-01 ingress | Inherited. Basket introduces additional authenticated Redis/SQL demand, tracked under BSK-SA-01. Prior budgets are not a Basket quota. |
| SA-06 Redis ACL/network | Inherited. Second pool shares endpoint, credentials and DB. Production ACL, transport/network isolation, eviction and persistence unverified. |
| SA-02/04 bounded Auth budgets and revocation, SA-13/14/16 dependency/redaction remediations | Unaffected. Auth options and deps unchanged, prior resolutions retained in scope. |
| SA-03/05/07/09/10 and SA-17 timing, session lifetime, mail, logging and legacy session index | Inherited or unaffected according to existing scope. Real mail provider and production log/secret delivery still gate rollout. |
| SA-08 and UI-SA-09 JSON parsing | Partially mitigated locally for Basket duplicate and case-sensitive keys. Existing parsers unaffected. |
| SA-11/12 and UI-SA-06 retention and account locks | Inherited lifetime issue. Users' SQL guarantee unaffected. Basket uses entry-time auth and does not claim lock equivalence or automatic cleanup. |
| SA-15 Lua rollback | Inherited Redis semantics. Basket prechecks expected command and data failures. Actual production ACL/OOM behavior unverified. |
| UI-SA-02/03, UI-SA-04/05 | Unaffected. Uncertain upload reconciliation and future Chat reference protocol remain partially fixed. S3 privacy, TLS/IAM, versioning/Object Lock remain deployment gates. |
| UI-SA-07/08/10 | Upload slots and core readiness unaffected. Existing rollout and mixed-version limits remain. Dedicated mutation-path diagnostics are tracked in BSK-SA-04. |
| CAT-SA-01 / CAT-SA-02 | CAT-SA-01 remains fixed in code, batch uses current shared predicate. Staging quota and restart lifecycle (CAT-SA-02) remain inherited production gates. |

[Auth/Accounts audit](auth-accounts-security-audit.md) · [Users/Images audit](users-images-security-audit.md) · [Catalog audit](catalog-security-audit.md) · [Catalog verification](catalog-final-verification.md)

## 7. Verification and limits

```bash
go vet ./...
go mod verify
make docs
make ci
git diff --check
go run golang.org/x/vuln/cmd/govulncheck@v1.8.0 -show verbose ./...
SLOY_MIGRATION_TEST=1 SLOY_REDIS_TEST=1 SLOY_E2E_TEST=1 go test -race -count=1 -json ./...
```

| Check | Result |
|---|---|
| Vet, module verification, CI, generated docs, whitespace | Passed. CI lint 0 issues. |
| Source govulncheck against Go Vulnerability Database | Passed. 0 reachable, 8 imported-package matches, 37 module-only matches. No binary or runtime image scan in this audit. |
| Gitleaks v8.24.2 | Passed. Offline Docker scan, read-only mount, redacted output, 9 commits from merge-base to HEAD, no alerts. No changed tracked .env or secret artifact observed in diff. |
| Opt-in full race including Basket HTTP faults, prior E2E, PG, Redis, S3 | Passed. 216 top-level tests and 1261 subtests, 0 failed, 0 skipped. Default CI omits tests gated by opt-in flags. |
| Plans on PostgreSQL 18.7 | One statement for each batch of 1/10/50, 0.645/2.583/8.753 ms execution on 6,000 seeded products and 12,000 memberships plus earlier fixtures. Candidate/product image and membership PK scans. Total category tree work and image-table scans depend on Catalog size. No production complexity or latency bound established. |
| Production ingress, ACL/OOM, eviction/persistence, topology and external provider controls | Not tested. Source and disposable fixtures do not establish production configuration. |

Gitleaks ran with `git --no-banner --redact=100 --log-opts=fd4f6b7b1e86f5d34aeadb6cc606fcb2fdd28e06..HEAD /repo` on the read-only mount. Findings totals are Critical 0, High 1, Medium 1, Low 2, Informational 0.

Module versions include pgx v5.9.2, go-redis v9.17.2, google/uuid v1.6.0 and chi v5.2.3. Go 1.26.12 was used for execution, with the repository's Go minimum declaration unchanged. OpenAPI verification compares previous 26 API operations and existing components with merge-base, plus 31 current operations and route parity. [Dependency manifest](../go.mod) · [SQL fixtures](../internal/modules/catalog/repository/tests/available_products_test.go)

## 8. Verdict and remediation order

**Merge readiness — Ready with Limitations.** No demonstrated isolation bypass, hidden-data exposure, replay of an uncertain Redis command or merge blocker. The branch inherits agreed entry-time authorization, explicit-empty ABA and future cleanup limits.

**Production readiness — Not Ready.** BSK-SA-01 requires capacity and admission evidence for shared Auth/Redis/PostgreSQL and ingress. Prior S3 privacy and cleanup, production mail, Redis/network isolation and rollout gates remain open. Audit did not authorize production changes.

1. Before public production rollout, establish and test capacity/admission, deadline and failure policies for the shared services.
2. In the next remediation stage, address stored byte limits and validation, then improve safe operational diagnostics and run targeted regressions.
3. Before Orders or strict privacy integrations, specify durable reconciliation and after-commit cleanup ownership. Preserve the existing CAS and no-replay behavior.

## 9. Remediation · 27.10.1

The initial findings and evidence above are retained. BSK-SA-01 is Deferred and remains a production blocker. BSK-SA-02 is Partially Fixed because HGETALL still materializes stored bytes. BSK-SA-03 is Fixed for Basket output. BSK-SA-04 is Fixed for bounded server diagnostics, with deployment monitoring still pending. [Remediation evidence](basket-audit-remediation.md)
