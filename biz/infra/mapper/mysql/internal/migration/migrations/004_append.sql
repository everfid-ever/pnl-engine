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
