# Recovered receipt and cash difference — synthetic example

On 2026-10-24 the January cash check showed ledger cash 13680,
owner-reported cash 12580, difference +1100. No unexplained adjustment
was posted. The original receipt was later found, checked against existing
entries and the selected detail scope, then authored/reviewed with its actual
transaction date in `journals/2026-01/2026-01-28-backfill.md`. This demonstration assumes an unsealed FY.
For closed years, request the authorized reopen/correction workflow; do not
backdate around a seal or silently shift a prior-year transaction to this year.

- Actual original: `raw/receipts/backfill.csv#L2`, `sha256:74049b196313369ce799bd2bdf9768918d333b1c16182593c9bd0076d739f351`.
- Independent count: `raw/cash-count.csv`, `sha256:51c90ee44d9162c67b7d643340ced767036320446e191b83f285991a32fa8224`.
- Bank original: `raw/bank/2026-01.csv`, `sha256:96226a7b3c97062c0b38b91c55bbc4b7ac3adcc39ac7a5a2add958644e109d5f`.

Posting the same draft again is not another receipt. When revisiting sources,
check their hash and existing targets, then process only genuinely uncovered
facts. A changed bank export needs a new source and row-by-row comparison with
completed state; changing a hash alone is not reconciliation. Correcting a
category summary later must replace/reclassify its covered amount, not add the
same purchase again. Counts and parse-cache statuses are advisory notes.
