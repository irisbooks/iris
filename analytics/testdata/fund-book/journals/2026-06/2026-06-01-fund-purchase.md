---
schema_version: 1
date: 2026-06-01
status: posted
payee: Synthetic broker
lines:
  - {account: Assets:Fund, debit: 100000, quantity: 100000, unit: SYNTHFUND}
  - {account: Assets:Bank, credit: 100000}
attachments:
  - {path: raw/trades.csv, locator: L2}
  - {path: raw/bank.csv, locator: L3}
---

One hundred thousand whole fund units, with no fee, withholding, FX or distribution.
This management example does not classify a tax regime or determine eligibility.
