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
