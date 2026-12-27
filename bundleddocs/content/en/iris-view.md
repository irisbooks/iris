# Your books on this computer (iris view)

`iris view` opens your books in the web app's screens, read straight from the
book files on your computer. You can read reports and journals, post drafts,
fix a draft, start a new entry or correct a posted one. It needs no account or
network, and it contacts the cloud only when you sign in and use the cloud
features (see [Sync with the cloud](#sync-with-the-cloud)). Changes are ordinary edits to your
files, and a linked book carries them to the cloud at your next sync.

## Open it

```bash
iris view                           # the book you're in
iris view ~/IrisBooks/shop-2026     # one book
iris view --books-dir ~/IrisBooks   # every book in this folder
```

Run inside a book folder, `iris view` opens that book. With `--books-dir`, it
opens every book directly inside the folder and adds **Dashboard** and **Net
Worth** across them. Outside any book, it opens the last folder you used, or
asks which one.

The page opens in a window of its own, using Chrome or Edge with no address
bar and no extensions. Without either browser it opens in your default
browser; `--tab` asks for that on purpose. On a Mac, the window appears as
Google Chrome or Microsoft Edge in the Dock and the app switcher.

`iris view` returns at once. The page keeps working until you close it. It
always shows the files on this computer; for a book that also syncs with the
cloud, changes reach the cloud copy at your next sync.

## The launcher

To open your books without a terminal or an AI, use the IrisBooks launcher.
The installer adds it on a first install on a desktop. To add it yourself, or
again after removing it, open **Settings → About** on the page and choose **Add
to Applications** (**Add to the Start Menu** on Windows, **Add to the app menu**
on Linux). Or run:

```bash
iris view --add-launcher
```

| System | Where it appears |
| --- | --- |
| macOS | **IrisBooks** in `~/Applications`. Find it with Spotlight, or drag it to the Dock. |
| Windows | **IrisBooks** in the Start Menu. |
| Linux | **IrisBooks** in your desktop's app menu. |

Once it's added, **Settings → About** shows where it is. On a Mac, **Show in
Finder** selects it, ready to drag to the Dock. On Windows, **Show in File
Explorer** opens its folder; on Linux, **Open folder** does.

The launcher opens the last folder you used, or asks which one. It holds no
folder of its own, so one launcher reaches every folder. To set the folder it
opens first, name it when you add the launcher:
`iris view --books-dir ~/IrisBooks --add-launcher`. Add `--tab` to have the
launcher use your default browser.

`iris view --remove-launcher` removes it, and so does `iris uninstall`. If you
move `iris` somewhere else, add the launcher again.

## Choosing a folder

A colored strip above the top bar names the folder you're in. The arrows at
its left go back and forward between the pages you've opened, since the
page's own window has no browser bar. Choose the folder's name to open its
menu, which shows the folder's path and holds:

- **Open in Finder** (**Open in File Explorer** on Windows, **Open folder** on
  Linux), which opens that folder on your computer.
- **Recent folders**, to switch to one you've opened before. The **×** beside
  a folder takes it off the list; the folder and its books stay as they are.
- **Choose a folder**, which opens your system's folder picker. Where there's
  no picker, type the path into **Folder path** and choose **Open**.
- **Create a book**, to start a new one (see [Create a book](#create-a-book)).
- **Color**: Green, Blue, Teal, Plum, Rust, Brown, Ochre or Charcoal.

Choose a book's own folder, or a folder that holds several books. iris works
out which it is. Switching opens the other folder in the same window.

The color is there so you can tell folders apart at a glance, for example one
client's books from another's. A folder of books keeps its color in its own
`.irisbooks/settings.yaml`, so it looks the same wherever that folder is opened.
A single book's color is kept on this computer, because the book's own files
sync, and removing that book from **Recent folders** forgets it. A folder you
haven't colored gets a color from its path, so different folders usually look
different from the start. To give every folder the same
starting color, set `color` in `~/.config/irisbooks/settings.yaml`; see
prices and settings for a folder of books (`iris docs cli-reference --section prices-and-settings-for-a-folder-of-books`).

Language and appearance are kept per folder. The book's language applies the
first time; after that, the language switch in the top bar decides.

## Create a book

You can start a new book from this page. Choose **Create a book**. When no
folder is open, it's next to **Choose a folder**. When a folder is open, it's
in the folder strip's menu. The form asks the same things as `iris init`:

- the book's name, and whether it's for a business or a household
- the region, the currency, the month the fiscal year starts, and the year the
  book covers (one book holds one fiscal year)
- the starting accounts, for a business book in a region that offers more
  than one set
- the book's language, used for account names and for the guide files your AI
  reads
- whether to add about 40 sample entries, to see what a book looks like
  (business books only)

**Save in** is the folder the book goes in. It starts as
`~/Documents/IrisBooks`, and you can choose another. The book gets its own
folder there, named after the book. Once the book is made, the page opens the
**Save in** folder and shows every book in it. That way, next year's book from
`iris yearend` appears beside this one. **Save in** can't be a book's folder,
or a folder inside a book.

Creating a book doesn't connect to the cloud, even when you're signed in. A new
book starts with the packages every book uses. Your region's packages appear on
the book's **Packages** screen under **Available to add**, and adding them
downloads them.

## Work on a book with your AI

If the Claude or ChatGPT desktop app is installed on this computer, each book's
**Overview** shows a button for it: **Open in Claude** or **Open in ChatGPT**.
The button starts a new session in that app, working in the book's folder.

The first message is already written for you. It asks the AI to read
`AGENTS.md` and help with the book. If the book is new, it asks to start with
the chart of accounts and the opening balances. Check the message, change it
if you like, then send it.

Claude asks you to confirm the folder each time, even a folder you've trusted
before.

The AI works on the files in the book's folder and runs `iris` there, as if
you had started it in that folder yourself. To connect other AI apps, see
Connect your AI assistant (`iris docs getting-started --section 4-connect-your-ai-assistant`).

The card with these buttons is also in **Book settings**. Choose **Hide** on the
Overview's card to take it off the Overview of every book, in every folder; to
bring it back, tick **Show on every book's Overview** in Book settings.

## What you can see

These screens work as they do in the web app (`iris docs web-app`), with figures
calculated by `iris` from your files:

- **Overview**, **Checks** (see below), **Journals** and each entry's page (see
  below).
- **Fixed assets** (see below), which only this page has.
- The five reports: **General Ledger**, **Trial Balance**, **Profit & Loss**,
  **Balance Sheet** and **Monthly Trend**.
- **Balance checks**, **Filings** and **Grouped Totals** (see below), which only
  this page has.
- **Next Year**, which only this page has (see below).
- **Chart of Accounts** (see below).
- **Files** and **Notes**. On both, **Open this folder in Finder** (File
  Explorer on Windows) opens the book's `raw/` or `notes/` folder, to add or
  tidy files there.
- **Packages**, and the reports the book's packages add under
  **Reports**, which only this page has (see below).
- **Sync**, which only this page has, for a book linked to the cloud (see
  [Sync a book](#sync-a-book)).
- **Book settings**, which here starts with **About this book**: what the
  book's settings files say, in words. That's the book's currency, fiscal year
  and drafts; whether the year is closed and whether posting needs approval
  (both as of the last sync); whether lines must use the chart's accounts;
  units; opening inventory; packages, the settings they declare and the values
  they keep; other settings in `config/book.yaml`; last year's figures; and the
  categorization rules your AI suggests accounts from. Below it are the book's
  folder, with a button that opens it in Finder or File Explorer, the **Work on
  this book with your AI** card, and whether the book has a cloud copy. The web
  app's book settings (**Book access**, **Inbound email**, **Posting
  approval**) belong to the cloud copy and stay there.
- **Dashboard** and **Net Worth** across books, when the folder holds more than
  one. They include every book in the folder.

When you or your AI change a file, the page updates within a few seconds. There
is no **Run aggregation** step. As everywhere, reports count posted entries
only; on this page, **Include drafts** on a report counts drafts too, as
`iris report --include-drafts` does, and says so while it's on. **Journals**
shows each entry's tags, and searching the list finds them. Its filters are
the web app's: dates, counterparty, status, an amount range, account and tag
(see Journals (`iris docs web-app --section journals`)). In the journal layout, a line in a unit
shows its quantity.

Screens that need the cloud copy aren't here: **Activity**, deleted journals,
**Year-end** and an entry's **History**. Use the web app for those.

The **help** icon at the top right opens this page of the manual on
irisbooks.io, in your browser. Everything else on the page works offline.

## Fixed assets

**Fixed assets**, under **Journals** in the sidebar, lists the assets in the
book's `assets/` folder with the figures `iris asset schedule` gives: when each
was acquired, its method and useful life, its cost, and its book value at the
start of the fiscal year, this year's depreciation and its book value at the
end. Above the list, the year is rolled forward over every asset: opening book
value, plus what was acquired, less depreciation and the book value of what was
sold or scrapped, equals the closing book value. **Booked** says whether this
year's depreciation has its draft yet, and links to it.

Choose an asset to see its file in words, this year's figures, how its schedule
was calculated, its whole schedule by fiscal year, any other fields it carries
and the checks on it. A schedule recorded by a package names the package and the
inputs it ran with, and says whether working it out again today still matches.

**Propose FY*nnnn* depreciation** does what `iris asset depreciate` does. Under
**Period**, choose the whole year for one draft per asset dated the fiscal
year's last day, or one of the year's months for that month's draft per asset,
dated the month's last day. It writes nothing until you choose
**Write *n* drafts**. The drafts then wait in **Journals** to be posted. If the
files change after the preview, writing is refused and the preview shown again.
A year is depreciated once or month by month, not both: when the year already
has entries of the other kind, the page lists them instead of proposing.
Nothing is proposed while an asset has an error or in a sealed year; the page
says which. Add or change an asset by editing its file, or ask your AI.

## An entry's page

Choose an entry in **Journals** to see it as its file has it. Each line shows
its account (choose it to open the account in **Chart of Accounts**), its
amount and description, and for a line in a unit, its quantity, unit and lot.
Under a line are the other fields it carries. Each shows its value, the words a
package gives for a value it lists, and the package that declares the field; a
field no package declares is shown as written. A field a package worked out
has **How it was worked out**: the package and preparation point that filled
it, the version, and the inputs and parameters it used, which `iris validate`
works out again from those. The entry's text is formatted, and a `[[name]]` in
it opens the entry, fixed asset or note it names. Fields the entry itself
carries beyond its date, payee, status, tags, documents and lines are listed
under **Other fields on this entry** the same way. **Checks on this entry**
lists its findings, and **Source for review** shows the file itself.

## Checks

**Checks**, under each book's **Overview** in the sidebar, lists everything
`iris validate` finds in the book: iris's own checks, such as an account missing
from the chart of accounts, and the rules and suggestions of the book's
packages. These are the same findings, in the same words, that your AI gets
from `iris validate`. The number beside **Checks** counts the errors, or the
warnings when there are none.

Each finding names the entry or file it's about (choose it to open it), says
which check raised it (**iris**, a package by its name, or **This book's own
packages** for definitions in `config/overlays/`), and gives its code. Narrow the
list by severity (**Errors**, **Warnings**, **Suggestions**) or by where the
findings are. An entry's own page lists its findings under **Checks on this
entry**, posted entries and entries in a sealed year included.

Below the findings, or in their place when there are none, **What was
checked** shows the pass's work: when it ran and the last file change it came
after; what it read (entries, lines, cited documents, accounts, fixed assets,
recorded figures, balance checks); iris's own guarantees, such as every entry
balancing and every cited document being in `raw/`, each with how many records
it covered; the rules and suggestions each package ran; and the balance checks,
recorded figures and depreciation schedules it worked out again from their
recorded inputs, each matching or not. `iris validate --json` reports the same
under `checked`.

To fix a finding, edit the file, or ask your AI: when Claude Code or Codex is
installed, **Fix with Claude Code** (or **Fix with Codex**) starts a session in
the book's folder with a first message about the findings. Suggestions a
package can fill in (a value it derives) can be recorded here: **Review
suggestions** shows each value and the line it goes on, and **Record** writes
exactly those, as `iris validate --apply` does; an entry's page offers its own
(`--apply --file`). A suggestion on an entry in a closed year, or on a posted
entry while posting needs approval, is shown but left for the files. If the
files change after the review, recording is refused and the review shown again.

## Chart of accounts

**Chart of Accounts** lists the accounts in `config/chart-of-accounts.yaml` in
the file's order, grouped by type, with each sub-account listed under the
account it belongs to and joined to it by a line. Each account shows its code, its description, the
section the statements place it in, and its balance, counting posted entries as
**Trial Balance** does, on today's date or the fiscal year's last day if that's
earlier. Each type shows its total. Short labels say what else the file sets: an
account deducted from another, a cash account, the owner's own money, the
account year-end closes the year's profit into, the date an account stopped
being used, and what the book's packages keep for the account, such as a
package setting that names it.

Choose an account to read the same in sentences under **About this account**,
above its ledger for the fiscal year so far. **Open in the general ledger, with
filters** opens it in **General Ledger**, where you can change the dates. The
web app's **Chart of Accounts** shows the same; what packages keep for an
account is on this page only. To change an account, edit the file, or ask your
AI.

## Balance checks

**Balance checks**, under **Reports**, compares each balance saved in
`config/balance-assertions.yaml`, read off a statement or a count, with what
the books say on that date: the balance observed, the balance recorded and the
difference. Entries can balance and still leave an account wrong, and this is
where that shows. Each check also says whether its document is still the one
the balance was read from; choose the document to open it, or the account to
open its ledger up to that date. These are the results `iris reconcile`
reports, and `iris validate` counts a failed check as an error.

## Filings

**Filings**, under **Reports**, lists every set of figures recorded under
`filings/`: what it is, its period, when it was recorded, and its figures.
Each says whether the book still gives the same figures, as `iris validate`
finds when it works them out again from the journals. **How it was recorded**
shows the package and version that recorded them, the recipe and the
parameters it ran with. Records of a package the book no longer uses are
listed too. **Open the report** opens a package report the book still has.

Below them, **Documents your AI prepared** lists the files in `compiled/`, such
as a filled-in return. Choose one to read it here. These files stay on this
computer and aren't synced.

## Grouped totals

**Grouped Totals**, under **Reports**, adds up every line in a period by what
you choose: account, payee, month, unit, or any other field the lines carry.
Choose a second and a third key to split each group further. Each row gives
its debits, its credits, the net (debits less credits) and how many lines it
counts; lines with no value for a key are grouped as **(none)**, so nothing
drops out of the total. Choose an account to open its ledger for the same
period. **Include drafts**, **Print** and **Download CSV** work as on the
other reports. These are the figures `iris report sum` gives.

## Next year's book

**Next Year**, under **Manage**, shows what `iris yearend` would do before you
run it: the folder of the next year's book, and whether it is created or
brought up to date; the opening balances it would write there, account by
account; the entries already dated in the next year, which move to its book; an
opening entry you wrote for it yourself, which the generated one replaces;
and this year's drafts, which the opening balances leave out. For a book
linked to the cloud it also says what happens there. If the next year's book
can't be made yet, the page says why. The page changes nothing: to go ahead,
run the command it shows, or ask your AI. See
Records, history and year-end (`iris docs records-and-year-end`).

## Posting drafts

Open a draft, read it, and choose **Post**. To post several, select them in
**Journals**, choose **Review and post**, read each one, then choose
**Post these journals**.

Posting changes only `status: draft` to `status: posted` and never syncs. On a linked book the page says "Posted on
this computer. It reaches the cloud at your next sync." When you're signed in,
**Sync now** beside it syncs the book.

A post is refused, and the file left as it was, when:

- the entry changed after you opened it. Read it again, then post.
- a sync is running. Try again when it finishes.
- the book is set to post in the web app (**Posting approval** is on).
- the entry's fiscal year is closed. Reopen it first.
- the book is an archive.

The posting approval setting and closed years come from the book's last sync.

## Editing entries

On a draft's or a posted entry's page, choose **Edit**. Work on the **Form** or on the **Source**,
the file itself; you can switch between them. The form changes only what you
change, and keeps everything it doesn't show, such as comments, quantities and
fields from the book's packages.

- **As you type, the book's packages calculate** what they can, the same as
  `iris journal complete` (`iris docs cli-reference --section iris-journal-complete`). A
  calculated amount appears in its blank field with a dashed outline, and a
  line a package would add appears below the others. Choose
  **Fill in** to enter them all at once; it also removes any row you added and
  left empty. **How it's calculated** works each calculated figure through from
  the figures it came from. An amount a package sets itself is
  explained by the reason the package gives, or by its own description, which
  follows. When two of the book's packages calculate the entry differently,
  both results appear side by side; choose one, and it stays your choice while
  you keep editing. When the entry can't be calculated, the reason
  appears under the totals. Nothing is saved until you check the amounts and
  choose **Save**. An entry saved with a blank amount, draft or posted, still
  opens here so you can fill it in.
- **Save** writes the entry to `journals/YYYY-MM/`. Changing its date moves it
  to that month's folder.
- After each save, **Checks on the saved entry** runs the same checks as
  `iris validate`. It lists this entry's problems and counts errors elsewhere in
  the book.

Save refuses an entry that would stop the book's reports: a blank amount, a line
with no account or with both a debit and a credit, or a date outside the book's
fiscal year. It also refuses a change of status, because posting is a separate
step. An entry that names an account the chart doesn't have is saved and
flagged in the checks, and so is a draft that doesn't balance. **Post** stays
unavailable until the draft balances.

If the checks say the book's own package layer isn't trusted on this computer,
review it and run `iris overlay trust`.

A posted entry is changed in place and stays posted. Save refuses a change that
posting would refuse, so a posted entry always balances. On a linked book, the
cloud keeps the earlier version in the entry's history after your next sync; a
book that doesn't sync keeps no earlier version. You can't edit a posted entry
here when its fiscal year is closed, or when **Posting approval** is on, because
the server would refuse the change. To leave the posted entry as it was and
record the fix as a new entry, use **Correct this entry** instead.

## New entries and corrections

**New entry** on **Journals** starts a draft dated today. In a book for an
earlier year, it starts inside that year. The file is named from the date and
payee.

**Correct this entry**, on a posted entry, starts a new draft whose lines
reverse it, keeping its attachments. Add the right lines below them and save,
then post the correction. The posted entry stays exactly as it was.

## Packages

**Packages** lists the packages (`iris docs packages`) this book
keeps a copy of, grouped as common or by region, above the **Core checks** that
always run. A package that needs another is shown under it. Choose one to see
what it adds to the book: checks, calculations, suggested values, completions,
inventory policies (how it allocates cost when a holding is sold or used up),
fields, tasks and guides, and the package's own notes. Each task says what it
covers and what it leaves to your judgment, and each guide opens in full: the
same text your AI reads. The book's own packages in `config/overlays/` are
listed above, and once you trust them on this computer, **Show what it defines**
lists their definitions the same way.

To turn a package on or off, use its switch or **Turn on** / **Turn off**. The
page first shows what would change: the packages that go with it (a package
that another one needs can't be turned off alone), what starts or stops, and
how many recorded results came from these packages. Nothing is written until
you confirm, and then exactly what you reviewed; if the book changed in
between, you're asked to review again. The page changes the package list under
`overlays:` in `config/book.yaml`, as `iris overlay select` (`iris docs cli-reference --section iris-overlay`)
does. A package you turn off keeps its copy in the book, and figures recorded
with it are still checked. On a linked book the change reaches the cloud at
your next sync.

A package with **Settings** shows them in a form: the book-level fields it
declares, such as a choice between methods. A field appears when it applies,
so choosing one value can bring up others it needs. A setting that names
accounts or units offers the book's chart of accounts, or its declared units
followed by the currencies a book uses without declaring them, and marks one the
book doesn't have. A yes-or-no setting, or one with a few choices, shows each
option as a button; a longer list is a menu. A setting the package doesn't
require says **Optional**. While required settings are still empty, the form
counts them, and saving waits until they're filled in. A package that doesn't
describe its settings field by field is edited as YAML. Before you save, the
page shows the change to `config/book.yaml`, and it saves exactly that;
comments and other settings stay as they were. If the book changed in
between, you're asked to review again.

Nothing here can change while the book's fiscal year is closed or the book is
an archive.

**Available to add** lists the newest version of each package the book doesn't
have yet. Most come with your version of `iris`. Others are listed in the
package index, the signed list of every released package that comes with
`iris`; these are marked **Downloads when added**. Listing them downloads
nothing. **Check for packages**, at the top of the list, downloads the newest
package index from IrisBooks (never a package itself) and says what it adds to
the list. The date
beside it is when the list on this computer was published;
`iris overlay upgrade` downloads the same list.

Choosing a package marked for download shows its name and summary.
**Download to read** fetches that release to this computer and checks its
signature, so its notes and what it adds show before you decide; the book
doesn't change. The package is then marked **Downloaded**, and adding it needs
no connection.

**Add** (or **Download and add**, which first fetches the package from
IrisBooks and checks its signature) shows the same kind of review, plus the
result of each package's own tests, then copies the exact package into the book
and turns it on, together with any package it needs. A package for another
region's books is listed under **Other regions** and can't be added. One marked
**Needs a newer iris** can be added once you update `iris`.

When a package that's on has a newer version, the package shows **Update to**
and that version: the newest one your `iris` can use, either one that comes with
`iris` or one in the package index, which updating downloads and checks first.
Its **Read about … first** link opens that version's own page, where
**Download to read** shows its notes before you update. **Update to** shows the
same kind of review, with the package's own tests, then uses the newer version
in its place.
Its settings in `config/book.yaml` stay as they are; the review says if the
newer version doesn't accept them. The book keeps the earlier version's copy,
off, so figures recorded with it are still checked. To move to a particular
version, use `iris overlay upgrade --to`.

While any package that's on has a newer version, **Update all** appears at the
top of the list with how many there are. It lists each package with its
current and newer version, then shows one review for all of them together, and
applies them as a single change.

The book's own definitions in `config/overlays/` appear at the top; they run
only after you trust them with `iris overlay trust`.

In [the demo](https://irisbooks.io/demo/) you can see what turning a package on
or off, adding one, or changing its settings would do, without changing
anything. The demo lists only the packages that come with it and downloads
nothing.

## Reports from packages

Some packages calculate figures from the book over a period. Those appear in the
sidebar under **Reports**, below the book's own reports, under **From
packages**, and on the package's own page under **Reports from this package**. A book whose
packages calculate none shows nothing there.

A report starts with the book's fiscal year; change the dates or use the
buttons above them for another period. If the package asks for other values,
they appear above the figures. A value the package takes from the book's
settings is shown with the setting it comes from; set it on the
[Packages](#packages) screen first if it's missing.

What a package's figures cover, and what they leave out, is set out in its
guide: open **About this report** at the bottom of the page to read it with the
package's description.

The figures use posted entries only. When drafts are dated in the period, the
page says how many and links to them. The package names and groups its figures;
a package that doesn't lists them under the names it uses. Where the package lists
the entries behind a figure, each opens that entry. **Print** and
**Download CSV** work as on the other reports. If the package can't calculate
the figures, the page shows its message, with a button to ask your AI app to
find the cause.

**Record** writes the figures to a file under `filings/`, together with the
package version and the values that produced them, as
`iris overlay recipe --apply --out` (`iris docs cli-reference --section iris-overlay`) does. The
page suggests a file name; if a record is already there, it says how many
figures would change before you replace it. `iris validate` calculates every
record again and reports one that no longer follows from the book.

When the period you're looking at has a record, the page says whether it still
matches the book. If entries changed after it was recorded, **Show
differences** puts the recorded figures beside the current ones and marks those
that changed; **Record** again to bring the file up to date. Records for other
periods are listed below, with a button to show each period.

Nothing can be recorded while the book's fiscal year is closed or the book is an
archive.

## Prices and currencies

**Net Worth** values your holdings with the prices recorded on this computer,
and with the folder's own prices if it has them. **Settings → Price history** lists them. To
record a price or exchange rate, ask your assistant or run
`iris price add` (`iris docs cli-reference --section iris-price`); add `--books-dir` to record it
for the folder. To bring down the prices you recorded on the web app or another
computer, [sync your prices](#sync-your-prices).

A folder whose books use different currencies needs a reporting currency for the
Dashboard and Net Worth. Set `reporting_currency` in the folder's
`.irisbooks/settings.yaml` or in your `~/.config/irisbooks/settings.yaml`, or
pass `--currency`, for example
`iris view --books-dir ~/IrisBooks --currency JPY`. Each book still opens
without one. As in the web app, the Dashboard's rate boxes change that view
only and save nothing.

## Several windows

You can open several windows, on different folders or on the same one. Each
window shows the book named in that window's own address (URL).

If two windows change the same entry, the second save is refused with "This
entry changed after you opened it" and your text stays in the box. Copy what you
need, then choose **Reload the entry** to see the other window's change.

## Sync with the cloud

Once you sign in, the page can sync a book with its cloud copy, put a book
online, download a book from the cloud, and sync your prices. Until then it
shows none of this, only a way to sign in.

### Sign in

Choose **Sign in to IrisBooks**. It's in **Settings → IrisBooks account**,
**Settings → Price history** and a book's **Book settings**, and on the Overview
and **Sync** page of a book with a cloud copy. The
sign-in page opens in your browser, and this page updates when you finish
there. If the sign-in page doesn't come up, for example because it opened
behind this window, choose **Open the sign-in page**. If signing in times out or
doesn't finish, choose **Sign in to IrisBooks** again.

This is the same sign-in as `iris api login`: the CLI and your AI's tools on
this computer use it, and **Sign out** here signs them out too. If
`IRIS_API_TOKEN` is set where IrisBooks runs, that token is used instead. To
sign in or out here, remove `IRIS_API_TOKEN` from that environment.

If the cloud stops accepting the sign-in because it expired or was revoked,
the page goes back to showing only **Sign in to IrisBooks**.

### Sync a book

A book linked to the cloud (one you [put online](#put-a-book-online) or
[downloaded](#download-a-book-from-the-cloud)) has a **Sync** page, listed
under the book in the sidebar. The book's Overview has a **Cloud copy** card
that says how many changes are waiting, with **Sync now** and **Open Sync**.
When a sync has brought files here, the card also says how many arrived and
when, and links to the Sync page.

The Sync page has:

- **Sync now**, at the top, which sends this computer's changes and brings the
  cloud's, the same as `iris sync`.
- **What syncs brought here**, the files that arrived from the cloud, one list
  per sync with the newest open. It appears once a sync has brought something,
  and includes syncs run by your AI or in a terminal. An entry shows its date,
  payee, amount and status, and opens from its name. **Show** shows what the
  sync changed in a file, line by line. The lists are kept on this computer for
  30 days.
- **Changed on this computer since the last sync**, the files you or your AI
  added, changed or deleted. The list updates as the files change. **Show**
  shows a file's changes line by line. The list is worked out on your computer
  without contacting the cloud.
- **In the cloud**, what a sync would bring here. **Check the cloud** asks the
  cloud what a sync would do, without doing it: the changes it would bring
  here, and the files changed both here and in the cloud. Nothing is sent or
  downloaded.

To have the page check on its own when a book's Overview or Sync page opens and
when you come back to the window, at most every five minutes, tick **Check the
cloud automatically** in **Settings → IrisBooks account**. It only checks; it
never syncs. The setting is yours on this computer, so it covers every book in
every folder you open.

Before a sync sends evidence files, or a book's files for the first time, the
page reminds you, next to **Sync now**, that data sent to IrisBooks must not
contain a government-issued personal identification number.

If the page can't load the book's sync status, it says why, with **Try again**.
If a sync reports files it couldn't send or changes it couldn't save, sync
again.

As with the AI card, **Hide** takes the **Cloud copy** card off every book's
Overview. The Sync page stays. To bring the card back, tick
**Show on every book's Overview** in Book settings.

### When a file changed in both places

If a file changed here and in the cloud since the last sync, a sync keeps the
cloud's version in the file and sets this computer's aside. The Sync page
lists these files first, under **Changed here and in the cloud**. The same
sync still carries the other files, but nothing more syncs until each one is
settled. **Compare** shows the two versions. Then choose one:

- **Keep this computer's** puts this computer's version back and syncs it.
- **Keep the cloud's** deletes this computer's version, after asking you to
  confirm. This can't be undone.

To combine both versions by hand instead, see
Sync conflicts (`iris docs troubleshooting --section sync-conflicts`).

Files the cloud refused, such as an entry it couldn't read, are listed on the
Sync page with the reason. Fix them, then sync again. See
Sync rejections (`iris docs troubleshooting --section sync-rejections-needs-attention`).

### Put a book online

A book with no cloud copy shows **Put this book online** on its Overview and in
Book settings.
Choosing it makes a cloud book from the book's settings, links this folder to
it, and syncs every file. The files stay in this folder. The book's address in
the page changes, because a linked book is known by its cloud ID.

### Download a book from the cloud

Choose **Download from the cloud** in the folder strip's menu, or next to
**Choose a folder** when no folder is open. Pick one of the books you own or
were invited to, and where to save it. The book gets a folder of its own there,
named after the book and its year. The page then opens the folder you saved in
and shows every book in it. Downloading here does the same as `iris clone`.

A book doesn't carry your prices. To value its holdings with the prices you
recorded elsewhere, also [sync your prices](#sync-your-prices).

### Sync your prices

The prices and exchange rates you record are yours, not a book's, so syncing a
book doesn't carry them. **Settings → Price history** has **Sync prices**. It
sends the prices recorded on this computer and brings down the ones you
recorded on the web app, on another computer or through your AI, the same as
`iris price sync`. The card says when this computer doesn't have your cloud
prices yet, and how many prices recorded here aren't in the cloud yet. Like a
book's sync, it runs only when you choose it.

On **Net Worth**, a holding with no recorded price is valued at book value. The
note that lists those holdings links to **Price history**.

If a price changed here and in the cloud since the last sync, the card lists it
with both prices, and Net Worth uses the cloud's until you choose.
**Keep the cloud's** discards this computer's price, after asking you.
**Keep this computer's** keeps it and syncs, so the cloud gets it too. When
more than one price is listed, **Keep this computer's for all** and
**Keep the cloud's for all** make the same choice for every one of them. If any
of them changed since the page showed them, your choice isn't applied and the
list shows them again.

A folder's own prices never sync. For the units they price, they're still used
instead of your synced prices.

## Updates

**Settings → About** shows which version of `iris` is running. Choose **Check
for updates** to ask irisbooks.io for the latest version. If a newer one is out,
choose **Update to …**: `iris` downloads it, checks its signature and checksum,
replaces itself and restarts IrisBooks; the page reloads on its own. If the check
fails, the version you have stays in place. The version is also at the bottom of
the sidebar; choose it to open **Settings → About**.

When you ask for help, choose **Copy details** in **Settings → About** and paste
the result: it holds the version of `iris`, your system and the page's
language, and no folder, book or account. If a screen fails, its error message
offers the same button, with the error added.

Tick **Check automatically** to have the page ask at most once a day while it's
open. An **Update available** label then appears at the top of the page when
there's a newer version. Nothing installs until you choose **Update to …**. The
setting is yours on this computer, so it covers every folder you open.

A development build can't update itself.

A book that a newer version of `iris` worked on still opens, and shows what your
version can read. A notice names the book, and the version at the bottom of the
sidebar reads **update needed**. Until you update, the page doesn't post or
change entries a newer version wrote, doesn't change anything in a book whose
settings a newer version wrote, and packages newer than your version don't check
the book.

## Privacy and stopping

- The page is served by `iris` at `127.0.0.1` on this computer. It reads only
  the book files and needs no account. It sends nothing anywhere, except the
  version check described in [Updates](#updates) when you ask for it, and,
  once you sign in, what you sync, check or download as described in
  [Sync with the cloud](#sync-with-the-cloud). Your sign-in stays with `iris`;
  the page itself never holds it.
- `iris view` signs your browser in with a one-time link that it never prints.
  Each time you open IrisBooks, it signs the browser in afresh, which signs out
  a page you opened earlier in a different browser, such as a tab beside the
  window. If someone else on this computer uses the link before your browser
  does, the page says "Someone else on this computer opened this view first;
  it was closed." and their access ends too. Open IrisBooks again.
- The window uses a browser profile of its own with extensions turned off, so a
  browser extension can't read your books through it. A tab in your everyday
  browser doesn't have that protection.

The page stops by itself about five minutes after you close the last window.
`iris view --stop` stops it now, and `iris view --status` says whether it's
running and which version of `iris` serves it. A page left open after that says "This view has closed. Open IrisBooks
again."

For assistants: `iris view` returns at once and never prints the sign-in link;
`--status --json` reports `{running, folder, books, version, port}`. Where no
browser can open, `iris view` exits 1, says so and leaves nothing running: the
link is withheld by design, not broken, so only the user can open the page, on
their own computer. Open it when the user
wants to look at the books themselves, for example to review and post the
drafts you prepared, not on every task. A browser in your VM or
container isn't the user's: from there, ask the user to open IrisBooks from
their launcher or run `iris view` on their own computer. On the user's own
computer, offer once to run `iris view --add-launcher` so they can open the
books later without you; ask first, because it adds an app to their system.
Once the user signs in, the page also syncs, puts a book online and downloads
cloud books, using the same sign-in as `iris api login`; a user who finds a
browser sign-in easier can sign in there under Settings → IrisBooks account.
