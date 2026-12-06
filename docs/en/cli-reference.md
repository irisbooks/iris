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
- `clone`, `sync`, `seal` and `reopen` use the network. `post` syncs the whole linked
  book after posting; `--local` skips that sync. Linked `yearend` creates/syncs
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

Calculations and repairs (`journal complete`, `organize`, `overlay recipe`,
and derived values in `validate`) write only with `--apply`.
Recipes also need `--out PATH`. Action commands such as `post`, `yearend`, `overlay select`,
`overlay upgrade`, and `seal` perform their named action; `--dry-run` previews
it. `yearend` carries balances into the next book; `seal` separately locks
the current year, and `reopen` unlocks it for amendments.

Commands print their result as text; most accept `--json` to print the same
result as one JSON document instead. The text is rendered from that JSON, so
both hold the same values under the same names: values as `name: value`, lists
of records as aligned tables with amounts on the right, nested records
indented. `allocation --schema` prints its request's JSON Schema. Successful data goes to stdout;
errors go to stderr. Exit 0 means success, 1 an operation/check failure, 2 invalid
arguments/setup, and 3 a terminal sync disconnect.

The command names are `journal complete`, `references`, and `sync issues`.
The former `autocomplete`, `show`, and `attention` names are removed. Folder
selectors use `--book-path`; the former ambiguous `--book` flag is removed.
Closing previews use `seal --dry-run`; calculation writes use `validate
--apply` and `overlay recipe --out PATH --apply`.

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

JSON result fields use **lowerCamelCase** across CLI commands and local MCP
results: `fiscalYear`, `commonCompletions`, `referenceData`, `newPath`, `localSha`,
`detectedAt`, `versionId` and `sizeBytes`. This replaces the former snake_case
result keys; update scripts to use the new names.

Dictionary keys, package fields, recipe parameters, source documents and JSON
input schemas retain their declared names. For example, allocation results use
`grossAmount` and `inputSha`, while the embedded `input` keeps the versioned
request's `schema_version` and `gross_amount` so it can be replayed. CLI flags,
MCP input arguments, saved Book files, REST and remote MCP wire schemas keep
their documented spelling.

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
| `--posting` | Posting policy written into AGENTS.md: `approve` (default — you review and post) / `auto` (your assistant posts everything that validates) |
| `--book-id` | Pre-link to an existing server book (advanced) |

The interactive wizard, parent-MCP `create_book` and explicit Web/API creation
use the same static planner. Every new book starts with the common packages,
which iris carries, so creating a book needs no network. Personal setup uses
household accounts. A business book is also suggested its region's packages.
iris doesn't carry those, so init prints the two commands that add them:
`iris overlay install` downloads and verifies the copies, and
`iris overlay select` turns on the complete set. Parent-MCP `create_book` returns
the same commands as `regionPackages`. The exact package copies are stored in
the book before the config that selects them is written. The config's
`creation` marker records the initial preset/version; edits, clone and year-end
use the actual Book files without reapplying it. Setup guidance leaves tax
applicability, evidence and account mappings for explicit decisions.
Init also prints the selected/resolved package sources and up to three task
links from the shared context resolver. An older package without task metadata says that its task list is limited;
init never shows a newer release's task as if it belonged to the older one.

For a fresh cloud book, `iris api books new --preset personal --name "Household"
--fy 2026 --region JP` uses the same choice. `--chart` and `--language`
are available for fresh creation. When connecting an existing local book, its
actual config/chart/policy are retained and preset overrides are refused.
A retried cloud creation keeps the seed files and hashes the server stored the
first time. Before attaching, the server checks those seed files and their
history, and only then replaces the cloud book's config, chart and policy
with the local book's.

### iris clone

Download a cloud book to this computer. `iris init` creates a new book;
`iris clone` fetches one that already exists in the cloud. Requires
sign-in. Works immediately on a brand-new book created in the web app or
with `iris api books new` outside a book folder — those are born with
`config/book.yaml`, a starter chart of accounts and `AGENTS.md`. (A cloud book created
from inside a local book starts empty and receives that folder's files on its
first `iris sync`.) Cloning preserves the synced `AGENTS.md`, including its
posting policy. Missing contracts in older books are filled before the clone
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

Print a book's identity, fiscal-year start, archive flags, and how many
`draft` drafts exist.

```bash
iris status [--json] [path]
```

**Output shape** (`--json`):

```text
{ name, bookId, region, language, currency, fiscalStartMonth,
  archived, archive?{ sourceBookId, fiscalYear },
  draftCount?, remoteDeleted?, packageContext?,
  sealStatus{ fiscalYear, state, source, checkedAt?, sealId?, sealedAt?, supersedesSealId?, reason? } }
```

`archive` appears only inside an archive folder, `draftCount` only when the
drafts could be counted, and `remoteDeleted` only when the server reports the
book gone.

`sealStatus` is the last seal state this computer saw for the fiscal year.
`iris status` never connects or logs in, so it shows saved data; run
`iris sync` to refresh it.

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

Live status includes selected/resolved package sources, up to three actual
task links and context diagnostic counts. `packageContext` carries that compact
summary in JSON. It is an offline read using the same resolver as `iris context`,
not validation or an eligibility verdict. A missing copy is diagnosed without
installation; archived status skips the live lookup. Use `iris context` for the
full task index, source errors and metadata limits.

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
iris yearend [--to PATH] [--carry notes,raw] [--yes] [--local | --link-existing BOOK_ID] [--dry-run] [--json] [path]
```

`--link-existing BOOK_ID` reuses an untouched next-year cloud starter you own.
It checks the target before local moves and attaches config/chart/AGENTS.md before moving
entries. The existing target keeps its grants and inbound address; the preview
sets `copyGrants` and `transferInbox` to false. It creates no cloud book and
cannot be combined with `--local`. Re-running against the same linked successor
verifies its cloud settings and seals, then refreshes it. The successor syncs
successfully before the old linked book syncs its removals.

`--dry-run` prints a preview of opening balances, moves and cloud actions, plus
the count of unposted drafts excluded. It writes nothing. `--json` prints that
plan as one object (`status: "preview"`); without `--dry-run` it carries the plan
out and prints the same object with `status: "done"`, plus `cloudBookId` when the
next book has a cloud copy. A `--json` run asks nothing, so creating a cloud
book needs `--yes`.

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
cloud copy. Local MCP's `seal` tool does the same for the selected book.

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
book selected.

```bash
iris validate [--v] [--json] [--apply [--file PATH]] [path]
```

`--apply` records the values the selected packages derive for you — reported as
hints, such as a tax amount a package computes for a line — into the files,
then validates again. `--file PATH` (book-relative) records only that file's.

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
iris's own checks have none. `recordable` marks a suggestion `--apply` records. The local MCP tool `validate` and the **Checks**
screen of `iris view` give the same findings in the same shape.

### iris journal complete

Preview completion of an existing journal, draft or posted, using the
completions of the book's selected packages. Leave an amount you want
calculated as `null`; the [package docs](https://github.com/irisbooks/overlays/blob/main/README.md) describe what each package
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
preserves authored values and requires balanced source postings. The same preview
and revision guard are available through local MCP `complete_journal`.

Completions come only from the packages the book selects, each from an exact
Book copy under `config/overlay-packages/`; new Books select the common ones.
Omitted or empty selections enable none, and embedded releases and caches never
supply a fallback. A specialist package or a trusted Book-local completion can
replace a common completion with the same ID.

`iris overlay list --json` and local MCP `describe_overlay` list completions.
Trusted book-local or selected published `completions/*.yaml` definitions can
choose native `balance` or `inventory` primitives. A matching ID replaces the
common definition; conflicting active proposals fail. Unavailable or untrusted
selected policy must be repaired before completing a journal.

### iris post

Promote journals from `draft` to `posted`, then sync the entire linked book,
including other pending changes. Use `--local` to post without syncing. If the
book owner turned on **posting approval** (web app → Settings), posting is
web-only: `iris post` refuses locally and the server rejects any pushed
status flip with `APPROVAL_REQUIRED`.
Web approval displays the stored source and submits only `status: posted` with
that reviewed file's hash. Bulk approval first displays every selected
source and uses those same hashes. A changed file requires a fresh review;
approval never fetches and posts an unseen replacement. Ordinary browser record
creation, editing, deletion and recovery are unavailable. Make corrections in a
local client under the owner's posting policy.
Checks each file first: it must have lines, balance, and use only accounts
listed in the chart of accounts (with `strict_accounts: false`, also accounts
under a recognized top-level name; see
[the chart of accounts](book-format-reference.md#chart-of-accounts-configchart-of-accountsyaml)).
A file that fails stays a draft, and the message names the line. A journal dated inside a
sealed fiscal year is refused (*"FY \<n\> is sealed (closed period) — run
`iris reopen` to amend it, then re-seal"*).

```bash
iris post [--dry-run] [--local] [--json] <file>...
iris post [--dry-run] [--local] [--json] --all
```

`--json` prints one object: `journals` (each with its book-relative `path`,
`result` — `posted`, `wouldPost`, `alreadyPosted` or `failed` — and for a
failure `reason` and `error`), `counts` of each result, and `sync`, whose
`status` is `synced` (the pass in the `iris sync --json` shape under `result`),
`dryRun`, `local`, `skipped` (with `reason`) or `error`. Exit codes stay the
same, and the object is printed whatever the exit code once journals were
considered. A post can exit 0 while its sync pass was incomplete, so check
`sync.result.status`.

`--all` posts every `draft` draft in the book instead of naming files —
including drafts you didn't author, such as other collaborators' entries and
generated depreciation. Drafts that fail validation are reported
and left as drafts. This is the ritual for books with the `auto` posting
policy.

Posting edits `status` in the source document, retaining other fields,
attachments, quantities, annotations and Markdown. YAML indentation may change;
scripts must parse YAML rather than match its formatting. The obsolete journal
fields `source` and `source.ref` are rejected before writing. Use an attachment
with `path: raw/bank/x.csv`, `type: bank_statement` and `locator: L2` instead
for the first data record after a one-line header. CSV `L` locators identify
physical lines, including headers and quoted record line breaks. Unknown units are
rejected without changing the journal; declare them in `config/book.yaml`.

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
See [the format and complete example](book-format-reference.md#balance-assertions).

### iris allocation

Split a dated expense's full amount into its business and private parts. The
command needs no book or login, reads no evidence and writes nothing. `--schema` gives the exact input contract. Amounts are
strings, scale and rounding are explicit, and the whole charge period must fit
one documented basis period. Results retain version/input identity and label
evidence unchecked. Review sources and both Books' counterpart entries separately.

```bash
iris allocation --schema
iris allocation --input raw/allocation-jan.json
iris allocation --input -     # read one bounded JSON object from stdin
```

The input is at most 8192 bytes. Invalid or ambiguous input exits 1; usage errors
exit 2. This calculator does not allocate acquisition cost or post journals.
See [the complete allocation example](book-format-reference.md#businessprivate-expense-allocation).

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
[the complete example](book-format-reference.md#mixed-use-equipment-with-a-full-acquisition-basis).

Native work is bounded; an invalid or excessive asset schedule is an error.
See [schedule limits](book-format-reference.md#schedule-recording-the-table-instead-of-computing-it).

### iris context

Show what the book's selected packages provide. A package bundles the fields,
checks, calculations and guidance your book uses.
Run it bare for a compact task index, then request only the task and record
you need:

```bash
iris context [path]
iris context --task <task-id> --record journals/2026-10/entry.md [path]
```

Prints text; `--json` prints JSON. `--help` lists every
supported flag, including the explicit `--book-path` selector.

The task must exist in the exact selected Book package. Older releases report
limited discovery instead of receiving metadata from a newer release. The
response separates package sources, inputs, diagnostics, supported operations
and remaining judgment. It is reference data, not permission to change or post.
Local MCP `get_book_context(task?, record?)` returns the same context;
parent mode also requires `book`. Context inspects asset and journal
records, or Book settings when no record is needed. It never downloads, installs, edits or posts.

Remote MCP `get_book_context(book_id, package?, task?, field?, guide?, example?)`
reads a bounded reference subset from synced Book copies. It returns stored
selection/settings, declared field/task metadata, accepted hashes and the checked
Book revision/time. An exact package source is required for a guide; an example
also requires its declaring task. Package and `book:<hash>` sources are read
without compiling their expressions. Compatibility, applicability, requiredness
conditions, execution plans, validation and replay remain
unevaluated. Missing tax settings stay missing. Unsynced local changes are excluded;
references do not authorize actions. Current grant/token checks apply to each read.

### iris overlay

Manage the book's packages: versioned common and regional rules, calculations
and derived values. The command, like the `overlay:` or `overlays:` key in
`config/book.yaml` that pins them, uses their technical name "overlay". The
book's own `config/overlays/` extends them when present.

```bash
iris overlay install [--pin id@version ...] [path]                  # copy exact definitions into the Book; selection unchanged; may download
iris overlay select --pin id@version [--pin ...] [--dry-run] [--json] [--revision HASH] [path]  # complete enabled set; --off disables optional packages
iris overlay example <task> <file#case> [path]                      # read a task's actual executable example
iris overlay list [--json] [path]                                   # the packages in effect: pins, layers, rules, recipes, derivations
iris overlay guide <id[#section]> [path]                                     # read a pinned package workflow guide
iris overlay recipe <id> --set name=value ... [--out <path> --apply] [path]  # run a recipe; --apply records it with provenance
iris overlay test [--json] [path]                                   # run the golden tests of every layer in effect
iris overlay test --dir <overlay-dir> [--json]                      # run one published package's golden tests, outside any book
iris overlay fetch [path]                                           # download + verify the version the book pins, if this iris lacks it
iris overlay upgrade [--to <id>@<version>] [--dry-run] [--json] [--revision HASH] [path]                   # move the pin to the newest published version (or --to)
iris overlay trust [--source book:HASH] [path]                       # trust the current layer or one exact retained local source on this machine
```

`list --json` includes `pins`, `fields` with allowed values, rule conditions
and assertions, parameter schemas, and guide IDs. Local MCP exposes this
through `describe_overlay` and `read_overlay_guide`. A recipe parameter that
accepts only one value can be left out of `overlay recipe` (and MCP
`run_recipe`): it is filled with that value. With plural pins, `fetch`
verifies every member and upgrade checks the complete candidate set. `--dry-run`
may populate the verified cache but leaves book files unchanged. See
[book configuration examples](book-format-reference.md#configure-shared-rules-and-recipes-for-your-book)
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

Use `iris context` / local MCP `get_book_context` to distinguish available Book
copies, enabled pins and task applicability. Installing a copy or reading a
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

#### Apply through local MCP

Local MCP `select_overlays` validates and applies a complete `pins` array (`[]`
for off) in one call and returns the change details. Parent-folder mode also
requires `book`. The selection replaces the whole enabled set; include every
existing pin you want to keep. No preview or revision is required.

For an optional prior review, call `preview_overlay_selection`, then pass the
same pins and returned `revision` to `select_overlays`. CLI `--revision` provides
the same stale-input refusal. Apply uses the sync lock and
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

Local MCP uses `preview_overlay_upgrade(to?)`, then `upgrade_overlays` with the
same `to` and required `revision`; parent mode adds `book`. CLI `--revision`
provides the same stale-review refusal. If a write fails, the upgrade rolls back only what it wrote itself and nobody
has changed since; edits made in the meantime are kept. Verified source copies
may already have been saved before the failure. An interrupted trusted parent/pin
mismatch blocks execution instead of substituting published policy; inspect it
and make a fresh explicit review before continuing.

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

### iris organize

Bring a book's layout into canonical shape. Dry-run by default.

```bash
iris organize [--apply] [--fix month-folders,extensions,empty-raw,config-typos] [--json] [path]
```

`month-folders` moves a journal filed under a `journals/YYYY-MM/` folder that
isn't its date's month into the right one, and updates the parse caches'
`target:` links in `notes/raw/` to the new paths. Subfolders below the month
(such as `auto/`) are kept; journals outside month folders are left alone.

**Output shape** (`--json`) — the plan, which is exactly what `--apply` executes:

```text
[ { family, code, path, newPath?, delete?, reason } ]
```

`family` is one of the `--fix` categories. A move carries `newPath`; a removal
carries `delete: true`.

## Reports and evidence

### iris view

Open books in a window on this computer, to read reports and journals, post
drafts, edit them, start new entries and correct posted ones. See
[Your books on this computer](iris-view.md).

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

### iris balance

Trial balance as of a date (posted entries by default).

```bash
iris balance [--as-of YYYY-MM-DD] [path]
```

Output is the same trial-balance document as `iris report tb` (see below).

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

Every report command and `iris balance` accepts `--mode approved|comparison`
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
The JSON always states the dates it used, and the web app, the MCP tools and
the remote connector use the same defaults. No command takes a year: the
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
[chart of accounts](book-format-reference.md#chart-of-accounts-configchart-of-accountsyaml)).
`net` is always a number, including `0` for a cleared account. When `type`
is present it uses the account's native direction; an unclassified row uses
`debits - credits`. Current CLI clients fill an omitted legacy net before
re-emitting JSON. Existing filters can still omit an entire zero row.

`ledger` reads like a paper general ledger, and has the same shape in every
place you can read one: here, the MCP servers and the web app's API.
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
[chart of accounts](book-format-reference.md#chart-of-accounts-configchart-of-accountsyaml)),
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
opening-balances entry has a line for. A statement with nothing to explain has no `diagnostics`.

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

### iris search

Find journals by any combination of filters (combined with AND). Deterministic
and offline.

```bash
iris search [--from D] [--to D] [--min AMOUNT] [--max AMOUNT] [--payee S] \
  [--status draft,posted,closed] [--account S] [--tag S] [--json] [path]
```

The status column shows the status the file says (`draft` or `posted`). A
journal dated inside a sealed fiscal year is also marked `closed` there (and
`closed: true` in JSON). `--status posted` matches posted entries, sealed or
not; `--status closed` selects exactly the sealed year's entries.

**Output shape** (`--json`):

```text
{ currency, currencyScale, count, total,
  journals[{ path, date, payee, status, closed?, amount, lines }] }
```

`amount` is the entry's debit total as a decimal string in the book currency
(`"54.99"`); `lines` is its line count. `count` and `total` are the number of
matches and their amounts added up, so quote `total` rather than summing the
rows. `--min` and `--max` take amounts in the same form: `--min 98` matches
entries of $98.00 or more.

### iris references

Show what cites a path and what it cites. For a document, list the journals
that cite it. For a journal, list the documents it cites and the other
journals that cite the same documents.

```bash
iris references [--json] <path> [path]
```

**Output shape** (`--json`):

```text
{ ref, mode,
  citedBy[{ path, date, payee, status }],
  cites[{ path, type?, locator?, alsoCitedBy[] }] }
```

`mode` says whether `ref` was read as a document or as a journal. `type` is the
attachment's provenance (`receipt`, `invoice`, `bank_statement`) and is absent
on supporting material. `alsoCitedBy` lists the *other* journals citing the same
document — how you spot a receipt booked twice.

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
`AGENTS.md` holds shared book policy; only an Owner may change it in the cloud.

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
the `--json` document holds.

Exit codes: `0` clean · `1` rejections/conflicts/IO · `2` usage/setup · `3`
terminal disconnect (book deleted, access revoked, session expired).

If a sync would delete most of the book's cloud files at once, the server
refuses those deletions (`BULK_DELETE_REFUSED`) as a safety net. When the mass
deletion is really what you want, re-run with `--allow-bulk-delete`.

**Output shape** (`--json`) — one document that replaces all of the above, and
the one your AI reads after every edit:

```text
{ status, plan?{ upload, download, both },
  counts{ pushed, pulled, deleted, conflicts }, queueLeft,
  disconnected, disconnectReason?,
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
- `errorDetail` — present with `error` when a request to the server failed.
  `kind` is `status` (the server answered with HTTP `status`), `timeout`,
  `connect`, `dns`, `tls`, `proxy`, `canceled` or `other`; `retryable` says
  whether running sync again may succeed. When no response arrived, `phase`
  says how far the request got (`dns`, `connect`, `tls`, `send` or `wait`)
  and `elapsedMs` when it failed. See
  [Troubleshooting](troubleshooting.md#a-cloud-command-reports-a-network-error).
- `notice` — present when the pass is the book's first upload or sends
  evidence under `raw/`: a reminder that data sent to IrisBooks must contain no
  government-issued personal identification numbers, with the evidence files in
  `files`. Other passes leave it out.
- `newRejections` / `allRejections` — attention records, the same shape
  `iris sync issues list --json` returns
- `queueLeft` — files not sent yet: a request failed, or the cloud answered
  that the book was busy with other writes (another device or person syncing
  at the same moment). Sync waits and sends busy files again a few times; the
  next `iris sync` sends whatever is still queued. Nothing in these files was
  refused, so they are not rejections.
- `blockedByConflicts` — canonical paths with an unresolved `.conflicted`
  sidecar. **Non-empty means the whole pass was a no-op**: nothing was pushed
  or pulled, so merge or resolve first.
- `applyErrors` — remote changes that failed to land locally. The working tree
  may be incomplete; re-run rather than trusting the files as they stand.

This is why an edit → sync → read loop needs no second call: the per-file accept
*and* reject are both in this one response.

### iris diff

Show what would be pushed — local changes versus the last-synced snapshot.
Works offline for local-only Books too: before the first sync, files appear
as added. Once changes are synced, use file history to inspect earlier versions.

```bash
iris diff                # list all pending changes
iris diff <relpath>      # line-level diff for one file
iris diff --paths        # names + kind only
```

The list also names unresolved sync conflicts. The file itself holds the
server's version, so it shows no change while your version waits in its
`.conflicted` sidecar; `iris sync` refuses to run until each one is resolved
(see `iris conflicts` below). `--json` lists them as `conflicts`.

### iris conflicts

List and resolve sync conflicts. When a push conflicts (409), the server's
version keeps the canonical path and your version is saved beside it as a
`.conflicted` sidecar file.

```bash
iris conflicts list [--json] [path]
iris conflicts resolve <path> --keep mine|cloud [--json] [path]
```

With `--json`, `resolve` prints `path` and `kept`, and for `--keep mine` the
sync pass under `sync` in the `iris sync --json` shape.

The usual resolution is to merge by hand (edit the canonical file, delete the
sidecar, `iris sync`). See
[Troubleshooting](troubleshooting.md#sync-conflicts).

### iris sync issues

List the files the server rejected, which are recorded on this computer, and
mark them to be pushed again.

```bash
iris sync issues list [--json] [path]              # show path + code + issues
iris sync issues retry [--json] [path]             # drop suppression; the next `iris sync` re-pushes
iris sync issues retry --path <relpath> [path]   # just one file
```

`retry --json` prints the paths it `dropped` and how many records are `remaining`.

**Output shape** (`list --json`):

```text
{ records[ { path, localFs, localSha, code?,
             issues[{ field, message, rule? }], detectedAt, reason? } ] }
```

`code` is the server invariant that refused the file — `UNBALANCED_JOURNAL`,
`UNKNOWN_ACCOUNT`, `PERIOD_SEALED`, `BULK_DELETE_REFUSED`, and so on.
`OVERLAY_RULE` means a package rule refused it (a published package's
or your book's own in `config/overlays/`); each issue's `rule` names the rule,
which `iris overlay list` shows.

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
under `opening_inventory` in `config/book.yaml`.
Prints text; `--json` prints JSON. Cloud inclusion settings do not apply.

### iris price

See the [complete fund example](book-format-reference.md#fund-units-partial-sales-and-dated-valuation) for per-10,000 NAV, actual units, independent cash checks and report freshness.

Record and list unit prices offline, and sync them to the server. Prices
belong to your user account and are not stored in the book.

```bash
iris price add --unit BTC --price 9850000 [--currency JPY] [--date YYYY-MM-DD] [--books-dir PARENT] [--source S] [--json]
iris price list [--unit BTC] [--currency JPY] [--year 2026] [--books-dir PARENT] [--json]
iris price sync [--json]
iris price conflicts [--json]
iris price resolve --unit BTC --currency JPY --date 2026-10-07 --choose local --revision 43 --edit <edit-id> [--json]
```

With `--json`, `price add` prints the recorded `unit`, `currency`, `date`,
`price` (a decimal string), `source` when given and `level` (`user` for your
log, `folder` with `--books-dir`). `price resolve` prints the conflict it
resolved, `choice`, and `pendingSync`, which is true when the kept correction
waits for `iris price sync`.

**Output shapes.** `list --json`:

```text
[ { unit, currency, date, price, source?, origin, recordedAt,
    revision?, baseRevision?, editId?, conflict?, pending? } ]
```

`price` is the value of **one whole unit** as a decimal string, as `--price`
takes it: a ¥9,850,000 bitcoin is `"9850000"`. `origin` is `local` (captured on this machine) or
`server`. `sync --json` returns `{ pushed, pulled, conflicts }`; unresolved
conflicts give exit code 1 after other cells have synced.

Prices are stored by observation calendar year under
`~/.config/irisbooks/prices/YYYY.jsonl`. The old `prices.jsonl` migrates on first
use and is retained. Sync downloads changes after the last successful page;
corrections to older years are included.

For concurrent edits of the same unit/currency/date, identical value and source
converge automatically. Different edits retain both candidates. Local reports
use the accepted server price for known conflicts and identify affected
positions in `priceConflicts`; history annotates each affected point and movers
include both dates. Other prices and bookkeeping reports continue working.
Inspect `price conflicts --json`, then resolve using the displayed server
revision and local edit ID. `--choose local` keeps the correction for the next
sync; `--choose server` discards it. To supply a replacement, keep local and
record the replacement before syncing. Stale resolution choices fail.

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
file. Resolve local price conflicts before exporting.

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

Wire this machine's AI assistant to the book: register `iris mcp serve` with
MCP clients and write the Claude Code skill. Claude Code's project config
(`.mcp.json`) is always written; Claude Desktop, the Codex CLI, Cursor,
Gemini CLI, and VS Code are registered when detected on the machine, or
forced with their flag.

```bash
iris onboard [--book-path PATH] [--claude-desktop] [--codex] [--cursor] [--gemini] [--vscode] [--install-path] [--no-skill] [--dry-run]
iris onboard --status [--json]    # read-only report: what is registered where
```

`--status` reports each client's registration state (including whether the
registered binary still exists — the stale state re-running `iris onboard`
fixes). `--json` makes the report machine-readable. Re-running `iris onboard`
is always safe: registrations are updated in place, never duplicated.

### iris offboard

The inverse of `iris onboard`: remove the `irisbooks` MCP registration from
every client config (including leftovers from clients no longer installed)
and the Claude Code skill. Does not touch the book's data or your sign-in.
Idempotent — safe to run before a clean reinstall.

```bash
iris offboard [--book-path PATH] [--keep-skill] [--remove-path] [--dry-run]
```

| Flag | Meaning |
| ---- | ------- |
| `--keep-skill` | Keep the Claude Code skill (when other books still use it) |
| `--remove-path` | Also remove the binary installed by `onboard --install-path` and revert its PATH entry |
| `--dry-run` | Print what would be removed without removing anything |

### iris mcp

Run a local Model Context Protocol server for one book or a parent folder of books:

```bash
iris mcp serve [--book-path PATH | --books-dir PATH] [--http 127.0.0.1:PORT]
```

Use the live tool schemas for arguments. Unknown fields and incorrect types return
a tool error before execution; strings such as `"true"` are not booleans.
Every tool also declares an output schema, and a successful call returns its
result as structured content that matches it, so the shape is known before the
call. A failed call returns text only. A check that finds something is not a
failure: `validate` and `reconcile` return their result with `ok: false`.
Amounts are decimal strings in the book currency, as the book files write them.
The following sections cover one workflow each.

#### Select a local book

With `--books-dir`, choose an existing parent such as `~/IrisBooks`; its immediate
children are books. Call `list_books`, then pass the child folder name as `book`
on each book operation, for example `validate(book="freelance-2026")`. New books
appear without restarting. Book references cannot be paths; escaping symlinks
are refused. For accountants, restrict the parent and credentials to one client.

`--book-path` serves one existing book and omits the selector; create it first
with `iris init` (an absent or empty target is refused, because a new book needs
an explicit region). The directory flags cannot be combined. Host paths
may differ from assistant-mounted paths; file access is separate from tool access.

#### Create a local book

An empty parent is valid. Use `create_book(book="freelance-2026", name="Acme",
region="JP", fiscal_start_month=1, fiscal_year=2026)` for a new child. Region is
required; ask the user rather than guessing. Currency defaults to the region's. Existing
books or non-empty folders are never overwritten; the parent is never a book.
For an existing cloud book, use the clone workflow below instead of creating locally.

#### Author and validate records

Read `AGENTS.md` and use native file tools for source inspection and draft/note
edits. Use MCP for calculations, validation and guarded workflows. `validate`,
`balance`, `report`, `status`, `diff` and `complete_journal` operate on the
selected book; completion previews before revision-checked draft application.
`post` accepts paths or an explicit all-draft sweep, respecting owner policy and
server approval. `dry_run=true` previews. `local=true` posts without syncing or
requiring sign-in; otherwise a linked book syncs automatically, including unrelated
pending changes across the whole book.

Discover the selected packages with `describe_overlay`. Both modes expose
`list_recipes` and `run_recipe`. Listing returns canonical CLI recipe IDs and
parameter schemas. Run `run_recipe(recipe=ID_FROM_LIST,
params={...})` to preview. Add `apply=true, out="assets/2026/equipment.md"` to
record a reviewed schedule, or a path under `filings/` for filing figures.
Supplying `out` alone still previews. Keep write controls outside `params`.
Parent mode also requires `book` on both tools.
The arithmetic calculators (including `allocation`), `check_update` and `read_docs`
need no book selector.
`read_docs` returns topic/section outlines by default; select a section to read it.
For reference lookup, use file tools or CLI `iris references`.
`open_view` opens the served books in [`iris view`](#iris-view) on the computer
running the server, in both modes, and never returns the sign-in link.

#### Authorize cloud access

Call `auth_status` first and reuse `signed_in`. Otherwise call `login`, have the
user approve in the host browser, then require `status="signed_in"` from
`auth_status`. `login` returns an `authorizationUrl` and a five-minute expiry;
repeating it while pending returns the same URL. `validate=false` on
`auth_status` checks credential presence only.

`login`, `auth_status`, `logout` and `list_cloud_books` need no book selector.
Credentials stay on the host and are shared with CLI/local MCP instances.
`logout` revokes the saved session and cancels pending approval. An
`IRIS_API_TOKEN` environment credential takes precedence; use its existing
permissions, or remove it from host configuration and restart to choose browser
sign-in. Current service authorization guidance is at `/start/cloud/`.

#### Create or attach a cloud mirror

Choose the situation before changing identity:

| Situation | Tool |
| --- | --- |
| Already linked local book | `sync(book=...)` |
| Unlinked local book, new cloud mirror wanted | `create_cloud_book(book=...)`, then `sync` |
| Unlinked local book, untouched existing cloud target wanted | `list_cloud_books`, then `link_book(book=..., cloud_book_id=...)` |
| Existing cloud book, no local folder | Use `clone_book` as described below |

Creation uses the local book's settings and retains a retry key for uncertain
responses. Attachment requires Owner access, compatible fiscal/region/currency
settings and an untouched starter or target without file history. Config, chart
and `AGENTS.md` are adopted atomically before the local link changes. Populated,
edited, sealed or concurrently changed targets refuse; clone them to another
folder for comparison. No force option bypasses these checks. Creation/attachment
refuse archives and already-linked books. Inspect sync rejections and errors.

#### Clone an existing cloud book

After authorization, use `list_cloud_books`, then
`clone_book(book="freelance-2026", cloud_book_id="bk_...")` into an absent/empty
child. Do not call `create_book` first. Clone keeps the synced files and policy, adds any missing local guides, and
sets up sync state and snapshots before the folder becomes available. Ordinary clones start clean; an older book missing `AGENTS.md` gains
a contract that remains pending for its first sync.

The result identifies the host path and book; `list_books` discovers it without
restart. Existing content, symlinks, archives or a pre-existing `<book>.partial`
entry are refused. There is no force option. Clone requires `--books-dir`.

#### Guarded changes and year-end

`list_conflicts` and `resolve_conflict` inspect/resolve sync conflicts. Keeping
mine immediately syncs; keeping cloud removes the sidecar. `list_conflicts`
returns JSON `{conflicts: [{path, local}]}`. `list_sync_issues` returns JSON
`{records: [...]}` with rejection details, and
`retry_sync_issues` inspect/clear rejection suppression; sync explicitly afterward.
`references(path)` lists a file's citation links, like `iris references`, and
`organize(fix?, apply?)` previews the layout repairs of `iris organize`;
`apply=true` makes them.
Preview destructive changes and follow the book's policy.
Use `sync(dry_run=true)` before a long run of edits to see what a sync would
push, pull and set aside as conflicts, without changing anything.
Use `seal(dry_run=true)` to inspect closing without sealing; omitting `dry_run`
or setting it to false executes closing. `seal` and `reopen` act on the book's
own fiscal year and take no year.

`asset_depreciate` previews drafts; `apply=true` writes them. Linked-book `get_fiscal_year`, `history`, `seal`
and `reopen` require sign-in and the applicable server permissions. Parent-mode
`yearend(book=..., next_book=...)` previews by default; `dry_run=false` executes,
`local=true` skips cloud actions. It may move journals, copy grants and
transfer the inbox; it does not seal the old year. `link_existing` attaches only
an untouched compatible next-year target, retaining its grants/inbox. See
[year-end](cli-reference.md#iris-yearend) for the complete lifecycle.

#### Net Worth and prices

`get_networth` values local posted records, including unsynced edits, without
network/login. Use `books_dir="."` or `books=["business-2026", "personal-2026"]`
inside the configured root. Single-book mode cannot select siblings. Optional
`as_of`, `currency`, `mode="current"|"history"|"movers"`, `months` and `compare`
control the read; mixed currencies require `currency`. `get_holdings` instead
reads the selected linked cloud book.

`list_prices` defaults to the local offline log, matching CLI `iris price list`.
Use `source="cloud"` for the authenticated cloud mirror (`iris api price list`).
`record_price` records a decimal-string observation (at most six fractional
digits); `sync_prices` publishes/pulls prices separately from book sync. Both
`record_price` and local `list_prices` accept `books_dir` for a
[folder's own prices](#prices-and-settings-for-a-folder-of-books).
Prices stay in user config, not tax book files. Cloud lists return one page;
follow `nextCursor` with the same filters. `list_price_conflicts` shows candidates;
use `resolve_price_conflict` only with the user's choice and displayed revision
and edit identifiers, then sync. Identical price/source edits converge.
Except `get_holdings`, these portfolio tools need no local book selector.

#### Local HTTP transport

`--http` listens on localhost instead of stdio and requires
`Authorization: Bearer <token>`. The token is created in
`~/.config/irisbooks/mcp-http.token`, readable only by its owner and stable across
restarts. Configure the client header once; deleting the file rotates the token
on next start and requires updating that header.

## Cloud administration (`iris api …`)

These manage your account and cloud books and require authentication
(`iris api login` or `IRIS_API_TOKEN`). Account commands (`login`, `whoami`,
`logout`, `books`, `token`, `config`, `price`) need no book. Per-book commands
(`grants`, `inbox`, `balance`, `holdings`, `history`, `export`, `networth`) take a
**book ID**: `--book-id ID`, the positional ID, or `IRIS_BOOK`.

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

#### Moving a saved old-production connection

An old profile may still select `irisbooks.jp`; login now prints the resolved
app/API before authorization and the API after completion. A binary upgrade
neither transfers a server session nor changes a Book's cloud identity.
Authorize the intended service in a new private profile, selecting it
explicitly:

```bash
export IRISBOOKS_TOKEN_FILE="$HOME/.config/irisbooks/profiles/personal-io/token.json"
unset IRIS_API_TOKEN IRIS_API_ENDPOINT
IRISBOOKS_APP_BASE=https://irisbooks.io IRISBOOKS_API_BASE=https://irisbooks.io/api iris api login --device
```

In PowerShell, set `$env:IRISBOOKS_APP_BASE = 'https://irisbooks.io'` and
`$env:IRISBOOKS_API_BASE = 'https://irisbooks.io/api'` before
`iris api login --device`. Successful login saves that selection in the
profile. Run `whoami` and `iris api books list`, and inspect that account's
actual books. Do not copy an old token into the new service or assume equal
email addresses/Book IDs imply access. Keep the old profile and a backup of
local files. Prefer cloning an accessible existing cloud Book into an
absent/empty folder for comparison. For an existing local Book, follow the
[attachment rules](cli-reference.md#iris-api-books) and explicitly choose
create versus attach before relinking; inspect retained connection state,
conflicts and sync results. Do not rewrite dev/beta profiles or overwrite
another account's data to make the migration appear complete. This is an
explicit migration workflow, not automatic credential or Book copying.

### iris api books

List or create cloud books, or link a local book to one.

```bash
iris api books list [--json]
iris api books new [flags]
iris api books link [--force] <book-id> [path]
```

Run `new` from inside a local book that has no cloud id yet and the new book
is linked to that folder automatically — so
the next `iris sync` just works. The cloud book is created from that folder's
`config/book.yaml` (name, fiscal year, region, currency and fiscal-year
start), so no flags are needed; a flag that contradicts the file is
refused. It starts empty, and that first sync pushes the folder's own files.
`--no-link` skips all of this. Run `new` from inside a
book that is *already* linked and it refuses: a second cloud book there would
sit empty while `iris sync` keeps pushing to the first.

Outside a book folder, provide `--name`, `--fy` and `--region` (the region has
no default; the currency follows it unless you pass `--currency`):

```bash
iris api books new --name "Acme Design" --fy 2026 --region JP
```

Other flags are `--currency`, `--scale`, `--no-link`, and
`--idempotency-key`. Creation prints a retry key; retain it
and reuse `--idempotency-key <key>` if the result is uncertain, to avoid a
duplicate book. Inside a local book, the default key is derived from its
stable local ID, so retrying the same creation uses the same key.

`books link` requires Owner access (and a `role:full` scope when using a PAT).
It accepts an untouched server starter or a cloud book with no file history.
Fiscal year, region, currency, scale and fiscal start must match. The server
adopts local `config/book.yaml` (including units), the chart and `AGENTS.md` together in one
revision-guarded transaction. The local ID changes only after acknowledgement.
A populated, edited, sealed or concurrently changed target refuses: clone it to
a separate folder and compare before choosing which content to keep. `--force`
only permits changing the local identity; it does not override these checks.
An identical attachment can be retried after a lost response. An older server
without the attachment endpoint refuses without changing the local link.

Sync state is bound to both the selected API endpoint and cloud book ID in
`.iris/sync/binding.json`. Changing either, or opening legacy state whose endpoint
cannot be verified, retains the entire old `.iris/sync/` directory as
`.iris/sync-before-link-<suffix>/` and starts fresh. The backup includes queued
operations, receipts, cursor, attention, snapshots and offline settings/seals.
Inspect it for recovery; never copy old receipts into a different connection.
Failed ID writes restore old state. The same ID on the same endpoint retains
state. A running sync/attachment holds a working-tree lock; another command
must finish or be retried after it exits. Local identity and book files remain.
Offline diff and guards only use state matching the current connection; run
`iris sync` after switching endpoints to establish a new baseline.
A cloud book's fiscal year is fixed; a different year requires another book.

### iris api token

List or revoke your Personal Access Tokens. Minting a new PAT is
web-only (your Settings → API tokens); revocation is available here too so an
automated run can revoke the PAT it used when it finishes. Requires a
signed-in session or a Full-access PAT.

```bash
iris api token list [--json]
iris api token revoke <token-id>
```

### iris api config

Show or set per-user preferences: the reporting currency, which cross-book
reports use. A book's units live in its own `config/book.yaml`.

```bash
iris api config
iris api config set --base-currency USD
```

### iris api grants

Manage book access (owner-only, except that any member may revoke their own
access to leave the book).

```bash
iris api grants list [--json] <book-id>
iris api grants invite --role BOOKKEEPER --email EMAIL <book-id>
iris api grants role --role OWNER|BOOKKEEPER|REVIEWER <book-id> <user-id>
iris api grants revoke <book-id> <user-id>
```

`invite --email` sends an invitation, not access. The person gets an email
with a link that works once for 7 days, and can open the book only after
accepting it through that link. Inviting never creates an account: one is
created only when the person opens the link and chooses a password. `list`
shows each row's status (`member` or `invited`; `"status": "active"|"pending"`
with `--json`). An invitation is listed by its invitation ID (`inv_…`) and a
masked address, because the address isn't shown again once sent; `revoke`
with that ID cancels it. `invite --user-id` changes an existing member's role.
No CLI command accepts an invitation.

### iris api inbox

Inbound email for a book: show the receiving address, manage the sender
allowlist, and review quarantined mail. See "Receipts by email".

```bash
iris api inbox show [--json] <book-id>
iris api inbox allow <pattern> <book-id>       # user@host or *@host
iris api inbox disallow <pattern> <book-id>
iris api inbox quarantine [--json] <book-id>
```

### iris api balance / holdings / history

```bash
iris api balance [--as-of YYYY-MM-DD] [--json] <book-id>     # server-side trial balance
iris api holdings [--as-of YYYY-MM-DD] [--json] <book-id>    # per-unit net positions
iris api history [--path PATH] [--from D] [--to D] [--all] [--limit N] [--json] <book-id> # durable correction/deletion record
```

**Output shapes:**

```text
balance   { currency, currencyScale, totalDebit, totalCredit,
            rows[{ account, code?, debits, credits, type?, net }] }
holdings  [ { account, unit, unitScale, quantity } ]
history   [ { id, path, op, sha?, versionId?, sizeBytes,
              actor, actorDisplay?, source?, reason?,
              postSealPeriod?, movedFromPath?, ts } ]
```

Amounts are decimals in the book currency and `quantity` is a decimal at the
unit's scale (`unitScale`), as journal files write them. `holdings` counts only
unit-tagged lines, and positions that net to zero are omitted server-side.

In `history` — the durable correction/deletion record — `actor` is the stable
account identifier (the audit identity) and `actorDisplay` is the server's
read-time resolution of it to a name or email, for human readers.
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

`books list --json` emits a stable list with `bookId`, `fiscalYear`, `role`,
`name`, `region`, and `currency`. The other cloud commands' `--json`
(`grants list`, `token list`, `inbox show`, `inbox quarantine`) passes the
server's response through unchanged.

### iris api export

```bash
iris api export [--out DIR] [--as-of YYYY-MM-DD] [--json] <book-id>  # CSVs
```

`--json` prints `outDir`, `year` (the book's fiscal year), `from`, `asOf`,
`journalCount` and the `files` written.

Like `iris export`, it covers the cloud book's fiscal year up to `--as-of`.
Sealing locks a book without removing files, so a sealed book exports like any
other.

### iris api price / networth

```bash
iris api price list [--unit BTC] [--currency JPY] [--year 2026] [--page] [--limit 500] [--cursor C] [--json]
iris api networth --book-id <book-id> [--as-of YYYY-MM-DD] [--json]
```

`iris api price list` follows every server page by default. `--page` returns
`{ items, nextCursor, syncCursor, hasMore, userId }`; follow `nextCursor` using
`--cursor` with the same filters. Page size is 1–1000. Each item includes its
`revision`. To record or correct a price, use `iris price add` and publish it
with `iris price sync`.

`iris api networth` values one explicitly selected cloud book.
Cloud cross-book totals, history, movers and inclusion settings were removed
from the CLI. Use local `iris networth` or the web app instead.
Web and remote MCP cloud cross-book reports share at most one automatic snapshot
generation per user per UTC day. It covers the books you own and the books you
included in Net Worth's Settings tab; a selection naming any other book returns
`REPORT_SELECTION_UNAVAILABLE`. Changing dates or book selections does not
regenerate it. To include synced changes sooner, choose **Run aggregation** on
the web app's Dashboard or Net Worth page. Responses include the generation time
and next automatic refresh time.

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
themselves, in the [packages repository](https://github.com/irisbooks/overlays/blob/main/README.md). After the chapters,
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
Local MCP exposes the same lookup as `read_docs(topic?, section?, outline?, full?)`,
without a book selector. A topic defaults to its outline; `full=true` opts into
the complete chapter. Offline cross-references show `iris docs` commands; use
the same topic and section with MCP.

### iris --version

```bash
iris --version          # iris 0.3.31
iris --version --json   # {"version": "0.3.31"}
```

### iris update

```bash
iris update --check [--json]   # read-only check against the latest stable release
iris update [--json]           # install after signature, checksum and version checks
```

Updates the executable currently running (resolving symlinks), so MCP
registrations keep pointing at the same path. JSON includes `currentVersion`,
`latestVersion`, `status`, `updateAvailable`, `executablePath`, `pathExecutable`,
`pathMismatch`, `installKind`, `downloadURL`, `updateCommand` (an argument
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

For `.mcpb` installations the check provides a matching bundle URL; installation
is done through the client's extension settings. After a CLI update, rerun
`iris onboard` in your book and restart MCP; call `check_update` to confirm the
agent's running version. On Windows, stop MCP servers and retry if locked.
Older binaries without this command use the installer to upgrade first.

### iris uninstall

Remove iris itself from this machine: the iris binaries where iris installs
them and the one you run, your sign-in and
local config (`~/.config/irisbooks` — the CLI session is revoked server-side
first), the Claude Code skill, machine-level MCP registrations (Claude
Desktop, Codex CLI), the PATH entry from `iris onboard --install-path`, and
the IrisBooks launcher from [`iris view --add-launcher`](#iris-view). A running
`iris view` is stopped first. It always prints the exact list of what it found
on this machine and asks for confirmation before deleting anything. Another
`iris` on your `PATH` that iris did not install, such as one from a package
manager, is named but not deleted.

Your books are never touched — they are plain files you own — and neither is a
folder's own `.irisbooks/`. Per-book agent
wiring (`.mcp.json` inside a book) is also left in place; run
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
