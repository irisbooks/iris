-- $1 JSON book IDs, $2 record kind, $3 JSON pointer, $4 optional exact JSON
-- value filter, $5 bounded page size, $6 bounded offset.
SELECT book_id, kind, path, line_index, value_json, value_type,
       integer_value::VARCHAR AS integer_value
FROM record_field_values($1, $2, $3)
WHERE $4::VARCHAR IS NULL OR value_json = $4::VARCHAR
ORDER BY book_id, path, line_index
LIMIT $5::INTEGER OFFSET $6::INTEGER;
