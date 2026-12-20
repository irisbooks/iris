# Mixed-equipment acceptance fixture

Two synthetic management Books for one owner; one full physical asset is kept
in the business Book. The owner selected 48-month straight-line arithmetic and
an annual 3/5 business-use allocation, flooring the annual business portion.
No tax life, eligibility, consumption-tax or corporate treatment is inferred.

Purchase: 240,049; eight native monthly gross charges: 40,008; closing asset
value: 200,041. Annual allocation: business 24,004 / private 16,004. The original
gross depreciation is retained once, followed by an owner-private-use expense
reclassification and a reciprocal private expense/equity entry. Combined expense
is 40,008 and combined closing net assets 559,992. Bank balances are 259,951 and
100,000. The original asset, purchase and gross schedule are never reduced to a
business fraction. Each Book retains the complete source/basis/request/note.

The native tests compare the gross snapshot with the real engine; ordinary
validation, source hashes, bank observations, original-basis preservation, gross
and net depreciation, balance sheets, separate/consolidated P&L, counterparty
references and explicit annual-versus-monthly rounding are checked. CLI tests
also regenerate the original gross draft and exercise cadence/idempotence guards.
Negative controls retain double entry while cutting the asset basis, expensing
the purchase a second time or repeating the private reclassification.
