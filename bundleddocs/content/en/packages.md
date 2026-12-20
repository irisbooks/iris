# Packages

The `iris` engine knows double-entry bookkeeping and nothing about any one
country's tax law. What differs by region or by business, such as tax,
depreciation or how a figure is calculated, comes as **packages** that a book
chooses. This page explains how packages work. What each package does is
documented by the package itself, in the [packages repository](https://github.com/irisbooks/overlays/blob/main/README.md) (offline: `iris docs package-list`).

## What a package is

A package is a set of rules and calculations with an exact version, written in
a form people can read: YAML, and an expression language called
[CEL](https://cel.dev) that can't read files or reach the network. Some
packages are **common** and work for any book, such as completing a journal's
missing amount. Others are for one region's books, such as its tax and
depreciation rules.

The published packages are open source (Apache-2.0) at
[github.com/irisbooks/overlays](https://github.com/irisbooks/overlays), so you
or your accountant can read the exact rule behind any check or figure. Each
function is a separate package, chosen on its own: you never switch on a whole
category.

The `iris overlay` command and the `overlays:` key in `config/book.yaml` use
the technical name "overlay" for packages.

## What a package can add

A package contains only the parts it needs:

| Part | What it does | Where you meet it |
| --- | --- | --- |
| Checks | Flag an entry that breaks one of its rules | `iris validate`, and **Checks on the saved entry** in `iris view` (`iris docs iris-view --section editing-entries`) |
| Completions | Fill in an amount, or a line, that a journal leaves blank | `iris journal complete` (`iris docs cli-reference --section iris-journal-complete`), and the entry form in `iris view` |
| Suggested values | Propose a value for a field, such as a classification, from what the entry already says | Hints from `iris validate`; `iris validate --apply` writes them |
| Calculations (recipes) | Work out figures, such as a depreciation schedule or the totals for a period, and record them with their source | `iris overlay recipe`; on the asset file or under `filings/` |
| Reports | Show a calculation over a period as a report | **Reports** in `iris view`, under From packages (`iris docs iris-view --section reports-from-packages`) |
| Settings and fields | Book-wide settings, such as a choice between methods, and extra fields on entries or assets | The **Settings** form on the Packages (`iris docs iris-view --section packages`) screen; `iris status --packages` |
| Tasks and guides | Explain a workflow step by step: what to record, which command to run, and what is left to your judgment | `iris status`, `iris overlay guide` |
| Tests | Example inputs with the results they must give | `iris overlay test`, and the review before you add or update a package |

A package's checks run next to the universal ones (balanced entries, known
accounts, dates and amounts), which always run. A package never decides your
tax status, an election or an eligibility for you: you confirm those and record
them as facts, and the package's documentation says what it doesn't cover.

## Versions and pins

Each release of a package has an exact version, such as
`journal-balance@2026.11.1`. Your book lists the versions it uses under
`overlays:` in `config/book.yaml`:

```yaml
overlays:
  - journal-balance@2026.11.1
  - inventory-disposal@2026.11.2
```

The book also keeps an exact copy of each of these versions under
`config/overlay-packages/`, and `iris` runs only those copies. So the book
works offline, and someone who opens it later runs exactly what you ran.

- **A pin never moves on its own.** You move to a newer version when you
  decide to, and the review shows what changes first.
- **A new release adds, never changes.** It may add cases, dates or
  documentation, but a result an earlier release produced stays the same. A
  release that corrects an earlier result declares it, and `iris validate`
  names the records calculated with the corrected release so you can redo
  them.
- **No packages, no extra rules.** With `overlays:` empty or left out, only
  the universal checks run. Setting a book's region never turns a package on
  by itself.

Every new book starts with the common packages. A package may need another
one: the Packages screen adds both together after your review, and
`iris overlay select` refuses a set that leaves one out.

## Add, turn off and update packages

The Packages (`iris docs iris-view --section packages`) screen of `iris view` does all of this
with a review first: what turns on or off, which recorded results came from
these packages and, when adding or updating, the result of the package's own
tests. Nothing is written until you confirm.

- **Add** a package from **Available to add**. Most come with `iris`; the
  others are marked **Downloads when added**.
- **Turn off** a package with its switch. Its copy stays in the book, so the
  figures recorded with it are still checked.
- **Update** a package when it shows **Update to** and a newer version. The
  book keeps the earlier copy, off, for the same reason.

The same with the `iris overlay` (`iris docs cli-reference --section iris-overlay`) command:

```bash
iris overlay install --pin <id>@<version>        # copy a version into the book, downloading it if needed; doesn't turn it on
iris overlay select --pin <id>@<version> ...     # the complete set to turn on; --off turns all off
iris overlay upgrade --dry-run                   # review newer versions of the selected packages
iris status --packages                           # what is in effect
```

`select` and `upgrade` take `--dry-run` to review first. Your AI can run the
same commands for you.

## Signed releases

The packages every new book starts with come with `iris`. Other packages and
versions are downloaded from their published release only when you add, read
or update one, and `iris` checks the release's signature before using it. The
list of released packages that `iris` shows (the package index) is signed too.
A copy in the book that no longer matches what was released is reported, and
never replaced with another version.

## Recorded figures are checked again

When a calculation's result is recorded, on an asset file or under `filings/`,
the record keeps the package version and the values that produced it.
`iris validate` calculates every record again with that version, from the copy
kept in the book, and reports one that no longer follows from your entries.
This still works after you turn the package off or move to a newer version.

## Your book's own definitions

A book can add its own checks, calculations, suggested values, fields and
tests in `config/overlays/`, in the same format as the published packages. On
each computer they run only after you trust them with `iris overlay trust`,
which shows the files first. A calculation from your own definitions is
recorded with `book:` and a hash of those files, so a reviewer can tell it apart.
See Your book's own package layer (`iris docs book-format-reference --section your-books-own-package-layer-configoverlays-optional`)
for the layout. Definitions that prove useful beyond one book can be proposed
to the packages repository.

## Example: completing a journal amount

`journal-balance` is a common package every new book starts with, and it comes
with `iris`. It has no settings. It adds one completion: when exactly one money
amount in a journal is blank (`null`), it fills in the amount that balances
the entry.

A draft recorded from a payout, before:

```markdown
---
schema_version: 1
date: 2026-03-01
payee: EXAMPLE.COM
status: draft
lines:
  - account: Assets:Bank
    debit: 97000
  - account: Expenses:Fees
    debit: 3000
  - account: Income:Sales
    credit: null
---
```

Preview the completion, then apply exactly what you reviewed:

```bash
iris journal complete journals/2026-03/2026-03-01-example-com.md
iris journal complete --apply --revision <revision-from-preview> journals/2026-03/2026-03-01-example-com.md
```

After, the blank line reads:

```yaml
  - account: Income:Sales
    credit: 100000
```

The draft stays a draft. In `iris view`, the entry form shows the same amount
in the blank field as you type, and **Fill in** enters it. The package refuses
when more than one amount is blank, or when the missing amount would be zero.
Balancing doesn't prove the entry is right: check the accounts and the
evidence yourself.

The package's tests are in its `tests/` folder, and its workflow guide in
`guides/`. `iris overlay test` runs the tests of every package the book uses,
and `iris overlay guide journal-balance.journal` reads the guide. The
package's [README](https://github.com/irisbooks/overlays/blob/main/journal-balance/README.md) describes it in full.

## Where package documentation lives

Each package documents itself in the [packages repository](https://github.com/irisbooks/overlays/blob/main/README.md) (offline: `iris docs package-list`): a README
that says what it does and what to check before using it, guides for its
workflows and what they leave to you, and its tests as worked examples. Each
region also has a guide to which of its packages to choose.

For the versions your book uses:

- the Packages (`iris docs iris-view --section packages`) screen of `iris view`: choose a
  package to see what it adds and its own notes
- `iris status` lists them with their tasks and guides, and any newer version
  in the package index on this computer; `iris overlay guide <id>` reads a guide
- `iris status --task <id>` shows what a task needs

For assistants: `iris docs package-list` lists, offline, the packages in the
package index the running `iris` embeds, each with its documentation address.
The repository holds the complete and latest list. In a book, read the pinned
versions' guides with `iris status --task <task>` and `iris overlay guide`
rather than a newer copy online.
