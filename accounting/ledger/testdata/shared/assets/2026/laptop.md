---
schema_version: 1
name: Laptop
acquisition_date: 2026-01-01
acquisition_cost: 1080000
method: straight_line
useful_life_months: 36
salvage_value: 0
asset_account: Assets:Equipment
depreciation_expense_account: Expenses:Depreciation
accumulated_depreciation_account: Assets:AccumulatedDepreciation
acquisition_journal: '[[laptop-purchase]]'
views:
  - view: tax
    useful_life_months: 60
  - view: assets-management
    useful_life_months: 36
  - view: assets-tax
    useful_life_months: 60
---
