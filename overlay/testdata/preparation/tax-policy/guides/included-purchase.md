# Confirmed tax-included purchase

This development fixture proves a two-provider field preparation chain. It is
not a released Japanese tax package or an automatic import connector.

The owner has already established taxable status, tax-included bookkeeping,
purchase eligibility and a standard-rate invoice. `PF_STD` represents that
explicit checked source code in this fixture; account names do not establish
the treatment. The platform adapter proposes `tax.category`; the regional
provider then calculates the tax inside JPY 1,100: JPY 100. Native double-entry
and active package validators check the final candidate. Gross postings remain
unchanged; `tax.amount` is metadata, not another tax posting.

Use `iris journal complete` for a source/revision-bound preview and explicit draft
apply. Ordinary validation only inspects the recorded candidate and never runs
the chain. Missing/incompatible/competing providers fail during selection;
unknown codes, wrong fields and conflicting recorded values fail explicitly.
Changing a workflow status does not change the calculation. Posting, evidence
judgment, sync and tax eligibility remain the host/user's separate decisions.
