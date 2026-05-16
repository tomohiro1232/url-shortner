CREATE TABLE code_ranges (
    id          SERIAL      PRIMARY KEY,
    range_start BIGINT      NOT NULL,
    range_end   BIGINT      NOT NULL,
    assigned_to TEXT        NOT NULL,
    assigned_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (range_end >= range_start)
);

