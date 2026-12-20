The package index the tests read in place of the embedded one
(`overlays.TestIndex`): published serial 3, copied unchanged with its
signature. Every version it lists is vendored beside it, so tests that start a
Book on the newest listed versions find their bodies offline. The embedded
`../catalog.json` follows production and may list versions that are only
released from their upstream tags, never vendored.

Replace both files together, with a published index whose every version is
vendored, only when tests need newer versions.
