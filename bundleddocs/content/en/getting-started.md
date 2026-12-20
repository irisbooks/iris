# Getting started

Whether the books are for a household or a business, you begin with book
files and your own AI. The **`iris` CLI** runs on your computer and needs no
account or network. If you use the cloud, the **web app** adds viewing, review
and cloud administration. This page walks through both.

Accountants: copy the book a client shared with you to your own computer
(`iris clone`) and work there; you don't create the book again for each
client. Keep a separate assistant work folder and session for each client. See
Accountants: use a separate work folder for each client (`iris docs cli-and-llm --section accountants-use-a-separate-work-folder-for-each-client`).

## Try the sample books

You can look around before you create anything. [The demo](https://irisbooks.io/demo/)
opens made-up books for a shop and its owner's household, in English and
Japanese, in the screens `iris view` shows on your computer, with `iris` itself
running in your browser. It needs no account. You can fix a draft, post it and
watch the reports change. Nothing leaves your browser, and your changes last
until you reload the page. The dates move so that this year's books run to today.

To try the same books with your own AI, choose **Try it on your computer** in
the demo and download the zip, which includes your changes. Its README covers installing `iris` and opening
a book in Claude Code or Codex. With `iris` installed,
`iris view --books-dir <unzipped folder>` opens them on your computer in the
demo's screens, with nothing uploaded. On your computer the household's fund
and coin are valued at cost until you record prices with `iris price add`, so
the net worth you see there differs from the demo's.

## Do I need an account?

Not for bookkeeping itself. The files on your computer and the CLI are
complete on their own, and `iris view` shows them on screen. An IrisBooks
account adds cloud sync, the web app, collaboration, and a correction and
deletion history kept on the server (see
Core concepts → Sync (`iris docs concepts --section sync-the-three-ways-to-work`)).

To start without an account, Path A is all you need. To use the cloud as
well, the usual order is to create the book with Path A and then go on to
Path B.

## Path A — Create a book on your computer (CLI)

### 1. Check for `iris`

Run `iris --version`. If it prints a version, `iris` is already installed: use
it, and run `iris update` when you want the latest release. Otherwise install
it as below.

For assistants: reuse an installed CLI; do not install a second copy just
because a new book or assistant session is starting. `iris update --check
--json` reports available updates and the executable path. Install only when
the tool is missing from this machine.

The CLI is free and provided **as is**. Individual support, bug fixes and
continued updates are not guaranteed. See CLI use and support (`iris docs cli-and-llm --section cli-use-and-support`).

`iris` is a single binary. On macOS or Linux:

```bash
curl -fsSL https://irisbooks.io/install.sh | sh
```

On Windows (PowerShell):

```powershell
irm https://irisbooks.io/install.ps1 | iex
```

The installer downloads the binary for your platform, checks that it matches
the published one, and puts it on your `PATH`. If it doesn't match, nothing
is installed. On a first install on a desktop, it also adds **IrisBooks** to
your apps, so you can open your books without a terminal (see
the launcher (`iris docs iris-view --section the-launcher`)); set `IRIS_NO_LAUNCHER=1` to skip
that. Updates never add it. Confirm the installed version with:

```bash
iris --version
```

If `iris` still isn't found, open a new terminal or use the absolute executable
path printed by the installer. Check `PATH` before installing another copy.

> **How the check works.** The installer carries the SHA-256 checksums for the
> current release. Those checksums come from the signed release and are served
> by irisbooks.io, separately from the download host, so a tampered download
> is refused even without `minisign`. To install another version with
> `IRIS_VERSION`, install `minisign` first: the installer then verifies that
> release's signed checksum file, and refuses without it. After installation,
> `iris update` verifies signatures with its built-in verifier and needs no
> external `minisign`.

### 2. Create your first book

Run the guided wizard in an empty folder:

```bash
iris init
```

It asks the questions below in turn, then creates the book folder.

| Question | Default and notes |
| --- | --- |
| Book name | — |
| Region | Required; there is no default |
| Currency | The region's currency |
| Fiscal-year start month | January |
| The fiscal year the book covers | A book is one year. Pick last year's if you're catching up on its filing |

You can also skip the questions and pass everything as flags:

```bash
iris init --name "Acme Design" --region JP --language en \
  --fiscal-start-month 4 .
```

Add `--sample` to seed ~40 demo entries you can explore and then delete. See
`iris init` (`iris docs cli-reference --section iris-init`) for every flag.

You can also make a book without the terminal. Open **IrisBooks** from your
apps and choose **Create a book**. The page asks the same questions on one
form. See Create a book (`iris docs iris-view --section create-a-book`).

### 3. Make the book your own

First open `config/chart-of-accounts.yaml` and adjust the accounts to match
your business or household.

Then record your **opening balances** (the cash, bank balances, receivables,
payables and loans you hold when the year starts) as your first journal
entry. Date it the first day of the book's fiscal year and tag it
`opening-balance`. The asset-movements report leaves out entries with this
tag, since a carried balance is not money coming in. The opening entry that
`iris yearend` writes into next year's book gets the same tag automatically.
If you're migrating from another system, the amounts should match that
system's trial balance at the cutover date. `notes/todos.md` lists this task
too.

If you already hold investments or anything else counted in units (fund
units, shares, coins) bought in earlier years, there are two more things to
do:

1. Give each holding its quantity and unit in that opening entry.
2. List what is left of its purchases as lots (original date, quantity and
   cost) under `opening_inventory` in `config/book.yaml`.

The book then keeps the holding's acquisition cost apart from its book value.
Later sales use up the oldest lots first by default, and `iris yearend`
carries the lots still held into the next year's book. The earlier purchases
themselves can't be entries in this book: they fall outside its fiscal year.
See
acquisition openings (`iris docs book-format-reference --section independent-annual-books-and-acquisition-openings`).

### 4. Connect your AI assistant

If your assistant can already run commands and read and write this folder, no
further setup is needed. It reads `AGENTS.md`, the working guide at the root
of the book, before it starts. If you use the Claude or ChatGPT desktop app,
the book's **Overview** in `iris view` can start a session in the book's
folder for you. See
Work on a book with your AI (`iris docs iris-view --section work-on-a-book-with-your-ai`).

Run this once in the book:

```bash
iris onboard
```

It adds any guide files the book is missing and writes a Claude Code skill
that tells your assistant how to work in the book. See
One-time setup: connect your AI (`iris docs cli-and-llm --section one-time-setup-connect-your-ai`).
Claude's apps without a terminal (Cowork, claude.ai, mobile) reach a book that
is online through the remote connector (`iris docs remote-connector`).

### 5. The everyday loop

```bash
# 1. Share a document, point to an accessible file, or report a personal cash balance
# 2. Your AI files available originals in raw/ and prepares entries (status: draft)
# 3. Check the structure and the math
iris validate
# 4. See where you stand
iris report tb
iris report pl --from 2026-04-01 --to 2026-06-30
```

Your AI can file the documents; you do not need to move files into `raw/`
yourself. Personal spending can start from a balance and a short interview,
with every estimate marked as an estimate. Business records need exact
amounts and supporting documents. `iris` itself needs no account or network;
your AI service may need a connection.

Each step is described in The everyday loop (`iris docs cli-and-llm --section the-everyday-loop`).
What saved documents, drafts and posted entries are each good for is in
The mental model (`iris docs cli-and-llm --section the-mental-model`).

### 6. See your books on screen

```bash
iris view
```

This opens the book in a window of its own: reports, journals and documents,
read from your files. Post the drafts your AI prepared, fix one, or start an
entry yourself. It needs no account. To open your books without a terminal,
open **IrisBooks** from your apps and choose the book's folder. If it isn't
there, add it with `iris view --add-launcher`. See
Your books on this computer (`iris docs iris-view`).

## Path B — Use the web app (cloud)

The web app shows your books in the browser and adds cloud sync, access from
several devices, collaboration, and the correction and deletion history kept
on the server. It needs an IrisBooks account.

### 1. Sign in

Cloud accounts are invitation-only. Request an invitation through the
[Discord community](https://discord.gg/wZDsv9gyb9). Open the link in the
invitation email and choose a password to create your account; from then on,
sign in to the [web app](https://irisbooks.io/app/) with that email address.
If someone invited you to a book, accept it through the link in that
invitation email.

### 2. Put your book online

A book starts on your computer (Path A), and you put it online from there.
While you have no books in the cloud, the web app shows how to set one up with
iris: a message you can copy to your AI assistant, a link to the setup guide
and a **Refresh book list** button. Run these inside the book folder:

```bash
iris api login                 # sign in
iris api whoami                # check which account you are signed in to
iris api books new             # create the cloud copy of this book
iris sync                      # send the files on your computer to the cloud
```

`iris api books new` creates the cloud book from the folder's own settings
(name, fiscal year, region, …) and writes its ID into `config/book.yaml`.
That's why `iris sync` works straight afterwards. Then choose **Refresh book
list** in the web app to open the book. Without a terminal, **Put this book
online** in `iris view` does the same (see
Put a book online (`iris docs iris-view --section put-a-book-online`)).

`iris api login` signs in through a browser, so the computer running the CLI
needs one. Where there is none, such as a server or an assistant's VM, run
`iris api login --device`, approve on your own phone, then run
`iris api login --device-complete`. Either way, check which account you are
signed in to with `iris api whoami` before putting a book online or syncing
it. See login modes and account profiles (`iris docs cli-reference --section iris-api-login`).

Now the same book is reachable from both the CLI and the web app. See
Core concepts → Sync (`iris docs concepts --section sync-the-three-ways-to-work`) for
what syncing does and doesn't change.

### 3. Use the book on another computer (optional)

A book that is already online, whether yours or one shared with you, comes to
another computer with `iris clone`:

```bash
iris api books list            # the books this account can open
iris clone <book-id>           # download one into a folder of its own
```

If the book was shared with you, sign in with the email address that received
the invitation.

### 4. Work in the app

Pick a book under **My Books** in the left sidebar and the sidebar lists that
book's screens: Overview, Journals, Activity, the reports, Files, Accounts,
Notes, Year-end and Book settings. Totals across several books are on the
**Dashboard** and **Net Worth**. The gear icon (top right) opens your own
settings. Full walk-through in Using the web app (`iris docs web-app --section layout`).

## Next steps

- Understand the moving parts → Core concepts (`iris docs concepts`)
- Do the file-first workflow → Bookkeeping with the CLI and your own LLM (`iris docs cli-and-llm`)
- Review and post on screen → Your books on this computer (`iris docs iris-view`)
- Learn the web app's screens → Using the web app (`iris docs web-app`)
- Close the year and prepare returns → Records, history and year-end (`iris docs records-and-year-end`)
- Your region's tax rules → [Packages](https://github.com/irisbooks/overlays/blob/main/README.md) (offline: `iris docs package-list`)
