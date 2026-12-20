WITH positions AS (
    SELECT * FROM portfolio_at($1::DATE, $2, $3)
    WHERE book_id IN (SELECT unnest(from_json($4, '["VARCHAR"]')))
      AND ($5 OR unit<>'' OR kind='liability')
)
SELECT *, sum(valuation) OVER ()::BIGINT AS total,
    CASE WHEN fx_micro IS NOT NULL THEN convert_money(carrying_value, scale, fx_micro, $3) END AS book_value
FROM positions ORDER BY book_id, account, unit;
