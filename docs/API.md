# API guide

The full contract is the OpenAPI 3 spec at `internal/httpapi/openapi.yaml`, also
served by every instance at `GET /api/openapi.yaml` (load it into Swagger UI or
Postman). This page covers what a payment team needs to integrate.

## Authentication

When `security.enabled` is on, send `X-API-Key`.

| Key type | Can call |
|---|---|
| client (payment systems) | `POST /api/v1/evaluate`, `POST /api/v1/transactions/{id}/reverse`, `GET /api/v1/transactions/{id}/rewards` |
| admin (dashboard, ops) | everything |

`X-User: <name>` records who did what in the audit trail and drives maker-checker.
`X-Request-ID` is echoed back and logged; one is generated if you don't send it.

## Evaluate a payment

Call after the payment succeeds. Safe to retry with the same `transactionId`:
the second call returns the first result with header `Idempotent-Replay: true`
and never rewards twice.

```http
POST /api/v1/evaluate
Content-Type: application/json
X-API-Key: <client key>

{
  "transactionId": "TXN-1001",
  "userId": "U42",
  "amount": 1499,                 // rupees, up to 2 decimals
  "txnType": "UPI",               // UPI, CARD, BILL_PAY, RECHARGE, WALLET_LOAD, P2P, ...
  "channel": "APP",
  "paymentMethod": "UPI",
  "merchantId": "M-778",
  "mcc": "5812",
  "timestamp": "2026-12-16T12:30:00+05:30",   // optional, defaults to now
  "attributes": { "tier": "GOLD", "city": "Chennai", "isNewUser": false }
}
```

Any key in `attributes` can be used in campaign conditions.

```json
{
  "transactionId": "TXN-1001",
  "userId": "U42",
  "rewards": [{
    "id": 1, "campaignCode": "UPI-CASHBACK-5", "rewardType": "CASHBACK_PERCENT",
    "value": { "cashback": 50, "points": 0, "label": "5% cashback", "cost": 50 },
    "status": "AVAILABLE", "availableAt": "2026-12-16T07:00:00Z"
  }],
  "decisions": [
    { "campaignCode": "UPI-CASHBACK-5", "outcome": "REWARDED", "detail": "5% cashback" },
    { "campaignCode": "GOLD-CARD-TIERED", "outcome": "CONDITIONS_NOT_MET" }
  ]
}
```

`decisions` explains every campaign that was considered. Outcomes:
`REWARDED`, `CONDITIONS_NOT_MET`, `NOT_IN_DATE_WINDOW`, `NTH_NOT_MATCHED`,
`BUDGET_EXHAUSTED`, `NO_REWARD_VALUE` (for example a blank scratch card),
`SKIPPED_BY_EXCLUSIVE`, `MAX_REWARDS_PER_TRANSACTION`, `ERROR`.

Reward `status` is `PENDING` (scheduled for later), `AVAILABLE`, `EXPIRED` or
`REVERSED`. `expiresAt` is set when the campaign has an expiry.

## Reverse (refund or chargeback)

```http
POST /api/v1/transactions/TXN-1001/reverse
{ "reason": "refund" }
```
```json
{ "transactionId": "TXN-1001", "reversed": 1, "releasedBudget": 50, "rewardIds": [1] }
```
Rewards are marked REVERSED and their budget is given back to the campaign and user.

## Errors

All errors share one shape:
```json
{"error":{"code":"validation_failed","message":"please fix the highlighted fields",
  "fields":[{"field":"amount","message":"must be greater than 0"}],"requestId":"954562e312d15d5c"}}
```

| HTTP | code | Meaning |
|---|---|---|
| 400 | bad_request | malformed JSON or unknown field |
| 401 | unauthorized | missing or wrong API key |
| 403 | forbidden | key type not allowed, or maker-checker (you cannot approve your own change) |
| 404 | not_found | no such campaign or transaction |
| 409 | conflict / in_progress / invalid_state | stale version on edit, same transaction being evaluated right now (retry), action not allowed in this status |
| 422 | validation_failed | see `fields` (and `rowErrors` for CSV) |
| 500 | internal | logged with the request id |

## Admin endpoints (dashboard)

| Method and path | Purpose |
|---|---|
| `GET /api/v1/campaigns?status=&q=` | list |
| `POST /api/v1/campaigns` | create a draft |
| `GET / PUT /api/v1/campaigns/{id}` | read, edit (send `version` or `If-Match`) |
| `POST /api/v1/campaigns/{id}/actions/{submit,approve,reject,pause,resume,end,archive}` | lifecycle |
| `POST /api/v1/campaigns/{id}/clone` | copy as a new draft |
| `GET /api/v1/campaigns/{id}/audit` | history |
| `POST /api/v1/campaigns/validate` | check a campaign without saving |
| `POST /api/v1/dry-run` | `{campaignIds, includeActive, draft, dataset or transactions}` |
| `POST /api/v1/dry-run/csv` | multipart: `file`, `campaignIds`, `includeActive`, `draft` |
| `GET /api/v1/dry-run/datasets[/{name}]` | bundled datasets and their CSV |
| `GET /api/v1/rewards?userId=&transactionId=&campaignId=&status=&limit=&offset=` | reward ledger |
| `GET /api/v1/dashboard` | KPIs, 14-day series, budget meters |
| `GET /api/v1/meta` | fields, operators, reward types, modes for the editor |

## Operational endpoints (no key)

`GET /healthz` (process up), `GET /readyz` (database and Redis reachable),
`GET /metrics` (Prometheus; keep it off the public internet).

## CSV format for dry runs

Header row, then one transaction per row. `userId` and `amount` are required.
Known columns: `transactionId, userId, amount, txnType, channel, paymentMethod,
merchantId, mcc, timestamp`. Any other column becomes an attribute (`true`/`false`
and numbers are typed). Timestamps may be `2026-12-16 14:05`, `16/12/2026 14:05`,
ISO 8601 and a few more, read as India time. Up to 50,000 rows per run. Download a
template from the Dry run screen.
