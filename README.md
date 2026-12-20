# iris

**English** | [日本語](README.ja.md)

`iris` is the command-line tool of [IrisBooks](https://irisbooks.io): double-entry
bookkeeping where a book is a folder of plain Markdown and YAML files on your own
computer, and your own AI assistant does the work by running `iris`. iris checks
the entries, calculates the reports and keeps the book consistent. It works fully
offline.

## Two editions

iris comes in two editions. Both are called `iris`, and `iris --version` says which
one runs (`iris 1.2.0 (oss)` or `iris 1.2.0 (online)`).

- **The oss edition** is the source in this repository, under the
  [Apache License 2.0](LICENSE). It has the engine and every command that needs no
  IrisBooks account: `init`, `status`, `validate`, `journal`, `reconcile`, `asset`,
  `report`, `export`, `networth`, `price`, `analytics`, `yearend`, `docs`,
  `overlay`, `onboard`, `update` and more. It never contacts the IrisBooks service.
  Only these commands use the network, and only when you run them:
  - `iris update` installs the latest release from this repository (`--check`
    only looks)
  - `iris overlay upgrade` checks
    [irisbooks/overlays](https://github.com/irisbooks/overlays) for newer
    versions of the book's packages
  - `iris overlay fetch` and `iris overlay install` download a package version
    from irisbooks/overlays when it isn't built into iris
- **The online edition** is the official IrisBooks release, which the installers
  below set up. It is the oss edition plus the features that work with an
  IrisBooks account: sign-in and the cloud API (`iris api`), `sync`, `diff`,
  `clone`, `seal`, `reopen`, `price sync` and `iris view`, the book's screens in
  your browser. Its added code is not published. Nor does it use the network on
  its own unless you set it to: that happens only once you turn on **Check
  automatically** (updates, at most once a day) or **Check the cloud
  automatically** in `iris view`.

In the oss edition, an online command says so in one line and exits with status 2.
A book folder works in either edition. To switch, install the other edition over
the one you have.

## Install

The online edition, on macOS or Linux:

```sh
curl -fsSL https://irisbooks.io/install.sh | sh
```

On Windows (PowerShell):

```powershell
irm https://irisbooks.io/install.ps1 | iex
```

The oss edition: download `iris-oss_<os>_<arch>` from the
[latest release](https://github.com/irisbooks/iris/releases/latest), verify it
(below) and put it on your `PATH` as `iris`. Or build it from source:

```sh
go install github.com/irisbooks/iris/cmd/iris@latest
```

A build from source reports version `0.1.0-dev` and doesn't update itself; a
downloaded release keeps itself current with `iris update`.

Then open the [getting started guide](https://irisbooks.io/docs/en/getting-started/).

## Verify a download

Every release carries `checksums.txt` (SHA-256 of every asset) and
`checksums.txt.minisig`, signed with the IrisBooks release key:

```sh
minisign -Vm checksums.txt -P RWRln0tEJszZEcTL7VcSL5XR+zcAA2FyqnfOAeLDnwaE7LAa7E3tJCCJ
grep " iris-oss_darwin_arm64$" checksums.txt | shasum -a 256 -c -
```

The oss binaries can also be rebuilt from the source at the release tag and
compared, byte for byte, with the signed checksums. The `release-rebuild`
workflow does it on GitHub's runners for every release. To do it yourself:

```sh
git fetch origin tag v1.2.3
.github/rebuild.sh v1.2.3
```

It needs Go, curl and minisign, and for the darwin binaries rcodesign 0.29.0;
the top of the script says how to install it.

## Release assets

| Asset | What it is |
|---|---|
| `iris_<os>_<arch>` | The online edition |
| `iris-oss_<os>_<arch>` | The oss edition, built from this repository's source at the release tag |
| `….gz` | The same binary, gzip-compressed |
| `checksums.txt`, `checksums.txt.minisig` | The checksums and their signature |

`<os>_<arch>` is `darwin_arm64`, `darwin_amd64`, `linux_arm64`, `linux_amd64`,
`windows_arm64.exe` or `windows_amd64.exe`.

## Build and test

You need the Go version named in [go.mod](go.mod).

```sh
go build ./cmd/iris
go test ./...
go vet ./...
```

[TESTING.md](TESTING.md) says what the tests must keep true, including the
goldens that pin each command's exact output.

## Repository layout

| Path | What it holds |
|---|---|
| `cmd/iris/` | The command-line tool |
| `accounting/`, `book/`, `validate/`, `overlay/`, … | The engine: double-entry primitives, the book format, validation, the package loader |
| `overlays/` | The released region packages, vendored from [irisbooks/overlays](https://github.com/irisbooks/overlays) |
| `bundleddocs/` | The English manual that `iris docs` serves offline |
| `internal/` | Packages only the command-line tool uses |
| `docs/` | The user manual, mirrored at each release |

The engine contains no jurisdiction's rules. Tax and filing rules live in the
packages of [irisbooks/overlays](https://github.com/irisbooks/overlays), written in
YAML and CEL.

## Documentation

- The user manual: <https://irisbooks.io/docs/>, and [docs/](docs/) as it shipped
  with each release
- The manual in one file for AI assistants: <https://irisbooks.io/llms-full.txt>
- Offline, from the installed binary: `iris docs`

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Report security problems privately, as it
describes, not in a public issue.

## License

The source is licensed under the [Apache License 2.0](LICENSE); see also
[NOTICE](NOTICE). The IrisBooks name and logo are not covered by the license.
