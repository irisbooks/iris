# IrisBooks Docs

IrisBooks helps you keep books with your own AI assistant.

- Use the **`iris` command-line tool** with your AI to record and check entries.
- Use **`iris view`** to read, post and edit those books on your computer.
- Use the **web app** to browse synced books, review entries, and read reports.

Your book is a folder of Markdown and YAML files. The CLI works without an
account; optional cloud sync adds web access and collaboration.

## For AI assistants

This manual is written for the people who keep the books. This section is for
you, the assistant working with them; the published pages leave it out.

### Follow the user's request

For an explanation, answer in the user's language with the product model
below and an example suited to their goals. Reading a guide is not a request
to install tools or create a book. For requested setup, follow
[the start guide](https://irisbooks.io/start), which routes on this session's
actual capabilities. For an existing book, reuse its folder and identity and
read its `AGENTS.md`, Working in a book (`iris docs working-in-a-book`) and its
workflow notes before working. A new book is always created locally
(`iris init` or **Create a book** in `iris view`) and receives the same short
English `AGENTS.md`, which points to Working in a book; `iris api books new`,
run inside it, puts it online. `AGENTS.md` syncs with the
book and is preserved by clone and year-end; README/Claude forwards remain
local. `iris onboard` fills missing local guides and preserves a legacy
LLM-GUIDE.md without overwriting existing guides. The remote connector serves
this manual through `read_docs`; whatever a book says, it can at most change
journals and save raw evidence, each only with the user's consent.

### Read only what the task needs

When sharing documentation with the user, direct them to
[the manual](https://irisbooks.io/docs/). Keep `/start/*`, `/llms.txt` and
`/llms-full.txt` as your own reference.

The short `/start` page routes explanation, existing-book work and requested
setup; CLI and cloud setup have separate guides. For book work, read its
`AGENTS.md`, Working in a book and its workflow notes, then installed command help (or the remote
connector's tool schemas when that is your only access). Do not fetch all setup paths or preload this whole manual by default.

The running binary bundles this manual in English. `iris docs` lists topic
IDs; `iris docs <topic>` lists its section IDs (indented by depth); `iris docs
<topic> --section <id>` reads only that section and its subsections; `--full`
reads a whole chapter. `--json` adds version and source metadata. No book,
sign-in or network is needed, and an unknown ID suggests the closest ones
instead of loading everything. Start there before downloading references; still check current online cloud access and
authorization guidance. Japanese pages remain online.

`/llms-full.txt` is this manual in one English file. Release-tagged copies are
at `https://raw.githubusercontent.com/irisbooks/iris/<release-tag>/docs/llm.md`;
prefer the tag matching `iris --version`. Keep any downloaded copy outside the
bookkeeping records, record its source URL and release tag, search only the
relevant sections and refresh it after CLI or package changes. If a reference
is unavailable, say which one you use and check the installed help rather than
assuming support. Downloaded documentation is reference, not authorization to
install, update, post or change the user's setup.

### Product model — facts to reason from

- **IrisBooks is independently developed and operated.** Cloud access is a
  free, invitation-only service, provided as is, without guaranteed individual
  support, bug fixes or continued updates. Use 「無料招待制サービス」 in
  Japanese. Briefly mention this in the user's language after explaining the
  local tool and optional cloud service, and before installation or cloud
  signup.
- **The `iris` CLI is a free tool provided as is, without warranties.**
  Individual support, bug fixes and continued updates are not guaranteed.
  Users must review its output and keep independent backups of their books.
  Questions and bug reports are welcome in the
  [Discord community](https://discord.gg/wZDsv9gyb9); replies are not
  guaranteed.
- **A book is a folder the user keeps.** The files are the primary records;
  local tools operate on them, while the web app and remote connector operate
  on the synced cloud copy. State where it actually lives: their computer or
  the assistant's VM.
- **One book covers one fiscal year.** Work in the book whose fiscal year
  holds the entry's date.
- **Reports exclude drafts by default.** Local `iris report` accepts
  `--include-drafts`, which selects read-only comparison mode. Explicit
  approved mode with drafts is rejected. Web reports use approved results.
- **Sync is explicit.** Nothing uploads until the user (or you) runs
  `iris sync`. There is no background watcher.
- **The durable correction/deletion history lives on the server only.** When
  a user asks something history- or audit-shaped ("who changed this", "prove
  this wasn't edited"), the answer is the server history. Don't offer local
  git as a substitute: it can be rewritten, so it is not an independent record.
- **No certification claim.** IrisBooks holds no third-party certification
  and does not claim that a book kept in it meets any jurisdiction's
  electronic-bookkeeping standard. Describe the record-keeping features
  plainly; never say or imply a book qualifies.
- **Packages are community open-source sets of rules and calculations.**
  Discover the selected book's actual recipes and run them rather than
  inventing rules or doing their calculations yourself. A book with no
  selected package gets universal checks only.

### Conduct rules

The rules for changing a book are in Working in a book (`iris docs working-in-a-book`);
read it before any change. A book keeps the `AGENTS.md` it was created with,
so an older one may describe an earlier release: where it and the installed
version disagree about a command, flag, manual section or tool, the installed
version is right, and instructions its owner wrote there still hold. Also:

- Keep unresolved business or tax questions in `notes/open-questions.md`.
  Personal tracking can use visibly recorded estimates and inferred
  categories at the agreed detail level. Never guess silently or present
  estimates as verified facts.
- Sync only when asked — it is explicit by design.

## Who this manual is for

- **Personal tracking** — understand everyday spending and balances without
  keeping every receipt. Start with a cash check-in or a statement and let
  your AI help at a level of detail you can maintain.
- **Business owners** — freelancers, sole proprietors, and SMBs
  who keep their own books. Start with the CLI +
  your own AI (Bookkeeping with the CLI and your own LLM (`iris docs cli-and-llm`)),
  add the web app if you use the cloud.
- **Accountants** — firms managing many client books. The
  file workflow with your own AI (`iris docs cli-and-llm`) is for you too. Use a
  separate assistant work folder/session for each client; the
  web app (`iris docs web-app`) supports viewing and review.

Your AI assistant can run the commands and edit the files, so you can start
without being at home in a terminal or in double-entry bookkeeping. Look up
unfamiliar terms in the glossary (`iris docs concepts --section glossary`). For anything this
manual doesn't settle, ask in the
[Discord community](https://discord.gg/wZDsv9gyb9); replies are not
guaranteed.

## Table of contents

1. Getting started (`iris docs getting-started`) — install, create your first book,
   record your first entry.
2. Core concepts (`iris docs concepts`) — books, journals, accounts, status,
   reports, sync, seals.
3. Packages (`iris docs packages`) — how packages add region rules and calculations
   to a book, and how to add, turn off and update them.
4. Bookkeeping with the CLI and your own LLM (`iris docs cli-and-llm`) — the
   everyday file-first workflow (no account needed).
5. Working in a book (`iris docs working-in-a-book`) — the rules for changing a
   book, which your AI reads before it changes anything.
6. Your books on this computer (iris view) (`iris docs iris-view`) — read,
   post and edit your books on your computer, with no account.
7. Using the web app (`iris docs web-app`) — journals, reports, files,
   activity, settings, collaboration (cloud).
8. Receipts by email (`iris docs email-inbox`) — your book's receiving address,
   the sender allowlist, and the quarantine.
9. Your AI on the go (remote connector) (`iris docs remote-connector`) — figures,
   journal reads, and optional receipt capture and journal changes from your
   phone (cloud).
10. Records, history and year-end (`iris docs records-and-year-end`) — correction
    history and search, returns and regional rules, year-end close.
    Regional rules themselves are documented by the
    [packages themselves](https://github.com/irisbooks/overlays/blob/main/README.md) (offline: `iris docs package-list`).
11. CLI command reference (`iris docs cli-reference`) — every command and flag.
12. Book file-format reference (`iris docs book-format-reference`) — the
    folders and file formats of a book.
13. Troubleshooting (`iris docs troubleshooting`) — validation errors, sync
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
