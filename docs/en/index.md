# IrisBooks Docs

IrisBooks helps you keep books with your own AI assistant.

- Use the **`iris` command-line tool** with your AI to record and check entries.
- Use **`iris view`** to read, post and edit those books on your computer.
- Use the **web app** to browse synced books, review entries, and read reports.

Your book is a folder of Markdown and YAML files. The CLI works without an
account; optional cloud sync adds web access and collaboration.

> **New here?** Read [Getting started](getting-started.md) first, then
> [Core concepts](concepts.md). Those two are enough to start; open the other pages when you need them.

## Who this manual is for

- **Personal tracking** — understand everyday spending and balances without
  keeping every receipt. Start with a cash check-in or a statement and let
  your AI help at a level of detail you can maintain.
- **Business owners** — freelancers, sole proprietors, and SMBs
  who keep their own books. Start with the CLI +
  your own AI ([Bookkeeping with the CLI and your own LLM](cli-and-llm.md)),
  add the web app if you use the cloud.
- **Accountants** — firms managing many client books. The
  [file workflow with your own AI](cli-and-llm.md) is for you too. Use a
  separate assistant work folder/session for each client; the
  [web app](web-app.md) supports viewing and review.

Your AI assistant can run the commands and edit the files, so you can start
without being at home in a terminal or in double-entry bookkeeping. Look up
unfamiliar terms in the [glossary](concepts.md#glossary). For anything this
manual doesn't settle, ask in the
[Discord community](https://discord.gg/wZDsv9gyb9); replies are not
guaranteed.

## Table of contents

1. [Getting started](getting-started.md) — install, create your first book,
   record your first entry.
2. [Core concepts](concepts.md) — books, journals, accounts, status,
   reports, sync, seals.
3. [Packages](packages.md) — how packages add region rules and calculations
   to a book, and how to add, turn off and update them.
4. [Bookkeeping with the CLI and your own LLM](cli-and-llm.md) — the
   everyday file-first workflow (no account needed).
5. [Working in a book](working-in-a-book.md) — the rules for changing a
   book, which your AI reads before it changes anything.
6. [Your books on this computer (iris view)](iris-view.md) — read,
   post and edit your books on your computer, with no account.
7. [Using the web app](web-app.md) — journals, reports, files,
   activity, settings, collaboration (cloud).
8. [Receipts by email](email-inbox.md) — your book's receiving address,
   the sender allowlist, and the quarantine.
9. [Your AI on the go (remote connector)](remote-connector.md) — figures,
   journal reads, and optional receipt capture and journal changes from your
   phone (cloud).
10. [Records, history and year-end](records-and-year-end.md) — correction
    history and search, returns and regional rules, year-end close.
    Regional rules themselves are documented by the
    [packages themselves](https://github.com/irisbooks/overlays/blob/main/README.md).
11. [CLI command reference](cli-reference.md) — every command and flag.
12. [Book file-format reference](book-format-reference.md) — the
    folders and file formats of a book.
13. [Troubleshooting](troubleshooting.md) — validation errors, sync
    rejections, conflicts.

## A 60-second picture

```text
your-book/
├── config/        # book settings + your chart of accounts
├── raw/           # original documents, filed by you or your AI
├── journals/      # double-entry entries, one Markdown file each
├── notes/         # working notes shared with your AI and accountant
└── compiled/      # AI-generated reports (regeneratable)
```

Share a statement or tell your AI what happened. It files available originals
under `raw/`, reasons about entries and explains its proposal. `iris validate`
checks the work; after posting under your chosen policy, `iris report tb` shows
the results. Notes preserve context for another session or assistant. Optional
`iris sync` mirrors book records to the cloud for the web app, collaboration
and server-side change history.
