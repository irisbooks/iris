# Monthly sales example

This package demonstrates overlay configuration. Its figures are not a statutory return.

1. Select exact account references from the book. For name matching, explicitly use `contains` or `subtree`; Japanese and English names are not treated as synonyms.
2. Configure `sales.memo-required` and `sales.channel` with the same selection if you want those checks and editing hints on the selected accounts.
3. Run `jp-sales-demo.monthly-sales` with `accounts`, `from` and `to`. Inspect the returned accounts and monthly rows before saving.
4. A saved result records the resolved account references. Re-run the recipe explicitly to include new matching account names.
