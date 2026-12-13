# Working in a book

A book is a folder of Markdown and YAML files. These rules keep it
trustworthy, whoever changes it: you, your accountant or an AI assistant
working for you. A book's `AGENTS.md` asks every assistant to read this page
before it changes anything.

## Where changes are made

- Change the files in the book folder, run `iris validate`, then run
  `iris sync` if the book is in the cloud. When others work in the same book,
  sync before you start as well.
- Away from the folder, the IrisBooks connector can change journals in the
  cloud copy. It runs only the basic checks a sync gives a file; the book's
  package rules run on a computer that holds the book. Write what such an
  entry still needs, that check included, as a `- [ ]` todo in it. Everything
  else changes in the folder.
- A book whose `config/book.yaml` has a locked `archive:` block takes no
  changes.
- A closed fiscal year refuses changes until its owner reopens it. Reopening a
  year, deleting evidence, changing who has access and changing the packages
  the book selects are the owner's decisions.

## Keep the record trustworthy

- Keep files under `raw/` exactly as they arrived, and cite them from the
  entries they support (`attachments:`).
- Use the accounts in `config/chart-of-accounts.yaml`. Don't invent accounts,
  amounts or tax classifications. Write down what is uncertain and why, and
  mark estimates as estimates.
- Never copy a government-issued personal identification number into any
  file. If a source shows one, redact the original before the book syncs.
- Don't edit `.iris/` (runtime state), `compiled/` (regenerated output) or
  generated records such as opening balances and recipe results. Correct the
  inputs and run the step again.
- Don't mass-edit posted entries. Record a correcting entry instead, so it
  stays clear what was corrected.
- Keep journal filenames stable, and never add an entry only to make a
  balance check pass.
- Take figures from IrisBooks reports and recipes instead of calculating them
  by hand.

## Files and names

| Folder | Holds |
| --- | --- |
| `config/` | Settings, accounts and categorization hints |
| `journals/YYYY-MM/` | Entries |
| `assets/` | Fixed assets |
| `filings/` | Recipe results |
| `raw/` | Original evidence |
| `notes/` | Workflow, decisions, open questions and todos |
| `compiled/` | Reports generated for someone |

Name a new entry `journals/YYYY-MM/YYYY-MM-DD-<slug>-NN.md`, with the date
matching its `date:`. The slug is lowercase ASCII letters, digits and hyphens
from the payee, romanized for a payee in another script (`smbc-card`), and
`NN` counts from `01` for entries with the same date and slug. Write amounts as the currency writes them:
`12.34` is 12.34 in a two-decimal book, not 1234 minor units. Write what an
entry still waits on as `- [ ]` todos in its body, and tick (`- [x]`) or
remove each when it is done. The
[book file-format reference](book-format-reference.md) lists every field
with a full example.

When you work through a statement, keep its rows and what became of each in
a note that mirrors its path: `raw/bank/2026-01.csv` uses
`notes/raw/bank/2026-01.csv.md`, with the source's hash as `source_sha`.
Check that the hash still matches before reusing the note, so the same rows
are never imported twice.

## Finish a piece of work

- Run `iris validate` after any change. It reports errors and every open
  todo. It checks the record's rules; it does not show that evidence is
  complete or that a filing is ready.
- Check sync separately: a clean validation doesn't mean the cloud copy is
  current.
- Reports leave out drafts unless you ask for them, so say which the figures
  use.
- Record decisions, evidence gaps and where the work stands in `notes/`.

