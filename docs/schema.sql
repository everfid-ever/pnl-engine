-- pnl-engine / MySQL 8.4 / deployed schema 001 + 002 + 003 + 004 (five original business tables plus checkpoints).
-- M1 has account metadata, two immutable-input tables and two result tables.
-- Canonical executable migrations: biz/infra/mapper/mysql/migrations/001_init.sql, 002_rules_identity.sql, 003_checkpoints.sql and 004_append.sql.
-- All DATETIME is UTC. schema_migrations is operational metadata.

CREATE TABLE accounts (
    account_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    name VARCHAR(128) NOT NULL,
    data_version BIGINT UNSIGNED NOT NULL DEFAULT 0,
    projected_data_version BIGINT UNSIGNED NOT NULL DEFAULT 0,
    projection_rules_version VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NULL,
    event_records INT UNSIGNED NOT NULL DEFAULT 0,
    price_records INT UNSIGNED NOT NULL DEFAULT 0,
    projection_from DATETIME(6) NULL,
    projection_through DATETIME(6) NULL,
    projection_asset_rows INT UNSIGNED NOT NULL DEFAULT 0,
    projection_trade_rows INT UNSIGNED NOT NULL DEFAULT 0,
    projection_hash BINARY(32) NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (account_id),
    CHECK (projected_data_version <= data_version)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE events (
    account_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    event_id VARCHAR(96) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    revision INT UNSIGNED NOT NULL,
    event_type VARCHAR(24) NOT NULL,
    occurred_at DATETIME(6) NULL,
    event_order BIGINT UNSIGNED NULL,
    payload JSON NULL,
    content_hash BINARY(32) NOT NULL,
    data_version BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (account_id, event_id, revision),
    FOREIGN KEY (account_id) REFERENCES accounts(account_id),
    CHECK (revision > 0 AND data_version > 0),
    CHECK (event_type IN ('OPENING','TRANSFER_IN','TRANSFER_OUT','TRADE','VOID')),
    CHECK ((event_type = 'VOID' AND occurred_at IS NULL AND event_order IS NULL AND payload IS NULL)
        OR (event_type <> 'VOID' AND occurred_at IS NOT NULL AND event_order IS NOT NULL
            AND event_order > 0 AND payload IS NOT NULL))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE prices (
    account_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    asset VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    observed_at DATETIME(6) NOT NULL,
    revision INT UNSIGNED NOT NULL,
    voided BOOLEAN NOT NULL DEFAULT FALSE,
    price_usdt DECIMAL(38,18) NULL,
    content_hash BINARY(32) NOT NULL,
    data_version BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (account_id, asset, observed_at, revision),
    FOREIGN KEY (account_id) REFERENCES accounts(account_id),
    CHECK (revision > 0 AND data_version > 0),
    CHECK ((voided = TRUE AND price_usdt IS NULL)
        OR (voided = FALSE AND price_usdt IS NOT NULL AND price_usdt > 0)),
    CHECK (asset <> 'USDT')
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- as_of is a UTC midnight boundary T; event cumulatives include event_time < T.
-- Decimal strings in state preserve the full internal computation precision.
-- VARCHAR monetary fields are canonical decimals, NOT values for SQL arithmetic.
-- Go calculates/aggregates them; analytical adapters must preserve that meaning.
CREATE TABLE asset_pnl (
    account_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    asset VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    as_of DATETIME(6) NOT NULL,
    asset_amount DECIMAL(65,18) NOT NULL,
    asset_value VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NULL,
    daily_pnl VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NULL,
    state JSON NOT NULL,
    data_version BIGINT UNSIGNED NOT NULL,
    rules_version VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (account_id, asset, as_of),
    FOREIGN KEY (account_id) REFERENCES accounts(account_id),
    CHECK (data_version > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE trade_pnl (
    account_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    symbol VARCHAR(40) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    base_asset VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    quote_asset VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    as_of DATETIME(6) NOT NULL,
    state JSON NOT NULL,
    data_version BIGINT UNSIGNED NOT NULL,
    rules_version VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (account_id, symbol, as_of),
    KEY idx_trade_base_boundary (account_id, base_asset, as_of),
    FOREIGN KEY (account_id) REFERENCES accounts(account_id),
    CHECK (data_version > 0),
    CHECK (base_asset <> quote_asset)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- Service supplies the pure callback; Store owns locks/SQL/commit/rollback.
-- Inputs, affected results, account versions and rules publish atomically.
-- Events/prices are INSERT-only. Derived rows may be replaced or removed on replay.
-- Current engine supports full reference, trusted append and historical-tail replay.
-- Select latest revision BEFORE excluding VOID/voided; never resurrect old input.
-- Account creation cap uses database coordination; imports lock one account.
-- M3 analytical/cache schemas and operational metadata belong to later migrations.

-- Migration 002; NULL legacy bindings require explicit verified rebuild.
-- Published rule contents are bound explicitly; NULL legacy rows require rebuild.
-- This migration never rewrites inputs, projection states, or data_version.
ALTER TABLE accounts
    ADD COLUMN projection_rules_digest CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NULL
    AFTER projection_rules_version;

-- Migration 003; derived checkpoints, no automatic backfill.
-- Rebuildable continuation states. Existing rows intentionally have no checkpoint.
ALTER TABLE accounts
 ADD COLUMN checkpoint_count INT UNSIGNED NOT NULL DEFAULT 0,
 ADD COLUMN checkpoint_head_hash BINARY(32) NULL;

CREATE TABLE projection_checkpoints (
 account_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 as_of DATETIME(6) NOT NULL,
 data_version BIGINT UNSIGNED NOT NULL,
 rules_version VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 rules_digest CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 checkpoint_schema INT UNSIGNED NOT NULL,
 state JSON NOT NULL,
 previous_hash BINARY(32) NULL,
 state_hash BINARY(32) NOT NULL,
 PRIMARY KEY (account_id,as_of),
 FOREIGN KEY (account_id) REFERENCES accounts(account_id),
 CHECK (data_version > 0 AND checkpoint_schema > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- Migration 004; explicit initialization, no trusted-state backfill.
-- No automatic trust/backfill. A full validated publication initializes v2 roots.
ALTER TABLE accounts
 ADD COLUMN projection_format TINYINT UNSIGNED NOT NULL DEFAULT 1,
 ADD COLUMN input_chain_hash BINARY(32) NULL,
 ADD COLUMN input_accepted_at DATETIME(6) NULL,
 ADD COLUMN checkpoint_bytes INT UNSIGNED NOT NULL DEFAULT 0;
ALTER TABLE asset_pnl ADD COLUMN state_hash BINARY(32) NULL;
ALTER TABLE trade_pnl ADD COLUMN state_hash BINARY(32) NULL;
CREATE INDEX idx_event_boundary ON events(account_id,occurred_at,event_order);
CREATE INDEX idx_price_boundary ON prices(account_id,observed_at,asset);

-- projection_format: runtime only accepts 3 (sparse); old 1/2 require explicit rebuild.
-- DEFAULT 1 is preserved from immutable migration 004; CreateAccount explicitly inserts 3.
-- Format 3 is a publication value in the existing 004 column, not a new DDL.
-- Per-row schemas/checkpoint schema remain 2; sparse initial dimension rows and
-- dense daily recovery checkpoints are retained. Explicit rebuild adopts 3.
