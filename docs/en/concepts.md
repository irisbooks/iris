# Core concepts

A short tour of the ideas that make IrisBooks make sense. Once these click,
both the CLI and the web app feel obvious. The [glossary](#glossary) at the
end of the page collects the terms.

## Files are your books

A **book** is a folder on disk, and its files are the primary accounting
records. You can read them, edit them, diff them, back them up, and hand them
to your accountant with any tool you already use.
The CLI works on those files; the web app works on their synced cloud copy.

One book covers one fiscal year. You can keep separate business and personal
books and combine selected books in cross-book reports. At year-end the next
year's book starts as a copy of this one — see [One book per year](#one-book-per-year).

```text
your-book/
├── config/
│   ├── book.yaml                 # identity, region, fiscal year, currency
│   ├── chart-of-accounts.yaml    # your accounts
│   ├── rules.yaml                # optional categorization hints
│   └── overlays/                 # optional: your book's own region rules
├── raw/                          # source documents (CSVs, PDFs, receipts)
├── journals/YYYY-MM/             # one Markdown file per entry
├── assets/YYYY/                  # fixed assets (for depreciation)
├── filings/                      # recorded return figures
├── notes/                        # working notes, todos, decisions, parse caches
└── compiled/                     # AI-generated reports (regeneratable)
```

The full layout is in the [Book file-format reference](book-format-reference.md).

## Journals — your transactions

Every transaction is one **journal** entry, stored as a Markdown file with a
YAML header at `journals/YYYY-MM/YYYY-MM-DD-<payee>-NN.md` — the folder is
the date's year and month, the first seven characters of the date. It's
double-entry: the debits and the credits must balance.

```markdown
---
date: 2026-05-04
payee: EXAMPLE.COM
status: draft
lines:
  - account: 資産:売掛金
    debit: 97000
  - account: 費用:支払手数料
    debit: 3000
  - account: 収益:売上
    credit: 100000
---

May invoice for the EXAMPLE.COM redesign engagement, net of the platform's 3% fee.
```

The text below the `---` is free-form: write *why* the transaction happened.
The filename is the entry's permanent identity — it stays put even as the
entry's status changes.

## Accounts — the chart of accounts

Your accounts live in `config/chart-of-accounts.yaml`, each with a
hierarchical path (`資産:普通預金`, `費用:消耗品費`) and a type (asset /
liability / equity / income / expense). Journals reference accounts by path.
The "normal side" of an account (whether debits increase it) is derived from
its type — you don't declare it.

You can give accounts **aliases** so journals can reference them in another
language or a shorter name. Don't invent account paths inside a journal — add
the account to the chart first (or ask your AI to propose it in
`notes/open-questions.md`).

## Status — the lifecycle of an entry

Every journal carries a `status`:

| Status | Meaning |
| --- | --- |
| `draft` | A draft. Being entered or still uncertain. Not on the books yet. |
| `posted` | On the books. Included in reports by default. |

By default, **`iris balance`, the P&L, and the balance sheet include only
`posted` entries.** To preview local drafts, add `--include-drafts`; this selects
read-only comparison mode without posting anything. The output identifies the
draft scope. Promote reviewed entries with [`iris post`](cli-reference.md#iris-post)
or by editing the field.

(You'll also see entries marked `closed` — that's any entry whose date falls
in a sealed fiscal year. It's derived, never stored in the file, and it sits
beside the status rather than replacing it: a sealed entry is still `posted`,
and the web app, `iris search`, `iris view` and both MCP servers report
`closed: true` next to that. Reopening the year clears the mark. The web app
additionally shows an `incomplete` marker for drafts that aren't ready.)

## Reports are computed, never stored

IrisBooks never stores a "balance sheet file". Reports are derived from your
posted journals every time you ask:

- **Trial balance** (試算表) — `iris balance` or `iris report tb`
- **Profit & loss** (損益計算書) — `iris report pl`
- **Balance sheet** (貸借対照表) — `iris report bs`
- **General ledger** (元帳) for one account — `iris report ledger --account …`

Because they're computed, they're always consistent with the underlying
entries. The web app renders the same reports graphically and can export each
to CSV.

## Source documents and cross-references

Anything under `raw/` — bank CSVs, receipt photos, PDF invoices — is the
*evidence* behind your entries. A journal points at its source via an
`attachments` entry, and you can walk that link in both directions:

- From a journal, see which documents it cites.
- From a document, see which journals cite it (`iris references <path>`, or the
  **Cited by** panel on the **Files** screen).

With it, you, your accountant or an auditor can go from any entry to its
evidence and back. For the book's other record-keeping features (correction
history, search), see [Records, history and year-end](records-and-year-end.md).

Journals point at documents by path. So when you move or rename a cited
document, change the old path to the new one everywhere it is written:

- the `attachments` of each journal that cites it (`iris references <old path>`
  lists them)
- the parse cache under `notes/raw/`: its `source:` line and the cache's own
  file name
- any `evidence` path in `config/balance-assertions.yaml`

Then run `iris validate` and sync once. Syncing before you finish loses
nothing: the cloud keeps the old file for as long as a journal still cites it.

## Region rules — packages

The `iris` engine knows double-entry bookkeeping, not any one country's tax
law. Checks and calculations that differ by region, such as tax and depreciation,
are distributed as **packages** that a book selects. A package is versioned
rules and computations (**recipes**) written in a readable form: YAML, and an
expression language called CEL. Each function is selected
independently: common functions such as journal balancing, and each region's
tax and depreciation functions. The public repository holds their sources,
guides and examples, and the [package docs](https://irisbooks.io/docs/en/overlays/) describe each region's
packages and what they leave to you. The `iris overlay` command and the
`overlays:` key use the technical name "overlay".

Your book pins its packages' published versions under `overlays:` in
`config/book.yaml`, for example:

```yaml
overlays:
  - journal-balance@2026.10.1
  - inventory-disposal@2026.10.1
```

A region's packages are added to the same list. Each selected function needs
an exact verified copy inside the Book.
You and your AI can change the selection, create Book-specific rules and
contribute improvements to the community.

- **Rules** check your entries through local `iris validate`. The cloud only stores
  the definitions and results; it does not run the rules.
- **Recipes** compute region figures — a depreciation schedule, the figures a
  tax return needs — and record the result together with its source (the package version and the
  inputs), on the asset file or under `filings/`. `iris validate` re-runs the
  recipe, so a figure that no longer follows from its inputs is caught.
- **The pin never moves on its own.** A new version can change what is checked
  or computed, so moving to it takes an explicit `iris overlay upgrade`, when
  you decide. Figures recorded under an older version keep being checked
  against that version.

If `overlays` is omitted or empty, no optional function runs. The universal
checks (balanced entries, known accounts, dates and amounts) still do. Setting
a book's region never enables a package by itself.

The published packages are open source (Apache-2.0) at
[github.com/irisbooks/overlays](https://github.com/irisbooks/overlays), so you
or your accountant can read the exact rule behind any figure; the tag names
there are the pins. A book can also add rules of its own in `config/overlays/` — see
the [Book file-format reference](book-format-reference.md).

## Sync — the three ways to work

The same book can live in three arrangements. You don't choose a "mode"; you
just use more or fewer of the features:

- **Offline.** Files only, no server, no account. You validate and report
  locally, and can read, post and edit on screen with
  [`iris view`](iris-view.md). Maximum privacy, zero network.
- **Files + Cloud.** Your local files plus a cloud mirror (sign in with
  `iris api login`). You edit locally and run `iris sync` to push and pull.
  The web app, multi-device access, collaboration, and timestamped history
  all live on the cloud side.
- **Cloud-only access.** You can view and review the cloud copy without a
  local folder. For bookkeeping work, accountants should also use files plus
  their own AI, with a separate work folder/session for each client.

Sync is **explicit**: nothing uploads until you (or your AI) run `iris sync`,
or `iris post`. Web-app changes are written directly to the cloud.
There is no background watcher silently
shipping your files. An owner and accountant can each sync their own copy of
the same book, then use web for viewing and review.

## One book per year

A book covers one fiscal year, recorded as `fiscal_year` in
`config/book.yaml`. When the year ends,
[`iris yearend`](cli-reference.md#iris-yearend) starts the next year's book
as a **copy**: a new folder beside this one with your settings, chart of
accounts, rules, guides and notes, the fixed assets you still hold, and an
opening-balances entry computed from this year's closing
balances. Entries you already recorded in the new year move across. If the
book is in the cloud, the new book gets its cloud copy in the same step,
with the same people's access and your inbound email address.

Nothing links the two books afterwards. The old one stays as it was: finish
its filing there, then seal it. The new one is where daily work goes. Each
year can change its own chart of accounts and settings without touching the
other, your AI only sees the year it's working in, and a year you no longer
need to keep can be deleted on its own.

## Seals — closing a year, visibly

At year-end you **seal** a fiscal year: the server records who closed it and
when. The lock covers the whole book except `raw/` evidence, `notes/`, and
`AGENTS.md`: every journal, whatever its date, and the book's `config/`,
`assets/`, `filings/`, and `compiled/` files. `iris post` refuses sealed-year
journals; the server rejects writes in this scope from sync, the web app,
and the remote connector. Entries are marked `closed` everywhere.
`raw/` evidence, `notes/`, and `AGENTS.md` remain writable. Local files can
still be edited, but changes in the locked scope cannot be pushed until you
reopen the year. A year cannot be sealed while it has drafts, or while the book
still holds entries dated after the year — `iris yearend` moves those into the
next year's book.

To amend a sealed year, use [`iris reopen`](cli-reference.md#iris-reopen).
Changes in the locked scope made after reopening are permanently flagged as
**post-seal edits** in the server's audit trail. Changes to `raw/` and `notes/`
have ordinary history, without that flag. When you're done, re-seal; the new
seal replaces the old one, and the old one stays in the history. Sealing never removes files.
See [Year-end close](records-and-year-end.md#year-end-close).

## The durable history (correction/deletion record)

With cloud sync, the server keeps an append-only log of every change to every
file — who changed it, when, and what it was before. View it with
`iris api history` or in the web app's **Activity** timeline and per-journal
**History** panel, and export the
book's — its fiscal year's — record as a file with
`iris api history --all --json`.

Local git history is not a substitute: it lives on your own machine and can be
rewritten, so it is not an independent record. That is why the durable history
lives on the server.

## CLI, iris view and the web app, side by side

| | CLI + your AI | `iris view` | Web app |
| --- | --- | --- | --- |
| Main use | Owners and accountants working with AI on files | Reading, posting and fixing your files on screen | Viewing, review and cloud administration |
| Edits | Your AI writes files; you review | Drafts and posted entries on a form or as source, saved to your files | Approving drafts only |
| Works offline | Yes | Yes | No (needs the server) |
| Reports | `iris report …` (text/JSON) | Rendered from your files | Rendered + CSV export |

They are not either/or. The CLI and your AI enter data fast, `iris view` lets
you check and post it on screen, and the web app adds sharing and the server's
history.

## Glossary

| Term | In a sentence | More |
| --- | --- | --- |
| Book | A folder holding one business's (or household's) records for one fiscal year | [Files are your books](#files-are-your-books) |
| Journal (entry) | The record of one transaction; one file each | [Journals](#journals-your-transactions) |
| Draft / posted | A journal's status. Reports include posted entries only | [Status](#status-the-lifecycle-of-an-entry) |
| Post | To turn a draft into a posted entry (`iris post`) | [Status](#status-the-lifecycle-of-an-entry) |
| Source document | A receipt, statement or other file an entry is based on, kept under `raw/` | [Source documents and cross-references](#source-documents-and-cross-references) |
| Package | A set of checks, calculations and guides a book selects, by exact version. The `iris overlay` command and the `overlays:` key use the technical name "overlay" | [Region rules](#region-rules-packages) |
| Recipe | A calculation a package provides; its result is recorded with its inputs | [Region rules](#region-rules-packages) |
| Sync | Bringing the files on your computer and the cloud copy into line (`iris sync`) | [Sync](#sync-the-three-ways-to-work) |
| Link | Tying a book folder on your computer to a cloud book | [Getting started](getting-started.md) |
| Seal | Locking a year's records and recording who closed it and when (`iris seal`) | [Seals](#seals-closing-a-year-visibly) |
| Reopen | Unlocking a sealed year so it can be amended (`iris reopen`) | [Seals](#seals-closing-a-year-visibly) |
| Correction and deletion history | The server's record of every change to every file | [The durable history](#the-durable-history-correctiondeletion-record) |
| MCP | A way for an AI app to call `iris` directly as a tool | [Bookkeeping with the CLI and your own LLM](cli-and-llm.md#one-time-setup-connect-your-ai) |

Next: [Bookkeeping with the CLI and your own LLM](cli-and-llm.md),
[Your books on this computer](iris-view.md) or
[Using the web app](web-app.md).
