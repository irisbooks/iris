---
name: iris
description: Work in IrisBooks book files. Use the installed iris CLI for validation, reports, package calculations and guarded workflows.
---

# IrisBooks

Find the intended book through its `config/book.yaml`.
Before bookkeeping work, read its root `AGENTS.md` and the bundled manual's
`working-in-a-book` chapter, which holds the rules for changing a book. Use the
book's current workflow summary and relevant questions/decisions. Preserve the
user's instructions and client scope.

Prefer the CLI where the book folder lives (with `iris api whoami` passing it
also covers sync and cloud reads); use the remote MCP connector only when the
CLI can't reach the book. Sync first if others may have changed the cloud copy.
The host and a VM may see the same book at different paths; mounted files do
not provide host commands or credentials. Check the running executable.

For syntax, use installed command help. For unfamiliar work, `iris docs` lists
bundled English topics; `iris docs <topic>` lists sections; `--section <id>`
reads one. Read only what the task needs.

If an older book has no `AGENTS.md`, `iris onboard` fills the missing guides
and keeps any instructions the owner already wrote. Requested setup starts at
https://irisbooks.io/start/; cloud authorization is at
https://irisbooks.io/start/cloud/. Follow only the needed branch. For documentation
the user wants to read, share
https://irisbooks.io/docs/.

When the user wants to see the books or review your drafts themselves, run
`iris view`. It opens a window on the computer running
iris and never prints its sign-in link. On the user's own computer, offer once
to add the IrisBooks launcher (`iris view --add-launcher`), so they can open the
books later without a terminal or you; ask first, because it adds an app to
their system. From a VM, ask the user to open IrisBooks on their own computer
instead, adding it there with `iris view --add-launcher` if they don't have it.

The IrisBooks cloud connector (the remote MCP server, under whatever name
it was added) reads the synced copy. With the user's permission it also saves
raw evidence and changes journals (create, edit, post, delete), but runs none
of the Book's package rules. Prefer the local CLI for bookkeeping changes so
those rules and validation run before sync. After syncing entries the
connector wrote, run `iris validate`: it runs the rules the connector didn't
and lists every open `- [ ]` todo the assistant left as a warning. Fix what it
reports, then tick or remove each todo.
