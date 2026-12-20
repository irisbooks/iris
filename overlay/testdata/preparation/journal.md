---
schema_version: 1
date: 2026-10-23
status: draft # Keep the owner's review comment.
payee: Platform invoice
provenance: {reference: invoice-42, integer: 9007199254740993, nothing: null}
lines:
  - account: Assets:Equipment
    debit: 1100
    quantity: 1
    unit: ITEM
    lot: invoice-42
    source_tax_code: PF_STD
    tax:
      rate: '10' # Confirmed invoice rate.
    evidence: {reference: checked-invoice-42, nothing: null}
  - {account: 'Assets:Cash', credit: 1100}
---

Owner checked the invoice and chose this treatment. Preserve this **body**.
