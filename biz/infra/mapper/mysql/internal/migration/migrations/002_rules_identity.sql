-- Published rule contents are bound explicitly; NULL legacy rows require rebuild.
-- This migration never rewrites inputs, projection states, or data_version.
ALTER TABLE accounts
    ADD COLUMN projection_rules_digest CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NULL
    AFTER projection_rules_version;
