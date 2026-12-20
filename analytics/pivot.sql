-- An example for native SQL users. DuckDB PIVOT is intentionally outside sqlc.
PIVOT journal_lines ON unit USING sum(debit-credit) GROUP BY book_id, account;
