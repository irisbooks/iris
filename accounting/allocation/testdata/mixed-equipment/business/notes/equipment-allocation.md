# Mixed equipment — synthetic management-book example

The owner keeps the complete equipment asset in the business Book and selected
straight-line arithmetic over 48 months, with a JPY 1 residual. This is an assumed
management treatment, not a tax-method/life/eligibility determination.

- Acquisition and full paying-bank movement: JPY 240,049.
- Native gross schedule: eight May–December charges of JPY 5,001 = JPY 40,008.
- Native closing carrying value: JPY 200,041.
- Explicit annual use basis: 3/5, floor once for the annual gross charge.
- Business expense: JPY 24,004; private remainder: JPY 16,004.

`raw/gross-depreciation.csv` is a retained synthetic export of the native
schedule, not an original supplier or bank document. It binds the asset source
hash. The executable tests compare it with the actual native schedule.

Keep the gross depreciation entry exactly once. The business reclassification
debits owner drawings and credits depreciation expense by JPY 16,004; it never
credits accumulated depreciation again. The personal counterpart debits private
equipment-use expense and credits owner contribution by JPY 16,004. Neither
entry moves cash. Combined expense remains the gross JPY 40,008.

This annual basis/rounding does not authorize monthly rounding: flooring each
of eight JPY 5,001 charges at 3/5 would give JPY 24,000 business expense instead.
Choose one charge grain and use one depreciation cadence per year. Do not post
both monthly and annual gross entries or repeat the reclassification. Reversal
uses the original recorded shares, not a newly selected fraction.

The split writes no journals and establishes no tax eligibility. The fixture uses
explicit off for optional packages and demonstrates native management arithmetic.
Check actual facts, applicable policy and accounts before any authorized posting.
