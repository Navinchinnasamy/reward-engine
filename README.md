# Reward Engine

A rule-based reward engine for a payments app: cashback, points, scratch cards and
vouchers, with budgets, Nth-transaction rules, reward schedules and expiry, a
dashboard to build and approve campaigns, and dry runs on sample data or your own CSV.

- **Go 1.27** API, single binary with the **React** dashboard built in
- **MySQL 8 or Microsoft SQL Server** (one setting), **Redis 7** for budgets and counters
- Runs on an **Ubuntu VM behind Nginx** or on **Kubernetes (AKS or EKS)**
- Tested at **300 requests per second with p99 of 5 ms** on a 4-core VM (see [docs/LOAD_TEST.md](docs/LOAD_TEST.md))

## Try it in one minute (no database needed)

```bash
# Ubuntu
./dist/rewardengine-linux-amd64 -config configs/lite.yaml
# Mac (Apple silicon)
./scripts/setup-macos.sh lite
```
Open http://localhost:8080. Lite mode uses a SQLite file and seeds 7 demo campaigns.
Budgets reset when it restarts, so use full mode for anything shared.

## Run the demo on Ubuntu with MySQL and Redis

```bash
./scripts/setup-ubuntu.sh             # creates the database and user, then starts the app
./scripts/setup-ubuntu.sh --service   # same, plus a systemd service behind Nginx on port 80
```
The script uses the MySQL and Redis already on the machine and installs them only if
missing. It never drops data. For a Mac with Homebrew: `./scripts/setup-macos.sh full`.

## Switch to MSSQL

Change two settings, nothing else:
```yaml
database:
  driver: sqlserver
  dsn: "sqlserver://USER:PASS@HOST:1433?database=reward_engine&encrypt=true"
```
or `RE_DB_DRIVER=sqlserver RE_DB_DSN=...`. Tables are created on start-up
(`autoMigrate`) or with `rewardengine migrate`. See [configs/mssql.yaml](configs/mssql.yaml).

## What's in the box

| Area | What you get |
|---|---|
| Rules | Nested AND / OR / NOT conditions, 13 operators, any transaction attribute |
| Rewards | Fixed or percent cashback (with caps), fixed points, points per amount, tiered percent, scratch card (weighted), voucher |
| Budgets | Campaign total, daily, monthly; per user total, daily, monthly; reward counts per user; partial grants |
| Nth rules | Every Nth, exactly Nth, first N; lifetime, daily or monthly |
| Schedule | Instant, after N days, end of month; expiry after N days, fixed date, end of month, never |
| Control | Draft, submit, approve (maker-checker), pause, resume, end, archive; audit trail; clone |
| Safety | Idempotent by transaction id, distributed lock, atomic Redis budgets, reversal releases budget |
| Dry run | Bundled datasets or CSV upload, unsaved drafts, nothing saved, per-campaign report, export |
| Ops | Health and readiness checks, Prometheus metrics, JSON logs with request ids, API keys |

## Project layout

```
cmd/rewardengine     the server (serve | migrate | seed | check | version)
cmd/loadtest         fixed-rate load generator
internal/            domain, rules, reward, schedule, budget, counter, engine,
                     store (SQL), redisstore, service, httpapi, app, config, metrics
web/                 React + Ant Design dashboard (embedded at build time)
configs/             lite, MySQL and MSSQL examples
deploy/              Dockerfiles, Nginx, Kubernetes, docker-compose, systemd
scripts/             Ubuntu and Mac setup, sample data, tracker helper
docs/                features review, architecture, API, operations, load test, demo script
TRACKER.md           task tracker and test-run log
```

## Build and test

```bash
make test        # Go unit tests + dashboard tests
make ui build    # rebuild the dashboard and the binary
make cross       # Ubuntu and Mac binaries into dist/
make test-it     # two-instance test on real MySQL + Redis (needs IT_DB_DSN)
```

## Docs

- [Feature review of fintech reward engines](docs/FEATURES.md)
- [Architecture and design](docs/ARCHITECTURE.md)
- [API guide](docs/API.md) and the full [OpenAPI spec](internal/httpapi/openapi.yaml) (served at `/api/openapi.yaml`)
- [Operations: config, deployment on AKS / EKS, runbook](docs/OPERATIONS.md)
- [Load test results](docs/LOAD_TEST.md)
- [Live demo script](docs/DEMO_SCRIPT.md)
- [Task tracker](TRACKER.md)
- Team deck (Claude Slides, opens for your account): https://claude.ai/artifact/7zZdob1txL8TcPHwogHbvW
