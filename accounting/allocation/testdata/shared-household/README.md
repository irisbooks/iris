# Shared-household advances and refundable deposits

Complete synthetic JPY personal management Books for unrelated co-tenants Ari
and Kei. No Overlay is selected. Rights and shares
are explicit source assumptions, not inferred from household relationships.

| Observation | Ari bank | Kei bank | Deposit claims | Reciprocal clearing |
| --- | ---: | ---: | ---: | ---: |
| May 2, full deposit paid | 140000 | 100000 | 40000 + 20000 | 20000 |
| May 4, reimbursement received | 160000 | 80000 | 40000 + 20000 | 0 |
| December 29, refund received by Ari | 214000 | 80000 | 0 | 18000 |
| December 31, refund paid to Kei | 196000 | 98000 | 0 | 0 |

Combined bank ends at 294000 = 300000 opening cash - 6000 actual deduction.
Income is zero. Expense is Ari 4000 + Kei 2000, arising only at settlement.
Each Book contains five posted journals, ten dated source-backed observations,
the agreement/settlement, independent bank/claim/clearing CSVs and reciprocal
entry references. Core validation/reconciliation/report checks and balanced
negative controls run via `go test ./iris/accounting/allocation` at repo root.
