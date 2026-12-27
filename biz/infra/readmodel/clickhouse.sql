-- 仅用于读模型。通过内容标识隔离发布，按原始排序序号幂等补送。
CREATE TABLE IF NOT EXISTS pnl.projection_rows
(
    snapshot_id String,
    ordinal UInt64,
    account_id String,
    data_version UInt64,
    rules_version String,
    rules_digest String,
    publication_hash String,
    through String,
    kind LowCardinality(String),
    entity String,
    as_of String,
    row_version UInt64,
    payload String,
    created_at DateTime DEFAULT now()
)
ENGINE = ReplacingMergeTree
ORDER BY (snapshot_id, ordinal)
TTL created_at + INTERVAL 7 DAY DELETE;
