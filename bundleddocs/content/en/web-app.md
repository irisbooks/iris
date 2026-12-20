# Using the web app

The web app is the viewing and review surface for owners and accountants:
read reports, review entries, approve where permitted, inspect history and
manage cloud access. For bookkeeping work, accountants should also use
book files with their own AI (`iris docs cli-and-llm`), in a separate workspace for
each client. The web app works against the cloud copy of your book, so it
requires sign-in and an online connection.

## Signing in

Accounts start with email + password. From the sign-in screen you can:

- **Log in** by entering your email and choosing **Continue**. Passkey sign-in
  starts automatically when available. If no passkey is available, enter your
  password.
  If the passkey prompt is cancelled or fails, retry it or choose
  **Use password instead**.
  If it keeps failing, include the displayed **Support reference** when contacting support.
  When authenticator protection is enabled, password login also requires
  its six-digit code.
- **Sign up** (when open) — submit your email and password, then confirm with
  the verification code emailed to you.
- **Reset a password** via "Forgot password" — request a code, then set a new
  password. If the code doesn't arrive or has expired, send a new one from the
  same step.

These screens have a language switch in the top-right corner (labeled
"日本語" / "English") in case your browser's language was guessed wrong.
Verification codes and reset codes arrive in the language you were using.
An invitation email arrives in the language of the person who invited you.

If someone invited you to a book, open the link in the invitation email. With
no IrisBooks account yet, choose a password there to create one; with an
account, sign in with the invited email address and choose **Accept the
invitation**. The link works once and expires after 7 days; ignoring it
declines. Until you accept, the book appears nowhere: not in your book list,
your reports, or your AI assistant's tools.

There's also a **CLI authorization** page: when you run `iris api login`, the
browser opens here to authorize the command-line tool. Confirm it's your email
and the expected tool, then approve.

For `iris api login --device`, open the printed IrisBooks URL on your own
phone. Sign in, enter the request number, then review your account, permissions
and warning before approving. Approve only a request you intentionally started;
the displayed device name is not verified. Your password, authenticator code
and passkey stay with you; the VM receives its own CLI session after approval.

### Passkeys and authenticator backup

In your avatar menu → Settings → Account security, first set up an
authenticator app. Scan the QR or copy the setup key, then verify a code.
Keep a backup of the authenticator. You can then add a passkey on your own
device, and add another passkey as a spare. Passkey login uses your device's
biometric or PIN verification; it does not require an additional authenticator
code. You can replace the authenticator or remove a passkey in the same card.

Sign in again if asked before changing protection. After a change, existing
browser, CLI, API-token and connector access is revoked; sign in or reconnect
where needed. If finishing the change fails, use the completion retry button.
Existing users choose when to enroll. Password reset does not remove
authenticator protection, and self-service recovery after losing all factors
is not available. Keep a working backup before relying on passkeys.

## When no books appear

The first-run screen explains how to set up a local book with your AI assistant
and the `iris` CLI, then sync it to this account. **Copy message for your AI**
includes this service's setup-guide URL and your signed-in email.
Paste it into your assistant on your computer. **Read the setup guide** opens
the manual if you prefer to follow the steps yourself.

If you already have a local book, open its folder with your assistant and ask
it to connect and sync that book. After sync finishes, choose **Refresh book
list**; a book found there opens in Overview. If you expected a shared book,
open the link in its invitation email; if the page says the invitation is
for another address, sign in with the invited email address. The account menu
remains available for language changes and logging out. The **Settings** gear
and language icon beside it are visible directly in the top bar, including on
phones. You can set up passkeys and an authenticator before syncing a book.

The web app doesn't create books. A book is born as a folder on a computer
(`iris init`, or **Create a book** in `iris view` (`iris docs iris-view`)), and
`iris api books new` inside that folder puts it online; after the first
`iris sync` it appears here. A book someone shares with you appears once you
accept the invitation. See
Put your book online (`iris docs getting-started --section 2-put-your-book-online`).

## Layout

The sidebar stays available on both global and book pages:

- **Across books** contains **Dashboard** and **Net Worth**, for portfolio
  reports.
- **My Books** lists each book with its fiscal year. Open a book to enter
  its Overview; when you switch from one book to another, the same
  kind of page opens in the new book (Journals, a report and so on), and the
  filters and file selections from the previous book are cleared. The arrow
  beside a book's name expands its sections without leaving the current page. One
  book expands at a time, with Overview, Journals, Activity, the report links, and management pages for Files, Accounts, Notes, Year-end and
  Book settings.
- **Closed books** groups closed and archived books. A direct link to one
  opens its group and sections automatically.
- **Manage books** opens the full **My Books** directory, with one book as
  well.

The top bar names the current global page: **Dashboard**, **Net Worth**,
**Manage books** or **Settings**. Inside a book, it shows
the book's name and fiscal year; the year links to its **Year-end** screen.
The top bar stays visible as you scroll, with the sidebar or mobile drawer
directly below it.
On a phone, use the top-left menu button for the same navigation.

The top-right **Settings** gear opens account settings, and the **language**
icon switches between English and Japanese. Its tooltip names the language
you will switch to ("日本語" / "English"). The **help** icon beside them opens
this manual in a new tab. The icons stay visible on global, book and first-run
pages.

Your **avatar** (top right) opens the account menu from anywhere: your
**Settings** (see below), a language switch, and log out. The language
item is always labeled in the *other* language ("日本語" / "English"),
so if the interface ever ends up in a language you can't read, the way
back stays readable. Everything else — including the color theme —
lives in Settings.

Each view has its own URL: `/app/` for Dashboard, `/app/networth` for Net
Worth, `/app/books` for the directory, and `/app/b/<book-id>/...` for book
pages. You can bookmark them or open independent browser tabs. The address
decides which book is shown; a previously visited book does not override
it. Existing report filters and file selections remain in their URLs.

## Dashboard

The portfolio home screen shows net worth, consolidated P&L, top movers
and pending drafts for one or more books. Book-specific P&L flow charts and
balance-sheet composition live in that book's **Overview**. Opening a book
in the sidebar does not change the books included in portfolio reports;
use each report's inclusion controls for that.

Cross-book reports (the Dashboard and Net Worth) show data that is aggregated
once a day, with the time it was generated. After you sync journals or record
prices, choose **Run aggregation** on the page you are viewing to rebuild that
page's data. On the Dashboard this refreshes both the P&L data and the Net
Worth data; on the Net Worth page it refreshes the Net Worth data only. The
remote connector's Net Worth reads the same result.

The daily aggregation covers the books you own and the books you included in
Net Worth's Settings tab. A book someone else shares with you stays out until
you include it; after including one, run aggregation to add it the same day.

Only data synced to the cloud is included. Changing the dates or the cash
filter recalculates from the data already downloaded, without a new
aggregation. Changing the selected books or the reporting currency starts a
separate aggregation for that selection.

While the next aggregation is queued, running or waiting for an automatic
retry, Net Worth keeps showing the last successful report. Choosing **Run
aggregation** again during that time reuses the job already in progress.
After a run succeeds or fails, wait 60 seconds before starting another; the
page shows the time left. If a refresh fails, the last completed figures stay
on screen with a warning. The next daily aggregation becomes available after
midnight UTC, once any running job and the wait have finished.

If your books don't all use the same currency, set a base currency under
**Settings → Reporting currency**. The consolidated P&L then shows
**Conversion rates** — one row per other currency, with the rate it used and
the date you recorded it. Each rate is editable: type a different one and the
total recalculates immediately. That edit changes the view only and is not
saved; to keep a rate, record it with `iris price add --unit USD --price 155`,
the same price store Net Worth values your holdings from.

A currency with no recorded rate shows an empty box, and books in that
currency are listed separately rather than folded into the total — a missing
rate stays visible instead of quietly changing the number.

## Net Worth

**Net Worth** adds up assets minus liabilities across your included books.
The headline shows that net amount. The chart separately shows **asset valuation**
as a line and **acquisition cost of remaining holdings** as a teal shaded area,
with their difference above it. When cash is included, an ochre area stacks
cash/book-value assets above holdings cost, and the combined total is labelled
**Acquisition cost + cash/book-value assets**. The legend, tooltips and dated table
show the two components separately. Buying holdings with existing cash changes
the split without changing the combined cost. Acquisition cost is not cumulative
deposits or realized profit. The cash checkbox changes the chart and the totals in the same way.
Liabilities affect the Net Worth headline; they are not acquisition cost.
Accounts marked `owner: true` and their descendants are excluded.

The **Settings** tab chooses included books. Each annual book contributes only
within its own fiscal year. **Books not counted** lists the included books the
figure leaves out at its date, because their year has ended or hasn't started.
It also lists a book that couldn't be counted, with what to do: a book whose
files aren't in the cloud yet (sync it), one the cloud was still reading (run
aggregation again in a few minutes), or one with a file that can't be read
(fix the file named, then sync). The other books stay counted. `iris yearend` carries complete opening lots and
costs into the next book, which works independently. Include earlier books for
their historical periods; missing years remain blank. The year boundary adds
no purchase or deposit.

A cloud aggregation reads all the synced data as it stood at the moment the
run started, and reuses that same data if it has to retry. An entry edited
while the run is reading cannot leave a mix of old and new figures. To include
later changes, sync and run the aggregation again.

Prices are the observations you record, never future prices. Missing prices use
book value and show a coverage warning. Missing acquisition basis or disposal
policy leaves cost blank; book-value revaluations do not become acquisition cost.
The chart samples weekly and includes the selected endpoint. Expand the date/value
table for exact displayed observations, or download the DuckDB file for your own
SQL and pivot analysis. The remote connector's `get_networth_download` links
the same file; `iris analytics export` builds one from your local book folders.
Acquisition cost uses the posted ledger.

Expand **Additional fields** to inspect saved journal-line, asset or book-setting
values in this report. Choose a record type, then use **Find fields** to list
observed paths and record counts in 100-path pages. Optional path search is a
literal, case-sensitive substring. Select a path such as `/tax/category` to
inspect it. **Records** shows each original source and its value/type;
an optional exact JSON filter distinguishes `100` from `"100"`. Results page
through 100 records at a time. Long values preview the first 4,096 characters;
download the report for the full values.

**Group by value** shows typed groups, record counts and sums. Integer sums are
exact; fractional sums marked `≈` are approximate. A value or sum outside the
supported numeric range shows **Out of range**, retaining the original value.
Strings, arrays and missing values are excluded from sums.
The first 100 groups are shown. Large integers retain every digit, while a
missing field stays distinct from an explicit `null`. These fields use the
displayed report's included books and generation time. Sync and run aggregation
to include later changes; older report files may also need regeneration.

**Read field references** opens declarations and guidance from the current synced
Book. For grouped results, explicitly select an included Book for reference help.
These references may be newer than the frozen report. Book settings also offers
the package overview: stored selection/settings, declared fields/tasks, exact
guide sections and task examples. It shows the Book revision and read time.
Unavailable metadata remains explicit. The cloud does not evaluate a
package's compatibility, applicability or required-field conditions, and runs
no validation or calculations. For those checks, and for changes you have not
synced yet, work locally.

No market data is fetched for you. Record prices, including FX, with `iris price
add`; refresh after syncing them. Acquisition FX uses the acquisition date when
available. These figures are a best-effort portfolio view.

## Journals

**Journals** is your transaction list. Each row shows the date, a
**description** (the first line of the entry's narrative body) with the
entry's tags, the counterparty, the amount and the status. On a phone, each entry is a card
and the filters fold behind a **Filters** button. From here you:

- **Filter and search** — by date range, counterparty/payee, free text
  (which also finds tags), status (posted / draft / closed), amount (a
  minimum and a maximum of the entry's total, both inclusive), account (any
  line whose account path contains the text, ignoring case, so a parent
  account also finds its sub-accounts) and tag (the exact name).
- **Export** the filtered list to CSV.
- **Switch to Journal book** to read the entries the way a paper journal
  book lays them out: posted entries only (a draft isn't in the book yet),
  oldest first, each entry's lines inline with the debit account and amount
  beside the credit account and amount, a line's own memo or else the entry's
  description, and the counterparty, with a line's quantity when it's in a
  unit; totals at the end once every entry in the period is loaded. It prints,
  and its CSV has the same rows.
- **Open an entry** to see its full detail: date, counterparty, status, tags,
  attached source documents (click through to the document), the line-item
  table with debits/credits, each line's quantity, unit and lot, totals, and
  the narrative body, formatted. Each line's account opens on **Chart of
  Accounts**.
- **Approve a draft** — read the **Source for review** on its detail page, then
  choose **Post**. For several, **Review and post** first displays each selected
  source; then choose **Post these journals**. Approval binds those exact
  versions; changed sources must be reviewed again.

Create, edit, delete and restore records through local files and permitted CLI/API
operations. Web records are read-only except for the reviewed `draft → posted`
transition. Posting preserves unknown fields, quantities, lots, comments and body.
To edit drafts and posted entries on screen, open your local folder with
`iris view` (`iris docs iris-view`); the edits reach this app at your next sync.

### History and the "after seal" warning

Every journal detail page has a **History** panel: the full audit trail of
that file — each put / delete / move, who did it, when, the source, and the
reason. If an entry was changed *while its fiscal year was reopened after a
seal*, a clear **"after seal"** badge appears. This is the per-entry view of
the durable correction/deletion record.

An entry whose date falls in a **sealed** fiscal year displays as `closed`
(in the list, the Closed filter, and the detail page) and cannot be edited,
deleted, or posted — the year has to be reopened first (from the
[**Year-end**](#year-end) screen, or `iris reopen`).

The **Deleted** view (from the Journals list) lists soft-deleted entries with
who deleted them and when — deletions are recorded, not erased. To read what a
deleted entry said, open its deletion on the [**Activity**](#activity) screen
and choose **View diff**; a live entry's earlier versions are in its **History**
panel. Restore through permitted local/CLI operations.

## Reports

Every report has date (or as-of) filters and CSV export. The P&L and balance
sheet also have a "hide zero-balance rows" toggle.

When figures look off for a reason the book can explain, the trial balance,
P&L, balance sheet and cash flow show a short notice above them: balances on
the unusual side (an asset with a credit balance, a liability with a debit
balance, contra accounts aside) with the accounts named, a book without an
opening-balances entry, or a cloud copy of the chart stored before account
order and cash marks were kept. Net Worth shows the same notice for balances
on the unusual side.

- **General Ledger** — pick an account and see its full ledger for the period
  laid out like a paper ledger: date, description, corresponding account,
  counterparty, debit, credit, Dr/Cr and balance, with an optional opening
  balance. A row's description is the line's memo, or the first line of the
  entry's body when the line has none. The corresponding account is the
  account on the other side of the entry, *Various* when there are several
  (click it to see their lines, and any other lines on the row's side), or
  *Brought forward* for the book's opening-balances entry. The balance is
  never negative; Dr/Cr says which side it stands on. A monthly total and a
  cumulative total follow each month unless a filter hides rows; the
  cumulative total runs from the start of the year even when the period
  starts later. Print shows
  the labels only; the CSV adds the lines behind them. Pick a parent account
  (or click a group row on the P&L or balance sheet) to see every account
  beneath it in one ledger, with a sub-account column.
- **Trial Balance** — balances as of a date, or switch to **Period** for each
  account's opening balance, the period's debits and credits, and its closing
  balance (the opening-balances entry counts as opening); warns if debits ≠
  credits.
- **P&L** — revenue and expenses with subtotals and net income for a period.
  When the chart gives accounts a section, it reads like a set of accounts:
  sales, cost of sales, gross profit, operating expenses, operating profit,
  other income and expenses, profit before tax and net income, with any
  unclassified accounts just before net income.
- **Balance Sheet** — assets, liabilities, and equity as of a date. With
  sections, assets and liabilities each split into current and non-current,
  with the owner's accounts on their own line at the end.
- **Compare with last year** on the P&L and balance sheet adds a last-year
  column: the same months a year earlier for the P&L, the balances at the end
  of the same month a year earlier for the balance sheet. The figures come
  from the book's `config/prior-year.yaml`, which `iris yearend` writes from
  last year's book.
- **Monthly Trend** — the months of a period side by side: revenue and
  expenses per month with net income, then each month-end's assets,
  liabilities and equity. Each section ends with its total, and each
  month-end closes like the balance sheet: net income for the year so far,
  then total liabilities and equity, equal to total assets (a warning shows
  when a month doesn't tie). With sections, the months follow the same lines
  as the P&L and balance sheet.
- **Cash Flow** — the cash flow statement for a period: cash at the start,
  receipts and payments by operating, investing and financing activity,
  entries it can't place (unclassified), and cash at the end. A chart without
  sections lists receipts and payments by account instead, in one list. It
  follows the accounts the chart marks as cash and names them under the
  statement; without one, it says what to mark.

Reports open on the book's fiscal year (`fiscal_year` in `config/book.yaml`),
from its first day to today, clamped to the year's first or last day when
today is outside that year. The **Journals** list opens on the whole book year,
so entries dated later in the year remain visible. Change the dates to see
another period.

Reports show only **posted** entries. A "freshness" note tells you when the
underlying figures were last computed, and an "incompletes" banner warns when
draft entries exist that aren't counted yet.

## Accounts

The **Chart of Accounts** page lists your chart of accounts in the file's order,
grouped by type (asset / liability / equity / income / expense), with each
sub-account listed under its parent and joined to it by a line. Each account
shows its code, description, section on the statements and balance, and each
type its total.
Click any account to see what the chart says about it and its ledger for the
fiscal year you are working in, up to today, with the opening balance.
**Open in the general ledger, with filters** opens it in **General Ledger**,
where you can choose another range.

## Files

The **Files** screen is a two-pane view of everything under `raw/`.
Select a file and it renders inline — images, PDFs, parsed CSV tables, or text.
A CSV or text file needn't be UTF-8: one exported in an older encoding, such as
a Windows code page, is recognized and shown as written. If one still looks
garbled, choose its encoding under **Encoding**, beside **Download**.
The **Cited by** panel shows which journals reference the document, so you can
jump from a receipt straight to the entry that booked it. Together with
the link from each entry to its documents, this lets an auditor walk between
entries and evidence in either direction.

## Notes

The **Notes** browser is a read-only Markdown viewer for everything under
`notes/` — your working notes, decisions, todos, and the AI's parse caches. A
parse cache can link back to its source document in **Files**.

## Activity

The **Activity** timeline is the book-wide audit log: every file operation
(put / delete / move) across the whole book, filterable by actor, path, and
operation. Each row can expand to show a content **diff** and download a prior
version when available. Web does not replace the current record. Post-seal changes
are badged. This is
the book-level view of the durable history.

## Year-end

The **Year-end** screen shows the book's fiscal year — how many journal
entries it holds, its close state (**Open** / **Closed** / **Reopened**), and
who closed it, when. It's where a book **owner** runs
the period close:

- **Close a year.** A preview shows which files the close will lock and
  lists what blocks it. A year cannot close while drafts remain — post or
  delete them first — or while the book holds entries dated after the year:
  run `iris yearend` in the book's folder to move those into the next year's
  book, or fix their dates. Each listed entry links to it. Closing locks the
  whole book until reopening — every journal and the accounting dependencies
  (`config/`, `assets/`, `filings/`, `compiled/`); `raw/`, `notes/`, and
  `AGENTS.md` remain writable.
- **Reopen a year.** Unlocks it for amendments. Every change to the locked scope made while
  reopened is permanently flagged "after seal" in the audit trail, and
  the screen counts the files amended. Close the year again when you're
  done — the **History** panel keeps every close and reopen on record.

Run `iris validate` locally before syncing and closing. Package checks and recipe
replay run on local clients using Book-contained definitions; the cloud checks
native accounting, access, posting, seals and revision consistency. A successful
cloud preview or close therefore says nothing about package validation or
recipe replay: those run only on your computer.

If `config/balance-assertions.yaml` is configured, the preview also compares its
observations with the accepted synced ledger and evidence versions. Review recorded,
observed and difference values; missing/changed evidence remains unresolved even
when balances match. Correct the underlying records locally, sync and preview again.
The server refuses close until those native observations pass.

If, after syncing, the preview still reports stale or missing source data, the
server has to rebuild it; trying to close again will not fix it. Matching
hashes establish that a source is the same file, not that its figures were
copied correctly or that it came from the bank.

Closing never removes anything: the year's files stay in the book.

A book covers one fiscal year. The next year starts as a book of its own —
created from the CLI with `iris yearend` (`iris docs cli-reference --section iris-yearend`) —
and appears in **My Books** beside this one, with the same people's access.
Once a book with the same name for the following year is in My Books, the
screen links to it instead of showing the command.

The same flow works from the CLI (`iris seal`, `iris reopen`) — see
Year-end close (`iris docs records-and-year-end --section year-end-close`). Members who aren't
the owner see the same year list read-only.

## Settings — your settings and book settings

Settings are split by what they affect. Open them with the top-right
**Settings** gear or **avatar menu → Settings**.

**Your settings** (avatar menu → Settings — available everywhere, even
outside any book) hold what belongs to you, not to a book. They are split
into sections: pick one from the list on the left (on a phone, the row of
buttons at the top). The address remembers the section, so you can bookmark
it.

- **Sign-in & security**
  - **Change password** — enter your current password and confirm a new one.
    After saving, browser/CLI sessions, API tokens and connected apps are
    revoked. Sign in with the new password and reconnect your tools.
  - **Sign-in email** — verify the new address with its email code. Until
    verification finishes, your current address still works for login and
    recovery. Use **I already have a verification code** after a page reload.
  - **Account security** — sign out every device and revoke all API tokens,
    CLI sessions, connected apps, and pending sign-in approvals. Confirm the
    action, then sign in again and reconnect your tools. Use this if a device
    or credential may have been lost. Resetting a forgotten password revokes
    the same things.
  - **Security emails** — IrisBooks emails you when your password, sign-in
    email, passkeys or authenticator app change, and when a token, a connected
    app or the CLI is authorized. Each email's only link is **This wasn't me:
    sign out everywhere**. It works once for 7 days and, like **Account
    security**, signs out every device and revokes all API tokens, CLI
    sessions and connected apps, without your having to sign in first. The
    account stays usable: sign in again, change your password, and review your
    passkeys and authenticator app. IrisBooks never emails you a sign-in link.
  - **Invite someone to IrisBooks** — send an invitation to IrisBooks without
    sharing a book. You can have 5 open at once; one stops counting when it's
    accepted or expires, not when you cancel it.
  - **Close account** — permanent. Export needed data and delete cloud books
    you created or hold Owner access to first. Sign out and sign in again,
    then close within five minutes by typing your email and confirming.
    Personal settings/prices and shared-book access are removed; your sign-in
    identity is deleted. Local files and others' shared books remain. Book
    histories, deleted-book retention and security records follow the privacy
    policy. If cleanup is incomplete, contact support privately with the
    reference shown. A closed account cannot be reopened.
- **Preferences**
  - **Language** — switch the interface between English and 日本語.
  - **Appearance** — light, dark, or follow the system.
- **Reporting currency** — the currency for totals across books, such as Net Worth.
- **Price history** — the prices and exchange rates you've recorded. Filter by
  unit, currency or year, and page through the list. **Record a price** adds
  one; **Correct** on a row changes its price or source.
- **Books** — every book you're a member of, with your role; each row opens
  that book's own settings page.
- **AI assistants**
  - **Connect your AI** — the remote connector URL and setup steps. See
    Your AI on the go (`iris docs remote-connector`).
  - **Connected apps** — the AI apps connected through the remote connector,
    with a **Disconnect** button to revoke one's access.
- **Access tokens**
  - **Personal Access Tokens** — create tokens for the CLI and integrations.

**Book settings** (sidebar → Settings, inside the book — or one click from
the Books list above) hold what belongs to that book:

- The book's **ID and fiscal year**.
- **Posting approval** (book owners only) — when on, CLI/AI writes to posted
  entries and local posting are refused (`APPROVAL_REQUIRED`). Review and approve
  exact draft sources in Web. The current Web supports approval only; correcting
  or demoting posted content while this gate is enabled remains unavailable.
  A chart-of-accounts change that would move posted lines to another account,
  or change the type or cash marking of an account posted lines use, is refused the same
  way. Only the owner can change this setting, from this page.

- **Inbound email** — the book's receiving address, the allowed-senders
  list, and quarantined mail with an "Allow sender" shortcut. See
  Receipts by email (`iris docs email-inbox`).
- **Grants** (book owners only) — manage who can access the book and at what
  role; invite new members by email and see invitations not yet accepted.
  See below.
- **Leave this book** (members other than owners) — remove your own access.
  See below.
- **Danger zone** (book owners only) — delete the book from the cloud. See
  below.

### Deleting a book

A book's **owner** can delete its cloud copy from the book's Settings →
**Danger zone**.
Deletion is deliberately a web-only ceremony: it requires your browser
session and typing the book's exact name — no CLI command, token, or AI
assistant can do it, whatever its access level.

What deletion means:

- The book disappears **immediately for every member** — from the web app,
  the CLI, and connected AI apps.
- For **30 days** the server keeps the data invisible in case of a mistake
  (seek support from the [Discord community](https://discord.gg/wZDsv9gyb9) to restore within the window). After that, everything on
  the server — journals, files, and the correction/deletion history — is
  **permanently destroyed**. If the book has sealed fiscal years, the dialog
  warns you: deleting destroys those closed-period records and their audit
  trail, so export anything you must keep first.
- **Local copies are never touched.** A clone on your computer keeps all its
  files; `iris sync` there reports that the book was deleted and explains
  how to keep working locally or connect to a new cloud book.
- Email sent to the book's receiving address is dropped, and pending upload
  links stop working.

For assistants: no CLI command, PAT or connector token can delete a book.
Direct a user who asks to the book's Settings → Danger zone in the web app.

### Collaboration and roles

A book owner grants others access by **role**:

| Role | Can do |
| --- | --- |
| **Owner** | Everything, including managing members and roles. |
| **Bookkeeper** | Create and edit entries. |
| **Reviewer** | Read-only review. |

Invite someone by email from the Grants section. They get an email with a link
that works once for 7 days. An invitation gives no access until they accept it
through that link, and no account is created until they open it and choose a
password. Until then the Grants list shows it as *Invited, not yet accepted*,
with the address masked (for example `t******@e******.com`), and you can cancel
it there. You can have up to 20 book invitations open at once; one stops
counting when it's accepted or expires, not when you cancel it. Change or
revoke a member's role anytime.

Only the invited person can accept, and only through the link in their email.
No CLI command, token or AI assistant can accept an invitation for you.

Any member can leave a book: book Settings → **Leave this book**. An owner
removes themselves from the Grants list instead. The last owner can't leave;
make someone else owner first, or delete the book. The Grants list marks the
book's only owner and offers no role change or revoke for them.

This is how an **owner and an accountant** share a book: the owner invites the
accountant (or the accountant invites the owner). Each can work with AI on
their own synced files, sharing the same cloud book. Web supports viewing,
review and permitted approvals alongside that file work.

### Personal Access Tokens (PATs)

A PAT is a long-lived credential for scripts and the CLI, scoped by role
(**viewer / bookkeeper / full**). Create one in your settings (avatar menu →
Settings), copy it **once** (it
won't be shown again), and use it as `IRIS_API_TOKEN`. A token expires after
90 days unused — each use renews it, up to one year from creation. Tokens show
their last-used time and expiry, and you can revoke any token immediately here in
Settings.
You can hold up to 50 active tokens at once; revoke one to create another.
Select the books the token may access. Your role on each book remains the
upper bound; listings and reports include only permitted books. **Allow creating
books** also gives this token the same action permissions on books it creates,
including the next year's book. Unrelated books created elsewhere are excluded.
Year-end continuation requires Full scope and Owner on the source book. A
restricted Full token can list/revoke itself; other tokens remain manageable in
the web app. Older unrestricted credentials retain their existing access;
revoke and recreate them to narrow it.

## For accountants — the daily shape

Prepare and validate work with your own AI in a separate work folder and
restricted assistant environment for each client. See the
file workflow (`iris docs cli-and-llm`) for folder, tool and credential boundaries.
Use the web app to organize your review across clients:

- **My Books** is your client directory — each book (one per client per
  fiscal year) with its year, draft count, last activity, and a **Year-end**
  column showing that year's close state: closed, reopened, **ready to
  close**, or what still blocks it ("N drafts", "N entries after the year"). At year-end this column is your
  worklist — each badge links straight into that book's Year-end screen.
- Switch into a client book to review and approve entries, check the
  **Activity** log for what staff did, and run reports.
- Run authorized **PAT** + `iris api …` batch scripts separately from
  individual clients' AI sessions.
- At year-end, close each client's fiscal year from **Year-end** (or the
  CLI) — see
  Year-end close (`iris docs records-and-year-end --section year-end-close`).

Cloud permissions are granted per book; a client may have several fiscal-year
books. Keep that client's files together in their own workspace. The dashboard's
**Consolidated P&L** and **Top movers** cover the books you own plus any other
book you include in Net Worth's Settings tab. A client book stays out until
you include it there, and then it counts toward Net Worth too. Use the P&L book
picker to choose the totals you want to see.
**Net Worth** defaults to books you created and own. Books you were invited
to, at any role including owner, count only after you include them in its
Settings tab.
