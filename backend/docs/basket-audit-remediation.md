# Basket Audit Remediation · 27.10.1

## Baseline

Branch `feature/basket`, HEAD `3e15b91442772edc90e49fb73253be5858878ccf`, merge-base `fd4f6b7b1e86f5d34aeadb6cc606fcb2fdd28e06`. Worktree clean on entry. Audit baseline had 216 tests and 1261 subtests passed under race with full opt-in, 0 failed and 0 skipped. Source scan had zero reachable vulnerabilities. [Initial security audit](basket-security-audit.md) · [Initial code review](basket-code-review.md)

## Findings

| Finding | Original assessment | Previous status | Actual change and verification | Current status |
|---|---|---|---|---|
| BSK-SA-01 | High, production blocker | Deferred | Production admission and capacity requirements remain explicit. Infrastructure configuration and traffic policy are unchanged. | Deferred |
| BSK-SA-02 | Medium | Deferred | UUID and quantity lengths precede Lua pattern matching. Bounded oversized revision, field and value fixtures exercise Redis and HTTP rejection, original state and exact expiry. | Partially Fixed |
| BSK-SA-03 | Low | Deferred | Basket Catalog SQL trims before sending the projection, Catalog reuses product title normalization, and Basket separately validates UTF-8 and rune/byte bounds. The parity regression checks a 200-rune, 800-byte title padded by historical outer spaces. | Fixed |
| BSK-SA-04 | Low | Deferred | Handler logs safe outcomes through existing slog. Regression checks categories, request ID, redaction, rate bound and HTTP error preservation. | Fixed |
| BSK-CR-01 | P2 | Open | Clear examples only show the empty success and reachable failures. GET 403 illustrates blocked account only. Schema and route assertions cover this change. | Fixed |
| BSK-CR-02 | P2 | Open | Basket domain owns Mutation, CleanupResult and sentinel errors. Redis keeps command execution, storage parsing and underlying cause wrapping. UseCase no longer imports the concrete repository package. | Fixed |
| BSK-CR-03 | P2 | Open | Timed independent cleanup is registered immediately inside guard subtests. Catalog visibility changes use their own category tree. | Fixed |

## Remaining constraints

**Redis byte budget.** HLEN bounds field count. HGETALL still materializes a malformed Hash before individual lengths can be checked. HSCAN COUNT is an advisory hint and does not bound bytes or guarantee a small amount of work for one call. A scanner loop would also need to preserve the atomic snapshot and termination budget. Store layout and access have not changed. Before rollout, restrict ACL and all import/restore writers to authorized Basket keyspace ownership, validate stored values on import and review malformed-state handling. Only small test fixtures were used.

**Catalog title budget.** Public eligibility continues to use the previous common predicate. Basket projects `btrim(p.title)` and normalizes via Catalog's product title validation. At the Basket boundary a title must be valid UTF-8 and at most 200 runes and 800 bytes. This bounds the decoded title before JSON escaping, without truncating titles or changing stored data. The 800-byte bound concerns title bytes, not the encoded response size. The read-only [title preflight](basket-title-preflight.sql) uses the exact current Catalog predicate. From the backend directory, concatenate the fragments below into a SQL session already running under a read-only transaction or a read-only role. It returns only IDs and lengths. No production preflight was run.

```bash
cat internal/modules/catalog/repository/sql/category_tree.sql \
    internal/modules/catalog/repository/sql/visible_products.sql \
    docs/basket-title-preflight.sql
```

**Diagnostics.** One warning per second per Handler instance across server failures. Expected business rejections are silent. Fields identify module, static operation, outcome, dependency and server-generated request ID. Inbound caller-controlled request IDs and wrapped errors are excluded. Sampling can suppress an individual failure during bursts. Fleet-wide aggregation, alerts, mutation-client ACL/command monitoring and validation of deployment readiness semantics remain operational responsibilities. Ordinary readiness does not execute Basket writes.

**Production blocker BSK-SA-01.** Verify ingress concurrency and per-account/IP budgets, Catalog query deadlines, PostgreSQL pool budgets, Redis memory/eviction/persistence and ACL/network isolation. Test representative concurrent load and Auth latency during Basket traffic. Existing Redis/S3/mail deployment gates remain open. No rate limiter or new pool was introduced.

## Verification

Go 1.26.12 with disposable PostgreSQL, Redis and Silo fixtures.

| Check | Result |
|---|---|
| gofmt, `git diff --check`, `go vet ./...`, `go mod verify`, `make ci`, `make docs` | Passed. CI lint reported 0 issues. |
| Full race with `SLOY_MIGRATION_TEST=1 SLOY_REDIS_TEST=1 SLOY_E2E_TEST=1` and `go test -race -count=1 -json ./...` | 217 top-level tests and 1290 subtests passed, 0 failed, 0 skipped. Baseline was 216 and 1261. |
| Redis fault repetitions | Five runs each for lost EVALSHA and lost EVAL with concurrent Clear. 5 top-level executions and 10 subtest executions passed, 0 failed or skipped. |
| HTTP fault and concurrency repetitions | Five runs covering Redis response loss, committed write with Catalog failure, concurrent Add and revision conflicts. 10 top-level executions and 45 subtest executions passed, 0 failed or skipped. |
| OpenAPI | 31 versioned API operations. All previous 26 operations and all HEAD components preserved. Only Basket GET and Clear examples changed. Two health operations are outside the versioned API count. |
| govulncheck v1.8.0, source scan | 0 reachable, 8 imported-package findings and 37 module-only findings, matching the audit baseline. |
| Gitleaks v8.24.2, offline and redacted | 0 findings across 10 branch commits and the working diff, including untracked deliverables. |

Retry safety remains verified for the agreed no-replay contract, including a lost acknowledgement followed by a concurrent Clear. The explicit empty-state ABA and unknown-write outcomes remain part of the contract.

## Changed files

Paths are relative to `backend/`.

- `internal/modules/basket/domain/operations.go`, `usecase/{mutations,ports,queries,usecase,usecase_test}.go` within the same module. Domain ownership and projection bounds.
- `internal/modules/basket/repository/{redis,redis_fault_test,redis_integration_test,redis_state,redis_state_test}.go`, `internal/modules/basket/repository/scripts/basket.lua`. Redis signatures and defensive validation.
- `internal/modules/basket/transport/http/{dto,errors,handler,handler_test}.go`, `internal/app/{wiring,basket_test,routes_test,basket_scenarios_e2e_test}.go`. Diagnostics, wiring and regressions.
- `internal/modules/catalog/domain/product.go`, `internal/modules/catalog/repository/queries.go`, `docs/basket-title-preflight.sql`. Bounded normalized Catalog title and read-only preflight.
- `internal/docs/basket.go`, `internal/docs/tests/docs_test.go`, `docs/openapi.json`. Operation-specific examples and assertions.
- `docs/basket-{audit-remediation,architecture,code-review,security-audit,test-report}.md`. Findings, verification and contract ownership.

## Verdict

Merge readiness — Ready with Limitations. Production readiness — Not Ready. No change to Redis data model, retry policy, runtime HTTP contracts, Orders, Accounts cleanup, migrations or deployment configuration.
