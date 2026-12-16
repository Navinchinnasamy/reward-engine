#!/usr/bin/env python3
"""Generates the demo CSV datasets embedded in the binary (deterministic seed)."""
import csv, os, random, datetime as dt

OUT = os.path.join(os.path.dirname(__file__), "..", "internal", "sampledata", "data")
HEAD = ["transactionId", "userId", "amount", "txnType", "channel", "paymentMethod", "merchantId", "mcc", "timestamp", "userSegment", "tier", "city", "isNewUser"]
CITIES = ["Mumbai", "Bengaluru", "Chennai", "Delhi", "Pune", "Hyderabad", "Coimbatore", "Kolkata"]
rnd = random.Random(20261216)

def user_profile(i):
    seg = rnd.choices(["NEW", "REGULAR", "DORMANT", "HNI"], [15, 60, 15, 10])[0]
    tier = {"HNI": "PLATINUM"}.get(seg, rnd.choices(["SILVER", "GOLD", "PLATINUM"], [65, 28, 7])[0])
    return {"userId": f"U{1000+i}", "userSegment": seg, "tier": tier, "city": rnd.choice(CITIES), "isNewUser": "true" if seg == "NEW" else "false"}

def txn(n, u, ts, typ=None, amount=None):
    typ = typ or rnd.choices(["UPI", "CARD", "BILL_PAY", "RECHARGE", "WALLET_LOAD", "P2P"], [45, 20, 12, 10, 8, 5])[0]
    pm = {"UPI": "UPI", "P2P": "UPI", "CARD": rnd.choice(["DEBIT_CARD", "CREDIT_CARD"]), "WALLET_LOAD": "NETBANKING"}.get(typ, rnd.choice(["UPI", "WALLET", "DEBIT_CARD"]))
    mcc = {"CARD": rnd.choice(["5411", "5812", "5814", "5541", "5999"]), "BILL_PAY": "4900", "RECHARGE": "4814"}.get(typ, rnd.choice(["5411", "5812", "5999", ""]))
    if amount is None:
        amount = {"RECHARGE": rnd.choice([199, 239, 299, 479, 719]), "BILL_PAY": rnd.randint(300, 4500), "WALLET_LOAD": rnd.choice([500, 1000, 2000, 5000])}.get(typ)
        if amount is None:
            amount = round(min(rnd.lognormvariate(6.0, 1.0), 25000), 2)
    row = {"transactionId": f"TXN{n:06d}", "amount": f"{amount:.2f}", "txnType": typ, "channel": rnd.choice(["APP", "APP", "APP", "QR", "WEB", "POS"]),
           "paymentMethod": pm, "merchantId": f"M{rnd.randint(1, 80):03d}", "mcc": mcc, "timestamp": ts.strftime("%Y-%m-%d %H:%M:%S")}
    row.update(u)
    return row

def write(name, rows):
    with open(os.path.join(OUT, name), "w", newline="") as f:
        w = csv.DictWriter(f, fieldnames=HEAD)
        w.writeheader()
        w.writerows(rows)
    print(name, len(rows))

start = dt.datetime(2026, 12, 1, 8, 0, 0)
users = [user_profile(i) for i in range(80)]
rows = []
for n in range(1, 501):
    ts = start + dt.timedelta(minutes=rnd.randint(0, 15 * 24 * 60))
    if not 7 <= ts.hour <= 23:
        ts = ts.replace(hour=rnd.randint(8, 22))
    rows.append(txn(n, rnd.choice(users), ts))
rows.sort(key=lambda r: r["timestamp"])
write("mixed-500.csv", rows)

u = user_profile(900); u.update(userId="U-NTH-DEMO", userSegment="REGULAR", tier="GOLD", isNewUser="false")
rows = [txn(1000 + i, u, start + dt.timedelta(days=i, hours=2), "BILL_PAY", 500 + 50 * i) for i in range(12)]
write("nth-bill-pay-12.csv", rows)

few = [user_profile(500 + i) for i in range(5)]
rows = []
for n in range(300):
    ts = dt.datetime(2026, 12, 12, 9, 0, 0) + dt.timedelta(minutes=2 * n)
    rows.append(txn(2000 + n, few[n % 5], ts, "UPI", rnd.choice([1200, 2500, 4000, 6000])))
write("budget-stress-300.csv", rows)
