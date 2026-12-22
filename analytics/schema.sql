-- Keep native exports readable by the pinned Wasm engine.
SET storage_compatibility_version = 'v0.10.2';
CREATE TABLE generation (schema_version INTEGER, generated_at TIMESTAMP, currency VARCHAR, scale INTEGER);
CREATE TABLE sources (book_id VARCHAR, name VARCHAR, fiscal_year INTEGER, revision VARCHAR, from_date DATE, until_date DATE);
CREATE TABLE journal_lines (book_id VARCHAR, source VARCHAR, date DATE, account VARCHAR, unit VARCHAR, debit BIGINT, credit BIGINT, quantity BIGINT, opening BOOLEAN, line_index INTEGER);
CREATE TABLE position_states (
    book_id VARCHAR, account VARCHAR, unit VARCHAR,
    date DATE, sequence INTEGER, currency VARCHAR, scale INTEGER, unit_scale INTEGER,
    quantity BIGINT, carrying_value BIGINT, acquisition_cost BIGINT,
    basis_currency VARCHAR, kind VARCHAR, source VARCHAR, stale_after DATE,
    inventory_method VARCHAR, contra BOOLEAN
);
CREATE TABLE prices (unit VARCHAR, currency VARCHAR, date DATE, price DECIMAL(38, 18), source VARCHAR);
CREATE TABLE coverage (book_id VARCHAR, account VARCHAR, unit VARCHAR, date DATE, reason VARCHAR, source VARCHAR);
CREATE TABLE record_fields (book_id VARCHAR, kind VARCHAR, path VARCHAR, line_index INTEGER, extra JSON, value_text JSON,
    PRIMARY KEY (book_id, kind, path, line_index));

-- Application-owned extraction, one row per original source grain. A JSON
-- pointer and book selection are bound data. Arrays/objects are displayed as
-- compound values and never expanded into additional accounting rows.
-- Field lexemes are strings captured before JSON numeric normalisation.
CREATE MACRO record_field_values(book_ids, record_kind, field_pointer) AS TABLE (
    WITH extracted AS (
        SELECT book_id, kind, path, line_index,
          json_extract_string(value_text, '/' || replace(replace(field_pointer, '~', '~0'), '/', '~1')) AS value
        FROM record_fields
        WHERE book_id IN (SELECT unnest(from_json(book_ids, '["VARCHAR"]')))
          AND kind = record_kind
    )
    SELECT book_id, kind, path, line_index, value::VARCHAR AS value_json,
      CASE WHEN value IS NULL THEN 'missing'
           WHEN json_type(value) = 'NULL' THEN 'null'
           WHEN json_type(value) IN ('ARRAY', 'OBJECT') THEN 'compound'
           WHEN regexp_matches(value, '^-?[0-9]+$') THEN
             CASE WHEN left(value, 1) = '-' THEN 'bigint' ELSE 'ubigint' END
           WHEN json_type(value) = 'DOUBLE' THEN 'fractional'
           ELSE lower(json_type(value)) END AS value_type,
      CASE WHEN regexp_matches(value, '^-?[0-9]+$') THEN try_cast(value AS DECIMAL(38, 0)) END AS integer_value
    FROM extracted
);

-- All money remains integer minor units. Avoid DOUBLE division and JS Number
-- in accounting; half-away-from-zero matches the Go valuation engine.
CREATE MACRO decimal_power(s) AS ('1' || repeat('0', s::BIGINT))::HUGEINT;
CREATE MACRO round_ratio(n, d) AS
    (sign(n) * (abs(n) // d + CASE WHEN (abs(n) % d) * 2 >= d THEN 1 ELSE 0 END))::BIGINT;
-- A price or rate is an exact decimal. It multiplies as the integer of its
-- digits without the zeros that pad it to 18 places, which would overflow.
CREATE MACRO decimal_text(d) AS rtrim(rtrim(d::DECIMAL(38, 18)::VARCHAR, '0'), '.');
CREATE MACRO decimal_digits(d) AS replace(decimal_text(d), '.', '')::HUGEINT;
CREATE MACRO decimal_places(d) AS
    CASE WHEN contains(decimal_text(d), '.') THEN length(decimal_text(d)) - strpos(decimal_text(d), '.') ELSE 0 END;
CREATE MACRO convert_money(amount, from_scale, rate, to_scale) AS
    round_ratio(amount::HUGEINT * decimal_digits(rate) * decimal_power(to_scale), decimal_power(from_scale + decimal_places(rate)));

-- A position is a stock: pick ONE state per date, never sum successive states.
CREATE MACRO portfolio_at(at_date, report_currency, report_scale) AS TABLE (
    WITH states AS (
        SELECT s.* FROM position_states s JOIN sources b USING (book_id)
        WHERE s.date <= at_date::DATE AND b.from_date <= at_date::DATE AND at_date::DATE < b.until_date
        QUALIFY row_number() OVER (PARTITION BY book_id, account, unit ORDER BY date DESC, sequence DESC) = 1
    ), observed AS (
        SELECT s.*,
          (SELECT p.price FROM prices p WHERE p.unit=s.unit AND p.currency=report_currency AND p.date<=at_date::DATE ORDER BY p.date DESC LIMIT 1) AS price,
          (SELECT date FROM prices p WHERE p.unit=s.unit AND p.currency=report_currency AND p.date<=at_date::DATE ORDER BY p.date DESC LIMIT 1) AS price_date,
          CASE WHEN s.currency=report_currency THEN 1::DECIMAL(38, 18) ELSE
            (SELECT p.price FROM prices p WHERE p.unit=s.currency AND p.currency=report_currency AND p.date<=at_date::DATE ORDER BY p.date DESC LIMIT 1) END AS fx_rate
        FROM states s
    )
    SELECT *,
      CASE WHEN unit<>'' AND price IS NOT NULL THEN convert_money(quantity, unit_scale, price, report_scale)
           WHEN fx_rate IS NOT NULL THEN convert_money(carrying_value, scale, fx_rate, report_scale) END AS valuation,
      CASE WHEN kind='liability' THEN NULL
           WHEN unit='' AND fx_rate IS NOT NULL THEN convert_money(carrying_value, scale, fx_rate, report_scale)
           WHEN basis_currency=report_currency THEN acquisition_cost END AS cost,
      (unit<>'' AND price IS NULL) AS missing_price,
      false AS stale
    FROM observed WHERE quantity<>0 OR carrying_value<>0
);
