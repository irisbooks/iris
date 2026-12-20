-- Net Worth's sign check (value.go signDiagnostics): positions standing on
-- the unusual side, an asset with a credit carrying value or a liability with
-- a debit one, contra accounts aside. Same bindings and position filter as
-- statement.sql. opened says whether every book the account is flagged in
-- has a line for it in its opening-balances entry (NO_OPENING_ENTRY). Run
-- only against artifacts that have position_states.contra (schema 6);
-- earlier artifacts lack the column.
SELECT kind, account,
    bool_and(EXISTS (SELECT 1 FROM journal_lines l WHERE l.book_id = p.book_id AND l.account = p.account AND l.opening)) AS opened
FROM portfolio_at($1::DATE, $2, $3) p
WHERE book_id IN (SELECT unnest(from_json($4, '["VARCHAR"]')))
  AND ($5 OR unit<>'' OR kind='liability')
  AND NOT coalesce(contra, false)
  AND ((kind = 'asset' AND carrying_value < 0) OR (kind = 'liability' AND carrying_value > 0))
GROUP BY kind, account
ORDER BY kind, account;
