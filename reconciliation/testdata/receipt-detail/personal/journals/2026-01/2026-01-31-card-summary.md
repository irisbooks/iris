---
schema_version: 1
date: 2026-01-31
status: posted
lines:
  - {account: Expenses:Groceries, debit: 12000}
  - {account: Expenses:Transport, debit: 8000}
  - {account: Liabilities:Card, credit: 20000}
attachments:
  - {path: raw/cards/2026-01.csv, type: bank_statement, locator: L3}
  - {path: raw/cards/2026-01.csv, locator: L6}
---
Personal monthly card category summary: 12000 groceries + 8000 transport = 20000, classified from the original card descriptions. Excludes separately recorded sofa 60000; summary 20000 + individual 60000 = statement charges 80000. No inferred exact merchant detail or tax eligibility. Cash spending is summarized separately.
