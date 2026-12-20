# Shared deposit — synthetic personal management example

Ari and Kei are unrelated co-tenants. The original agreement explicitly gives
them refundable deposit claims of JPY 40,000 and 20,000. Ari pays the full
JPY 60,000. Kei owes JPY 20,000 until the separate May 3 reimbursement.
This fixture assumes those rights; it does not infer them from who paid.

The December 28 settlement records a JPY 6,000 actual deduction, agreed shares
JPY 4,000/2,000, and a JPY 54,000 bank refund to Ari. Ari owes Kei JPY 18,000
until the December 30 payout. A refundable claim is retained as an asset until
settlement. Only the actual deduction becomes expense; repayments/refunds do
not create income. Keep disputes, changed rights or additional fees separate.

- Original agreement: `raw/agreement.csv#L2`, `sha256:cfdba8b5bd00df4c6edba805a70197f9f0dfbbfe036381dbd7b70f0882497c08`.
- Settlement: `raw/settlement.csv#L2`, `sha256:38843227c3c5e9dc6061540fa0cfcc6e92ca6eb8c056daebabd4359d0d2afcc7`.
- Independent bank statement: `raw/bank.csv`, `sha256:65ab5b6ac6855cbf45468e768f3c1fee2159f5c1c87e7fc639794f51812cb72a`.
- Confirmed clearing statement: `raw/clearing.csv`, `sha256:d706684a55fef706d90fccd801c20103a6934d3806762b496c930bbcbe650ca3`.
- Confirmed deposit claims: `raw/deposit.csv`, `sha256:ff42a498245398959e2a1497a6a0a118c506edf588ec7ef73c3578a17d849e43`.

Each party maintains and authorizes their own Book. Counterpart Book/path and
allocation_ref are passive references, not a command to write another Book.
Physical CSV locators are one-based single-line records. All sources are made-up
test evidence; hashes prove byte identity, not authenticity or legal ownership.
