# Live demo script (about 15 minutes)

Every step below was rehearsed on the build machine against the seeded demo data.
Numbers in brackets are what you should see; small differences are fine if you
re-seed on a different day.

## The day before

1. On the Ubuntu box: `./scripts/setup-ubuntu.sh` (MySQL + Redis already there).
   For a clean start, use a fresh database name: `DB_NAME=reward_demo ./scripts/setup-ubuntu.sh`.
2. Open http://localhost:8080 and check the header shows **full** and **mysql**.
3. Warm up once, so the first request in front of people is fast:
   `./dist/loadtest -url http://localhost:8080 -rate 50 -duration 10s`
   (those transactions show on the dashboard as traffic, which helps the story).
4. Have two browser windows ready: one with **Settings → Your name = priya**
   (the maker), one private window with **Your name = navin** (the checker).
5. Keep a terminal open in the project folder for the API and load test steps.
6. Backup plan: if MySQL or Redis misbehaves, stop the app and run lite mode
   (`./dist/rewardengine-linux-amd64 -config configs/lite.yaml`). Everything in this
   script works there except step 8.

## 1. The dashboard (1 min)

Open **Dashboard**.
- Rewards issued today, cost, hit rate, live campaigns, campaigns waiting for approval.
- 14-day trend, reward mix by type, and each campaign's **budget meters**
  (total, this month, today) that move as payments come in.

Say: "This is the control room for every reward we give."

## 2. A campaign in plain words (2 min)

**Campaigns** → open **UPI-CASHBACK-5**. Walk the six tabs:
- **Who qualifies:** `txnType = UPI` built with the AND/OR builder.
- **Reward:** 5% cashback capped at ₹50.
- **Budgets and limits:** ₹50,000 total, ₹5,000 a day, ₹100 per user a day, ₹500 per user a month.
- **Nth transaction / Release and expiry:** instant, no Nth rule.
- The summary at the top reads the whole rule back in plain English.
- **History** shows who created and who approved it (demo-maker, demo-checker).

Then open **BILLPAY-EVERY-5TH** to show an Nth rule (every 5th bill payment,
₹25, released after 7 days, expires after 90).

## 3. Build a new campaign and dry-run it before saving (3 min)

In the **priya** window: **Campaigns → New campaign**.
- Code `DINING-FRIDAY`, name "Friday dining 10%".
- Who qualifies: `mcc in 5812, 5814` AND `day of week in FRI`.
- Reward: 10% cashback, cap ₹75.
- Budgets: ₹20,000 total, ₹150 per user a month.
- Press **Check** (validation), then **Dry run**.

The Dry run screen opens with this **unsaved draft** loaded. Pick the dataset
**Mixed traffic, 500 transactions**, tick **All live campaigns**, press **Run**.
- See how many payments the draft would reward and what it would cost, next to the
  live campaigns [about 11 rewards costing about ₹494].
- Switch **Only rewarded** to see the matching rows; **Export** downloads the result.

Say: "Marketing can see the cost before a rupee is spent. Nothing here touched live budgets."

## 4. Upload your own CSV (1 min)

On **Dry run**, choose **Upload CSV**, use **Download template** to show the
columns, then drop `internal/sampledata/data/mixed-500.csv` (or your own file).
Any extra column, such as `city`, becomes a field you can write rules on.
Bad rows are listed with their row number instead of failing the whole file.

## 5. Budgets hold under pressure (2 min)

Dataset **Budget stress, 300 large UPI payments** with **All live campaigns**, **Run**.
- UPI-CASHBACK-5 rewards only 10 and refuses 290 with **budget exhausted**
  [5 users x ₹100 daily cap = ₹500]. Per-user daily caps work.

Then **Nth**: dataset **One user, 12 bill payments**, only BILLPAY-EVERY-5TH.
- Exactly 2 rewards, on the 5th and 10th payment.

## 6. Maker-checker (2 min)

Back in the **priya** window, **Save draft**, then on **Campaigns** use
**Submit for approval** on DINING-FRIDAY.
- Try **Approve** as priya: refused, "another person must approve".
- In the **navin** window, **Approve**: it goes live. History shows both names.

## 7. A real payment end to end (2 min)

**Test a payment**: user `U42`, ₹1,499, type UPI, **Evaluate**.
- ₹50 cashback (5% capped) and a decision line for every campaign explaining why it did or did not reward.
- Press **Evaluate** again with the same transaction id: same answer, marked as a
  replay. No double reward, even when the payment system retries.
- Same user, **New ID and evaluate** twice more: the third is refused, budget
  exhausted for today [₹100 per user per day].
- **Rewards ledger** → find the transaction → **Reverse**: the reward is reversed
  and ₹50 goes back into the budget meter.

The same call from a terminal:
```bash
curl -s -XPOST localhost:8080/api/v1/evaluate -H 'Content-Type: application/json' \
  -d '{"transactionId":"DEMO-1","userId":"U7","amount":899,"txnType":"UPI"}'
```

## 8. Speed (2 min, full mode only)

```bash
./dist/loadtest -url http://localhost:8080 -rate 300 -duration 30s
```
Expect `errors 0`, `achieved 300/s` and a p99 of a few milliseconds. Switch to the
dashboard and watch the counters and budget meters climb.

Say: "Our target is 300 a second at peak. 10 lakh a day is only about 12 a second
on average. On one 4-core VM it held 1,000 a second."

## 9. Close (1 min)

- Same code runs on MySQL or MSSQL by changing one setting, and on AKS or EKS with
  the manifests in `deploy/k8s`.
- What's next: connect single sign-on, run the MSSQL test on the allocated server,
  and the roadmap items in docs/FEATURES.md.

## Questions people usually ask

- **What if Redis goes down?** Evaluations fail safe (no reward, no overspend) and
  callers retry with the same transaction id. See OPERATIONS.md.
- **Can a campaign be changed while live?** Yes, but with approval on, the edit moves
  it to "waiting for approval" and it stops rewarding until a second person approves.
  For a change that must not pause rewards, clone it, edit the copy, approve it,
  then end the old one. (Keeping the old version live during approval is on the roadmap.)
- **How fast does a pause take effect?** Within 2 seconds on every server.
- **Where is the money?** The engine decides and records rewards; crediting the
  wallet or points account stays with your payment system, which reads the reward
  from the response.
