# January allocation — synthetic example

The owner explicitly confirms 1/4 business use for 2026-01-01 through 2026-03-31,
using the measured-area record in `raw/area.csv#L2`. This is an assumption in a
test fixture, not a determination of tax eligibility or authentic evidence.

The split, worked once for the whole January charge:

- Gross January rent: JPY 10,001.
- Business share, floor(10,001 × 1/4): JPY 2,500.
- Private remainder: JPY 7,501.
- Source: `raw/rent.csv#L2`, `sha256:e5a22bf56e640afc4880a0ef16dd353c3c56ead85111cd715d9b21dbe3652454`.
- Basis: `raw/area.csv#L2`, `sha256:b6303be8397f238136d4d6c925a41b20f5ffe70c0e737aeb3fb006876dc635de`.

Both Books retain this note and identify their paired entries. The full paying
bank movement is JPY 10,001. Settlement clears the matching accounts; it creates
no additional income or expense. The separate JPY 5,000 owner transfer uses
equity accounts and changes neither consolidated income nor expenses.

Reconcile banks independently and run ordinary validation before any
authorized posting/sync.
