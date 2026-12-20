# Bookkeeping with the CLI and your own LLM

This page describes the file-first way to keep your books: you bring your own
AI assistant (Claude, Codex, Cursor, Copilot or another agent that can run
commands), it reads and writes the book's files, and the `iris` CLI checks the work and calculates
reports. Accounting records are Markdown files that start with a block of YAML
fields (frontmatter); configuration is plain YAML. `iris` itself works offline
without an account; your chosen AI service may need its own internet
connection.

On a first read, three sections are enough: [The mental model](#the-mental-model),
[One-time setup: connect your AI](#one-time-setup-connect-your-ai) and
[The everyday loop](#the-everyday-loop). Come back to the rest when you need it.

## CLI use and support

The `iris` CLI is free and provided **as is**, without warranties. Individual
support, bug fixes and continued updates are not guaranteed. Review its output
and keep independent backups of your books. Questions and bug reports are
welcome in the [Discord community](https://discord.gg/wZDsv9gyb9); replies are
not guaranteed.

## The mental model

Before any setup, agree with your assistant what you need at the end: an
entry, figures to review, or a source-backed summary to hand to another
person. If records are incomplete, a handoff note can still link the
sources, distinguish confirmed facts from proposed amounts, and list the open
questions and next action. Ask the assistant to recommend a useful result if
you are unsure.

The work then runs in four steps:

1. Share a document, point your AI to an accessible file, or tell it what
   happened. With the tools and access you grant, it can also retrieve a statement.
2. Your **AI** files available originals under the book's `raw/`, interprets
   the information and proposes **journal entries** and a summary.
3. **`iris`** validates the structure and the math and computes reports.
4. **You** review, approve or ask questions.

The AI reasons and explains; `iris` checks and calculates. You do not need to
organize files manually or learn the file formats. Validation checks encoded
rules; it does not prove that a source was interpreted correctly.

Your assistant's handoff should connect the current work to the result you asked
for: how the saved records or figures will be used, and what evidence, review or
outside work is still needed. It should also make clear what you can use now:

| What is ready | What it gives you now |
| --- | --- |
| Source files and notes | Evidence and known facts to review or resume from; no monetary journal is required to retain them. |
| Draft journals | Proposed entries to review; excluded from ordinary financial reports. |
| Posted journals | Entries included in ordinary reports for the selected book and period. Preparing or submitting an external filing is a separate step. |

When evidence is missing, keep what is known and save the gaps in notes. Ask
your assistant for the next action and who can take it; the full checklist can
stay with the records. `iris validate` checks record structure and selected
rules. It does not verify calculations in chat or establish that evidence or
a tax return is complete.

## One-time setup: connect your AI

An assistant that can run commands and read files on the computer where the
book lives (Claude Code, Codex, Cursor, Gemini CLI, VS Code and the like) works
with the book directly: it reads and writes the files and runs `iris`. Nothing
needs registering. Run `iris onboard` once in the book to get it ready:

```bash
iris onboard
```

`iris onboard` adds the guide files an older book lacks, writes a Claude Code
skill and, with `--install-path`, puts `iris` on your PATH. It also removes any
`irisbooks` MCP server registered for the book in an AI app (Claude Code,
Cursor, Gemini CLI, VS Code, Claude Desktop or Codex): the assistant runs
`iris` itself. Re-running it is always safe. `iris offboard` removes the skill
without touching your books or sign-in.

Claude's apps without a terminal (Cowork, claude.ai and the mobile apps) reach
the book through the remote connector instead. It works on the book's cloud
copy, so the book needs to be online (see [Going online](#going-online-cloud)).
It reads the synced reports and records, and can change journals when you allow
it; you then check those entries on your computer with `iris validate`. Every
other change needs the local setup. See
Your AI on the go (remote connector) (`iris docs remote-connector`).

Every new book has a short English `AGENTS.md` at its root. It tells
assistants that the folder is an IrisBooks book and sends them to
Working in a book (`iris docs working-in-a-book`) in the manual that comes with
`iris` before they change anything, so the rules they follow are always those
of the version you run. `iris init` and **Create a book** in `iris view` write
the same file. It syncs with the book, and cloning preserves its contents.
`README.md` briefly explains the folder; `CLAUDE.md` points agents to `AGENTS.md`.
An Owner can add instructions of their own; changing it in the cloud requires
Owner access.
For an older local book, `iris onboard` adds missing entry files and preserves
an existing `LLM-GUIDE.md` policy in `AGENTS.md`, without overwriting custom guides.

> **Sandboxed assistants** (e.g. agents in a VM): the book folder holds no copy
> of `iris`. Install it where the assistant runs commands, the same way as on
> your computer (Getting started (`iris docs getting-started`)). For client work, the
> assistant's access must respect the client boundary described under
> [Accountants: use a separate work folder for each client](#accountants-use-a-separate-work-folder-for-each-client).

For accountant work, keep one client's books under one folder, such as
`~/IrisBooks/ClientA/2026` and `~/IrisBooks/ClientA/2027`, and give that
client's assistant access to `~/IrisBooks/ClientA` only. Check its cloud
credentials separately. A separate chat alone does not restrict access.

## The everyday loop

This walks the four steps of [the mental model](#the-mental-model), with the
commands for each.

### 1. Share information with your AI

You can attach a bank CSV, receipt scan or PDF invoice in chat, point to an
accessible folder, or ask the AI to retrieve it with tools and access you
grant. The AI can save the original under the book's `raw/`; you can also put
files there yourself if you prefer. Subfolders by date or vendor are fine.
For personal cash tracking, a reported balance and a short interview can be
enough without a document.

### 2. Ask your AI to process it

Tell your assistant something like *"record this statement"* or
*"help me catch up on my personal cash spending"*.
Following Working in a book (`iris docs working-in-a-book`), it will:

- For a document, read it in full and write a **parse cache** to
  `notes/raw/<source>.md` — a durable table marking each row `journaled`,
  `ignored`, or `deferred`. This means re-opening the same statement later
  doesn't redo the work.
- For an interview, save what you reported and any assumptions in the entry's
  body or book notes.
- Propose journals as `journals/YYYY-MM/…-NN.md` with `status: draft` at the
  agreed detail level.
- Record unresolved business questions or material unknowns in
  `notes/open-questions.md`; make personal estimates and inferred categories explicit.

### 3. Validate

```bash
iris validate
```

This checks every file: YAML parses, debits equal credits, accounts exist in
your chart, dates are consistent, statuses are valid, and the rules of the
packages your book selected pass. Fix any errors — usually
a missing account in the chart, or an unbalanced entry — and re-run. Your AI
can do this loop for you.

If `iris validate` ends with a note about files *the server refused*, that's a
server-side rejection, not a file problem — see
Troubleshooting (`iris docs troubleshooting --section sync-rejections-needs-attention`).

### 4. Review and read the books

```bash
iris report tb                       # trial balance today (posted only)
iris report pl --from 2026-04-01 --to 2026-06-30
iris report bs --as-of 2026-06-30
grep -rli amazon journals/                       # find entries
grep -rl raw/2026-05-invoice.pdf journals/       # what cites this document
```

Use filesystem tools (`rg`/`grep`, `find`, `cat`, `sed`, or a file editor) for
routine file listing, reading, text searches and draft/note edits. Keep
operations within the selected book and run validation after bookkeeping
edits. `iris` does the accounting: calculations, validation, reports,
authentication, sync and guarded workflows such as seals, depreciation and
year-end. To filter entries by amount or account, `iris export` writes the
year's `journals.csv`.

To read the same reports and entries on screen, run `iris view` in the book
folder; its journal list filters by date, payee, status, amount, account and
tag. See Your books on this computer (`iris docs iris-view`).

### 5. Post the entry

A `draft` entry stays out of your reports and balances until posted. When
you're happy with one, post it by changing its status line. Your AI does it,
or you edit the file:

```yaml
status: posted
```

Then run `iris validate`, and `iris sync` if the book is linked to the cloud.
They check what posting needs: the entry has lines, each on one side, it
balances, your chart allows its accounts and its year isn't closed.

You can also post from `iris view` (`iris docs iris-view`): open the draft, read it and
choose **Post**. That changes only the status on this computer; a linked book
carries it to the cloud at your next sync.

## Personal tracking can stay relaxed

For everyday personal spending, keep as much detail as is useful to you.
You do not need every receipt. Report your current cash and let your AI ask
a few broad questions about spending since the last check-in, accounting for
cash added or transferred. Or use a credit-card or bank statement: keep its
amounts and let the AI infer broad categories. Estimates and unexplained
differences should stay visible rather than become invented purchases.

Business books need precise amounts, dates, classifications and supporting
evidence; personal records used for tax or reimbursement need the same care.
Ask your AI to save your preferred detail level in `notes/workflow.md` and
keep assumptions in the entries or notes. These files also preserve decisions
and questions for your next session or a different assistant. Optional sync
adds a cloud mirror and server-side change history.

## Accountants: use a separate work folder for each client

Accountants should also prepare and validate work in book files with their
own AI. Keep each client's books in a separate persistent folder. Give a
dedicated assistant session or VM, such as a Cowork session for Client A,
access only to Client A's folder. It can contain that client's books for
several fiscal years; do not mount the firm's all-client parent folder.

Clone existing shared books into that folder and sync through an authorized
workflow. Read their guides and notes, prepare corrections and validate them. Save
context in the client's files so the
next session can continue. Keep a persistent copy outside temporary VM storage.

Check connected tools and credentials too. A cloud sign-in can reach more
books than the session's folder holds, and PAT roles do not limit a token
to one client. Keep broad firm credentials and batch tools outside the client
session; if needed, clone/sync separately and give the AI only the selected
files and tools that cannot access other clients. Verify the actual boundary.

Use the web app (`iris docs web-app`) for reports, review, permitted approvals and
history. It complements the accountant's file work.

## Going online (cloud)

Linking a local book to the cloud unlocks the web app, multi-device access,
collaboration, period seals, and the durable history. The local
file-first workflow above doesn't change — you simply gain `iris sync`.

```bash
iris api login            # browser sign-in; this device gets its own CLI session
iris api whoami           # confirm the effective credential and API endpoint
iris api books new        # inside the book: create its cloud copy
iris sync                 # one explicit push + pull pass
```

`iris api books new` creates the cloud copy from the book's
`config/book.yaml`, makes you its Owner and writes the cloud ID into that
file; the first `iris sync` pushes the folder's files. On another computer, or
for your accountant, `iris clone <book-id>` downloads a book that is already
online.

`iris api login` needs the browser to be able to answer the computer running
the CLI. For a remote or headless environment, or to approve in another
browser profile, use `iris api login --device`: approve on your own device,
then run `iris api login --device-complete` and check with `iris api whoami`.
While the result says it is still waiting, you are not signed in yet. See login modes and account profiles (`iris docs cli-reference --section iris-api-login`).

During browser approval, select the books this CLI may access. Enable
**Allow creating books** to put a book online or create next year's book: books
created by this credential are automatically included with the same permissions.
Books added later in any other way are not included. Every login mode uses the
same book picker. Starting next year's book (`iris yearend`) still requires
Owner on the source book and Full token scope.

After that:

- `iris sync` pushes your local changes and pulls anything new (e.g. entries
  your accountant prepared and synced from their files). It reports per-file accept/reject.
- `iris diff` shows exactly what *would* be pushed before you sync.
- `iris api history --path journals/2026-05/...md <book-id>` shows the durable
  correction/deletion record for a file.

Sync stays **explicit** — it runs when you ask, never in the background.

## Fixed assets and depreciation

If you own depreciable assets, describe each one in `assets/YYYY/<name>.md`
(acquisition cost, useful life, method). Then:

```bash
iris asset schedule                       # see each asset's depreciation plan
iris asset depreciate --apply               # one year-end entry per asset
iris asset depreciate --month 2026-05 --apply  # or that month's entries, if you close monthly
```

Without `--apply`, `iris asset depreciate` only previews. With it, it writes
proposed entries (`status: draft`) you review and post like any other. The file format is in the
Book file-format reference (`iris docs book-format-reference`); a region's methods and
rules are in its guide under [Packages](https://github.com/irisbooks/overlays/blob/main/README.md) (offline: `iris docs package-list`).

### Depreciation your AI can't get wrong

Straight-line iris computes itself. Methods whose rules a country sets — a
declining-balance method that switches rate partway, for example — work
differently: your AI looks up the rates and
decides where the method switches, then hands the arithmetic to iris and records
the finished table on the asset file under `schedule:`.

Your AI uses these commands for this:

| Command | What it does |
| --- | --- |
| `iris asset schedule` | the engine's per-asset figures — use these for filings verbatim |
| `iris status --packages` | the selected packages' recipes and their parameters |
| `iris overlay recipe <id> --set name=value …` | runs a recipe and previews the table; add `--out` and `--apply` to record it |
| `iris overlay test` | runs the test cases of a recipe written for this book |

Use `iris status --packages` to find the recipe ID and its parameters, then
`iris overlay recipe <id> --set …` to preview. Add `--out` with a
book-relative path and `--apply` to record the result; `--out` alone still
previews.

The point is that your AI never multiplies a balance forward by hand — that's
where arithmetic slips happen, and a slip that still adds up to the right total
is one iris cannot detect. When a selected package has a **recipe** for the
method (`iris status` lists it), your AI runs it: the recipe composes the
tables in the prescribed order and records where the rows came from, so
`iris validate` can replay them and catch an error such as a method switch that
landed a year late. For a method no package covers, your AI writes a recipe
for this book in `config/overlays/recipes/`, built from the same exact table
calculations (see
Your book's own package layer (`iris docs book-format-reference --section your-books-own-package-layer-configoverlays-optional`)).
See
`schedule:` (`iris docs book-format-reference --section schedule-recording-the-table-instead-of-computing-it`)
for the file format and what iris checks.

For assistants, in this order: (1) run the selected package's recipe for the
method with `iris overlay recipe` when one exists; (2) otherwise write a recipe
under `config/overlays/recipes/` whose steps `call:` the table primitives, add a
golden case under `config/overlays/tests/`, run `iris overlay test`, then run it
with `iris overlay recipe <id> --set … --out <asset file> --apply`.

| Primitive | `with:` arguments | Emits |
| --- | --- | --- |
| `declining_table` | `basis`, `rate_bp`, `periods`, `salvage`, `start`, `step_months`, `rounding` | remaining × rate_bp/10000 per row; not forced onto salvage |
| `flat_table` | `basis`, `amount_per_row`, `salvage`, `start`, `step_months` | the fixed charge each row until written down; row count derived |
| `straight_line_table` | `basis`, `periods`, `salvage`, `start`, `step_months`, `rounding` | (basis − salvage) split evenly, remainder on the last row |

`rate_bp` is the rate per row, so with `step_months: 12` (the default) pass
the published annual rate as is (0.500 → 5000); pass `step_months: 1` for
monthly rows. `start` is `YYYY-MM`; for an annual book use the fiscal year's
last month. `rounding` is `floor` (default), `half_up` or `ceil`. Inside a
recipe, `basis`, `salvage` and `amount_per_row` are integers in the currency's
smallest unit (cents in a two-decimal currency). Tables stop at 4,096
rows and refuse dates after year 9999; excessive or invalid work fails rather
than returning zero.

## Exporting

```bash
iris export                 # the book's year: journals.csv, trial-balance.csv, ledger-*.csv
iris export --as-of 2026-06-30   # stop at a date
iris export assets          # per-asset depreciation schedule
```

CSVs are written UTF-8 with a BOM so Excel opens non-ASCII text, such as
Japanese, correctly. A text cell (payee, memo, tags, account or asset name)
that starts with `=`, `+`, `-` or `@` is written with a leading `'`, so a
spreadsheet shows it as text
instead of running it as a formula; amounts are never changed. For a
cloud-linked book, `iris api history --all --json <book-id>` writes the
book's — that year's — correction/deletion record as a file.

## Receipt detail, personal summaries and backfill

This section is a detailed worked example: receipt-level records, a personal
summary and a receipt found later, shown in actual files.

Agree the detail level in `notes/workflow.md` before recording a period. Use
receipt-level business records when that is the chosen policy; preserve original
item detail even when one journal totals the receipt. For everyday personal
management, a confirmed total with explicitly inferred categories can be useful.
Keep purchases at or above an owner-selected threshold separate and explain
whether the owner tracks them as expense or assets. Business asset/tax handling follows the asset workflow and
actual eligibility, not the personal example's amount or classification.

These are two independent synthetic management Books, not paired halves of the
same spending. The examples assume JPY scale 0, a calendar 2026 FY and no selected
optional packages. Define bank/cash as assets, opening equity as equity and the
shown expense paths in each Book's chart. The examples below show their final
posted form; create/review drafts and post only within that Book's policy and
your authority. Tax and reimbursement evidence requirements still apply where
relevant; per-receipt detail here is a working policy, not a universal legal
requirement. What your region's law asks for is in its guide under
[Packages](https://github.com/irisbooks/overlays/blob/main/README.md) (offline: `iris docs package-list`).

### Keep the receipt and bank row attached to one business payment

The business Book opens with bank 100,000, cash 10,000 and opening equity
110,000. The January 5 stationery receipt has two items but one payment:

```csv
date,merchant,item,amount,currency
2026-01-05,Synthetic Stationer,Paper,1000,JPY
2026-01-05,Synthetic Stationer,Pens,320,JPY
```

```yaml
schema_version: 1
date: 2026-01-05
status: posted
lines:
  - {account: Expenses:Supplies, debit: 1320}
  - {account: Assets:Cash, credit: 1320}
attachments:
  - {path: raw/receipts/stationery.csv, type: receipt, locator: L2-L3}
```

A January 12 software receipt and its card row both support the same 3,300
charge: debit `Expenses:Software`, credit `Liabilities:Card` once, and attach both
sources. Reconcile every card charge against existing receipt entries before
adding uncovered charges. For a January 18 rail charge of 2,200, the owner
confirms date, amount, payer and business purpose but has no receipt:

```csv
date,merchant,amount,purpose,receipt_status
2026-01-18,Synthetic Rail,2200,Owner confirms client meeting travel,missing
```

```yaml
schema_version: 1
date: 2026-01-18
status: posted
tags: [no-receipt]
lines:
  - {account: Expenses:Travel, debit: 2200}
  - {account: Liabilities:Card, credit: 2200}
attachments:
  - {path: raw/cards/2026-01.csv, type: bank_statement, locator: L4}
  - {path: raw/statement-review.csv, locator: L2}
```

Keep `no-receipt` and the missing original in `notes/open-questions.md`.
The statement proves the charge; owner review supplies the stated purpose.
This management entry does not establish invoice eligibility or tax deductibility.
If the nature or amount itself is unresolved, defer classification and ask for
the missing fact instead of guessing an expense. The later bank deduction
settles the card liability; it is not another purchase. The January 20 withdrawal debits `Assets:Cash` 5,000 and credits
`Assets:Bank` 5,000. It transfers money without creating expense. A separately
recovered January 28 client-folder receipt records `Expenses:Supplies` 1,100
against cash. Describe its discovery/review in notes while retaining the actual
transaction date. Do not use a monthly personal estimate as business evidence or
infer tax eligibility from a receipt's filename. Mixed-use allocation has its
own dated-basis workflow in the format reference (`iris docs book-format-reference --section businessprivate-expense-allocation`).

### Keep personal estimates and large purchases distinguishable

The personal Book opens with bank 200,000, cash 10,000 and opening equity
210,000. A January 10 withdrawal moves 10,000 from bank to cash. The owner
confirms 9,000 total ordinary cash spending for January; the 8,000/1,000 category
split is inferred. Individual merchant/date details are unavailable:

```csv
period_from,period_through,total_cash_paid,groceries_estimate,transport_estimate,currency
2026-01-01,2026-01-31,9000,8000,1000,JPY
```

```yaml
schema_version: 1
date: 2026-01-31
status: posted
lines:
  - {account: Expenses:Groceries, debit: 8000}
  - {account: Expenses:Transport, debit: 1000}
  - {account: Assets:Cash, credit: 9000}
attachments:
  - {path: raw/interview.csv, locator: L2}
```

January 31 is the agreed period-end summary date, not an invented date for
each purchase. Keep the confirmed total, inferred category split, covered period
and exclusions in the body. If precise receipts later replace part of a summary,
review and replace/reclassify that covered portion; adding them on top would
duplicate spending. This relaxed record is personal management, not receipt-level
tax/reimbursement substantiation.

The owner selects an individual-purchase threshold of **JPY 50,000 or more**.
The 60,000 sofa is a separate January 15 card purchase, excluded from both
cash and card summaries. The
owner explicitly chooses expense tracking for it in this personal Book; the
example establishes no business capitalization threshold or tax treatment:

```csv
date,merchant,description,amount,currency
2026-01-15,Synthetic Furniture,Personal sofa,60000,JPY
```

```yaml
schema_version: 1
date: 2026-01-15
status: posted
lines:
  - {account: Expenses:Furniture, debit: 60000}
  - {account: Liabilities:Card, credit: 60000}
attachments:
  - {path: raw/receipts/sofa.csv, type: receipt, locator: L2}
  - {path: raw/cards/2026-01.csv, locator: L4-L5}
```

### Preserve the statement, row state and physical locators

The personal card original is `raw/cards/2026-01.csv`. Its sofa description
contains a quoted line break; do not rewrite the source to flatten it:

```csv
date,description,charge,payment,balance
2026-01-01,Opening,0,0,0
2026-01-07,Synthetic Market,12000,0,12000
2026-01-15,"Sofa delivery
order S-15",60000,0,72000
2026-01-19,Synthetic Rail,8000,0,80000
2026-01-31,Closing balance,0,0,80000
```

The personal card category summary covers only the 12,000 market and 8,000
rail charges. The inferred categories stay explicit; actual amounts come from
the statement. The 60,000 sofa is excluded: **20,000 summary + 60,000 individual
= 80,000 statement charges**. Keep its original January 15 date and source.
Cash spending is the separate 9,000 summary above, not part of this card total.

```yaml
schema_version: 1
date: 2026-01-31
status: posted
lines:
  - {account: Expenses:Groceries, debit: 12000}
  - {account: Expenses:Transport, debit: 8000}
  - {account: Liabilities:Card, credit: 20000}
attachments:
  - {path: raw/cards/2026-01.csv, type: bank_statement, locator: L3}
  - {path: raw/cards/2026-01.csv, locator: L6}
```

Mirror the full raw path beneath `notes/`, preserving the original extension:
`raw/cards/2026-01.csv` → `notes/raw/cards/2026-01.csv.md`.
Bank sources use the same rule, for example `raw/bank/2026-01.csv` →
`notes/raw/bank/2026-01.csv.md`. This parse note is
assistant-maintained coordination data, not an automatic importer or duplicate
guarantee. Its completed targets are stable. Opening/closing balance metadata
have explicit ignore reasons; do not ignore an unknown cash outflow merely to
finish the file. Leave genuinely unresolved transaction rows `deferred` and
explain the missing fact in `notes/open-questions.md`.

```markdown
---
source: raw/cards/2026-01.csv
source_sha: sha256:9bfde1fbdc1a8cffcdf724cb867a3dd1980dabdf03efaa2734682bcbe386991b
parsed_at: 2026-10-24
counts: {total: 5, journaled: 3, ignored: 2, deferred: 0}
---

## Rows

| id | date | description | amount | status | target / reason | locator |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 2026-01-01 | Opening | 0 | ignored | Zero opening liability; no transaction | L2 |
| 2 | 2026-01-07 | Synthetic Market | -12000 | journaled | journals/2026-01/2026-01-31-card-summary.md | L3 |
| 3 | 2026-01-15 | Sofa delivery / order S-15 | -60000 | journaled | journals/2026-01/2026-01-15-sofa.md | L4-L5 |
| 4 | 2026-01-19 | Synthetic Rail | -8000 | journaled | journals/2026-01/2026-01-31-card-summary.md | L6 |
| 5 | 2026-01-31 | Closing balance | 0 | ignored | Balance-only observation; no transaction | L7 |

IDs count data records, excluding the header. Locators count actual physical
lines, including the header and quoted line breaks. Ignored opening/closing
rows are balance metadata, not skipped spending. Negative charge amounts in
this note are statement presentation; liability assertions use credit-positive
account direction. This assistant-maintained note is not a native importer or
automatic duplicate guarantee. Preserve completed targets before backfilling.
```

Data-record ID 3 corresponds to physical lines `L4-L5`; ID 4 starts at `L6`.
IDs exclude the header and quoted line breaks, while `L` locators include both.
Native CSV parsing and the Web preview keep these same physical record spans.
Compare `source_sha` with `iris hash` before reusing the note. If a statement is
reissued, preserve it separately, compare changed rows with existing targets,
and retain completed decisions; updating only the hash does not reconcile it.
The receipt and statement still represent one event, not two expenses.

### Resolve backfill from evidence and reconcile cash separately

The personal cash count is 10,970 on January 31:

```csv
date,owner_reported_cash
2026-01-31,10970
```

Before the recovered receipt is posted, the ledger says 11,000, so
`iris reconcile` reports actual 11,000 / expected 10,970 / difference +30 and
exits 1. The bank still matches 190,000. Keep this unexplained difference visible;
do not invent a 30 purchase or reduce the assertion to make the check pass.
On October 24 the original January 29 copy receipt is genuinely found and
confirmed to be outside the 9,000 summary. Retain it and its actual date:

```csv
date,merchant,description,amount,currency
2026-01-29,Synthetic Library,Personal copies,30,JPY
```

```yaml
schema_version: 1
date: 2026-01-29
status: posted
lines:
  - {account: Expenses:Copies, debit: 30}
  - {account: Assets:Cash, credit: 30}
attachments:
  - {path: raw/receipts/backfill.csv, type: receipt, locator: L2}
```

Explain discovery/review time in `notes/backfill.md`; it does not replace the
transaction date or filename. Check for existing coverage before authoring a
draft. Posting needs the Book's ordinary authority and seal guards. This example
assumes an unsealed 2026 FY. For a closed/prior year, use the authorized
reopen/correction workflow rather than shifting the transaction into today or
changing sealed inputs. Record any still-missing evidence as an open question.

Add balance assertions (`iris docs book-format-reference --section balance-assertions`) with
`scope: posted` and `unit: JPY`; a CSV does not automatically create observations.
The business Book observes January cash 13,680 on the 27th, then cash 12,580,
bank 95,000 and credit-positive card liability 5,500 on the 31st. The personal
observations below cover January bank/cash/card and February bank/card settlement:

```yaml
schema_version: 1
assertions:
  - id: cash-close
    date: 2026-01-31
    account: Assets:Cash
    measure: amount
    unit: JPY
    scope: posted
    expected: 10970
    evidence: {path: raw/cash-count.csv, sha: sha256:397b3eadca51ca10e939460e0ee82390a7aec7312db5e633b011e3a6054654e8, locator: L2}
  - id: bank-close
    date: 2026-01-31
    account: Assets:Bank
    measure: amount
    unit: JPY
    scope: posted
    expected: 190000
    evidence: {path: raw/bank/2026-01.csv, sha: sha256:a175549e16e2ccdda81172918c7ec2a89c3731c299d5b127d050ddeda48889c7, locator: L4}
  - id: card-close
    date: 2026-01-31
    account: Liabilities:Card
    measure: amount
    unit: JPY
    scope: posted
    expected: 80000
    evidence: {path: raw/cards/2026-01.csv, sha: sha256:9bfde1fbdc1a8cffcdf724cb867a3dd1980dabdf03efaa2734682bcbe386991b, locator: L7}
  - id: bank-after-card-payment
    date: 2026-02-28
    account: Assets:Bank
    measure: amount
    unit: JPY
    scope: posted
    expected: 110000
    evidence: {path: raw/bank/2026-02.csv, sha: sha256:6ad346750ec1cdbe6ed31cf4cfeaa8f07143cd1614c565ef2ae7168845cd04e2, locator: L3}
  - id: card-after-payment
    date: 2026-02-28
    account: Liabilities:Card
    measure: amount
    unit: JPY
    scope: posted
    expected: 0
    evidence: {path: raw/cards/settlement.csv, sha: sha256:b3b8cf9395f45432e2072b7858cd8d7770c0404c659af4e391416442b2e9674f, locator: L2}
```

After reviewing/posting the real backfill, run these read-only checks:

```bash
iris validate --json /path/to/business
iris reconcile /path/to/business
iris report pl --from 2026-01-01 --to 2026-01-31 /path/to/business
iris report pl --from 2026-02-01 --to 2026-02-28 /path/to/business
iris validate --json /path/to/personal
iris reconcile /path/to/personal
iris report pl --from 2026-01-01 --to 2026-01-31 /path/to/personal
iris report pl --from 2026-02-01 --to 2026-02-28 /path/to/personal
```

| January closing figure | Business | Personal |
| --- | ---: | ---: |
| Bank | 95,000 | 190,000 |
| Cash | 12,580 | 10,970 |
| Card liability | 5,500 | 80,000 |
| Expense | 7,920 | 89,030 |
| Income | 0 | 0 |
| Net assets | 102,080 | 120,970 |

The February 10 deductions debit `Liabilities:Card` and credit `Assets:Bank`:
5,500 business and 80,000 personal. February 28 banks are 89,500/110,000 and
card liabilities zero. Cash and net assets stay unchanged; February income and
expense are zero. Observe those balances from the February bank/card originals
too: six business observations and five personal observations in total.

Each checked Book has seven journals, original bank/card files and exact-hash
parse notes, independent counted-cash evidence, a detail policy and backfill notes.
Business expense is 1,320 + 3,300 + 2,200 + 1,100. Personal expense is
60,000 + 20,000 + 9,000 + 30.
Matching the bank alone would miss the personal cash difference; matching both
cash accounts and total expense still would not prove that the sofa kept its
own classification and source. These checks test detail as well as totals.

## Check and update iris

```bash
iris update --check --json     # installed/latest versions and executable path
iris update                   # verify and replace the running executable
```

Checks contact the release server only when requested. They need no sign-in;
bookkeeping commands continue to work offline. A failed check means the
latest version is unknown. Development/prerelease builds are reported as
`development` and are not replaced automatically; newer stable builds are
never downgraded.

After updating, run `iris onboard` in your book to refresh agent guidance,
and `iris --version` to confirm the version that runs. The update report
names a PATH conflict, where `iris` on your PATH is a different executable
from the one updated, and says how to resolve it.

Older binaries without `iris update` can be upgraded by rerunning the
installer (`iris docs getting-started`), then `iris onboard`. Ask before installing
an update unless the user has already authorized it.

For assistants: older binaries without `iris update` need the
installer; compare `iris --version` with
`https://irisbooks.io/dl/latest/version.txt` first. Keep local bookkeeping
available when the release server cannot be reached.

## Online docs and optional downloads

`iris` ships with its English manual, readable with no login, download or
network:

| Command | Shows |
| --- | --- |
| `iris docs` | the bundled topics |
| `iris docs <topic>` | that topic's sections and their sizes |
| `iris docs <topic> --section <id>` | one section |
| `iris docs <topic> --full` | the whole chapter |

Your assistant first reads the book's `AGENTS.md` and the
Working in a book (`iris docs working-in-a-book`) chapter it points to, then the
book's current workflow summary and relevant questions and decisions, and
uses these docs alongside command help.

When you ask an assistant to set things up, give it the
[start guide](https://irisbooks.io/start/); current cloud authorization is
covered in [cloud setup](https://irisbooks.io/start/cloud/). Older tools that
cannot read the bundled docs can use the
[docs index](https://irisbooks.io/llms.txt). The
[complete AI manual](https://irisbooks.io/llms-full.txt) is optional reference.

If you keep a Markdown copy of the manual, store it outside the book and note
its source URL and release tag:
`https://raw.githubusercontent.com/irisbooks/iris/<release-tag>/docs/llm.md`.
Where you can, pick the release tag that matches `iris --version`, and search
only the sections you need. For the rules that apply to a book, check the
packages that book selects. Reading reference material does not authorize any
action.

## A note on what *not* to do

These rules keep your books trustworthy (your AI follows them too):

- Don't mass-edit `posted` entries. It becomes impossible to tell what was
  corrected. Record a correcting entry instead.
- Don't hand-edit `compiled/`. It is regeneratable output, so the next
  regeneration overwrites your edit.
- Don't invent accounts inside a journal. `iris validate` reports an account
  the chart doesn't have. Add it to the chart first.
