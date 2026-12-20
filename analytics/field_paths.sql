-- Discover observed RFC 6901 paths at the original record grain. Search text
-- is literal data (including %, quotes and backslashes), never a LIKE/SQL
-- pattern. Each pointer appears at most once in a source record's index.
SELECT pointer, count(*)::VARCHAR AS record_count
FROM (
    SELECT unnest(json_keys(value_text)) AS pointer
    FROM record_fields
    WHERE book_id IN (SELECT unnest(from_json($1, '["VARCHAR"]')))
      AND kind = $2::VARCHAR
)
WHERE strpos(pointer, $3::VARCHAR) > 0
GROUP BY pointer
ORDER BY pointer
LIMIT $4::INTEGER OFFSET $5::INTEGER;
