# CLI command reference

Every `iris` command, grouped by purpose. `iris --help` separates books,
bookkeeping, reports, sync, portfolio, AI integration, cloud administration and
installation. Command placement does not imply that it is offline.

- Local book commands accept `--book-path PATH` or their documented positional
  book path. With neither, they find the nearest book above the current folder.
  Portfolio commands accept `--books-dir PATH` or an explicit list of folders.
- Per-book cloud commands (`iris api …`) accept `--book-id ID`, their positional
  cloud ID, or `IRIS_BOOK`. Account commands need no book selector. Cloud access
  requires `iris api login` or `IRIS_API_TOKEN`.
- `clone`, `sync`, `seal` and `reopen` use the network. Linked `yearend` creates/syncs
  the next cloud book unless `--local` is chosen. `price sync`, package downloads
  and `update` also use the network.

`iris <command> --help` is the source for a command's flags and arguments in
the version you run; this reference explains behaviour, output shapes and
procedures that span commands. Add `--full` for the page and every page under
it in one read (`iris report --help --full`; `iris --help --full` is every
command). Add `--json` to get the pages as data: each page's text, its flags
(name, whether it takes a value) and its subcommands. Help works offline
without a book or login, writes to stdout and exits 0. Flags may precede or follow arguments; `--` makes the remaining arguments
literal. Boolean values use `--flag=true` or `--flag=false`; a separate value
(`--json false`) is refused with that hint.

Calculations (`journal complete`, `overlay recipe`, and derived values in
`validate`) write only with `--apply`.
Recipes also need `--out PATH`. Action commands such as `yearend`, `overlay select`,
`overlay upgrade`, and `seal` perform their named action; `--dry-run` previews
it. `yearend` carries balances into the next book; `seal` separately locks
the current year, and `reopen` unlocks it for amendments.

Commands print their result as text; most accept `--json` to print the same
result as one JSON document instead. The text is rendered from that JSON, so
both hold the same values under the same names: values as `name: value`, lists
of records as aligned tables with amounts on the right, nested records
indented. Successful data goes to stdout;
errors go to stderr. Exit 0 means success, 1 an operation/check failure, 2 invalid
arguments/setup, and 3 a terminal sync disconnect.

A name that is not a command prints `iris: unknown command "<name>"` and the
command list (`unknown subcommand` and that command's list one level down) and
exits 2; a close misspelling adds a "Did you mean" guess. An unknown flag exits
2 with the command's usage. The commands and flags are exactly those
`iris --help` and `iris <command> --help` list.

Results printed with `--json` share one convention: dates are
`YYYY-MM-DD` strings, and the document is pretty-printed with a two-space
indent. **Amounts are decimal strings in the book currency**, written the way
journal files write them (`"54.99"`; `"1200"` for ¥1,200), so a figure you
copy out of a result goes straight back into a journal or a command argument.
A result with amounts names its `currency` and `currencyScale` (how many
decimal places the book uses). Quantities are decimals at their unit's scale
(`"0.5"` for half a bitcoin) and prices are decimals of one whole unit
(`"9850000"`). Where you would add rows up, the result carries the total
already. The output shapes below are written as key skeletons — `?` marks a
key that is omitted when empty.

JSON result fields use **lowerCamelCase** across CLI commands: `fiscalYear`, `commonCompletions`, `referenceData`, `localSha`,
`detectedAt`, `versionId` and `sizeBytes`. This replaces the former snake_case
result keys; update scripts to use the new names.

Dictionary keys, package fields, recipe parameters, source documents and JSON
input schemas retain their declared names. CLI flags, saved Book files, REST
and remote MCP wire schemas keep their documented spelling.

For assistants: a balance row's `net` is always numeric, `0` for a cleared
account; with `type` it follows the account's native direction, without it it
is `debits - credits`. Read results with `--json`; the text layout is for people and is not a contract.

## Books and fiscal years

### iris init

Create a new book. Bare `iris init` runs a guided wizard in the current directory.
With flags, supply a destination path (`.` for the current directory) to skip the
prompts.

```bash
iris init [flags] <path>
```

| Flag | Meaning |
| --- | --- |
| `--name` | Book display name |
| `--region` | Region code (ISO 3166-1 alpha-2); `iris init --help` lists the supported ones. Required; there is no default |
| `--preset` | Setup intent: `personal` (household chart) or `business` (default). Legal entity and tax status remain independent |
| `--language` | Language (ISO 639-1) |
| `--chart` | Starter-chart variant, where the region offers several (`iris init --help` lists them). A region without a chart of its own gets a neutral starter chart |
| `--currency` | Currency (ISO 4217); defaults to the region's |
| `--fiscal-start-month` | Fiscal-year start month 1–12 (default 1, January — pass `4` for a year that starts in April) |
| `--fiscal-year` | The fiscal year the book covers (YYYY; default: the one holding today) — e.g. last year's, when you're catching up on its filing |
| `--sample` | Seed ~40 demo journals for the business chart; unavailable with personal setup |

`iris init` never contacts the cloud, even when you are signed in: a book is
born as a local folder. To put it online, run [`iris api books new`](#iris-api-books)
inside it.

The interactive wizard, `iris init` with flags and **Create a book** in
`iris view` (`iris docs iris-view`) use the same static planner. Every new book starts with the common packages,
which iris carries, so creating a book needs no network. Personal setup uses
household accounts. A business book is also suggested its region's packages.
iris doesn't carry those, so init prints the two commands that add them:
`iris overlay install` downloads and verifies the copies, and
`iris overlay select` turns on the complete set. The exact package copies are stored in
the book before the config that selects them is written. The config's
`creation` marker records the initial preset/version; edits, clone and year-end
use the actual Book files without reapplying it. Setup guidance leaves tax
applicability, evidence and account mappings for explicit decisions.
Init also prints the selected/resolved package sources and up to three tasks,
each with its `iris status --task` command. An older package without task metadata says that its task list is limited;
init never shows a newer release's task as if it belonged to the older one.

### iris clone

Download a cloud book to this computer. `iris init` creates a new book;
`iris clone` fetches one that already exists in the cloud, for example on a
second computer or for your accountant. Requires sign-in. A cloud book holds
the files its folder pushed with `iris sync`. Cloning preserves the synced
`AGENTS.md`. Missing guides in older books are filled before the clone
is published; local `CLAUDE.md` and `README.md` entry files are added when absent.
Existing custom files are preserved.

```bash
iris clone [--force] [--json] <book-id> [dest]
```

Without `dest`, the folder is named after the book and its fiscal year
(`Acme-2026`, `サンプル商店-2026`), the name `iris yearend` continues. Download
progress goes to stderr every two seconds; the summary names the book, its
fiscal year and the folder it landed in. Clone also reads the book's seals and
settings, so a sealed year refuses edits and `iris status` shows its seal before
the first sync.

**Output shape** (`--json`):

```text
{ status, bookId, name?, fiscalYear?, path?, files, bytes, guidesAdded[],
  error?, errorDetail?{ kind, status?, retryable, phase?, elapsedMs? } }
```

`status` is `ok` or `error`; a refusal or failure keeps its exit code and
reports `error` (and `errorDetail` for a failed request) the way
[`iris sync`](#iris-sync) does. `path` is absolute.

### iris status

What the book is and what can be done in it, in one screen. It reads this
folder and what this computer already has, and never connects or logs in.

```bash
iris status [--json] [path]                                    # everything, in one screen
iris status --task <task-id> [--record <file>] [--json] [path]  # one task in detail
iris status --record journals/2026-10/entry.md [--json] [path]  # one journal or asset record's context
iris status --packages [--json] [path]                         # the selected packages in full
```

The screen shows, in order:

- **Identity**: the name; the Book ID, or the Local ID marked `(not online)`;
  region, language, currency and fiscal year.
- **Seal state**: `not online (no cloud seal)`, or the cloud's state as of the
  last sync, with `Checked at:` and the reminder that `iris sync` (network)
  refreshes it.
- **Drafts**: how many `draft` journals the book has.
- **Packages**: the selected versions; `Not selected:` copies the book keeps
  but doesn't use; `Local layer:` the book's own `config/overlays/`. `Index:`
  is the package index on this computer, either built into `iris` (with its
  serial and date) or the one `iris overlay upgrade` or `iris view` last
  fetched. `Newer:` lists newer versions of packages the book has, and
  `Not in book:` the newest version of each package for the book's region, or
  for every region, that the book doesn't have.
- **Tasks** (ID and title), **Recipes** and **Guides** (their IDs), and
  **Diagnostics** in full.
- **Next**: `iris status --task <ID>`, `iris status --packages`,
  `iris overlay upgrade --dry-run` (network: fetches the newest package index
  and lists updates) and, for an online book, `iris sync` (network).

`--task` takes an ID from the task list and shows that task: its summary, the
fields it reads or asks for, the operations (recipes, completions,
derivations) and rules that serve it, what it covers, what stays your
judgment, its guide and its examples. The task must exist in the exact package
version the book selects; an older version without task metadata says its
task list is limited instead of borrowing a newer release's. Add `--record`
with a file under `journals/` or `assets/` to see that record's values against
the task's fields; `--record` alone shows the context for that one record. If
a file changes while it is being read, the command stops; run it again.

`--packages` shows the selected packages in full: pins, fields with their
accepted values, rules, recipes with their `--set` parameters, derivations,
completions and guides. With `--json` it adds rule conditions and assertions
and parameter schemas. It can't be combined with `--task` or `--record`.

What `iris status` shows is reference data, not validation, an eligibility
verdict or permission to change or post. A missing package copy is reported,
never installed. An archive folder shows its archive marker and skips the
packages.

**Output shape** (`--json`):

```text
{ name, bookId, region, language, currency, fiscalYear, fiscalStartMonth,
  archived, archive?{ sourceBookId, fiscalYear },
  draftCount?, remoteDeleted?, packageContext?,
  sealStatus{ fiscalYear, state, source, checkedAt?, sealId?, sealedAt?, supersedesSealId?, reason? },
  context?, contextError?, packages?,
  packageIndex?{ source, serial, issued?, fetchedAt?, updates[{ pin, newer }],
    notInBook[], refresh, error? } }
```

`--json` alone prints all of it. With `--task`, `--record` or `--packages`, it
prints only that part: `--task` and `--record` the shape of `context`, and
`--packages` the shape of `packages`.

`archive` appears only inside an archive folder, `draftCount` only when the
drafts could be counted, and `remoteDeleted` only when a sync found the cloud
book deleted. The files stay in the folder; run `iris api books new` in it to
put it online again as a new cloud book.

`packageContext` is the short summary `iris init` also prints: selected and
resolved packages, up to three tasks and the diagnostic count. `context` holds
the requested, available and enabled packages, the task list, diagnostics and
the revision of each file read; `contextError` says why it couldn't be read.
`packageIndex.source` is `built-in` or `fetched`; `updates` and `notInBook`
are the `Newer:` and `Not in book:` lines; `refresh` is the command that
fetches a newer index (network).

`sealStatus` is the last seal state this computer saw for the fiscal year.
`iris status` shows saved data; run `iris sync` to refresh it.

- `closed` and `reopened` include the active seal ID, the original close time
  and the superseded seal ID when known; an old closed flag can lack the IDs
  and time.
- `unsealed` means the last complete read found no seal.
- `unknown` means the saved state is missing, corrupt, unbound or from another
  endpoint; `reason` says why and what refreshes it.
- `checkedAt` is when a server read, a close or a reopen last succeeded; a
  failed refresh keeps the previous data and time.
- `local-only` is a local book with no cloud seal.
- `archive` describes the local archive marker and does not claim the live
  cloud is still closed.

A clone reads the seals before it finishes. Local unsynced files may differ
from the sealed sources.

The remote connector (`iris docs remote-connector`)'s
`get_book_status(book_id, package?, task?, field?, guide?, example?)` reads a
bounded reference subset from synced Book copies. It returns stored
selection/settings, declared field/task metadata, accepted hashes and the checked
Book revision/time. An exact package source is required for a guide; an example
also requires its declaring task. Package and `book:<hash>` sources are read
without compiling their expressions. Compatibility, applicability, requiredness
conditions, execution plans, validation and replay remain
unevaluated. Missing tax settings stay missing. Unsynced local changes are excluded;
references do not authorize actions. Current grant/token checks apply to each read.

### iris yearend

Create the next year's book and carry forward opening balances. This leaves
the current year open; close it separately with `iris seal` when ready.
A book covers one fiscal year, so `iris yearend` creates the next one as a
standalone copy, in a new folder beside this one (`acme-2025` →
`acme-2026`; `--to` picks the folder). The new book gets:

- `config/` — `book.yaml` with `fiscal_year` advanced and its own book ID,
  the chart of accounts, `rules.yaml` and `config/overlays/`;
- the guides (`README.md`, `AGENTS.md`, `CLAUDE.md`) and the policy notes
  (`decisions.md`, `workflow.md`, `todos.md`, `open-questions.md`);
- the fixed assets still held when the new year starts;
- an opening-balances journal at
  `journals/<YYYY-MM>/0000-opening-balances.md`, dated the new year's first
  day and tagged `opening-balance`. Balance-sheet accounts carry forward at
  their closing balance (with quantities for currency, crypto and other
  unit-tracked holdings); income and expense reset to zero; net income folds
  into the equity account marked `retained_earnings: true` in
  `config/chart-of-accounts.yaml`, or the chart's only equity account when
  none is marked. The owner's accounts (`owner: true`) also start the new
  year at zero: their balances fold into that same account, so the owner's
  capital goes up by the profit and contributions and down by the draws. With several equity accounts and none marked, the run stops
  and asks you to mark one;
- `config/prior-year.yaml`: last year's figures per account (its opening
  balances and each month's posted totals), so the new book's P&L and balance
  sheet can compare with last year on their own (`--compare prior-year`).
  `iris validate` in the new book checks that this file and the
  opening-balances entry agree: each asset and liability account's closing
  balance last year must be what the entry carries, and equity with last
  year's profit must match the entry's equity in total. A difference (after
  either was edited, or after last year changed) is a warning; run
  `iris yearend` again in last year's book to rewrite both.

Entries already dated in the new year **move** to the new book, with the raw
files they cite. Earlier journals, `compiled/`, `filings/`, parse caches and
disposed assets stay here. `--carry notes,raw` copies all of `notes/` or
`raw/` as well. Run `iris yearend` once more just before `iris seal`: sealing is
refused while this book still holds entries dated in the new year.

If this book is linked to the cloud, the same run creates the new book's
cloud copy — everyone with access to this book gets the same access, and
this book's inbound email address moves to the new one — then syncs both
books. It asks first; `--yes` skips the question (needed when no terminal is
attached), and `--local` makes only the local book.

Nothing links the two books afterwards. To carry a late correction to the
old year, fix it in the old book and run `iris yearend` again with the same
`--to`: the new book's opening entry is refreshed (identical results are a
no-op), and entries dated in the new year that appeared in the old book since
are moved. The new book's config and notes are left as they are. Once the new
year is sealed, its opening entry is frozen — a mismatch is reported with
remedies, never silently rewritten. Drafts still dated in the old year produce a warning; drafts are not carried
forward.

It takes no year: a book covers one fiscal year, and the next book covers the
year after it.

```bash
iris yearend [--to PATH] [--carry notes,raw] [--local] [--yes] [--dry-run] [--json] [path]
```

Re-running against a next-year book that is already online verifies its cloud
settings and seals, then refreshes it. The new book syncs successfully before
the old book syncs its removals. If the cloud book was created but its ID could
not be written into the new folder, run `iris yearend` again with the same
`--to`: it returns the same cloud book rather than creating another.

`--dry-run` prints a preview of opening balances, moves and cloud actions, plus
the count of unposted drafts excluded. It writes nothing. `--json` prints that
plan as one object (`status: "preview"`); without `--dry-run` it carries the plan
out and prints the same object with `status: "done"`, plus `cloudBookId` when the
next book has a cloud copy. A `--json` run asks nothing, so creating a cloud
book needs `--yes`.

An opening-balances entry you wrote yourself for the new year is replaced by the
generated one: the run deletes it from this book, and the plan lists its path in
`journalsToRemove` (absent when there is none) rather than counting it in
`journalsToMove`. When this year has no balances to carry, no opening entry is
generated and yours moves to the next book like any other entry.

The run holds the sync lock of this book and of an existing next book while it
writes, and works the plan out again first. While a sync of either is running it
refuses and changes nothing; run it again when the sync has finished.
`--dry-run` needs no lock.

### iris seal

Close the linked cloud book's fiscal year (a period seal). A book covers one
fiscal year, so the command takes no year. The server locks the whole book
except `raw/`, `notes/`, and `AGENTS.md`: every journal, whatever its date, and
`config/`, `assets/`, `filings/`, `compiled/`. Local files can still be edited, but locked
changes cannot sync; the year's files stay in your working tree. To amend a sealed year, run `iris reopen`. While the year is
reopened, changes to the locked scope are flagged in the audit trail
(`iris api history`). When you are done, run `iris seal` again to close the
year; the new seal replaces the old one, and the old one stays in the history.
`--dry-run` lists the files the seal would lock, without sealing. Sealing is
**refused** while the year still contains drafts — a sealed year must be fully
resolved — and while the book holds entries dated after the year. Post each
draft if it belongs in the year, or delete it if abandoned. Move entries dated
after the year into the next year's book with `iris yearend`, or fix their
dates. `--dry-run` lists the blockers.

Run `iris validate` locally before syncing and closing. Local clients check
package rules and replay recorded recipes using definitions retained in the Book;
the cloud does not execute those definitions or certify that those checks passed.
When `config/balance-assertions.yaml` is configured, `--dry-run` runs the balance check on the synced data and shows the book
balance, the observed balance, the difference, the scope and the evidence
status. Unresolved balances or evidence block closing.
Correct the source records or observations locally, review the evidence, sync,
and preview again. Local unsynced changes are outside this preview. A missing or
stale native source mirror after sync needs a server projection rebuild; seek
support from the [Discord community](https://discord.gg/wZDsv9gyb9).

```bash
iris seal [--dry-run] [--json] [book-path]
```

`--json` prints one object with `dryRun` and `periodKey`. A preview adds
`alreadySealed`, `fileCount`, `totalBytes`, `files` (`path`, `sizeBytes`),
`drafts`, `reconciliation` when balances are configured, and `ready` (no drafts
and nothing unresolved); a blocked preview still exits 0. Sealing adds `seal`
(`id`, `periodKey`, `sealedAt`, …).

Run it in the linked book's folder or pass `--book-path`; it closes that book's
cloud copy.

### iris reopen

Unlock the book's sealed fiscal year for amendment; like `iris seal`, it takes
no year. The seal is unlocked on the server
(the book's journals and `config/`, `assets/`, `filings/`, `compiled/` are
locked until this runs; edits to that scope after reopening are permanently
flagged as post-seal edits). `raw/`, `notes/`, and `AGENTS.md` remain writable
throughout.
Sealing locks the year; it does not remove files. The year's files are still
in your working tree, so there is nothing to restore: edit them directly, run `iris sync` to push
your edits, and `iris seal` to close the year again.

```bash
iris reopen [--json] [path]
```

`--json` prints `status` (`reopened`), `fiscalYear` and the reopened `sealId`.

## Bookkeeping and accounting rules

### iris validate

Validate a book's structure and entries: YAML, double-entry balance, account
existence, date consistency, status values, and the rules of the packages the
book selected. Open todos (`- [ ]` items) in a journal's body are warnings.

```bash
iris validate [--v] [--json] [--apply [--file PATH]] [path]
```

`--apply` records the values the selected packages derive for you — reported as
hints, such as a tax amount a package computes for a line — into the files,
then validates again. `--file PATH` (book-relative) records only that file's.
When there is something to record it holds the book's sync lock, so it refuses
and writes nothing while a sync is running; run it again when the sync has
finished.

Package checks share input, execution and output limits across the entire Book.
If a limit is reached, `overlay.checks-incomplete` is an error and `--apply`
writes no proposals, including hints collected earlier. Core accounting checks
continue. Validation checks the recorded candidate; it does not run a preparation
chain to repair it. See the book-format reference for the resource limits.

`--v` prints every file scanned; `--json` emits issues + counts and exits 1
on errors.

**Output shape** (`--json`):

```text
{ book, bookOk, chartOk, journals, assets, notes,
  errors, warnings, hints, ok,
  issues[{ severity, file, code?, message, references?, source?, recordable? }],
  checked{ lines, citations, accounts, closedAccounts, filings,
           holds[{ id, of, unit, failing }],
           packages[{ source, pin?, rules, suggestions, targets[], found }],
           reproduced[{ kind, file, ok, … }] } }
```

`checked` says what the pass did, so a clean result shows its work. `holds`
lists iris's own guarantees (`balanced`, `accounts`, `documents`, `months`,
`closed`, `chart`): `of` records were checked, in `unit`, and `failing` of them
have a finding that breaks it. A book with `strict_accounts: false` reports
`accountsPrefixed` in place of `accounts`: every line's account is in the chart
or starts with a recognized top-level name. `packages` lists each package whose rules or
suggestions ran, the records they run on, and how many findings it raised.
`reproduced` lists each balance check (`assertion`), recorded figures
(`filing`) and depreciation schedule (`schedule`) worked out again, with `ok`
when it matched.

`code` is a stable catalogue key — `journal.date-required`,
`chart.duplicate-path`, `asset.ikkatsu-cost-range`, and so on. Branch on it
rather than on `message`, which is translated. `ok` is `errors == 0`; warnings
and hints affect neither `ok` nor the exit code. `source` names the package that
raised a finding, or `book` for the book's own definitions in `config/overlays/`;
iris's own checks have none. `recordable` marks a suggestion `--apply` records. The **Checks**
screen of `iris view` gives the same findings in the same shape.

### iris journal complete

Preview completion of an existing journal, draft or posted, using the
completions of the book's selected packages. Leave an amount you want
calculated as `null`; the [package docs](https://github.com/irisbooks/overlays/blob/main/README.md) (offline: `iris docs package-list`) describe what each package
completes.

```bash
iris journal complete [--book-path PATH] [--completion ID] [--apply] [--revision HASH] <journal>
iris journal complete journals/2026-10/2026-10-21-sale.md
iris journal complete --apply --revision <preview-revision> journals/2026-10/2026-10-21-sale.md
iris journal complete --completion <completion-id> journals/2026-10/2026-10-21-sale.md
```

The path is relative to the book. Omitted `--book-path` finds the current book.

The result has these keys (as JSON with `--json`):

- `proposal` — the complete proposed Markdown
- `allocations` — quantities, costs (decimals, as the journal writes them),
  lots and effective methods
- `balanced` — the line filled with the amount that balances the entry
- `name`, `description` — the completion's own short name and what it
  calculates
- `overlayName` — the name of the book's own layer
- `policy` — the inventory policy applied, with its description
- `reasons` — why the proposal set each figure, by line
- `revision` — identifies the inputs and the proposal

A completion that would leave the journal unchanged
doesn't conflict with one that changes it. Preview writes nothing. `--apply` recalculates before
writing and refuses a stale revision. It leaves the journal's status as it
is and does not sync. Archived books and known sealed years refuse apply, and
so does a posted journal while the book's posting approval is on.

When nothing can be proposed, the command exits 1 and prints the refusal:
`refusal.reason` and `refusal.message`. `refusal.reason` is one of:

- `completeSeveral` — more than one amount is `null`
- `completeQuantity` — a quantity line needs its amount
- `completeUnbalanced` — nothing is `null` and the amounts differ
- `completeZero` — the missing amount would be zero
- `completeSide` — the `null` amount is on the wrong side
- `completeAccount` — an account isn't in the chart
- `year` — the date is outside the fiscal year
- `completeNone` — no selected completion applies
- `completeConflict`, `completeNotChosen` — described below
- `completeOther` — the message carries the engine's reason

For `completeConflict`, the book's
completions disagree: `choices` holds each one's full preview, and
`--completion ID` takes the proposal of one of them, for preview and for
`--apply`. When there is only one proposal and you pass `--completion`, it must name the
completion that made that proposal; any other ID is refused with
`completeNotChosen`. Nothing chooses for you.

A package that supports it (one with bindings v5 preparation points) can also
fill missing extra fields before the amount is completed, classifying first
and then calculating. The result includes
`preparationPlan` and `preparationTrace` with exact providers, consumed inputs
and proposed values. Apply saves per-field provenance in `preparation_source`;
ordinary `iris validate` can replay it from retained Book definitions. Preparation
preserves authored values and requires balanced source postings.

Completions come only from the packages the book selects, each from an exact
Book copy under `config/overlay-packages/`; new Books select the common ones.
Omitted or empty selections enable none, and embedded releases and caches never
supply a fallback. A specialist package or a trusted Book-local completion can
replace a common completion with the same ID.

`iris status --packages` lists completions.
Trusted book-local or selected published `completions/*.yaml` definitions can
choose native `balance` or `inventory` primitives. A matching ID replaces the
common definition; conflicting active proposals fail. Unavailable or untrusted
selected policy must be repaired before completing a journal.

### iris reconcile

Check the balances you recorded in `config/balance-assertions.yaml` — a bank
statement's closing balance, a cash count — against the book, offline.

```bash
iris reconcile [--json] [path]
```

The result shows, for each observation, the recorded and observed balance, the
difference and whether its evidence file still matches. Exit 1 means a
mismatch, missing or changed evidence, or invalid input. Without the file, or
with an empty list, there is nothing to check. Nothing is rewritten or posted;
`iris validate` reports the same failures. Closing a cloud year runs the same
check on the synced copy and refuses unresolved observations, so sync first.
See the format and complete example (`iris docs book-format-reference --section balance-assertions`).

For assistants: results carry account, date and fiscal year,
measure/unit/scale, posted or explicit posted-and-drafts scope, normal
direction, exact decimal strings for actual/expected/difference,
and evidence status. A pass does not certify package policy or the authenticity of
the source evidence.

### iris asset

Fixed-asset depreciation and reporting.

```bash
iris asset schedule [--json] [path]  # each asset's depreciation in the book's fiscal year
iris asset depreciate [--apply] [--json] [path]                  # one FY-total entry per asset, dated the FY's last day
iris asset depreciate --month YYYY-MM [--apply] [--json] [path]  # or that month's entries (status: draft)
```

`depreciate` is a calculation: without `--apply` it previews the drafts it
would write and changes nothing; `--apply` writes them. It never posts or
syncs.

With `--json`, `schedule` prints `asOf`, `currency` and `assets` (each with
its `file`, cost, opening, period and closing book values and accumulated
depreciation as decimal strings, `disposed` with the disposal date when it was
sold or scrapped, and `booked` with the year's depreciation drafts and their
status once `depreciate` wrote them) for the book's fiscal year, from
`periodStart` to `asOf`, plus `fiscalYear` and `totals`: the year rolled
forward over every asset (`openingBookValue` + `acquired` − `depreciation` −
`disposedBookValue` = `closingBookValue`). The **Fixed assets** screen of
`iris view` shows the same figures.
`depreciate` prints `cadence`, `fiscalYear`, `date`, `currency`, `applied`
(whether the drafts were written), the `proposals` (`path`, `asset`, `amount`),
those `skipped` because they already exist, the `noActivity` count and any
`failed` assets.

Pick one cadence per fiscal year: `depreciate` refuses to write annual entries
into a year that already has monthly ones, and vice versa (mixing them would
double-count). While it writes, `depreciate` holds the working-tree lock. It refuses a year
it knows is sealed, and a year other than the one the book covers. Its seal
information is a local copy, so a year with no seal recorded locally may
still be sealed in the cloud.
For an explicit mixed-use manual pattern, keep gross depreciation once and
record a separate private-use reclassification; see
the complete example (`iris docs book-format-reference --section mixed-use-equipment-with-a-full-acquisition-basis`).

Native work is bounded; an invalid or excessive asset schedule is an error.
See schedule limits (`iris docs book-format-reference --section schedule-recording-the-table-instead-of-computing-it`).

### iris overlay

Manage the book's packages: versioned common and regional rules, calculations
and derived values. The command, like the `overlay:` or `overlays:` key in
`config/book.yaml` that pins them, uses their technical name "overlay". The
book's own `config/overlays/` extends them when present.

```bash
iris overlay install [--pin id@version ...] [path]                  # copy exact definitions into the Book; selection unchanged; may download
iris overlay select --pin id@version [--pin ...] [--dry-run] [--json] [--revision HASH] [path]  # complete enabled set; --off disables optional packages
iris overlay example <task> <file#case> [path]                      # read a task's actual executable example
iris overlay guide <id[#section]> [path]                                     # read a pinned package workflow guide
iris overlay recipe <id> --set name=value ... [--out <path> --apply] [path]  # run a recipe; --apply records it with provenance
iris overlay test [--json] [path]                                   # run the golden tests of every layer in effect
iris overlay test --dir <overlay-dir> [--json]                      # run one published package's golden tests, outside any book
iris overlay fetch [path]                                           # download + verify the version the book pins, if this iris lacks it
iris overlay upgrade [--to <id>@<version>] [--dry-run] [--json] [--revision HASH] [path]                   # move the pin to the newest published version (or --to)
iris overlay trust [--source book:HASH] [path]                       # trust the current layer or one exact retained local source on this machine
```

`iris status` lists the task, recipe and guide IDs that `example`, `recipe`
and `guide` take, and `iris status --packages` the recipes' parameters. A recipe parameter that
accepts only one value can be left out of `overlay recipe`: it is filled with
that value. With plural pins, `fetch`
verifies every member and upgrade checks the complete candidate set. `--dry-run`
may populate the verified cache but leaves book files unchanged. See
book configuration examples (`iris docs book-format-reference --section configure-shared-rules-and-recipes-for-your-book`)
for stored defaults and account selectors.

`recipe` prints the proposal; with `--apply --out PATH` a schedule recipe rewrites the
asset file (`schedule:` + `schedule_source:`) and a figures recipe writes a
filing under `filings/`. Map-valued params are passed as `--set name='{"1": 90}'`.

`fetch` fills the verified distribution cache only. `install` copies exact
embedded or signed release bytes into `config/overlay-packages/`; it does not
change selection. `select` checks the complete exact set, settings, dependencies
and local-layer compatibility. Omitted/empty selection and `select --off` enable
no optional packages. Core structural/accounting checks remain active.

#### Change the enabled selection

`iris status` tells the copies the book keeps (`Not selected:`) from the
enabled pins, and `iris status --task` shows a task's applicability. Installing a copy or reading a
guide does not enable its policy. Selection validates and applies in one call:

```bash
iris overlay select --off ./books/example
```

From inside the Book, `iris diff config/book.yaml` shows pending selection edits
against the last successful sync. Before the first sync, files appear as added.
After syncing, use file history to inspect earlier changes. To inspect the
definition and provenance impact before applying, preview is optional:

```bash
iris overlay select --off --dry-run --json ./books/example
iris overlay select --off --revision REVISION_FROM_PREVIEW ./books/example
```

For another selection, repeat `--pin` for **every** desired exact version,
including dependencies. Both preview and apply report before/after pins, required versions,
changed rules, recipes, derivations, completions, fields and preparation points.
A missing provider, incompatible version or cycle blocks apply; choose a complete
compatible set explicitly. No dependency is downloaded or enabled automatically.

`affectedResults` inventories recorded asset schedules, filing sources and
prepared journal fields whose recorded providers would become inactive. Each
entry identifies its path, zero-based journal line (`-1` for whole records),
field and any raw `sourceView` declaration. This is a provenance inventory,
not a calculation. `retained` means verified
source bytes are present; `will-retain` means apply will preserve the current
local definition with its original parent pins. A source being available, being trusted on this machine, and replaying
successfully are three separate things. Missing historical sources produce a warning;
selection does not repair them. The preview neither checks the ledger nor
replays historical recipes, and does not rewrite recorded amounts or fields.

#### Checks and limits when applying

The selection replaces the whole enabled set; include every existing pin you
want to keep. `--revision` from a preview refuses to apply when the book
changed since that preview. Apply uses the sync lock and
rechecks configuration, definitions, trust, record membership and provenance.
Archives and known sealed settings refuse changes. Seal observations are cached;
an available local write is not proof of current cloud permission or seal state.
Preview creates no runtime/cache files and never connects to a service.

The current writer refuses YAML aliases or merges that would alter other
settings. Preview also refuses incomplete input. The limits are:

| Item | Limit |
| --- | --- |
| Selected packages | 16 |
| Dependency files | 1,024, 64 MiB |
| Captured files | 10,000, 128 MiB |
| Recorded provenance entries | 2,048 |
| Affected provider identities | 64 |
| Preview JSON | 2 MiB |

Upgrade uses the same bounded source/impact review.
An empty selection is never upgraded by region.

#### Upgrade selected versions

```bash
iris overlay upgrade --to id@version --dry-run --json ./books/example
iris overlay upgrade --to id@version --revision REVISION_FROM_PREVIEW ./books/example
```

`--to` replaces one already selected package. Omitting it checks the newest
published versions of selected packages. Dependencies must remain explicitly
selected and compatible; upgrade never adds them. An exact target already
verified inside the Book works offline. Otherwise preview may download verified
release bytes into the distribution cache, while leaving all Book files unchanged.

The preview includes planned `copies`, package `goldenTests`, dependency and
retained-result impact, and `local_source` / `local_source_after` identities and
trust. Fixture test success does not validate the owner's ledger or replay its
recorded results. The upgrade keeps the selection's form in `config/book.yaml` (a single pin or
a list) and leaves unrelated settings alone. Before it updates the package a
book's own layer builds on (its parent), it saves the layer's original content
and parent versions.
An active trusted layer keeps trust only for the reviewed parent change;
untrusted layers stay inactive.

`--revision` from the preview refuses an upgrade when the book changed since
that review. If a write fails, the upgrade rolls back only what it wrote itself and nobody
has changed since; edits made in the meantime are kept. Verified source copies
may already have been saved before the failure. A book whose upgrade was
interrupted runs on the packages `config/book.yaml` names, its own trusted layer
included.

Runtime resolution and historical replay use only Book-contained definitions.
A missing, changed, incompatible or competing copy produces a diagnostic and
never executes a regional, embedded or cached substitute. `upgrade` checks
candidate goldens/settings, copies new definitions before selecting them and
retains old versions and local-layer content with its original parent pins.
Disabling does not remove stored fields or recorded results. Clone/sync carry
the Book copies; ordinary reads never install them. Cloud stores definitions
and results as data, runs host integrity/security guards, and does not compile
package expressions or replay package recipes at close.

#### Trust retained historical definitions

Cloning does not transfer another machine's local-layer trust. To replay a
recorded `book:HASH` after its active layer has changed, inspect that exact
retained definition under `config/overlay-packages/local/HASH/` and its original
parents, then explicitly trust it on this machine:

```bash
iris overlay trust --source book:HASH ./books/example
```

Use the actual identity from recorded provenance; `HASH` is a placeholder.
The command verifies the retained content and original Book-contained parents,
then records trust for that identity only. It does not select packages or change
Book sources. Missing, changed or linked sources refuse; no current definition
or distribution cache substitutes for missing history. Rollover carries retained
copies without replacing the successor's selection and checks the combined
snapshot-store limits before copying.

## Reports and evidence

### iris view

Open books in a window on this computer, to read reports and journals, post
drafts, edit them, start new entries and correct posted ones. See
Your books on this computer (`iris docs iris-view`).

```bash
iris view [book-path | --books-dir PATH] [--tab] [--currency CODE]
iris view --choose
iris view [book-path | --books-dir PATH] --stop | --status [--json]
iris view [book-path | --books-dir PATH] --add-launcher [--tab]
iris view --remove-launcher
```

With no folder, it opens the nearest book at or above the current folder;
outside any book it acts like `--choose`, which opens the last folder used or
asks. The page opens in a Chrome or Edge window of its own, with extensions off,
or in your default browser if neither is installed; `--tab` asks for the default
browser. It is served on `127.0.0.1`, works offline, and the command returns at
once. `--currency` sets the reporting currency for a folder whose books use
different currencies, like `reporting_currency` in
[folder settings](#prices-and-settings-for-a-folder-of-books).

`--add-launcher` adds one IrisBooks launcher for the Dock, Start Menu or app
menu. It holds no folder: a folder named with it only opens first, and
`--currency` is refused there. `--status` names the version of `iris` serving
the page. `--status --json` prints `running`, `folder` and `books`, and while it
runs `version` and `port`; `binaryVersion` appears when the server is an older
`iris` than this one, which the next `iris view` replaces. Neither it nor any
other output includes the sign-in link. Where no browser can open, as on a VM
or over SSH, `iris view` says so and exits 1, leaving nothing running: on a
computer with no display it starts nothing, and a page it started for a browser
that then failed to open is stopped. A page that was already running is left as
it was. With `--json` it also prints the summary with `opened: false`. Open the
books on your own computer instead.

### iris report

Financial statements. Subcommands:

```bash
iris report tb [--from D] [--as-of YYYY-MM-DD] [path]    # trial balance (period form with --from)
iris report pl [--from D] [--to D] [--compare prior-year] [path]  # profit & loss
iris report bs [--as-of YYYY-MM-DD] [--compare prior-year] [path]  # balance sheet
iris report trend [--from D] [--to D] [path]             # monthly trend
iris report cf [--from D] [--to D] [path]                # cash flow statement
iris report ledger --account PATH [--from D] [--as-of D] [path] # general ledger for one account
iris report sum --by KEY[,KEY...] [--from D] [--to D] [path]
                                                         # group-by sums over journal lines
```

Every report command accepts `--mode approved|comparison`
and `--include-drafts`. Approved mode, the default, reports posted journals.
Comparison mode is read-only: it calculates inventory and depreciation without
writing files. `--include-drafts` adds draft entries and selects comparison mode
when `--mode` is omitted; for example, `iris report pl --include-drafts`. The
result identifies the effective mode and whether draft sources are included.
Without the flag, drafts are excluded. Explicit `--mode approved
--include-drafts` is rejected.

Reports print as text: the statement's figures in order, its rows as tables
with amounts aligned on the right, account names in any script lined up. With
`--json` they print JSON (amounts as decimal strings in the book currency), the
form to read when you process the figures. Cloud responses may include
additional revision or freshness metadata.

`report sum` groups posted journal lines by the keys you choose — `account`,
`unit`, `payee`, `month`, or a dotted line field such as `sales.channel` (one a
package or your book's layer defines) — and returns debit/credit/net totals plus
a line count per group (e.g. `--by sales.channel,month`). Lines
missing a key form an explicit empty-keys group, so unclassified lines are
visible rather than dropped. `--from/--to` take arbitrary inclusive dates.

**Default dates.** A date you leave out comes from the book's fiscal year
(`fiscal_year` — a book is one year). Balances (`balance`, `tb`, `bs`,
`ledger`) are as of today, where today is the date where the book is kept
(the time zone of the book's region), or as of the year's last day once that year is
over; `pl` and `sum` run from the year's first day to that same date (today, or the
year's last day once the year is over). So last
year's book, opened in February to file its return, shows last year in full.
A book whose year hasn't begun yet reads as of that year's first day, so next
year's book shows its opening balances.
Give only `--to` and the range starts on
the first day of that date's fiscal year; give only `--from` and it runs
through today. An entry dated after today stays out until its date arrives.
The JSON always states the dates it used, and the web app and the remote
connector use the same defaults. No command takes a year: the
book's own fiscal year is the default, and once it is over the default covers
all of it. To file while the year is still open, name the dates with
`--from`/`--to`.

**Output shapes.** The statements build on one row type:

```text
Balance = { account, code?, contra?, section?, debits, credits, type?, net, prior? }

tb      { asOf?, rows[Balance], totalDebit, totalCredit, balanced }
tb --from { from, to, rows[{ account, code?, type?, opening, debits, credits, closing }],
          totalOpeningDebit, totalOpeningCredit, totalDebit, totalCredit,
          totalClosingDebit, totalClosingCredit, balanced }
pl      { from?, to?, income[Balance], expenses[Balance],
          totalIncome, totalExpense, net,
          prior?{ from, to, totalIncome, totalExpense, net },
          lines?[StatementLine], contraNets?[ContraNet] }
bs      { asOf?, assets[Balance], liabilities[Balance], equity[Balance],
          totalAssets, totalLiabilities, totalEquity,
          currentEarnings, balanced,
          prior?{ asOf, totalAssets, totalLiabilities, totalEquity, currentEarnings },
          lines?{ assets[StatementLine], liabilities[StatementLine] },
          contraNets?[ContraNet] }
StatementLine = { kind, id, label?{ en, ja }, type?, accounts?[], amount, prior? }
ContraNet = { account, gross, deduction, net, prior? }
ledger  { account, from?, to, openingBalance, openingBalanceSide?,
          entries[{ date, filePath, account, payee, status, memo?, summary?,
                    counter{ kind, account? }, opposite?[EntryLine], sameSide?[EntryLine],
                    debit, credit, balance, balanceSide? }],
          months[{ month, debit, credit, cumulativeDebit, cumulativeCredit,
                   balance, balanceSide? }],
          totalDebit, totalCredit, closingBalance, closingBalanceSide? }
EntryLine = { account, amount, memo? }
trend   { from, to, months[],
          income[TrendRow], totalIncome, expenses[TrendRow], totalExpenses, netIncome,
          assets[TrendRow], totalAssets, liabilities[TrendRow], totalLiabilities,
          equity[TrendRow], totalEquity, currentEarnings, balanced,
          lines?{ profitAndLoss[TrendLayoutLine], assets[TrendLayoutLine], liabilities[TrendLayoutLine] } }
TrendRow = { account, code?, contra?, type, values[], total }
TrendLayoutLine = { kind, id, label?, type?, accounts?[], values[], total }
cf      { from?, to?, cashAccounts[], openingCash,
          operating{ rows[CashFlowRow], total }, investing{ … }, financing{ … },
          flows?{ rows[CashFlowRow], total },
          unclassified[{ date, filePath, account?, amount }], unclassifiedTotal,
          netChange, closingCash, balanced }
CashFlowRow = { account, code?, inflow, outflow, net }
TrendLine = { values[], total }   # totalIncome … currentEarnings
sum     { groupBy[], from?, to?,
          rows[{ keys[], debit, credit, net, lines }],
          totalDebit, totalCredit, totalNet, totalLines }
```

`tb`, `pl` and `bs` rows follow the chart's order, and `code` is the chart's
code for the account when it has one (see
chart of accounts (`iris docs book-format-reference --section chart-of-accounts-configchart-of-accountsyaml`)).
`net` is always a number, including `0` for a cleared account. When `type`
is present it uses the account's native direction; an unclassified row uses
`debits - credits`. Current CLI clients fill an omitted legacy net before
re-emitting JSON. Existing filters can still omit an entire zero row.

`ledger` reads like a paper general ledger, and has the same shape in every
place you can read one: here, the remote connector and the web app's API.
`filePath` is the journal each row came from, so every row traces back to it. `memo` is the line's memo and
`summary` the first line of the entry's body; a row's description is the memo,
or the summary when there is none. `counter` is the row's corresponding
account: `account` when the other side of the entry is one account (named in
`counter.account`), `various` when it is two or more, `opening` for the book's
opening-balances entry (the entry tagged `opening-balance`), `none` when the
entry has no other side. `opposite` lists the other side's lines as recorded;
`sameSide` lists this side's other lines, which explain a row that differs
from the other side's total (sales of 1,000 beside a shipping charge of 100
when cash moved 1,100). Each list appears only when it adds something `counter` does not already say.
`opposite` is left out when the other side has a single line and
`counter.account` already names it; that line's amount equals this row's
amount plus the `sameSide` amounts. `sameSide` is left out when the row is the
only line on its side. `balance` is the running balance *after* the row and
is never negative; `balanceSide` (`debit` or `credit`, absent at zero) says
which side it stands on. A sales account stands on the credit side; cash on
the credit side means something is wrong. `months` has each month's totals
(`debit`, `credit`), the cumulative totals from the start of the book's year
(months before `--from` included) and the month-end balance. The
opening-balances entry is carried forward, not a month's movement, so it
counts in neither total. `closingBalance` is the balance after the last row,
on `closingBalanceSide`.

`--account` can name a parent path such as `Assets:Bank` when the chart
lists `Assets:Bank:Main` and `Assets:Bank:Savings`: its ledger rolls up every
account beneath it, and each entry's `account` names the one it hit. A
transfer between two of them shows both rows, each with the other as its
corresponding account. With `--from`, postings before that date are carried
in as `openingBalance` (never negative, standing on `openingBalanceSide`) and
the listing starts there.

When the chart gives accounts a `section` (see
chart of accounts (`iris docs book-format-reference --section chart-of-accounts-configchart-of-accountsyaml`)),
`pl` and `bs` add `lines`: the statement laid out the way a set of accounts
reads. Each account row (`Balance`) also carries its `section`. In `lines`, a line
whose `kind` is `section` groups one or more sections: `accounts` lists their
accounts and `amount` is their total, in the accounts' own direction (`type`; a line holding both income and expenses totals income
minus expenses). A `subtotal` line is the profit so far: sales minus cost of
sales is gross profit, then operating profit, profit before tax and net
income. Accounts with no section go in an `unclassified` line just before the
last subtotal, so they count in net income but in no other subtotal. On the
balance sheet, assets and liabilities each split into current and
non-current, then any unclassified accounts, then an `owner` line for the
owner's accounts (`owner: true`) that set no section. `label` gives each line's name
in English and Japanese. A chart without sections gets no `lines`, and the
rest of the output is unchanged.

A row with `contra` is a contra account, deducted from the account or parent
path it names. `contraNets` gives the figure for each of those: `gross` (that
account, or the accounts beneath the path, without its contra accounts), the
`deduction`, and the `net`, gross minus the deduction, all in that account's
own direction. With `--compare prior-year`, `prior` is last year's net. A
statement without contra accounts gets no `contraNets`.

`--compare prior-year` adds last year's figures from the book's
`config/prior-year.yaml` (see [`iris yearend`](#iris-yearend)): `pl` gets the
same calendar months a year earlier, `bs` the balances at the end of the same
month a year earlier. Each row gains `prior` (in the account's own direction,
`0` for an account without figures last year) and the statement a `prior`
block with last year's dates and totals; accounts only last year had appear
with a zero current figure. Months are whole: the file keeps monthly totals.
A book without the file gets no `prior`; `diagnostics` says so.

A statement explains a figure that is empty, zero or likely off in
`diagnostics`, a list of `{ code, message, accounts? }` (the text output
prints it after the figures). `PRIOR_YEAR_MISSING`: `--compare prior-year`
found no `config/prior-year.yaml`. `NO_CASH_ACCOUNTS` (`cf`): no account is
marked `cash: true`. `UNUSUAL_SIGN` (`tb`, `bs`): an asset with a credit
balance or a liability with a debit balance, contra accounts aside, named in
`accounts` (an account deducted from another, such as accumulated
depreciation, needs `contra:` in the chart to stand on the other side);
`NO_OPENING_ENTRY` joins it and names those of the accounts that no
opening-balances entry has a line for. `AMOUNT_OVERFLOW`: the amounts are too
large to add up exactly, so the figures are wrong; `message` names the entry.
`ENTRIES_AFTER_YEAR`: the book holds entries dated after its fiscal year, which
the figures leave out; `message` names their files, and
[`iris yearend`](#iris-yearend) moves them to the next year's book. An entry
dated before the year stops the report instead. A statement with nothing to explain has no `diagnostics`.

`iris report trend` lays the whole months from `--from`'s to `--to`'s side by
side, at most 120 months; a longer span is refused. `values` has one number per month in `months`, in the account's own
direction: income and expense accounts show each month's movement (`total`
is the period's sum, and `netIncome` the months' net income); asset,
liability and equity accounts show the balance at each month's end, the
opening-balances entry included (`total` is the closing balance). Each
section has its total, a `{ values, total }` line like a row's.
`currentEarnings` is net income from the start of the year up to each
month's end, which the balance sheet shows with equity, so each month's
assets equal liabilities, equity and current earnings; `balanced` is true
when every month ties. When the chart gives accounts a section, `lines` lays
the months out the way `pl` and `bs` lay out their `lines`, one value per
month: the profit and loss lines with their subtotals, then the asset and
liability sides by section.

`iris report cf` is the cash flow statement for the period. It follows the
accounts the chart marks `cash: true` and the accounts beneath them, listed
in `cashAccounts`, and starts from their balance before `--from`, the opening-balances entry
included (`openingCash`). Each movement is classified by the other side of
its entry: a line on another account moved its credit minus debit through
cash, and that account's section decides whether it was `operating`,
`investing` or `financing` (an account's `cash_flow` overrides; the owner's
draw and contribution accounts count as financing). Each category lists
those accounts with their receipts (`inflow`), payments (`outflow`) and
`net`. An entry is split by line only when it is exact: when its other lines
all share one category, or when its cash lines stand alone on their side.
Otherwise the whole entry goes in `unclassified`, never apportioned, as does
a line on an account with no section. Moves between cash accounts are not
flows. `netChange` is the sum of the categories and `unclassified`, and
`balanced` is true when opening cash plus `netChange` equals `closingCash`,
and absent when the chart has no cash account (there is nothing to check).
A chart without sections keeps the plain statement: the categories stay
empty and `flows` lists every account cash moved against, with its receipts,
payments and net, so nothing is unclassified.
A chart with no cash account gets empty sections and the `NO_CASH_ACCOUNTS`
diagnostic.

`iris report tb --from D` gives the trial balance for the period from `D` to
`--as-of`: each account's `opening` balance, the period's `debits` and
`credits`, and its `closing` balance, with opening and closing in the
account's own direction like `net`. The opening-balances entry counts as
opening whatever its date. Each pair of totals (opening debit and credit
balances, the period's debits and credits, closing debit and credit balances)
ties when `balanced` is true.
`sum.rows[].keys` is positional: one entry per `--by` key, in the order you gave
them.

### iris export

Export journals, trial balance, ledgers, or assets as CSV (UTF-8 with BOM).

```bash
iris export [--out DIR] [--as-of YYYY-MM-DD] [--json] [path]
iris export assets [--out FILE] [--json] [path]
```

Both cover the book's fiscal year. `iris export` writes the journals and
ledgers dated from the year's first day to `--as-of` and the trial balance as
of that date; `--as-of` defaults to the same date as the reports (today, or the
year's last day once the year is over). `--json` prints the files written:
`iris export` gives `outDir`, `files`, `journalCount`, `from` and `asOf`;
`iris export assets` gives `files` and `assetCount`. Paths inside the book are
book-relative.

Each `ledger-<account>.csv` is laid out like a paper ledger: `date`, `file`,
`description`, `counter_account` (the account, or *Various* / *Brought
forward* in the book's language), `payee`, `debit`, `credit`, `balance_side`
(*Dr* / *Cr*), `balance` (never negative), then `opposite` and `same_side`,
the lines behind the corresponding account as `account amount; account
amount`. A monthly total row and a cumulative total row follow each month.

The assets CSV adds one column per extra field your asset files carry, such as a
field a package defines, named by its dotted path (for example `location.room`)
and sorted after the standard columns. Assets without that field leave the cell
empty.

### iris hash

Print the canonical content hash of a single file (useful when comparing
local bytes against what the server accepted).

```bash
iris hash [--raw] <file>
```

## Sync and recovery

### iris sync

One explicit pass: push local changes, pull remote changes, report per-file
accept/reject. Needs the book linked to the cloud and you signed in.

```bash
iris sync [--quiet] [--json] [--dry-run] [--allow-bulk-delete] [path]
```

Sync includes `AGENTS.md`, the canonical config files (`book.yaml`, `chart-of-accounts.yaml`,
`rules.yaml`, `balance-assertions.yaml`), YAML under `config/overlays/`, retained
files under `config/overlay-packages/`, Markdown under `journals/`,
`assets/`, `notes/` and `filings/`, and source bytes under `raw/`. It excludes
`.iris/`, conflict sidecars, editor/OS residue, generated `compiled/` output,
exports, and local entry files such as `README.md` and `CLAUDE.md`.
`AGENTS.md` is shared by everyone working in the book; only an Owner may change
it in the cloud.

Before it pushes anything, a pass prints what it found by comparing this folder
with the cloud, for example `Before pushing: 3 to push, 247 to pull from the
cloud, 2 changed on both sides (conflicts).` A pass pushes before it pulls, so
this line is the moment to notice that this copy has fallen far behind the
cloud. The summary repeats it.

`--dry-run` makes the same comparison and stops there: it lists each file a
sync would push, pull or set aside as a conflict, and changes nothing (no
upload, no download, no sync state). Run it before a long run of edits in a
book other people or devices also change; a large pull count means the cloud
moved on, and syncing first avoids drafting against a stale copy. Its `--json`
document is `{ dryRun, status, plan{ upload, download, both }, upload[{ path,
kind }], download[{ path, kind }], both[], blockedByConflicts[], error?,
errorDetail? }`, where `kind` is `added`, `modified` or `deleted` and `status`
is `ok`, `conflicts` (a sync would do nothing until they are resolved) or
`error`. Exit code `0` when the comparison was read, `1` otherwise.

Every pass ends with one summary line that states the outcome and the counts,
for example `Sync complete: 0 pushed, 0 pulled, 0 server deletions, 0
conflicts.` — so a clean pass with nothing to do reads as such without
`--json`. Below it come any failure, files still queued, unresolved
conflicts, changes that failed to apply locally and rejections: the same facts
the `--json` document holds. When the pass brought files from the cloud, the
summary says how many; [`iris diff --received`](#iris-diff) lists them and shows
what changed in each.

Exit codes: `0` clean · `1` rejections/conflicts/IO · `2` usage/setup · `3`
terminal disconnect (book deleted, access revoked, session expired).

If a sync would delete most of the book's cloud files at once, the server
refuses those deletions (`BULK_DELETE_REFUSED`) as a safety net. When the mass
deletion is really what you want, re-run with `--allow-bulk-delete`.

**Output shape** (`--json`) — one document that replaces all of the above, and
the one your AI reads after every edit:

```text
{ status, plan?{ upload, download, both },
  counts{ pushed, pulled, deleted, conflicts }, received?[{ path, kind,
  conflicted? }], queueLeft, disconnected, disconnectReason?,
  newRejections[], allRejections[], applyErrors[], blockedByConflicts[],
  error?, errorDetail?{ kind, status?, retryable, phase?, elapsedMs? },
  notice?{ message, files[] } }
```

- `status` — `ok` | `rejected` | `conflicts` | `disconnected` | `error`
- `disconnectReason` — `deleted` | `forbidden` | `auth_expired`
- `plan` — what the pass found before its first push: files to push, files to
  pull from the cloud, and files changed on both sides (the cloud's version is
  kept and this copy's set aside as a conflict). Absent when the pass stopped
  before reading the cloud's file list.
- `received` — the files this pass brought from the cloud. `kind` is what
  happened to each in this folder: `added`, `modified` or `deleted`.
  `conflicted` marks one whose version here was set aside. Absent when nothing
  arrived.
- `errorDetail` — present with `error` when a request to the server failed.
  `kind` is `status` (the server answered with HTTP `status`), `timeout`,
  `connect`, `dns`, `tls`, `proxy`, `canceled` or `other`; `retryable` says
  whether running sync again may succeed. When no response arrived, `phase`
  says how far the request got (`dns`, `connect`, `tls`, `send` or `wait`)
  and `elapsedMs` when it failed. See
  Troubleshooting (`iris docs troubleshooting --section a-cloud-command-reports-a-network-error`).
- `notice` — present when the pass is the book's first upload or sends
  evidence under `raw/`: a reminder that data sent to IrisBooks must contain no
  government-issued personal identification numbers, with the evidence files in
  `files`. Other passes leave it out.
- `newRejections` / `allRejections` — files the server refused, this pass's
  and every one still refused (see [Refused files](#refused-files))
- `queueLeft` — files not sent yet: a request failed, or the cloud answered
  that the book was busy with other writes (another device or person syncing
  at the same moment). Sync waits and sends busy files again a few times; the
  next `iris sync` sends whatever is still queued. Nothing in these files was
  refused, so they are not rejections.
- `blockedByConflicts` — canonical paths with an unresolved `.conflicted`
  sidecar. **Non-empty means the whole pass was a no-op**: nothing was pushed
  or pulled, so merge first (see [Write conflicts](#write-conflicts)).
- `applyErrors` — remote changes that failed to land locally. The working tree
  may be incomplete; re-run rather than trusting the files as they stand.

This is why an edit → sync → read loop needs no second call: the per-file accept
*and* reject are both in this one response.

#### Refused files

A file the server refuses stays on this computer, recorded with the reason,
and every later `iris sync` sends it again, so a fix (to the file, the chart, a
reopened year) is picked up by the next sync with nothing to clear. `iris
validate` lists the refused files from that record without contacting the
server. Each one has this shape:

```text
{ path, localFs, localSha, code?, issues[{ field, message, rule? }],
  detectedAt, reason? }
```

`code` is the server invariant that refused the file — `UNBALANCED_JOURNAL`,
`UNKNOWN_ACCOUNT`, `PERIOD_SEALED`, `BULK_DELETE_REFUSED`, and so on.
`OVERLAY_RULE` means a package rule refused it (a published package's
or your book's own in `config/overlays/`); each issue's `rule` names the rule,
which `iris status --packages` shows. See
Sync rejections (`iris docs troubleshooting --section sync-rejections-needs-attention`).

#### Write conflicts

When a file changed here and in the cloud since the last sync, the cloud's
version keeps the file's path and this computer's is saved beside it as a
`.conflicted` copy. Sync does nothing more until each one is settled: merge
your changes into the file and delete the `.conflicted` copy (to keep yours as
it is, copy it over the file first), then run `iris sync`. `iris diff` lists the
open ones, and iris view (`iris docs iris-view --section when-a-file-changed-in-both-places`)
keeps one side with a click. See
Troubleshooting (`iris docs troubleshooting --section sync-conflicts`).

### iris diff

Show what would be pushed — local changes versus the last-synced snapshot.
Works offline for local-only Books too: before the first sync, files appear
as added. Once changes are synced, use file history to inspect earlier versions.

```bash
iris diff                # list all pending changes
iris diff <relpath>      # line-level diff for one file
iris diff --paths        # names + kind only
iris diff --received             # what the last sync brought from the cloud
iris diff --received <relpath>   # line-level diff of what it changed in one file
```

The list also names unresolved sync conflicts. The file itself holds the
server's version, so it shows no change while your version waits in its
`.conflicted` sidecar; `iris sync` refuses to run until each one is resolved
(see [Write conflicts](#write-conflicts)). `--json` lists them as `conflicts`.

`--received` shows the other direction: the files that arrived with the last
sync that brought any, each `added`, `modified` or `deleted`. It covers a sync
run by your AI, in a terminal or in iris view, and a later sync that brings
nothing keeps the list. Evidence and package files are listed without a
line-level diff. `--json` returns `{ syncedAt, count, changes[{ path, kind,
modifiedAt?, conflicted? }] }`. It reads a record each sync keeps in the book's
`.iris/` folder on this computer for 30 days, so it works offline and doesn't
reach syncs made on another computer. A book with no cloud copy has nothing to
list.

## Portfolio and prices

### iris networth

```bash
iris networth --books-dir ~/IrisBooks --as-of 2026-10-06
iris networth --currency JPY ~/IrisBooks/business-2026 ~/IrisBooks/personal-2026
iris networth history --books-dir ~/IrisBooks --months 12
iris networth movers --books-dir ~/IrisBooks --compare 2026-09-30
```

Calculate net worth across several books, from posted local journals and the
local price log, without network access.
Select immediate child books of a parent folder or supply explicit book folders.
Mixed currencies require `--currency`. Explicitly linked annual books form one
continuous position history; the next year's opening
balances must reconcile with the previous year's closing position and then
replace it, so nothing is counted twice. Without a successor the last known holdings carry forward. Drafts are excluded. Missing prices use book value and appear in `unpriced`.
Duplicate folders/book identities are refused to avoid counting copies twice.
`diagnostics` explains likely-off figures as the reports do (`UNUSUAL_SIGN`,
`NO_OPENING_ENTRY`), and `ACQUISITION_COST_UNKNOWN` names the holdings whose
acquisition cost is unknown, which leaves the acquisition cost and the
unrealized gain blank: record the cost of units held before the book began
under `opening_inventory` in `config/book.yaml`. `AMOUNT_OVERFLOW` names the
holdings left out because their value is too large to calculate exactly.
Prints text; `--json` prints JSON. Cloud inclusion settings do not apply.

### iris price

See the complete fund example (`iris docs book-format-reference --section fund-units-partial-sales-and-dated-valuation`) for per-10,000 NAV, actual units, independent cash checks and report freshness.

Record and list unit prices offline, and sync them to the server. Prices
belong to your user account and are not stored in the book.

```bash
iris price add --unit BTC --price 9850000 [--currency JPY] [--date YYYY-MM-DD] [--books-dir PARENT] [--source S] [--json]
iris price list [--unit BTC] [--currency JPY] [--year 2026] [--books-dir PARENT] [--json]
iris price sync [--json]
```

With `--json`, `price add` prints the recorded `unit`, `currency`, `date`,
`price` (a decimal string), `source` when given and `level` (`user` for your
log, `folder` with `--books-dir`).

**Output shapes.** `list --json`:

```text
[ { unit, currency, date, price, source?, origin, recordedAt,
    revision?, baseRevision?, editId?, conflict?, pending? } ]
```

`price` is the value of **one whole unit** as a decimal string, as `--price`
takes it: a ¥9,850,000 bitcoin is `"9850000"`. `origin` is `local` (captured on this machine) or
`server`. `sync --json` returns `{ pushed, pulled, conflicts, kept? }`; unresolved
conflicts give exit code 1 after other cells have synced. `kept` lists prices
with more than six fractional digits: the cloud can't hold them exactly, so
they stay on this computer.

Prices are stored by observation calendar year under
`~/.config/irisbooks/prices/YYYY.jsonl`. The old `prices.jsonl` migrates on first
use and is retained. Sync downloads changes after the last successful page;
corrections to older years are included.

For concurrent edits of the same unit/currency/date, identical value and source
converge automatically. Different edits retain both candidates. Local reports
use the accepted server price for known conflicts and identify affected
positions in `priceConflicts`; history annotates each affected point and movers
include both dates. Other prices and bookkeeping reports continue working.
`list --json` marks each one with `conflict` and the waiting edit as
`pending`. Choose between them in iris view (`iris docs iris-view --section sync-your-prices`),
under **Settings → Price history**.

For assistants: `--price` is the value of one whole unit in the reporting
currency; `--unit` is the symbol exactly as it appears on journal lines.
Record every price yourself, exchange rates included — IrisBooks has no market
feed, and an unpriced unit is listed as unpriced, not filled in. Look prices up
as a personal lookup (a public price page or the user's own statement); never
scrape a licensed market-data feed such as JPX/TSE. Net Worth values units at
recorded prices (`basis: price`) and everything else at book value
(`basis: book`). A book counts only inside its own fiscal year; `excluded`
lists the others with `year_ended` / `year_not_started`, and after a year ends
`iris yearend` brings the business back in. A book listed as `unreadable`
couldn't be read (`detail` says what failed); the other books are still
counted, so tell the user the total leaves that book out and fix the file named. `not_synced` means the book's files aren't in the cloud (run `iris sync` in its folder); `catching_up` means the cloud was still reading them (run aggregation in the web app again in a few minutes). A price
conflict is the user's choice, made in iris view.

#### Prices and settings for a folder of books

A parent folder can keep its own prices and settings in `<folder>/.irisbooks/`, the
same layout as `~/.config/irisbooks/`. They travel with the folder and apply when you
pass `--books-dir` to `iris price`, `iris networth`, `iris analytics export` or
`iris view`.

```bash
iris price add --books-dir ~/Clients/acme --unit USD --price 155 --currency JPY
iris price list --books-dir ~/Clients/acme --json
```

A folder that prices a unit owns that unit: its history replaces your personal log
for that unit and currency, even where your log has a newer date. Units it doesn't
price still use your personal log. With `--books-dir`, `list --json` adds
`level: folder` or `level: user` to each row. A folder's prices never sync:
`iris price sync` works only on your personal log.

`settings.yaml` has the same shape at both levels, `<folder>/.irisbooks/settings.yaml`
and `~/.config/irisbooks/settings.yaml`, and the folder's value wins:

```yaml
reporting_currency: USD
color: teal
```

The reporting currency is `--currency` if you pass it, then the folder's setting, then
your personal one, then the currency the books share.

`color` is the folder's strip in `iris view`: `malachite` (green), `azurite` (blue),
`teal`, `tyrian` (plum), `sienna` (rust), `umber` (brown), `ochre` or `charcoal`.
Choosing a color on the page for a folder of books writes it to the folder's file. In
your personal file it is the color for folders you haven't colored. Any other value is
ignored.

### iris analytics

```bash
iris analytics export --books-dir ~/IrisBooks --out portfolio.duckdb --currency JPY
duckdb -readonly portfolio.duckdb
```

`export` reads posted local journals and the local price log, including unsynced
edits. Install the native DuckDB CLI or pass `--duckdb /path/to/duckdb`.
Supply either `--books-dir` or explicit book folders. The output must be a new
file. Settle any price conflict in iris view (Settings → Price history) before
exporting.

Entries dated after their book's fiscal year are left out: they belong in the
next year's book. `--json` counts the posted ones in `entriesAfterYear`, which
is absent when there are none.

The file contains sources, journal flows, position checkpoints, prices and
coverage issues, plus a `portfolio_at` table macro. You can query or pivot it:

```sql
SELECT account, unit, valuation, cost, inventory_method FROM portfolio_at('2026-10-19', 'JPY', 0);
PIVOT journal_lines ON unit USING sum(debit-credit) GROUP BY book_id, account;
```

Unlike command results, the file keeps the engine's integers: money columns
are in the currency's smallest unit (cents in a two-decimal currency) and
quantities in the unit's. Divide by 10 to the power of the scale before you
quote a figure.

`iris yearend` carries complete opening lots and costs into each new book.
Each annual book works alone and contributes only within its fiscal year.
Select historical books to include their historical periods. Missing years
remain gaps; no relationship between books is stored or required.

Acquisition cost is the cost of remaining holdings. It is separate from book
value, cumulative contributions and realized profit. FIFO is the default. An inventory method set explicitly in the book's
configuration for a matching holding takes precedence; otherwise the method
recorded with the opening inventory carries over. Moving average and specific identification are also supported, with
explicit lot selection required for specific disposals. Missing acquisition
history or opening basis remains unknown. `inventory_method` states the
effective method per position.

## AI assistant integration

### iris onboard

Ready this machine's AI assistant for the book. Assistants run `iris` as a
command and read the book's files, so nothing is registered: `iris onboard`
adds the guide files an older book lacks (`AGENTS.md`, `CLAUDE.md`,
`README.md`), writes the Claude Code skill and, with `--install-path`, puts
`iris` on your PATH. It also removes any `irisbooks` MCP server registered for
the book in an AI client: Claude Code's `.mcp.json`, the Cursor, Gemini CLI and
VS Code project configs, the Claude Desktop config and the Codex CLI.

```bash
iris onboard [--book-path PATH] [--install-path] [--no-skill] [--dry-run]
```

| Flag | Meaning |
| ---- | ------- |
| `--install-path` | Copy `iris` to a user-scope folder and add it to PATH (when you ran it from a download folder) |
| `--no-skill` | Don't write the Claude Code skill |
| `--dry-run` | Print what would happen without writing anything |

Re-running `iris onboard` is always safe: existing guides are kept, never
overwritten.

### iris offboard

The inverse of `iris onboard`: remove the Claude Code skill and any `irisbooks`
MCP registration for the book from the same client configs. Does not touch the
book's data or your sign-in. Idempotent — safe to run before a clean reinstall.

```bash
iris offboard [--book-path PATH] [--keep-skill] [--remove-path] [--dry-run]
```

| Flag | Meaning |
| ---- | ------- |
| `--keep-skill` | Keep the Claude Code skill (when other books still use it) |
| `--remove-path` | Also remove the binary installed by `onboard --install-path` and revert its PATH entry |
| `--dry-run` | Print what would be removed without removing anything |

## Cloud administration (`iris api …`)

These manage your account and cloud books and require authentication
(`iris api login` or `IRIS_API_TOKEN`). Account commands (`login`, `whoami`,
`logout`, `books`) need no book. `history` takes a **book ID**: `--book-id ID`,
the positional ID, or `IRIS_BOOK`.

Reports, exports and Net Worth read the local book: sync or clone it, then use
the local commands. Who can open a book, its inbound email address and allowed
senders, access tokens and the reporting currency are set in the
web app (`iris docs web-app`).

### iris api login

Browser-assisted sign-in. This device gets its own CLI session:
signing out of the web app does not affect it, it expires only after
90 days unused (each use renews it), and you can revoke it in the web
app under your Settings (avatar menu) → API tokens.

```bash
iris api login
iris api whoami     # check the credential, its source and its account
iris api logout     # revoke this device's session and remove the token
```

Without a browser on the machine — a server, or an assistant's VM — approve
from your own phone instead:

```bash
iris api login --device
# Open the printed IrisBooks URL on your phone, sign in, enter the request number and approve.
iris api login --device-complete
iris api whoami
```

Sign in with your passkey, or password and authenticator code, in your own
browser only; never give them to an assistant. Entering the number alone does
not approve access: check the account, permissions and warning before
approving. A request expires ten minutes after it starts. Continue once
`--device-complete` prints `Authorized` and `whoami` succeeds.

When the browser's download folder is reachable from the CLI, file delivery
also works:

```bash
iris api login --handoff-file
# Open the printed URL, sign in, and allow access. The browser downloads iris-login.json.
iris api login --complete /path/to/downloads/iris-login.json
iris api whoami
```

The file holds a single-use authorization code, not a session token, and
expires five minutes after approval. Remove it after completion.

For assistants: give the user the printed URL and request number; never ask
for passwords or authenticator codes. The device name comes from the
requesting device and is not verified. `--device-complete` checks once: a
waiting message with exit code 0 means approval is still pending and no
credential was saved. Wait at least five seconds between checks and continue
only after `Authorized` and a successful `whoami`. Starting again replaces the
pending request; use the latest number. Denied, expired or uncertain completion
needs a new request. Completion uses the environment selected when login
started. With a handoff file, pass only its path — never read, print or paste
its contents, pending-login files or session tokens; the CLI handles the code
and credential storage. Cancelling on the consent page downloads a
cancellation result; completing that file clears the pending login without a
credential. `iris api logout` clears local pending state.

### Separate accounts and environments

Use **one private directory per account/environment pair**, outside every Book.
Set `IRISBOOKS_TOKEN_FILE` to that directory's token path before login and keep
it selected for completion and later CLI commands. Endpoint configuration,
pending authorization and user price state also live in the directory, so
`personal.json` and `business.json` in one directory are not separate. A
separate Book folder does not select a different account.

POSIX shell, selecting a personal profile:

```bash
export IRISBOOKS_TOKEN_FILE="$HOME/.config/irisbooks/profiles/personal-prod/token.json"
iris api login --device
# Approve on your own device, then keep the same IRISBOOKS_TOKEN_FILE:
iris api login --device-complete
iris api whoami
iris api books list
```

PowerShell, selecting the same kind of profile:

```powershell
$env:IRISBOOKS_TOKEN_FILE = Join-Path $HOME '.config/irisbooks/profiles/personal-prod/token.json'
iris api login --device
# Approve on your own device, then keep the same IRISBOOKS_TOKEN_FILE:
iris api login --device-complete
iris api whoami
iris api books list
```

For another account, select a different directory such as
`.../profiles/business-prod/token.json` and sign in to that account; select
the original path to return. Do not put credentials or authorization downloads
in `raw/`, notes, chat or any synced Book file.

Starting authorization leaves an existing session intact. Successful completion
replaces only the selected local credential; it does **not** revoke the old
server session. Revoke an unwanted old session in web Settings → API tokens.
`iris api logout` attempts server revocation and removes the selected local
session/pending login. If revocation fails, follow its warning and revoke in the
web app. Saved endpoint configuration and price data remain. Logout does not
remove `IRIS_API_TOKEN`; unset it separately if it should stop applying.

For assistants: cloud requests resolve `IRIS_API_ENDPOINT`, then
`IRISBOOKS_API_BASE`, then `IRISBOOKS_APP_BASE` plus `/api`, then the selected
directory's saved `config.json`, then the production default. Login picks its
app/API from `IRISBOOKS_APP_BASE` / `IRISBOOKS_API_BASE` and saves the choice;
an inherited `IRIS_API_ENDPOINT` can send later commands elsewhere, so keep
endpoint overrides cleared unless deliberately selecting another service.
`whoami` reports the actual API endpoint and checks the effective credential:
`IRIS_API_TOKEN` wins over a cached session, the output says which one it
checked (`IRIS_API_TOKEN`, or the saved login and its file), the server names
the account behind either one, shown partly masked (`o***r@e*********m`; an
older server can't name a token's account), and authentication alone does not
establish every Book permission. Price sync refuses a store bound to another endpoint or user; use a
fresh profile directory rather than deleting that binding.

### iris api books

List your cloud books, or put the local book you are in online.

```bash
iris api books list [--json]
iris api books new [--idempotency-key KEY]
```

Run `new` inside a local book. It creates the book's cloud copy from
`config/book.yaml` (name, fiscal year, region, currency, scale and fiscal-year
start), grants you the Owner role and writes the new cloud ID into
`config/book.yaml`. The cloud copy starts empty: the next `iris sync` pushes
the folder's files. Outside a book folder it refuses and points at `iris init`:
a cloud book is always the copy of a local one.

In a book that is already online, `new` refuses and tells you to run
`iris sync`: a second cloud book there would sit empty while `iris sync` keeps
pushing to the first. The exception is a book whose cloud copy was deleted (a
sync records that, and `iris status` shows it): `new` then creates a new cloud
book for the folder and switches the folder to it.

Running `new` again in the same folder after a failure, for example when the
cloud book was created but writing its ID into `config/book.yaml` failed,
returns the same cloud book rather than a second one: the request carries a
retry key derived from the book's stable local ID. `--idempotency-key` sets
that key explicitly.

Sync state is bound to both the selected API endpoint and cloud book ID in
`.iris/sync/binding.json`. Changing either, or opening legacy state whose endpoint
cannot be verified, retains the entire old `.iris/sync/` directory as
`.iris/sync-before-link-<suffix>/` and starts fresh. The backup includes queued
operations, receipts, cursor, attention, snapshots and offline settings/seals.
Inspect it for recovery; never copy old receipts into a different connection.
Failed ID writes restore old state. The same ID on the same endpoint retains
state. A running sync holds a working-tree lock; another command
must finish or be retried after it exits. Local identity and book files remain.
Offline diff and guards only use state matching the current connection; run
`iris sync` after switching endpoints to establish a new baseline.
A cloud book's fiscal year is fixed; a different year requires another book.

`books list --json` emits a stable list with `bookId`, `fiscalYear`, `role`,
`name`, `region`, and `currency`.

### iris api history

The durable correction/deletion record of a cloud book.

```bash
iris api history [--path PATH] [--from D] [--to D] [--all] [--limit N] [--json] <book-id>
```

**Output shape** (`--json`):

```text
[ { id, path, op, sha?, versionId?, sizeBytes,
    actor, actorDisplay?, source?, reason?,
    postSealPeriod?, movedFromPath?, ts } ]
```

`actor` is the stable account identifier (the audit identity) and
`actorDisplay` is the server's read-time resolution of it to a name or email,
for human readers.
`postSealPeriod` is set when the change landed *after* that fiscal year was
sealed; that is the flag an auditor looks for. `movedFromPath` records a
rename rather than a delete plus a create.

`history` returns the newest 100 events unless you narrow it:

- `--path` — one file's timeline.
- `--all` — every event. A book is one fiscal year, so this is the year's
  whole record, corrections made after it was closed included.
- `--from` / `--to` — changes made between two dates, in the book's time
  zone (the time zone of the book's region).

With `--from`, `--to` or `--all` it returns every matching event;
`--limit` still caps it when you give one. To hand the record over as a file,
for example when a tax office asks for it, write it out as JSON:

```bash
iris api history --all --json <book-id> > history-2025.json
```

## Installation and reference

### iris docs

Read the English LLM reference bundled with the running executable. No book,
login, network or downloaded cache is required. Chapters match that binary's
release; Japanese human-facing docs remain online.

```bash
iris docs                                      # list topics
iris docs cli-reference                         # list section IDs and word counts
iris docs cli-reference --full                  # explicitly read the whole chapter
iris docs cli-reference --section iris-sync     # one section + its subsections
iris docs --json cli-reference --section iris-sync
```

The manual is region-agnostic. Regional rules are documented by the packages
themselves, in the [packages repository](https://github.com/irisbooks/overlays/blob/main/README.md) (offline: `iris docs package-list`). After the chapters,
`package-list` lists the packages in the package index this executable was
built with: each package's newest version, what it does, whether it comes with
`iris` or downloads when added, and the address of its documentation. The
complete and latest list is in the repository. A package ID, or a topic shaped
`overlay/<id>` or `region/<cc>`, exits 2 with that address. A book runs the
versions it pins; read their guides with `iris overlay guide`.

Flags may precede or follow the topic. A topic returns its section outline by
default; `--list` explicitly requests the same outline. `--section` reads one
section and its children; `--full` explicitly reads the chapter. These modes
cannot be combined. Topic/section lists include word counts. JSON includes
`version`, `source: "bundled"`, `language: "en"`, `words`, and `topics`,
`sections` or `markdown` according to the request. Each topic has `kind`:
`manual` for a chapter, `overlay` for the package list. Unknown selectors
exit 2 with discovery guidance; they never fall back to the full manual.
Use `iris <command> --help` for invocation details and current online docs for
changing cloud access/authorization. Docs are reference, not permission to act.
Offline cross-references show `iris docs` commands.

### iris --version

```bash
iris --version             # iris 0.3.31 (online)
iris --version --json      # {"version": "0.3.31", "edition": "online"}
iris --version --licenses  # the licence of each piece of software in this binary
```

The word in parentheses names the edition of iris that runs. `--licenses`
prints iris's licence, then the licence of each piece of third-party software
built into the binary, with the notices those licences ask to keep.

### iris update

```bash
iris update --check [--json]   # read-only check against the latest stable release
iris update [--json]           # install after signature, checksum and version checks
```

Updates the executable currently running (resolving symlinks). JSON includes
`currentVersion`, `latestVersion`, `status`, `updateAvailable`, `executablePath`,
`pathExecutable`, `pathMismatch`, `downloadURL`, `updateCommand` (an argument
array), `instructions`, `updated`, `restartRequired`, and optional `error`.
`updateAvailable` is null for a failed check or development/prerelease build.
Status is `update_available`, `up_to_date`, `newer_than_latest`, `development`,
`check_failed`, or `updated`. Exit 0 means a successful check/update (including
no update needed); exit 1 means failure; exit 2 means invalid arguments.

No implicit network checks occur during book operations. `iris view`'s
**Settings → About** runs the same check and install when the person asks, or
daily once they tick its automatic check. `IRIS_DL_BASE`
selects the download base (default `https://irisbooks.io/dl`). The default
base serves the newest release; a file it doesn't serve, such as an older
version, comes from the releases repository at
`https://github.com/irisbooks/iris/releases` instead, and the installers do the
same. A base you set with `IRIS_DL_BASE` has no such fallback. Either way the
release signature is always checked against the built-in key, without requiring
`minisign` to be installed. A failed verification preserves the old executable.
No downgrade or development-build replacement is automatic.

After an update, rerun `iris onboard` in your book and check the running
version with `iris --version`. When `pathMismatch` is true, `iris` on your PATH
is a different executable from the one updated; the instructions say how to
reconcile PATH. Older binaries without this command use the installer to
upgrade first.

### iris uninstall

Remove iris itself from this machine: the iris binaries where iris installs
them and the one you run, your sign-in and
local config (`~/.config/irisbooks` — the CLI session is revoked server-side
first), the Claude Code skill, any `irisbooks` MCP server entry in the Claude
Desktop or Codex CLI configuration, the PATH entry from
`iris onboard --install-path`, and
the IrisBooks launcher from [`iris view --add-launcher`](#iris-view). A running
`iris view` is stopped first. It always prints the exact list of what it found
on this machine and asks for confirmation before deleting anything. Another
`iris` on your `PATH` that iris did not install, such as one from a package
manager, is named but not deleted.

Your books are never touched — they are plain files you own — and neither is a
folder's own `.irisbooks/`. An `irisbooks` entry in a book's own client
config (such as `.mcp.json`) is also left in place; run
`iris offboard --book-path PATH` first if you want that removed too.

```bash
iris uninstall [--yes] [--dry-run]
```

| Flag | Meaning |
| ---- | ------- |
| `--yes` | Skip the confirmation prompt |
| `--dry-run` | Print the deletion plan without removing anything |

## Environment variables

| Variable | Purpose |
| --- | --- |
| `IRIS_API_TOKEN` | Personal Access Token; takes precedence over the cached login token |
| `IRISBOOKS_TOKEN_FILE` | Selected token path; use a separate private directory per account/environment (default `~/.config/irisbooks/token.json`) |
| `IRIS_BOOK` | Default book ID for cloud commands (a positional arg still wins) |
| `IRIS_API_ENDPOINT` | API endpoint override; takes precedence over everything below |
| `IRISBOOKS_APP_BASE` | App base URL (default `https://irisbooks.io`) |
| `IRISBOOKS_API_BASE` | API base URL (default `<app-base>/api`) |

When none of the endpoint variables are set, commands use the endpoint
saved by your last `iris api login` — so a session signed in to one
environment keeps talking to that same environment.

## Common exit codes

| Code | Meaning |
| --- | --- |
| `0` | Success |
| `1` | Validation errors, rejections, or I/O failure |
| `2` | Usage or setup error (not in a book, bad flags) |
| `3` | Terminal disconnect — sync commands only (book deleted, access revoked, session expired) |
