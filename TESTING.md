# Testing

**English** | [日本語](TESTING.ja.md)

What must hold in iris, and what checks it. `go test ./...` runs all of it, and
CI runs it on every pull request, and the book format, validation and the CLI
(`book`, `validate`, `cmd/iris`, goldens included) on Windows too.

## The golden contract

[cmd/iris/testdata/golden/](cmd/iris/testdata/golden/) holds books, the commands
run on them, and their exact output: report JSON, CSV exports, validate
diagnostics, the files a command writes, and exit codes. Each file is a
[testscript](https://pkg.go.dev/github.com/rogpeppe/go-internal/testscript)
archive: the script at the top, then the book's files, then the expected output
under `want/`.

A golden changes only when a result changes, and a result is what people and
their AI assistants read. So:

- If your change alters a golden, regenerate it with
  `go test ./cmd/iris -run TestGolden -update`, check that the diff is what you
  meant, and say why in the pull request. The maintainer reviews every change
  to the goldens ([CODEOWNERS](.github/CODEOWNERS)).
- `-update` rewrites what `cmp` compares. Output with absolute paths is compared
  with `cmpenv` (`$WORK` stands for the test's folder); edit it by hand.
- `journal complete --apply --revision` names the revision its preview printed.
  When a preview changes, copy its new `revision` into the apply line.
- Every command has a golden: `TestEveryCommandHasAGolden` fails on one that no
  golden runs. A parent that only routes to its subcommands has nothing of its
  own to pin.
- Goldens run only commands both editions have, and every command names its
  dates, so nothing depends on the day the test runs. Where a command records
  the moment it runs, `env IRIS_NOW=…` fixes it.
- A golden never reaches the internet or the developer's own files: the
  addresses iris downloads from point at a closed local port, and the per-user
  files are in the test's folder. A command that needs the network is pinned on
  what it does without it.
- Pin output that programs and assistants rely on: JSON, CSV, written files, exit
  codes. Text written for people changes freely and stays out; for those
  commands a golden pins the exit code and which files appear.

## Package goldens

Every released package version under [overlays/](overlays/) carries
`tests/*.yaml`, and `go test ./overlay` runs every version on today's engine. A
result an earlier release produced keeps coming out. The packages are vendored
from [irisbooks/overlays](https://github.com/irisbooks/overlays) and never edited
here.

## Properties and fuzzing

Both kinds of check run as Go [fuzz targets](https://go.dev/doc/security/fuzz/),
named after what they check, each citing the invariant IDs it covers. They
differ in what they feed the code and what they expect back:

- **A property** checks an invariant on every book a generator can make, not
  on one example. [internal/testgen](internal/testgen/) turns the fuzzer's
  bytes into well-formed books and journals: charts with some sections
  missing, balanced entries with up to six lines, drafts, dates on month
  ends, accounts the chart doesn't list, keys iris doesn't name, quantities
  of a unit (some with a lot), YAML-hostile payees and memos, amounts from one
  minor unit to 10^12, at scale 2 or 0. A property may build other inputs
  from the same bytes: the inventory properties make trade histories that
  never sell more than is held. `FuzzStatementsReconcile`,
  `FuzzYearEndCarriesForward`, `FuzzReplayConserves` and
  `FuzzJournalRoundTrip` are properties.
- **A fuzz target** hands raw bytes to a reader, the way a damaged or
  hand-written file reaches it, and expects no panic; where the bytes read,
  it also checks that they write and read back the same. `FuzzReadJournal`
  and `FuzzReadBookFiles` are fuzz targets.

Each finds what the other can't: a generator never makes the odd inputs people
write, and raw bytes rarely form a book that reaches the accounting.

- `go test ./...` runs each target's seeds: a few hundred generated books or
  histories, plus the example files in the module's `testdata/` folders for
  the readers. That is
  what pull requests run.
- `go test ./accounting -run '^$' -fuzz '^FuzzReadOrder$'` searches further for
  as long as you let it (`-fuzztime 5m`). The
  [nightly workflow](.github/workflows/nightly.yml) fuzzes every target for ten
  minutes each night.
- When a target fails, Go writes the input to the package's
  `testdata/fuzz/<target>/` (the nightly log prints it). Commit that file with
  the fix: from then on it runs with the seeds as a regression test.
- To check a new invariant, add a fuzz target in the package that owns the
  code, cite its ID, and fill in the table below. Extend the generator when a
  property needs books it can't yet make.

## Invariants

What must hold for every book. Tests cite the ID.

| ID | Invariant | Checked today by |
|---|---|---|
| I1 | Every posted journal balances per currency; the trial balance's debit total equals its credit total | Properties (`FuzzStatementsReconcile`), goldens |
| I2 | Assets = liabilities + equity + current-year net income | Properties (`FuzzStatementsReconcile`), goldens |
| I3 | Monthly P&L sums to the annual P&L; each account's ledger sums to its trial-balance row | Properties (`FuzzStatementsReconcile`) |
| I4 | Reading the journal files in another order changes no report; renaming them changes no figure, except where a rename reorders a day's inventory movements, which are calculated in file-name order | Properties (`FuzzReadOrder`; for the inventory calculations (ledger, holdings, analytics, autocomplete), renames that keep each day's order) |
| I5 | Splitting a journal into two balanced journals, or adding a journal and its reversal, leaves every balance unchanged | Properties (`FuzzSplitAndReverse`) |
| I6 | Drafts never change a posted-only report | Properties (`FuzzDraftsIgnored`), goldens |
| I7 | Read → write → read gives the same record, for every file iris writes, from a record or by editing what it read (approving a journal, a hand-written `book.yaml`): journals, assets, `book.yaml`, filings and the prior-year file; writing is idempotent and canonical; every amount reads back as itself | Properties (`FuzzJournalRoundTrip`, `FuzzAssetRoundTrip`, `FuzzConfigRoundTrip`, `FuzzFilingRoundTrip`, `FuzzPriorYearRoundTrip`, `FuzzAmountRoundTrip`, `FuzzAmountText`, `FuzzConfigIdentityEdits`, `FuzzDocumentWrites`), fuzz targets (`FuzzReadJournal`, `FuzzReadBookFiles`) |
| I8 | The year-end opening entry balances and passes validate, and a close that can't carry a holding's units with their cost is refused; the next book's opening balance sheet equals this book's closing one; income and expense start at zero | Properties (`FuzzYearEndCarriesForward`), goldens |
| I9 | Inventory and lots conserve quantity and cost basis: what a sale doesn't take stays held, to the minor unit, and replaying a book's holdings keeps every entry balanced. Only a basis rounded to a unit cost moves, and only within that rounding | Properties (`FuzzReplayConserves`, `FuzzReplayBasisConserves`, `FuzzMulDiv`, `FuzzInventoryComparisonConserves`) |
| I10 | No bytes make a book file reader panic: journals, documents, `book.yaml` and the other config files, assets, filings, amounts. No reader reads a value other than the one written: an amount written as a list or a mapping, or a fraction in a whole-number field, is refused | Fuzz targets (`FuzzReadJournal`, `FuzzReadBookFiles`, `FuzzAmountText`), properties (`FuzzAmountShape`, `FuzzWholeNumbers`) |
| I11 | The oss and online editions give the same output for the same book | The goldens, which the maintainers run in both editions |
| I12 | A package version gives the results it was released with on every later iris | Package goldens (`overlay.TestGolden` runs each carried version's own cases on this engine) |
| I13 | The cash-flow statement's sections sum to the change in cash over the period | Properties (`FuzzStatementsReconcile`) |

"Goldens" in the table means the goldens pin figures on particular books where
the invariant shows. "Properties" means a fuzz target checks it on every
generated book.

I12 is about iris, not about packages: no change here may change what a
released version computes. That a later release of a package keeps the
results an earlier one produced, unless its `fixes` declare the correction,
is the overlays repository's release rule, which its CI holds each release
to (`check-continuity.py`). This repository relies on that rule
(`overlay.Supports`, carried openings) and doesn't check it.
