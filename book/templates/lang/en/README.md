# IrisBooks book

This folder is one fiscal year's double-entry bookkeeping record: plain
Markdown and YAML that you own and can back up or open with any editor.

- `config/`: book settings and chart of accounts
- `journals/`: journal entries; `assets/`: fixed assets
- `raw/`: original receipts, statements and other evidence
- `notes/`: workflow preferences, decisions, questions and handoff notes
- `filings/`: recorded recipe results; `compiled/`: generated reports

[AGENTS.md](AGENTS.md) is the English entry point for AI assistants. It sends
them to the rules for working in a book, in the manual included in the CLI
(`iris docs`). It syncs with the book. `CLAUDE.md` and optional tool-specific
files point to it.

To start, check the chart and opening balances, add available evidence under
`raw/`, and ask your assistant to prepare entries. Review the drafts, run
`iris validate`, and use `iris report tb` for totals.
To read, post or fix entries on screen, open IrisBooks and choose this folder
(`iris view --add-launcher` adds IrisBooks if you don't have it), or run
`iris view` in this folder.
Save decisions and unresolved questions in `notes/` for the next session.

Local bookkeeping works offline without an account. Optional cloud sync adds
browser review, sharing, seals and server-side correction/deletion history.
Keep independent backups. These files are yours to adapt; existing instructions
are preserved when guides are installed or the book is cloned.

Before installing another copy, run `iris --version`. For optional cloud
access, use `iris api login` with a reachable browser callback, or `iris api login --device`
for phone approval when working remotely. Confirm with `iris api whoami`.
Use a separate private credential directory per account/environment, outside
this book; see `iris docs cli-reference --section separate-accounts-and-environments`.
