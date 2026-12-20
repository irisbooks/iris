# Complete synthetic fund management Book

Native acceptance for overlay-plan R5/Q1/Q2: full cash payments, explicit whole
units, independent broker holdings/cost statements, partial sale, realized gain,
per-10,000 NAV normalization, dated management valuation and six evidence-backed
cash/quantity/book-value assertions. Overlays are explicitly disabled.

This Book has one acquisition and no fees, taxes, FX, distributions or corporate
actions. It does not establish tax-method, NISA or product eligibility. All
prices and evidence are fictional; price logs are generated only in isolated
test configuration, never committed here or written to the user's account.

| At | Bank | Units | Acquisition/carrying cost | Latest per-unit price | Total worth |
| --- | ---: | ---: | ---: | ---: | ---: |
| 2026-07-31 | 900000 | 100000 | 100000 | 1.2345 (2026-06-30) | 1023450 |
| 2026-08-31 | 926000 | 80000 | 80000 | 1.5 (2026-08-31) | 1046000 |

With no market price, August worth falls back to book value 1006000 and marks
SYNTHFUND unpriced. Missing quantity is a different failure: recording a price
cannot manufacture a holding. Missing proven opening acquisition basis remains
unknown even when quantities, book values and current market valuation exist.

Local P&L with the selected inventory policy uses `iris report pl --mode comparison`;
this output is unapproved. Calculated inventory has comparison figures only, so
default approved local reports refuse this selection.
