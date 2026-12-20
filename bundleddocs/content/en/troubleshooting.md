# Troubleshooting

Common situations and how to clear them. When in doubt, run `iris validate` —
it's the fastest way to learn what's wrong.

## `iris validate` reports errors

`iris validate` checks every file and prints what's wrong. The usual causes:

- **Unbalanced entry** — debits don't equal credits. Fix the amounts so they
  sum to the same total.
- **Unknown account** — a journal references an account not in
  `config/chart-of-accounts.yaml`. Add the account to the chart, or use the
  path of an existing account. A path that exists only inside a journal is not an
  account, unless the book sets `strict_accounts: false`; then it must start
  with a recognized top-level name such as `Expenses:`.
- **Date mismatch** — the `date:` field doesn't match the `YYYY-MM-DD` prefix
  of the filename. Make them agree.
- **Bad status** — `status` must be `draft` or `posted`.
- **YAML won't parse** — usually indentation or a stray colon in the
  frontmatter. The error names the file.
- **Package rules** — a check from a package your book selected, such as a
  field with a value the package doesn't accept. The message names the rule;
  the package's docs under [Packages](https://github.com/irisbooks/overlays/blob/main/README.md) (offline: `iris docs package-list`) explain its fields.

Fix and re-run. Your AI assistant can do this loop for you.

## "I posted an entry but it's not in my reports"

Reports include **only `posted`** entries. If a transaction is missing from
the trial balance, the P&L, or the balance sheet, its status is almost certainly
still `draft`. Post it: set its `status:` to `posted`, run `iris validate`,
and run `iris sync` if the book is linked to the cloud.

## "iris: command not found"

The shell cannot find `iris` on its `PATH`. Check in this order:

1. Which machine or VM is running the command? It may not be the one where
   `iris` was installed.
2. If you have just installed it, open a new terminal.
3. If it is still not found, run `iris --version` using the absolute executable
   path the installer printed.

Install only if `iris` is actually missing; see getting started (`iris docs getting-started`).
A book folder does not contain the `iris` executable. An assistant working in
a sandbox needs `iris` installed in that sandbox too. For a book that is
online, Claude's apps can use the remote connector (`iris docs remote-connector`)
instead.

## Sync rejections (needs-attention)

`iris validate` checks the *files* on your computer. When a sync sends them,
the server runs further checks and refuses a file when:

- a journal uses an account the server's chart of accounts doesn't have (with
  `strict_accounts: false`, one that also doesn't start with a recognized
  top-level name);
- a journal references a `raw/` file that hasn't been uploaded yet;
- a `raw/` file was deleted or moved while journals still cite its old path;
- the server can't read the file as a record, or the change isn't allowed.

When files have been refused, `iris validate` ends with a note naming each
refused file and the reason, field by field; the summary `iris sync` prints
names them too. The files are not damaged; *sending* them was refused.

Read the reason, then fix the cause. It is usually one of these:

- add the missing account to `config/chart-of-accounts.yaml`;
- make sure the referenced `raw/...` document is in the folder and synced;
- for a moved document, change the `attachments` of the journals the message
  names to its new path (see Source documents and cross-references (`iris docs concepts --section source-documents-and-cross-references`)).

Even when a move is refused, the moved file has already reached the cloud.
Once you change the journals and sync, the copy left at the old path goes too.

**Every sync sends the refused files again**, so once the cause is fixed — in
the file itself, in the chart of accounts, by adding a missing `raw/`
document, or on another computer or in the web app — the next `iris sync`
sends them, with nothing to clear first. A file that is still refused is listed
again with the current reason.

## Capacity limits (`CAPACITY_EXCEEDED`)

This is a capacity limit, not a transient failure. Repeating the same request
will not resolve it. Read the named operation and limit. For a report or
search, narrow the date range or filters when possible. Chart replacement
must fit within 1,500 accounts in one atomic update; keep accounts referenced
by journals. If the operation cannot be reduced safely, seek support from the [Discord community](https://discord.gg/wZDsv9gyb9).

## Sync conflicts

If you and someone else (or you on another device) changed the same file, the
two changes can collide when you sync: a conflict. The **server's version
keeps the original file name**, and your version is saved beside it as
`<file>.conflicted`. `iris sync` refuses to proceed while any `.conflicted`
file exists, so neither version is lost. `iris diff` lists them.

Resolve each one. The usual way is to **merge by hand**: open the original
file and copy in whatever you need from the `.conflicted` file. Then delete
the `.conflicted` file and run `iris sync` again. To take one side wholesale
instead, copy the `.conflicted` file over the original before deleting it (to
keep yours), or just delete it (to keep the server's).
iris view (`iris docs iris-view --section when-a-file-changed-in-both-places`) does either with
a click.

## `iris sync` exits with code 3

Exit code `3` means the book is **disconnected from the cloud**, and running
the same command again will not sync it. There are three causes; the summary
(and the `disconnectReason` field of `iris sync --json`) says which:

- **deleted** — the owner deleted the book on the server (web app →
  the book's Settings → Danger zone). **Your local files are intact.** Nothing
  was removed from your folder, and `iris status` shows
  `Remote: deleted on the server`.
  - To keep working locally, set `book_id` in `config/book.yaml` back to your
    local id. `iris status` prints it.
  - To put it online again, run `iris api books new` in the folder. It creates
    a new cloud book and switches the folder to it; then run `iris sync` to
    push the files.
- **forbidden** — your access was revoked, or you left the book. Your
  credential is valid, but you no longer have access to this book. To use it
  again, ask the book's owner to re-invite you, then accept through the link
  in the invitation email. If the access was removed on purpose, there is nothing to fix.
- **auth_expired** — your session has expired. Sign in again
  (`iris api login`) and run `iris sync` again.

## Putting a book online stopped partway

If `iris api books new` created the cloud book but could not write its ID
into `config/book.yaml`, it says so. Run `iris api books new` again in the
same folder: it returns the same cloud book rather than creating a second one.
`iris yearend` reports the same failure for next year's book; run it again
with the same `--to`.

If next year's book already has a cloud copy that your folder is not linked
to, for example one `iris yearend` created on another computer, don't create
another. Download it with `iris clone <book-id>`, then run
`iris yearend --to <that folder>` in this year's book: it refreshes that book
instead of creating a new one. An Owner can delete an unwanted extra copy in
the web app (the book's Settings → Danger zone).

## A cloud command reports a network error

When a request to the server fails, the message names the request, what went
wrong, and whether trying again can help:

```text
iris api login: device authorization request failed: POST https://irisbooks.io/api/cli-auth/device/start: no HTTP response within 45s (timeout; retryable): context deadline exceeded (Client.Timeout exceeded while awaiting headers)
```

The parentheses hold the kind of failure and whether a retry may succeed:

- **timeout**, **connect** — no answer arrived. This is usually a passing
  network problem: run the same command again. If it keeps failing, check your
  connection.
- **dns** — the server's name did not resolve. `not retryable` means the name
  does not exist: check the address in the message and your DNS settings.
- **tls** — the secure connection could not be verified. This usually happens
  on a network that inspects traffic; ask its administrator to allow the
  address in the message.
- **proxy** — your proxy failed or refused the address. `not retryable` means
  the proxy blocks it: add the address to the proxy's allowlist.
- **HTTP** followed by a status — the server answered. `retryable` statuses
  (408, 429, 500, 502, 503, 504) are temporary, so try again shortly. Any other
  status will come back every time until you change the request, so read the
  text that follows the status.

When no answer arrived, the message also says how far the request got and
when it failed, for example `while connecting, after 30.0s`. Stuck while
resolving the host name or connecting points to your network or a proxy;
waiting for the response points to the service, so try again shortly.

If `iris api login --device-complete` gets no answer, the pending login is
kept, so run the same command again. `iris sync --json` reports the same facts
in its `errorDetail` field.

## "I need to change a sealed year"

A sealed fiscal year is **locked**: posting from `iris view` refuses journals
dated in it ("FY \<n\> is sealed (closed period) — run `iris reopen` to amend
it, then re-seal"). The server also rejects changes to those journals and to `config/`,
`assets/`, `filings/`, `compiled/` until reopening. `raw/` and `notes/` remain
writable. Local files remain editable, but locked changes cannot sync.
To amend the accounting records, reopen the year first:

```bash
iris reopen           # unlocks the seal; the files are already in the working tree
# …make the correction…
iris sync
iris seal             # close the year again
```

The server records the corrections as **post-seal edits** — visible in the
Activity log and badged in the web app. This is not a fault: a sealed year can
still be corrected, and every such correction stays on the record. When you
seal again, the new seal replaces the old one, and the old one stays in the
history.

**Changing an entry's date moves it to another year.** So if an entry sits in
a sealed year, re-dating it into an open year is refused too. Moving an amount
out of a sealed year changes that year's totals just as much as editing the
entry in place would. The rejection names the *sealed* year, not the year you
are moving to. Reopen the sealed year first, then re-date.

## "The web app shows different numbers than my CLI"

Almost always a sync gap or a status difference:

- Run `iris diff` to see local changes you haven't pushed, then `iris sync`.
- Remember the web app, like the CLI, reports only `posted` entries — a draft
  you see locally won't appear until it's posted and synced.
- Reports in the web app show when the server last computed their figures.
  Right after a sync, give the figures a moment to catch up.

## `iris view` doesn't open, or says it has closed

- **"This view has closed. Open IrisBooks again."** The page stops when no
  window has used it for a few minutes, for example after its windows closed or
  while the computer slept. Run `iris view` again or open IrisBooks from the
  launcher.
- **It opened in a browser tab, not a window of its own.** `iris` found neither
  Chrome nor Edge. A Chromium installed as a snap on Linux also gets a tab.
  Everything works the same, but extensions in that browser stay on.
- **The launcher does nothing.** It runs the `iris` that added it. If you moved
  `iris`, run `iris view --add-launcher` again. On a Mac the reason appears in
  an alert.
- **Your AI ran `iris view`, but no window appeared.** If your assistant works
  in a VM or container, the window opened there, not on your screen. Open
  IrisBooks from your launcher, or run `iris view` yourself.
- **The Dashboard asks for a reporting currency.** The folder's books use
  different currencies. Set one as described in
  Prices and currencies (`iris docs iris-view --section prices-and-currencies`).
- **A notice names a book it couldn't read.** Run `iris validate` in that book
  to see why. If it names two folders as copies of the same book, only the
  first is shown; keep one copy in the folder.
- **Posting or saving says a sync is running.** A sync, or a save from another
  window, is using the book at that moment. Try again.

## Still stuck?

- Re-read Core concepts (`iris docs concepts`) — most confusion is about `status`
  (drafts vs posted) or what sync does.
- Check the in-book `notes/open-questions.md` — your AI files ambiguous items
  there.
- For your region's tax rules, see its guide under [Packages](https://github.com/irisbooks/overlays/blob/main/README.md) (offline: `iris docs package-list`);
  your AI verifies volatile values (rates, tables, form layouts) against the
  tax authority's current pages.
- Still stuck after that? Ask in the
  [Discord community](https://discord.gg/wZDsv9gyb9). Include the command you
  ran and the message you got, not the contents of your books. Replies are not
  guaranteed.
