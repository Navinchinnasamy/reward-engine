# Reward Engine: Market Review and Feature List

Reviewed on 16 Dec 2026 from the vendors' own public pages. Vendors covered: Talon.One, Voucherify,
Open Loyalty, Xoxoday (banking & fintech), M2P Fintech Rewards, Razorpay Engage, and the
Hubble Money write-up on rewards infrastructure for Indian fintech apps.

## What the market offers (summary)

| Capability | Talon.One | Voucherify | Open Loyalty | Xoxoday | M2P | Razorpay Engage |
|---|---|---|---|---|---|---|
| Visual rule builder (conditions on transaction/customer attributes) | Yes | Yes (validation rules) | Yes | Yes (earn/burn rules) | Yes | Basic |
| Cashback (fixed / percent) | Yes | Yes | Via units | Yes | Yes | Wallet credits |
| Points | Yes | Yes | Yes | Yes | Yes | Yes |
| Vouchers / gift cards | Yes | Yes | Yes | Yes (catalog) | Discounts | Gift cards |
| Campaign budget caps | Yes | Total redemptions / amount | Limits | Redemption caps | n/a | Rules |
| Per-customer caps | Per-customer limits | Per customer per timeframe | Yes | Yes | n/a | n/a |
| Per-day / per-month caps | Timeframe limits | Day / week / month budgets | n/a | n/a | n/a | n/a |
| Max cap on percentage reward | Yes | Max discount | n/a | Redemption caps | Yes | n/a |
| Nth / milestone transaction rewards | Achievements ("first 10 transactions") | n/a | Yes | Loan milestones | n/a | n/a |
| Pending (lock) period before reward is usable | n/a | Pending points | Pending formula | n/a | n/a | n/a |
| Expiry (days after issue / fixed date) | Yes | Points expiration | Yes | Expiry windows | n/a | Expiration rules |
| Merchant category (MCC) / payment method targeting | Custom attributes | Metadata | Attributes | Card type, MCC | MCC, payment method | n/a |
| Tier multipliers | Tier-based | Tiers | Tiers | Tier multipliers | n/a | n/a |
| Maker-checker approval | Permissions | n/a | n/a | Yes | n/a | n/a |
| Audit log | Yes | Yes | Yes | Yes | n/a | n/a |
| Fraud controls (velocity, duplicates) | Fraud protection | n/a | n/a | Velocity and duplicate checks | n/a | n/a |
| Real-time API latency claim | < 50 to 60 ms | n/a | n/a | n/a | n/a | n/a |
| Reporting (issued, redeemed, outstanding, ROI) | Yes | Yes | Yes | Yes | n/a | Reports |

"n/a" means the page we read did not mention it, not that the product lacks it.

## Must-have features (built in this release)

1. **Campaigns** with status lifecycle (Draft, Pending approval, Active, Paused, Ended, Archived),
   start and end dates, priority and stacking (exclusive campaigns stop lower-priority ones).
2. **Rule builder**: nested AND / OR / NOT groups over transaction and customer fields
   (amount, transaction type, channel, payment method, MCC, merchant, user segment, tier, city,
   day of week, hour, any custom attribute). Operators: =, !=, >, >=, <, <=, in, not in,
   between, contains, starts with, exists.
3. **Reward types**: fixed cashback, percentage cashback with cap, tiered (slab) percentage,
   fixed points, points per amount spent (multiplier), scratch card (weighted random), voucher code.
4. **Budgets and caps** enforced atomically in Redis: campaign total, per day, per month;
   per user total, per day, per month; maximum number of rewards per campaign and per user.
   Optional partial award when a budget is almost spent.
5. **Nth transaction rules**: every Nth, exactly the Nth (for example 1st = first-transaction bonus),
   or the first N; counted per user, over campaign lifetime, per day or per month.
6. **Reward schedule**: instant, delayed by N days (lock or cooling period for refunds),
   on a fixed date, end of month, end of campaign.
7. **Expiry**: never, N days after the reward becomes available, fixed date, end of month.
8. **Idempotency**: the same transaction ID never earns twice, even under concurrent retries.
9. **Reversal / clawback** when a transaction is refunded; budgets are released.
10. **Dry run** against bundled test data or an uploaded CSV, including unsaved draft rules,
    without touching live budgets or the ledger.
11. **Maker-checker approval** for activating a campaign (configurable), and a full **audit trail**
    with a snapshot of each change.
12. **Dashboard**: rewards and value issued, budget use per campaign, trend over 14 days,
    reward type mix, recent rewards.
13. **Reward ledger** per user and per transaction with status (Pending, Available, Expired, Reversed).
14. **Operations**: health and readiness checks, Prometheus metrics, structured JSON logs,
    API keys, MySQL or MSSQL by configuration, horizontal scaling on Kubernetes.

## Best-to-have (roadmap, not built yet)

| Feature | Why | Seen at |
|---|---|---|
| Event outbox to Kafka / webhooks for wallet credit | Decouple payout from decision | Talon.One webhooks |
| Redemption (burn) and wallet balance | Close the loop on points | Razorpay Engage, Xoxoday |
| Referral campaigns (advocate + friend) | Common fintech growth lever | Talon.One |
| Segment builder and A/B test split | Measure lift | Voucherify, Talon.One |
| Fraud rules: velocity per device, blocklists | Abuse protection | Xoxoday |
| Voucher code pools uploaded from partners | Real gift card inventory | Xoxoday catalog |
| Notifications (SMS, WhatsApp, push) | Tell the user | Xoxoday |
| Breakage and liability reporting, reconciliation | Finance and audit | Hubble Money article |
| Role-based access with SSO | Enterprise security | Talon.One permissions |

## Sources
- Talon.One, Financial services: https://docs.talon.one/docs/dev/industries/financial-services
- Talon.One, Promotion engine: https://www.talon.one/promotion-engine
- Voucherify, Campaign limits: https://docs.voucherify.io/docs/campaign-limits
- Voucherify, Validation rules reference: https://docs.voucherify.io/optimize/validation-rules-reference.md
- Open Loyalty, Expiration and pending settings: https://help.openloyalty.io/main-features/campaigns/custom-units-expiration-and-pending-settings
- Xoxoday, Banking & fintech: https://www.xoxoday.com/solutions/banking-fintech
- M2P Fintech, Rewards: https://marketing-test.m2pfintech.com/vas/rewards
- Razorpay Engage docs: https://razorpay.com/docs/engage
- Hubble Money, Rewards infrastructure for Indian fintech apps: https://www.myhubble.money/blogs/rewards-infrastructure-for-indian-fintech-apps
