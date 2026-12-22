# Contributing

**English** | [日本語](CONTRIBUTING.ja.md)

Bug reports, fixes and improvements to the engine and the command-line tool are
welcome. For tax and filing rules, contribute to
[irisbooks/overlays](https://github.com/irisbooks/overlays) instead: the engine
holds no jurisdiction's rules.

## How a change gets in

Open a pull request against `main`. A maintainer reviews it and, once the checks
pass, merges it here with you as its author. For anything larger than a small
fix, open an issue first, so we can agree on the approach before you write the
code.

The maintainers also work on this code in the IrisBooks source repository, which
holds the online edition too. Their changes arrive here as "Sync from the
IrisBooks source repository" commits, and what is merged here goes back into that
repository.

Two folders are generated from the IrisBooks user manual, so they aren't edited
here: `docs/` and `bundleddocs/content/`. Report a problem in them as an issue.

## Before opening a pull request

1. **Run the checks.** With the Go version named in [go.mod](go.mod):

   ```sh
   gofmt -l .
   go vet ./...
   go test ./...
   ```

   [go.mod](go.mod) also requires the modules only the online edition imports,
   each marked with a comment. Keep them if you run `go mod tidy`.

2. **Add a test** that fails without your change. If the change alters what a
   command outputs, a golden fails: regenerate it and say why in the pull
   request. [TESTING.md](TESTING.md) describes the goldens and the invariants
   tests cite.
3. **Add a DCO sign-off.** Each commit needs a
   [Developer Certificate of Origin](https://developercertificate.org/) sign-off
   matching its author (`git commit -s`). It certifies your right to contribute the
   change under the Apache License 2.0.

## Rules the code keeps

- **iris works fully offline.** The binary embeds what it needs and downloads
  nothing on first use. The network is only for features whose purpose it is,
  run on the person's request. Every function that uses it directly is listed,
  with the reason, in [internal/netpolicy/declared.txt](internal/netpolicy/declared.txt),
  every command that can get to one is listed in
  [internal/netpolicy/commands.txt](internal/netpolicy/commands.txt), and
  `go test ./internal/netpolicy` fails on one that isn't. Before adding a line
  to either, make the feature work without the network.
- **No jurisdiction logic in Go.** Region rules, recipes and calculations are
  package data in [irisbooks/overlays](https://github.com/irisbooks/overlays).
- **The book is the user's files.** iris reads and writes plain Markdown and YAML;
  it doesn't move a book's data into a store of its own.
- **JSON goes through `jsonx`.** iris uses `encoding/json/v2`, and every encode
  goes through the `jsonx` package so the bytes stay stable.
- **Amounts cross boundaries as decimal strings**, never as floating-point numbers
  or integer minor units.
- **A command reads and writes only its `env`**: `e.In`, `e.Out` and `e.Err`,
  never `os.Stdin`, `os.Stdout` or `os.Stderr`, so commands can run side by side
  and tests can read what one printed. `go test ./cmd/iris` fails on a command
  that doesn't.
- **Comments describe the code as it is now**: why it is the way it is, and any
  trap. Leave the history to the commit messages.

## The online edition

The official release adds features that need an IrisBooks account. Their code is
not here. Where shared code calls into them, it calls a function value in
[cmd/iris/edition.go](cmd/iris/edition.go) whose default here does the local
thing. You don't need to keep the online edition building: a maintainer adapts
it after a merge. It is built from this code plus its own parts, so a change
merged here ships in both editions. Like all the code here, it stays under the
Apache License 2.0.

## Security

Report a security problem privately: on this repository's **Security** tab,
choose **Report a vulnerability**. Please don't open a public issue for it.
