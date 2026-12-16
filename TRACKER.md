# Reward Rule Engine: Task Tracker

Owner: Navin · Built by: Claude · Started: 16 Dec 2026
Status legend: ✅ Done · 🔄 In progress · ⏳ Not started · ⚠️ Done with caveat

Overall: all 21 tasks done on 16 Dec 2026. Open items: MSSQL live test, Docker image build in CI, SSO (see docs/OPERATIONS.md, Known limits).

## Decisions
| # | Decision | Why |
|---|---|---|
| D1 | Go 1.27 for the API (Navin chose between Go, Python, Node) | Headroom for 300 req/s, pure-Go MySQL and MSSQL drivers (no ODBC), single binary with the dashboard built in |
| D2 | GORM with `mysql`, `sqlserver`, `sqlite` drivers; versioned SQL migrations per database | Switch database with one setting; SQLite for lite mode and tests |
| D3 | Redis with Lua scripts for budgets and Nth counters; keys hash-tagged per campaign | Atomic check-and-reserve under concurrency; works on Redis Cluster (Azure Cache, ElastiCache) |
| D4 | Money held as integer paise, points as integers | No floating point rounding errors |
| D5 | React + Vite + TypeScript + Ant Design + Recharts dashboard, embedded in the binary and also shippable as an Nginx image | Attractive, fast to build, works on a VM or Kubernetes |
| D6 | Target: Kubernetes on AKS or AWS (EKS) behind NGINX; stateless pods with HPA | Navin's production target |
| D7 | Lite mode: SQLite file + in-memory budgets, no Redis | Try it on a laptop with nothing installed |

## Tasks
| ID | Module / task | Tests (pos/neg) | Status | Notes |
|---|---|---|---|---|
| T00 | Market review and feature list (`docs/FEATURES.md`) | n/a | ✅ | 7 vendors reviewed |
| T01 | Project scaffold, config (YAML + env), logging | config tests | ✅ | YAML + RE_* env overrides, lite and full modes, validation, secret redaction; 5 tests |
| T02 | Domain model: campaign, transaction, money, validation | domain tests | ✅ | Money as paise, campaign/transaction validation; 11 tests |
| T03 | Rule engine: condition tree, operators, field resolver | rules tests | ✅ | AND/OR/NOT groups, 13 operators, compiled once (~180 ns per rule set); 43 cases |
| T04 | Reward calculators (7 types) | reward tests | ✅ | 7 reward types as pluggable calculators; 9 tests incl. distribution check |
| T05 | Reward schedule and expiry | schedule tests | ✅ | Release + expiry in IST, leap-year and timezone edge cases; 4 tests |
| T06 | Budget store: in-memory + Redis Lua | budget tests | ✅ | Atomic Lua reserve/release, partial grants; tested on miniredis and real Redis 7, 300 concurrent requests never overspend |
| T07 | Nth transaction counters: in-memory + Redis | counter tests | ✅ | Every Nth / exactly Nth / first N; lifetime, daily, monthly |
| T08 | Engine orchestration: priority, stacking, idempotency | engine tests | ✅ | Priority, exclusive stop, max rewards per transaction, budget release on failure; 11 tests |
| T09 | Persistence: migrations (MySQL, MSSQL, SQLite), repositories | store tests | ✅ | Embedded migrations per dialect; tested on SQLite and live MySQL 8; MSSQL script and driver compile but no MSSQL server here; 7 tests |
| T10 | Campaign service: CRUD, audit, maker-checker | service tests | ✅ | CRUD, audit trail, maker-checker (no self-approval), optimistic locking, clone; 12 tests |
| T11 | Evaluation service, reversal, reward lifecycle job | service tests | ✅ | Idempotent evaluate (20 concurrent same-id calls reward once), budget released on save failure, reversal, PENDING to AVAILABLE to EXPIRED job; 10 tests |
| T12 | Dry run: sample data + CSV upload | dryrun tests | ✅ | Sandbox dry run (fresh in-memory budgets, nothing saved), unsaved draft support, CSV upload with row errors, 3 bundled datasets; 8 tests |
| T13 | Dashboard statistics | stats tests | ✅ | 14-day series, live budget meters, type and status mix, recent rewards, 7 demo campaigns; 4 tests |
| T14 | HTTP API, middleware, OpenAPI spec | API tests | ✅ | REST API with API keys (admin/client), X-User audit actor, request ids, JSON logs, Prometheus, CORS, OpenAPI spec, SPA serving; 8 tests; smoke-tested on SQLite and on MySQL + Redis |
| T15 | Web dashboard: home, campaigns, rule editor, dry run, ledger, tester | UI unit tests | ✅ | React + Ant Design: dashboard, campaigns, rule editor with nested AND/OR builder and plain-words summary, dry run with datasets and CSV upload, payment tester, ledger with reversal, settings; 12 unit tests + 8-screen smoke test against a live server |
| T16 | Integration tests on real MySQL + Redis | integration | ✅ | Two app instances sharing MySQL 8 + Redis 7: 200 parallel payments keep the per-user cap exact, 40 retries of one id reward once, new campaign reaches the second instance; store and Redis suites also pass on MySQL and real Redis |
| T17 | Load test 100 to 300 req/s | n/a | ✅ | 0 errors at 100/200/300 rps and up to 1,500 rps; worst case (every payment rewarded) p99 5 ms at 300 rps after warm-up. See docs/LOAD_TEST.md |
| T18 | Deploy: Dockerfiles, Nginx, Kubernetes (AKS/EKS), setup scripts Ubuntu + macOS | n/a | ✅ | Makefile (build, cross, test), MySQL/MSSQL/lite configs, API + Nginx Dockerfiles, VM Nginx config (nginx -t and live proxy test passed), 12 Kubernetes resources (kubeconform valid), docker-compose, systemd unit, setup-ubuntu.sh (run here, works), setup-macos.sh. Docker images not built here: no Docker daemon |
| T19 | Docs, team deck, live demo script | n/a | ✅ | README, ARCHITECTURE, API, OPERATIONS, LOAD_TEST, DEMO_SCRIPT (rehearsed against the API); 14-slide team deck |
| T20 | Package zip and hand over | n/a | ✅ | Final run green; code zip and binaries zip in /mnt/project-files/reward-engine |

## Test runs (full suite after each module)
| When (UTC) | After | Packages | Result |
|---|---|---|---|
| 2026-12-16 17:51 | T08 engine | 8 packages | PASS (vet clean) |
| 2026-12-16 18:01 | T09-T12 store, services, dry run | 13 packages | PASS (vet clean) |
| 2026-12-16 18:04 | T13 dashboard + demo seed | 14 packages | PASS (vet clean) |
| 2026-12-16 18:09 | T01 + T14 config and API | 17 packages | PASS (vet clean) |
| 2026-12-16 18:18 | T15 UI + T16 integration | 17 Go packages + 3 UI files + integration | PASS |
| 2026-12-16 18:32 | T17 load test | loadtest on MySQL + Redis, 10 runs | PASS, 0 errors in 261,000 requests |
| 2026-12-16 18:38 | T18 deploy | nginx -t, live Nginx proxy, kubeconform, setup-ubuntu.sh | PASS |
| 2026-12-16 18:47 | T20 final | 15 Go packages (148 cases) + integration on MySQL/Redis + 12 UI tests | PASS |
