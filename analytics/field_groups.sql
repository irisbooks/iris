-- Group at the original source grain, without joining successive position
-- states or expanding arrays. Typed values and missing/null remain distinct.
-- Integer sums stay exact. Fractional sums use ordered compensated floating
-- point addition and are labelled approximate. Never silently omit an
-- out-of-range fractional input or expose Infinity/NaN as a usable sum.
WITH field_data AS (
    SELECT *, CASE WHEN value_type = 'fractional'
                   THEN try_cast(value_json AS DOUBLE) END AS fractional_value
    FROM record_field_values($1, $2, $3)
), classified AS (
    SELECT *, CASE WHEN value_type = 'fractional' THEN
        coalesce(isfinite(fractional_value) AND (fractional_value <> 0 OR
            NOT regexp_matches(split_part(lower(value_json), 'e', 1), '[1-9]')), false)
        END AS fractional_valid
    FROM field_data
), grouped AS (
    SELECT value_type, value_json, count(*) AS record_count,
           count(integer_value) AS integer_count,
           sum(integer_value) AS integer_sum,
           count(*) FILTER (WHERE value_type = 'fractional' AND NOT fractional_valid) AS fractional_invalid,
           fsum(fractional_value ORDER BY book_id, path, line_index)
             FILTER (WHERE fractional_valid) AS fractional_sum
    FROM classified
    GROUP BY value_type, value_json
)
SELECT value_type, value_json, record_count::VARCHAR AS record_count,
       integer_count::VARCHAR AS integer_count, integer_sum::VARCHAR AS integer_sum,
       CASE WHEN fractional_invalid = 0 AND isfinite(fractional_sum)
            THEN fractional_sum::VARCHAR END AS fractional_sum,
       CASE WHEN value_type IN ('bigint', 'ubigint') THEN
              CASE WHEN integer_count = record_count THEN 'exact' ELSE 'out_of_range' END
            WHEN value_type <> 'fractional' THEN NULL
            WHEN fractional_invalid > 0 OR NOT coalesce(isfinite(fractional_sum), false) THEN 'out_of_range'
            ELSE 'approximate' END AS sum_status
FROM grouped
ORDER BY value_type, value_json
LIMIT $4::INTEGER;
