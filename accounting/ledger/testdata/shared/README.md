# Shared accounting views — executable local proof

From the repository root:

```sh
go run ./iris/cmd/iris report pl --view management --mode comparison --from 2026-01-01 --to 2026-12-31 iris/accounting/ledger/testdata/shared
go run ./iris/cmd/iris report bs --view tax --mode comparison --as-of 2026-12-31 iris/accounting/ledger/testdata/shared
go run ./iris/cmd/iris report pl --view assets-management --view inventory-average --mode comparison --from 2026-01-01 --to 2026-12-31 iris/accounting/ledger/testdata/shared
go run ./iris/cmd/iris report pl --view assets-tax --view assets-management --view inventory-average --view-conflicts first-wins --mode comparison --from 2026-01-01 --to 2026-12-31 iris/accounting/ledger/testdata/shared
```

The book starts with bank/equity of 2,000,000 yen, buys ten units for 100,000 and ten for 200,000, sells five for 120,000, and acquires a laptop for 1,080,000. Management uses FIFO and 36-month straight line; the tax-labeled analytical view uses moving average and 60 months. No fees, FX or legal eligibility assumptions.

| Year-end result | Management | Tax-labeled comparison |
| --- | ---: | ---: |
| Sale cost / gain | 50,000 / 70,000 | 75,000 / 45,000 |
| Remaining units / inventory | 15 / 250,000 | 15 / 225,000 |
| Depreciation / equipment net | 360,000 / 720,000 | 216,000 / 864,000 |
| Bank | 740,000 | 740,000 |
| Profit / assets and equity | −290,000 / 1,710,000 | −171,000 / 1,829,000 |

`views` declares the purposes once and overrides only the differing root policy/life. `facts` preserves actual sale proceeds and units; the recorded FIFO `lot` in the sale's financial lines is a calculated result, not an instruction to the average method. Purchase `lot` identifies each original acquisition. Omitting `inventory.recipe` invokes the generic core calculation; versioned regional recipe outputs are not implemented by this proof.

Repeated `--view` flags compose explicit payloads on top of the shared root. `assets-management` plus `inventory-average` produces 360,000 depreciation and 45,000 sale gain, for a profit of −315,000; shared bank and quantities stay 740,000 and 15. `assets-tax` plus `inventory-fifo` produces a profit of −146,000. Different explicit values for the same field fail with the file, view names and field path. For example, `assets-management` plus `assets-tax` conflicts at `useful_life_months`. `--view-conflicts first-wins` gives the earlier flag priority while preserving later nonconflicting fields. The fourth command above uses 60 months and produces −171,000. Arrays replace as a whole, and explicit nulls remain overrides. All declared views and the composed ledger must validate.

Local MCP `report` accepts `view` as a name or ordered array and `view_conflicts` as `error` (default) or `first-wins`. JSON returns `selection.views` and `selection.viewConflicts`. Omitting all views selects the book default; explicit views inherit the shared root without implicitly applying that default's payload. File `schema_version` remains 1.

Comparisons leave all source bytes unchanged. They return selection/mode/input-horizon metadata and never promote virtual results to posted. Approved named/calculated views, retained openings/results, fees/FX, exceptional operations, periodic methods and cloud selection remain pending. The tests also consume the pure inventory engine's remaining state independently; this does not establish standalone year-book file rollover yet.
