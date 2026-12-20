-- Net Worth's cost check (value.go costDiagnostics): holdings whose
-- acquisition cost is unknown, the reason the acquisition cost and the
-- unrealized gain read blank (ACQUISITION_COST_UNKNOWN). $1 date, $2
-- currency, $3 scale, $4 selected book IDs, as statement.sql binds them.
SELECT DISTINCT account
FROM portfolio_at($1::DATE, $2, $3)
WHERE book_id IN (SELECT unnest(from_json($4, '["VARCHAR"]')))
  AND unit <> '' AND quantity <> 0 AND acquisition_cost IS NULL AND kind <> 'liability'
ORDER BY account;
