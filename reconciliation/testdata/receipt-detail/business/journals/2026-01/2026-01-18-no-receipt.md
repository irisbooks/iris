---
schema_version: 1
date: 2026-01-18
status: posted
tags: [no-receipt]
lines:
  - {account: Expenses:Travel, debit: 2200}
  - {account: Liabilities:Card, credit: 2200}
attachments:
  - {path: raw/cards/2026-01.csv, type: bank_statement, locator: L4}
  - {path: raw/statement-review.csv, locator: L2}
---
Statement reconciliation found an uncovered January 18 charge. Owner confirms amount, date, payer and business purpose in raw/statement-review.csv. Receipt is missing; keep the no-receipt tag and notes/open-questions.md. This management entry claims no invoice eligibility or tax deductibility.
