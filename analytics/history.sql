-- $1/from, $2/to, $3/currency, $4/scale, $5/include cash, $6/selected book IDs.
-- Include the exact endpoint, even when it is not on a weekly boundary.
WITH dates AS (
    SELECT d::DATE AS date FROM generate_series($1::DATE, $2::DATE, INTERVAL 7 DAY) t(d)
    UNION SELECT $2::DATE
), points AS (
    SELECT d.date, p.* EXCLUDE(date),
      EXISTS (SELECT 1 FROM sources s WHERE s.from_date<=d.date AND d.date<s.until_date AND s.book_id IN (SELECT unnest(from_json($6, '["VARCHAR"]'))))
        OR NOT EXISTS (SELECT 1 FROM sources WHERE book_id IN (SELECT unnest(from_json($6, '["VARCHAR"]')))) AS known,
      CASE WHEN p.kind<>'liability' THEN p.valuation END AS asset_value,
      CASE WHEN p.kind='liability' THEN p.valuation END AS liability_value
    FROM dates d LEFT JOIN LATERAL (
      SELECT * FROM portfolio_at(d.date, $3, $4)
      WHERE book_id IN (SELECT unnest(from_json($6, '["VARCHAR"]')))
        AND ($5 OR unit<>'' OR kind='liability')
    ) p ON true
)
SELECT date::VARCHAR AS date,
    CASE WHEN bool_or(known) AND count(*) FILTER (WHERE kind<>'liability' AND valuation IS NULL)=0 THEN coalesce(sum(asset_value),0)::BIGINT END AS valuation,
    CASE WHEN bool_or(known) AND count(*) FILTER (WHERE kind<>'liability' AND cost IS NULL)=0 THEN coalesce(sum(cost),0)::BIGINT END AS acquisition_cost,
    CASE WHEN bool_or(known) AND count(*) FILTER (WHERE kind<>'liability' AND unit<>'' AND cost IS NULL)=0 THEN coalesce(sum(cost) FILTER (WHERE kind<>'liability' AND unit<>''),0)::BIGINT END AS holdings_acquisition_cost,
    CASE WHEN bool_or(known) AND count(*) FILTER (WHERE kind<>'liability' AND unit='' AND cost IS NULL)=0 THEN coalesce(sum(cost) FILTER (WHERE kind<>'liability' AND unit=''),0)::BIGINT END AS cash_book_value,
    CASE WHEN bool_or(known) THEN coalesce(sum(liability_value),0)::BIGINT END AS liabilities,
    CASE WHEN bool_or(known) AND count(*) FILTER (WHERE book_id IS NOT NULL AND valuation IS NULL)=0 THEN coalesce(sum(valuation),0)::BIGINT END AS net_worth,
    count(*) FILTER (WHERE book_id IS NOT NULL) AS positions,
    count(*) FILTER (WHERE book_id IS NOT NULL AND (missing_price OR valuation IS NULL OR stale)) AS incomplete,
    -- Holdings valued at book value for want of a recorded price.
    count(*) FILTER (WHERE book_id IS NOT NULL AND missing_price) AS unpriced
FROM points GROUP BY date ORDER BY date;
