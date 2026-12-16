# Operations guide

## Modes

| | Lite | Full |
|---|---|---|
| Database | SQLite file | MySQL 8 or SQL Server 2019+ / Azure SQL |
| Budgets, counters, locks | in memory | Redis 7 |
| Instances | one only | as many as you like |
| Budgets after restart | reset to zero | kept |
| Use for | laptop demos, trying rules | Ubuntu demo, staging, production |

## Configuration

Settings come from a YAML file (`-config file.yaml`, or `RE_CONFIG`) and are then
overridden by environment variables. Examples: `configs/lite.yaml`,
`configs/mysql.yaml`, `configs/mssql.yaml`.

| Env var | YAML | Default | Notes |
|---|---|---|---|
| RE_MODE | mode | lite | `lite` or `full` |
| RE_SERVER_ADDR | server.addr | :8080 | |
| RE_SERVE_UI | server.serveUI | true | false when Nginx serves the dashboard |
| RE_CORS_ORIGINS | server.corsOrigins | none | comma-separated, only if the UI is on another origin |
| RE_DB_DRIVER | database.driver | sqlite | `mysql`, `sqlserver` (or `mssql`), `sqlite` |
| RE_DB_DSN | database.dsn | reward-engine.db | MySQL needs `parseTime=true&loc=UTC` |
| RE_DB_MAX_OPEN / RE_DB_MAX_IDLE | database.maxOpenConns / maxIdleConns | 50 / 25 | per instance |
| RE_DB_AUTO_MIGRATE | database.autoMigrate | true | set false when a migrate Job runs |
| RE_REDIS_ENABLED | redis.enabled | false | must be true in full mode |
| RE_REDIS_ADDR | redis.addr | localhost:6379 | single node or primary endpoint |
| RE_REDIS_CLUSTER_ADDRS | redis.clusterAddrs | none | comma-separated; turns on cluster client |
| RE_REDIS_USERNAME / RE_REDIS_PASSWORD | redis.username / password | none | ACL user and password or access key |
| RE_REDIS_DB | redis.db | 0 | ignored in cluster mode |
| RE_REDIS_TLS | redis.tls | false | true for Azure Cache (6380) and ElastiCache in-transit encryption |
| RE_REDIS_POOL | redis.poolSize | 100 | |
| RE_SECURITY_ENABLED | security.enabled | false | turn on anywhere shared |
| RE_ADMIN_KEYS / RE_CLIENT_KEYS | security.adminKeys / clientKeys | none | comma-separated |
| RE_APPROVAL_REQUIRED | security.approvalRequired | true | maker-checker |
| RE_ALLOW_SELF_APPROVAL | security.allowSelfApproval | false | only for solo demos |
| RE_TIMEZONE | engine.timezone | Asia/Kolkata | day and month budget windows |
| RE_MAX_REWARDS_PER_TXN | engine.maxRewardsPerTxn | 3 | |
| (YAML only) | engine.cacheRefresh / lifecycleInterval | 2s / 30s | campaign cache poll, reward release job |
| RE_LOG_LEVEL / RE_LOG_FORMAT | log.level / format | info / json | |
| RE_SEED_DEMO | demo.seed | false | adds 7 demo campaigns if there are none |

Check a config without serving: `rewardengine -config x.yaml check`
(connects to the database and Redis, runs migrations, exits).

Run `rewardengine version` to see the build.

## Ubuntu VM (the demo set-up)

```bash
./scripts/setup-ubuntu.sh --service
```
creates the database and user, writes `/etc/reward-engine/config.yaml`, installs a
hardened systemd unit (`deploy/systemd/reward-engine.service`) and the Nginx site
(`deploy/nginx/reward-engine.conf`). Logs: `journalctl -u reward-engine -f`.
To run two instances on one VM, copy the unit with another port and add the port
to the Nginx `upstream`.

## Kubernetes on AKS or EKS

Files in `deploy/k8s` (validated with kubeconform against Kubernetes 1.31):

| File | What |
|---|---|
| namespace.yaml | `rewards` namespace |
| configmap.yaml | non-secret settings |
| secret.example.yaml | DSN, Redis password, API keys (template) |
| migrate-job.yaml | runs `rewardengine migrate` once per release |
| api.yaml | API Deployment (2+ pods, probes, zone spread, non-root, read-only filesystem), Service, HPA (2 to 10 on 60% CPU), PodDisruptionBudget |
| web.yaml | Nginx dashboard Deployment, Service, PodDisruptionBudget |
| ingress.yaml | NGINX Ingress with TLS and 20 MB uploads |
| kustomization.yaml | sets your registry and tag |

The API `preStop` uses the built-in `sleep` action, which needs Kubernetes 1.30 or newer.

Steps:
```bash
make docker docker-web REGISTRY=myregistry.azurecr.io/ VERSION=1.0.0   # or your ECR URL
docker push myregistry.azurecr.io/reward-engine:1.0.0
docker push myregistry.azurecr.io/reward-engine-web:1.0.0
kubectl apply -f deploy/k8s/namespace.yaml
kubectl -n rewards create secret generic reward-engine-secrets \
  --from-literal=RE_DB_DSN='...' --from-literal=RE_REDIS_PASSWORD='...' \
  --from-literal=RE_ADMIN_KEYS='...' --from-literal=RE_CLIENT_KEYS='...'
kubectl apply -f deploy/k8s/configmap.yaml
kubectl apply -f deploy/k8s/migrate-job.yaml   # edit the image first, or use kustomize
kubectl -n rewards wait --for=condition=complete job/reward-engine-migrate --timeout=120s
kubectl apply -k deploy/k8s
```

### Managed services

| Need | Azure (AKS) | AWS (EKS) |
|---|---|---|
| MySQL | Azure Database for MySQL Flexible Server | Amazon RDS / Aurora MySQL |
| MSSQL | Azure SQL Database or Managed Instance | Amazon RDS for SQL Server |
| Redis | Azure Cache for Redis (TLS on 6380; clustered tiers use `RE_REDIS_CLUSTER_ADDRS`) | ElastiCache for Redis / Valkey (cluster mode: configuration endpoint in `RE_REDIS_CLUSTER_ADDRS`) |
| Registry | Azure Container Registry | Amazon ECR |
| Secrets | Key Vault with the Secrets Store CSI driver | Secrets Manager with External Secrets Operator |
| Ingress | ingress-nginx or the app routing add-on | ingress-nginx or AWS Load Balancer Controller |
| Metrics | Azure Monitor managed Prometheus | Amazon Managed Service for Prometheus |

Notes:
- Redis keys are hash-tagged per campaign, so Lua scripts work on clustered Redis.
- Turn off Redis eviction (`maxmemory-policy noeviction`) so budget keys are never
  dropped; size memory for about 200 bytes per active user per campaign window.
- Keep `pods x RE_DB_MAX_OPEN` below the database's connection limit.
- Use private endpoints / VPC for database and Redis; payment systems should call
  `/api/v1/evaluate` over the private network with a client key.

### Sizing

One pod at 0.25 to 1 vCPU handled the target comfortably in testing: a single
4-vCPU VM running the app, MySQL and Redis together sustained 1,000 requests per
second with every payment rewarded (docs/LOAD_TEST.md). For 300 requests per second
in production: 2 to 3 API pods (HPA up to 10), database 2 vCPU / 8 GB, Redis 1 to 2 GB.
Re-run `cmd/loadtest` on your cluster before go-live.

## Monitoring

Metrics at `/metrics`:
- `reward_evaluations_seconds{outcome}` histogram: alert if p99 > 100 ms for 5 min
- `http_request_duration_seconds{route,method,status}`: alert on 5xx rate > 1%
- `reward_issued_total{campaign,type}` and `reward_cost_rupees_total{campaign}`:
  dashboards and anomaly alerts on spend
- `/readyz` failing means the database or Redis is unreachable

Logs are JSON with `requestId`; send `X-Request-ID` from callers to trace a payment.

## Runbook

| Situation | What to do |
|---|---|
| Campaign overspending or wrong | Pause it in the dashboard (takes effect on every pod within 2 s). Reverse wrong rewards via the API. |
| Redis down | `/readyz` fails and evaluations return an error, so payments are not rewarded and nothing overspends. Callers can retry later with the same transaction id. |
| Redis data lost | Budgets restart from zero for the current window. Pause high-value campaigns, then rebuild usage from the `rewards` table (sum of `cost` by campaign and user for today and this month) before resuming. |
| Database down | Evaluations fail and reserved budget is released; dashboard is read-only. |
| Duplicate request storms | Safe: same transaction id returns the stored result. |
| Deploy | Run the migrate Job, then roll the Deployment (maxUnavailable 0). |
| Switch MySQL to MSSQL | Point `RE_DB_DRIVER` and `RE_DB_DSN` at the new server, run migrate. Data is not copied automatically; for a live switch, export campaigns via the API and re-create them. |

## Backups and data

- Back up the database daily with point-in-time restore (managed services do this).
- Redis persistence (AOF) is useful but not the record; the database is.
- `evaluations` grows by one row per payment (about 30 crore a year at 10 lakh a
  day). Partition or archive rows older than your dispute window, for example 13 months.

## Known limits of this build

- MSSQL is supported through its migration script and driver but was not run
  against a live SQL Server here. Run `make test-it` with an MSSQL DSN, or the
  docker-compose `mssql` profile, before choosing it.
- Docker images and Kubernetes manifests were written and validated but not built
  or deployed here (no Docker daemon or cluster in the build environment).
- Dashboard sign-in uses API keys and an `X-User` name; connect your SSO
  (for example oauth2-proxy in front of Nginx) before production.
