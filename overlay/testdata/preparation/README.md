# Typed preparation development fixture

These are unreleased packages for the bindings v5 scalar-field contract.
They establish no tax eligibility and do not infer tax status or source evidence.

`platform-import@1-dev` maps the explicit owner-confirmed `PF_STD` invoice code
to the category exported by `tax-policy@1-dev`. The regional provider then uses
its existing included-tax arithmetic: JPY 100 within the recorded JPY 1,100.
Gross debit/credit, quantity, unit, lot, original evidence and workflow state
remain source facts. This fixture does not create a tax posting or filing.

The packages intentionally have different private helpers named `tax_of`.
Composition must use each package's own environment. The calculation consumes
only checked classification data from the earlier declared stage.

`points_test.go`, `point_program_test.go` and `prepare_replay_test.go` cover plan
compatibility/conflicts, source preservation, independent environments, bounded
helper execution and exact saved-input replay. `execution_budget_test.go` adds
whole-session, private comprehension, native ledger/table, input expansion and
output exhaustion regressions. `cmd_validate_budget_test.go` verifies that
incomplete checks leave earlier `--fix` proposals unwritten while native guards
continue. CLI fixtures sign packages with
a test key, copy them into the Book, use an empty distribution cache, compare
CLI/single/parent MCP previews, and check stale/draft guards and retained local
override replay after disabling it. No public release is implied.
