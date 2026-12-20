# Synthetic fund evidence and valuation

The declared quantity unit is one whole fund unit, scale 0. It is independent of
the NAV quotation denominator. `raw/nav.csv` (sha256:1cabb7c038663b681515a3c762dd3eeb11c1625fc51dcd83f63c626ed10bc1dc) quotes values
per 10,000 units: 12,345 / 10,000 = 1.2345 JPY per unit on June 30, and
15,000 / 10,000 = 1.5 on August 31. The native price precision is six decimals;
record those per-unit amounts as 1,234,500 and 1,500,000 `valueMicro` respectively.
Do not record 12,345/15,000 as one-unit prices or reduce recorded quantities.

After the partial sale, cash is 926,000, holdings 80,000 whole units and known
acquisition/carrying cost 80,000. Management value at August 31 is 120,000 for the
fund plus cash 926,000 = 1,046,000. Book net assets are 1,006,000; realized income
is 6,000 and the remaining 40,000 market uplift is not another journal income.
The July 31 report selects the June 30 observation, not the future August price.

The sources are synthetic acceptance data, not real bank/broker evidence or a
security recommendation. Tax regime and NISA eligibility are unresolved. Generic
inventory methods are not proof of a statutory cost method, especially after
multiple acquisitions, fees, withholding, distributions or transfers.

Primary references checked 2026-10-24:
- [Per-unit NAV example from the fund manager](https://direct.smd-am.co.jp/learn/guide/price/)
- [NTA No.1464, acquisition cost](https://www.nta.go.jp/taxes/shiraberu/taxanswer/shotoku/1464.htm) (law reference date 2026-04-01)
- [FSA NISA overview](https://www.fsa.go.jp/policy/nisa2/know/index.html)
- [FSA current eligible-product references](https://www.fsa.go.jp/policy/nisa2/products/) (list checked 2026-10-23 version)

Price capture is user-scoped and outside the Book. It does not register a unit,
change journal cost/quantity, post, sync this Book or regenerate cloud reports.
Book sync, price sync and cloud report generation are separate explicit steps.
