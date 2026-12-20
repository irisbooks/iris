---
schema_version: 1
date: 2026-02-10
status: posted
lines:
  - {account: Liabilities:Card, debit: 80000}
  - {account: Assets:Bank, credit: 80000}
attachments:
  - {path: raw/bank/2026-02.csv, type: bank_statement, locator: L2}
  - {path: raw/cards/settlement.csv, locator: L2}
---
Pays January card liability. Bank deduction is not another expense. Cash receipt backfill and monthly summaries retain their January dates.
