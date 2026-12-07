# Your AI on the go (remote connector)

The remote connector lets an AI app read the cloud copy of your synced books
when you are away from your computer. Ask for figures, inspect journals and
look up stored references from your phone or browser. It is also how Claude's
apps without a terminal, such as Cowork and claude.ai, work with your books.
It reads the cloud copy only, so a book must be online to be reached this way
(see [Put your book online](getting-started.md#2-put-your-book-online)).

When you allow it, the connector can also save source documents, such as a
photo of a receipt or a written note of what you paid, and **change journal
entries**: add, edit, post and delete them. A journal the connector writes
gets the checks any synced file gets, but the rules of the packages your book
selects run only on your computer. So each entry it writes carries an open
todo, and `iris validate` on your computer lists it until you have checked
the entry. Make every other change, such as to the chart or the settings,
with the local CLI setup, then sync, and the connector sees it.

The connector speaks MCP and supports **Claude** (mobile, web, desktop and
Claude Code) and **ChatGPT**. It recognises supported apps through their Client
ID Metadata Documents, so other MCP apps cannot sign in at present.

After you choose a book, your assistant first calls `read_book_guide` to read
the book's synced `AGENTS.md`, its working guide. Whatever the guide says, it
cannot give the connector more than the permissions you approved.

## Set it up

1. Add a custom connector in your AI app with this URL:

   ```text
   https://irisbooks.io/mcp
   ```

   In Claude: Settings → Connectors → Add custom connector.
2. Sign in through the browser and approve **Viewer — read-only** access.
   To save source documents, also allow **raw document uploads**. To let the
   assistant change journals, also allow **journal changes**. If the AI app
   runs on the same computer as your browser, the page shows a warning about
   localhost. Approve it only if you started the connection yourself a moment
   ago.
3. Ask the assistant to list your books and select one. The connector can
   read only the books you currently have access to.

What a connection is allowed to do:

- A new connection gets Viewer access. If you also allowed uploads, it gets
  the `evidence:upload` permission, which lets it issue upload links and
  save written notes as source documents. If you allowed journal changes, it
  gets the `journals:write` permission.
- A connection approved earlier with Bookkeeper access is limited to reading
  and saving source documents. To let it change journals, disconnect it and
  connect again.
- Renewing a connection keeps the combination you approved.
- On the general REST API, a connector's token has Viewer access only.

Your local CLI sign-in and your role in each book are managed separately.
Nothing you change on the connector affects them.

## What you can do from anywhere

- **Read reports** — `get_report` provides trial balance, P&L, balance sheet,
  account ledger and grouped totals. The figures come from posted entries.
  Responses include the sync watermark `figuresAsOf` when available. When a
  figure is empty, zero or likely off, `diagnostics` says why: no prior-year
  file for a comparison (`PRIOR_YEAR_MISSING`), no account marked as cash
  (`NO_CASH_ACCOUNTS`), balances on the unusual side (`UNUSUAL_SIGN`), accounts
  the opening-balances entry leaves out (`NO_OPENING_ENTRY`), or a cloud copy of the chart
  stored before account order and cash marks were kept (`CHART_NOT_REPROJECTED`).
- **Read the cash flow statement** — `get_report(report="cash-flow-statement")`
  gives the movements of the accounts the chart marks as cash, by operating,
  investing and financing activity, with opening and closing cash.
- **Inspect asset movements** — `get_report(report="asset-movements")` gives
  monthly gross asset increases/decreases, including receivables and fixed
  assets. Transfers can count on both sides. It is not a cash-flow statement.
- **Browse journals and accounts** — `list_accounts`, `search_journals` and
  `get_journal`. Search filters combine with AND. Amounts, including the bounds,
  are decimal strings in the book currency, as journal files write them
  (`"98.00"`); follow `nextCursor` using the same filters. Pass a result's
  `journalPath` to `get_journal` as `journal_path`. `status` is what the file
  says; sealed-year entries also carry `closed: true`, in search and in
  `get_journal`. `get_journal` also returns the file as written (`source`),
  including fields its summary leaves out, and the version's `sha`.
- **Read Net Worth, holdings and prices** — `get_networth`, `get_holdings` and
  `list_prices` read synced cloud data. Price listing accepts `unit`, `currency`,
  `year`, `limit` and `cursor`; follow `nextCursor` until empty. Prices belong
  to the signed-in user, not to a book. When `as_of` is omitted, Net Worth uses
  the reporting date of its aggregation, and holdings use today. Net Worth's
  `diagnostics` name positions on the unusual side (`UNUSUAL_SIGN`), contra
  accounts aside.
- **Download Net Worth as a DuckDB file** — `get_networth_download` returns a
  link to the Net Worth DuckDB file the web app's Net Worth page offers, for
  SQL and pivot analysis. Open the link within 5 minutes (`expiresAt`); ask
  again for a fresh one. Alongside the link, the assistant learns which books
  the file covers and which it leaves out (with the reason), how amounts are
  stored (whole numbers in the currency's smallest unit, which it converts
  before quoting), the tables and example queries, so it can write queries for
  you. The file covers every book included in Net Worth, so a connection
  limited to some books gets no link. `snapshot.status: "refreshing"` means a
  newer file is being made; ask again shortly for it.
- **Look up what the book's packages define** — `get_book_status` lists the
  packages the book selects, with their tasks, fields, guides and examples; pass
  a package and a task, field, guide or example to read one. It is reference
  data: it does not check whether a package applies, run its rules or validate
  records. `iris` on your computer does that.
- **Check the fiscal year** — `get_fiscal_year` reports whether the book's year
  is open, closed or reopened, its entry counts, and the drafts and entries
  dated after the year that block closing.
- **Capture raw evidence** — with upload permission and Owner/Bookkeeper access,
  `create_upload_link(book_id=...)` creates a one-time image/PDF link (15 minutes,
  up to 10 MB). Scanned files land under `raw/uploads/`. It accepts no
  `journal_path` and never edits or attaches to a journal. Wait until the upload
  page confirms that the file arrived. Linking it to a journal is done later,
  in the local workflow.
- **Save what you tell it** — with the same permission and access,
  `save_raw_text(book_id=..., text=...)` saves the assistant's written account
  of a transaction as a Markdown file under `raw/text/`, so the journal can be
  drafted from it later at your computer. The assistant is asked to write
  down everything that drafting needs, because whoever drafts it sees only the
  file: the date, each amount and its currency, the other party, how it was
  paid, the purpose, and anything still uncertain. IrisBooks adds a header
  with the time the note arrived, in the book's time zone, and the app that
  sent it. Like an upload, it never creates or changes a journal.
- **Change journals** — with the journal-changes permission and
  Owner/Bookkeeper access:
  - `create_journal(book_id=..., source=...)` adds an entry. The assistant
    sends the whole file, frontmatter and body, in the format your book's
    `AGENTS.md` shows, as a draft unless your posting policy and you say to
    post. IrisBooks names the file from its date and payee.
  - `update_journal(book_id=..., journal_path=..., sha=..., source=...)`
    replaces an entry's file. The assistant reads it with `get_journal`,
    changes it, and sends it back with the `sha` it read. If the entry changed
    in the meantime, the call is refused and the assistant reads it again.
    Posting is this edit: the assistant changes `status: draft` to
    `status: posted`.
  - `delete_journal(book_id=..., journal_path=..., sha=...)` deletes an entry.

  Each file is checked the way a sync checks a file: the format, that it
  balances, that your chart allows its accounts, and that its year is not
  closed. A field IrisBooks doesn't know is kept as written. When a check
  fails, nothing is saved and the assistant gets the problems to fix. If your
  book requires approval for posting, the connector can't post or change
  posted entries; you approve drafts on the web app's Journals page. If you
  changed the same entry on your computer and haven't synced, your next sync
  reports a conflict for you to resolve. Asking again after an uncertain
  answer can add a second copy, so the assistant is told to search first.
- **Look up an existing receiving address** — `get_inbox_address` reads address
  metadata only. It does not send email or create upload links.

Select a cloud book with a `book_id` from `list_books`. The arguments
`get_report` takes depend on the report:

| Report | Arguments |
| --- | --- |
| Trial balance | `as_of`; add `from` for the period form |
| Balance sheet | `as_of`; `compare: prior-year` to add last year's figures |
| P&L | `from`, `to`; `compare: prior-year` to add last year's figures |
| Monthly trend (`trend`) | `from`, `to`, at most 120 months apart |
| Cash flow statement (`cash-flow-statement`) | `from`, `to` |
| Ledger | `account`, with `from`/`to` or `as_of` |
| Grouped totals | `by`, with `from`/`to` or `year` |
| Asset movements (`asset-movements`) | `year` |

An argument the report does not use, a value of the wrong type, an unknown
argument or a reversed date range returns an error; none is silently ignored.

Net Worth uses the same aggregation as the web's cross-book reports. It runs
automatically **once per user per UTC day**. Changing the dates, the book
selection or the currency does not refresh the data that run captured. The
run covers the books you own and the books you included in Net Worth's
Settings tab in the web app.
`snapshot.generatedAt` is when it ran. Nothing runs on a timer: the first read
after `snapshot.refreshableAfter` starts the next run in the background and
still answers from the previous one, marked `snapshot.status: "refreshing"`.
To pick up synced changes sooner, choose **Run aggregation** on the web
Dashboard or Net Worth. The connector reads the updated result but cannot start
that run itself.

## Checking connector changes at your computer

Each entry the connector creates or edits ends with an open todo, in the
book's language, saying when and from which app it was written and that your
packages' rules have not run on it yet:

```markdown
- [ ] Run `iris validate`: written through the IrisBooks connector by Claude on 2026-12-06 10:30 (+09:00), so the book's package rules have not run on it yet
```

The connector keeps that todo open for as long as it is the one editing the
entry. Anything else the assistant could not settle, such as a receipt still
to come or an account it was unsure of, it writes as another `- [ ]` line.

The next sync on your computer brings the entries into the book folder. Run
`iris validate`: it runs your packages' rules, which the connector does not,
and lists every open todo as a warning. Fix what it reports, check the
evidence, then tick the todo (`- [x]`) or delete it. Posting doesn't run those
rules either, so validate before you post. Ticking a todo on an entry that is
already posted changes that entry, and the change shows in its history.

## What it deliberately can't do

The connector cannot:

- run your packages' rules, apply completions or run recipes;
- change files other than journals and source documents, such as the chart
  or the settings;
- record prices;
- approve entries for a book that requires approval;
- seal or reopen a year.

Saving source documents and changing journals are available only when you
allowed them. Make other bookkeeping changes with the local CLI, so that your packages' rules and validation run before the change is
synced.

## At the computer or on the go?

| You are… | Use | What it provides |
| --- | --- | --- |
| At your computer | the [local setup](cli-and-llm.md) | live files and the author → validate → post → sync workflow |
| Away from it | the remote connector | cloud reports, journals and stored references, plus optional raw evidence capture and journal changes |

You can set up both. An assistant that can use both is told to prefer the
local one, because it also sees edits you have not synced yet. When the
assistant can run `iris` on the computer that holds your book and you are
signed in, the CLI also reaches the cloud copy, so it does not need the
connector at all.

## Disconnecting

Remove the connector in your AI app, or use IrisBooks Settings → Connected apps
→ **Disconnect**. From then on the next request is refused; a request that
was already accepted may still finish. Disconnecting does not change your
role in the book, which is managed in the book's Settings → Grants.
