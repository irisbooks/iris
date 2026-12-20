# Recovered receipt and cash difference — synthetic example

On 2026-10-24 the January cash check showed ledger cash 11000,
owner-reported cash 10970, difference +30. No unexplained adjustment
was posted. The original receipt was later found, checked against existing
entries and the selected detail scope, then authored/reviewed with its actual
transaction date in `journals/2026-01/2026-01-29-backfill.md`. This demonstration assumes an unsealed FY.
For closed years, request the authorized reopen/correction workflow; do not
backdate around a seal or silently shift a prior-year transaction to this year.

- Actual original: `raw/receipts/backfill.csv#L2`, `sha256:380ac903a54eee5be7c87b4fa62b5cbb2eddaab58763cd949226c86a72a9e3f0`.
- Independent count: `raw/cash-count.csv`, `sha256:397b3eadca51ca10e939460e0ee82390a7aec7312db5e633b011e3a6054654e8`.
- Bank original: `raw/bank/2026-01.csv`, `sha256:a175549e16e2ccdda81172918c7ec2a89c3731c299d5b127d050ddeda48889c7`.

Posting the same draft again is not another receipt. When revisiting sources,
check their hash and existing targets, then process only genuinely uncovered
facts. A changed bank export needs a new source and row-by-row comparison with
completed state; changing a hash alone is not reconciliation. Correcting a
category summary later must replace/reclassify its covered amount, not add the
same purchase again. Counts and parse-cache statuses are advisory notes.
