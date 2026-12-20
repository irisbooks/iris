# Dual-book allocation acceptance fixture

Synthetic source files and explicitly reviewed 1/4 business-use assumption.
Both Books retain the same
source/basis and their paired entry references; all journal amounts are posted
fixture data, not posting instructions or authority.

Before settlement: personal bank 89,999, business bank 20,000, receivable and
liability each 2,500. After the 2,500 settlement and separate 5,000 owner transfer:
personal bank 97,499, business bank 12,500, both clearing balances zero.
Consolidated expense is 10,001 (personal 7,501 + business 2,500), income zero.
Combined cash is 109,999 from an opening 120,000 less the complete 10,001 payment.

The native tests parse/validate both Books, check the recorded split against
the source and basis rows, verify paired references, reconcile each observed
bank/clearing balance, and check income/expense totals separately from net profit.
Negative controls preserve double entry while dropping part of the paying bank
movement or misclassifying reimbursement as income.
