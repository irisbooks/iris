#!/usr/bin/env bash
# Install the pinned DuckDB CLI (x86_64, Linux or Windows) onto the job's
# PATH: `iris analytics export` runs it, and tests check what it wrote. The
# hashes are the digests GitHub lists for the release's files. Change them
# together with the version.
set -euo pipefail
VERSION=2.0.1
case "${RUNNER_OS:?}" in
Linux)
  platform=linux
  SHA256=b676268be4d39e4e41a904442c9796c9914e645cc085c7505f048f2c992b5eca
  ;;
Windows)
  platform=windows
  SHA256=8e40d1e9c53dfd70dd671c1f886506211bd054272e7eed35e8aa979ad7bcc9b7
  ;;
*)
  echo "no pinned DuckDB for $RUNNER_OS" >&2
  exit 1
  ;;
esac
dir="${RUNNER_TEMP:?}/duckdb"
mkdir -p "$dir"
# From inside the folder: tar takes the colon of a Windows path for a host.
cd "$dir"
curl -fsSL --retry 3 -o duckdb.tar.gz "https://github.com/duckdb/duckdb/releases/download/v$VERSION/duckdb-cli-$platform-amd64.tar.gz"
echo "$SHA256  duckdb.tar.gz" | sha256sum -c -
tar xzf duckdb.tar.gz
echo "$RUNNER_TEMP/duckdb" >>"$GITHUB_PATH"
