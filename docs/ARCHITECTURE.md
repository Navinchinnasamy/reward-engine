# Architecture

## Big picture

```
 Payment systems ──POST /api/v1/evaluate──┐            ┌── Dashboard users (browser)
 (client API key)                         │            │   (admin API key)
                                          ▼            ▼
                                  ┌───────────────────────────┐
                                  │  Nginx (VM) / Ingress (K8s)│
                                  └─────────────┬─────────────┘
                                                ▼
                     ┌──────────────────────────────────────────────┐
                     │  rewardengine pods (stateless, 2..N)          │
                     │  HTTP API → services → engine                 │
                     │  in-memory campaign cache (refresh every 2 s) │
                     └───────┬──────────────────────────┬───────────┘
                             │                          │
               ┌─────────────▼──────────┐   ┌───────────▼─────────────┐
               │ MySQL 8 or MSSQL        │   │ Redis 7 (or Cluster)     │
               │ campaigns, audit,       │   │ budgets, Nth counters,   │
               │ evaluations, rewards    │   │ idempotency locks,       │
               └─────────────────────────┘   │ cache version            │
                                             └─────────────────────────┘
```

Every pod is the same and holds no state of its own, so any pod can serve any
request and Kubernetes can add or remove pods freely.

## How one payment is evaluated

1. **Idempotency.** If this transaction id was already evaluated, return the stored
   result with `Idempotent-Replay: true`. Otherwise take a short Redis lock on the id
   so two retries arriving together cannot both reward.
2. **Match.** Campaigns come from an in-memory cache (no database read per request).
   Each campaign's condition tree is compiled once; matching takes well under a
   microsecond per campaign. Only ACTIVE campaigns inside their dates are considered,
   in priority order.
3. **Nth check.** A Redis counter per campaign and user (lifetime, day or month)
   decides every-Nth, exactly-Nth and first-N rules.
4. **Calculate.** The reward type's calculator works out cashback or points (and
   their cost in rupees for budgeting).
5. **Reserve budget.** One Lua script checks and reserves every limit at once:
   campaign total, day, month, user total, user day, user month and reward counts.
   It is atomic, so 300 parallel requests can never overspend. If only part of the
   reward fits and the campaign allows it, the remainder is granted.
6. **Stack rules.** Stops after an exclusive campaign or after `maxRewardsPerTxn`.
7. **Schedule and expiry.** Works out when the reward becomes available and when it
   expires, in India time (day and month windows are IST).
8. **Save.** One database transaction stores the evaluation and its rewards. If the
   save fails, the reserved budget is given back.

A background job (every 30 s, safe to run on every pod) moves PENDING rewards to
AVAILABLE when due and AVAILABLE to EXPIRED. Reversing a transaction marks its
rewards REVERSED and gives the budget back.

## Code structure (hexagonal, SOLID)

| Package | Responsibility | Depends on |
|---|---|---|
| `domain` | Campaign, Transaction, Money (paise), validation | nothing |
| `rules` | Condition tree, 13 operators, field resolver | domain |
| `reward` | 7 calculators behind one `Calculator` interface | domain |
| `schedule` | Release and expiry times | domain |
| `budget`, `counter` | Interfaces plus in-memory versions | domain |
| `redisstore` | Redis versions (Lua) of budget, counter, lock, cache version | budget, counter |
| `engine` | Orchestrates match, Nth, calculate, budget, stacking | interfaces only |
| `store/sqlstore` | GORM repository and per-database migrations | store |
| `service` | Use cases: campaigns, evaluation, dry run, dashboard, seed | small interfaces |
| `httpapi` | REST handlers, middleware, OpenAPI | service interfaces |
| `app` | Composition root: picks real or in-memory parts from config | everything |

How SOLID shows up:
- **Single responsibility:** each package does one job; the engine never touches SQL
  or HTTP.
- **Open/closed:** a new reward type is a new `Calculator` registered in one map; a
  new operator is one entry in the operator table. The engine does not change.
- **Liskov:** the in-memory and Redis budget stores pass the same test suite, so
  either can be used anywhere.
- **Interface segregation:** services declare the few methods they need
  (`CampaignReader`, `StatsRepo`), not the whole repository.
- **Dependency inversion:** the engine and services depend on interfaces; `app`
  wires concrete MySQL, MSSQL, SQLite, Redis or memory parts.

## Database portability (MySQL and MSSQL)

- GORM generates the SQL; there is no database-specific query in the services.
- Migrations are plain SQL per database (`internal/store/sqlstore/migrations/{mysql,sqlserver,sqlite}`),
  embedded in the binary and recorded in `schema_migrations`.
- Types chosen to behave the same on both: `BIGINT` money in paise, `DATETIME2(3)` /
  `DATETIME(3)` in UTC, `NVARCHAR` / `VARCHAR` with utf8mb4, JSON stored as text.
- A unique key on the transaction id in `evaluations` is a second guard against
  double rewards at the database level, behind the Redis lock.
- Tested live on SQLite and MySQL 8. MSSQL is covered by its migration script and
  the driver, but was **not run against a live SQL Server** in this build.

## Why Redis for budgets

A budget check has to read and write in one step across all pods. Doing it in SQL
means row locks on hot campaign rows at 300 requests per second. Redis Lua scripts
run atomically in about 100 microseconds. Keys carry a hash tag per campaign
(`re:{c12}:...`) so all keys a script touches sit on one shard in Redis Cluster
(Azure Cache for Redis clustered, ElastiCache cluster mode).

Budget usage in Redis is the live source for limits. Rewards in the database are
the record. If Redis were lost, budgets restart from zero for the current window;
see the runbook in OPERATIONS.md for rebuilding from the rewards table.

## Dry run

A dry run builds a fresh engine with in-memory budgets and counters, so it never
touches live budgets or saves anything. It can include saved campaigns, an unsaved
draft from the editor, or both, and replays the transactions in time order so daily
caps and Nth rules behave as they would live.

## Security

- API keys: **admin** keys reach everything; **client** keys only evaluate, reverse
  and read a transaction's rewards. Keys are compared in constant time.
- `X-User` names the person for the audit trail and maker-checker. Behind your
  single sign-on, set it from the identity proxy, not from the browser.
- Maker-checker: the last person to change a campaign cannot approve it.
- Secrets come from environment variables or Kubernetes Secrets; logs redact DSNs.
