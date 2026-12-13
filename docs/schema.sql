-- pnl-engine / MySQL 8.4 / 迁移 001–004 后的结构（五张原业务表及检查点表）。
-- 账户元数据、两张不可变输入表与两张派生结果表构成原始业务结构。
-- 实际可执行迁移位于 biz/infra/mapper/mysql/internal/migration/migrations/，依次为 001_init.sql、002_rules_identity.sql、003_checkpoints.sql、004_append.sql。
-- 全部 DATETIME 使用 UTC；schema_migrations 保存迁移运维元数据。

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

-- as_of 为 UTC 零点边界 T；累计事件只包含 event_time < T 的记录。
-- state 内的十进制字符串保留完整内部计算精度。
-- VARCHAR 金额字段保存规范十进制值，不用于 SQL 数值运算。
-- 计算和汇总由 Go 完成，分析适配器必须保留这些字段的原始语义。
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

-- 领域提供纯内存计算回调，Store 负责锁、SQL、提交和回滚。
-- 输入、受影响结果、账户版本与规则在同一事务中原子发布。
-- 事件/价格只追加修订；回放时允许替换或删除派生结果行。
-- 当前引擎支持完整参考回放、可信追加和历史尾部重算。
-- 先选择最新修订，再排除 VOID/voided，避免撤销后旧输入复活。
-- 账户创建上限通过数据库锁协调；导入只锁定目标账户。
-- 后续分析/缓存结构及相应运维元数据通过新增迁移引入。

-- 迁移 002：旧账户的 NULL 规则绑定须在核对规则后显式重建。
-- 显式绑定已发布规则内容，旧账户缺少绑定时不能直接认领。
-- 本迁移不改写权威输入、投影状态或 data_version。
ALTER TABLE accounts
    ADD COLUMN projection_rules_digest CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NULL
    AFTER projection_rules_version;

-- 迁移 003：新增派生检查点，不自动回填。
-- 保存可重建的续算状态；已有数据不会因建表自动生成可信检查点。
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

-- 迁移 004：由显式发布初始化来源信息，不自动回填可信状态。
-- 完整校验后的发布建立输入来源根，不自动认领或回填信任关系。
ALTER TABLE accounts
 ADD COLUMN projection_format TINYINT UNSIGNED NOT NULL DEFAULT 1,
 ADD COLUMN input_chain_hash BINARY(32) NULL,
 ADD COLUMN input_accepted_at DATETIME(6) NULL,
 ADD COLUMN checkpoint_bytes INT UNSIGNED NOT NULL DEFAULT 0;
ALTER TABLE asset_pnl ADD COLUMN state_hash BINARY(32) NULL;
ALTER TABLE trade_pnl ADD COLUMN state_hash BINARY(32) NULL;
CREATE INDEX idx_event_boundary ON events(account_id,occurred_at,event_order);
CREATE INDEX idx_price_boundary ON prices(account_id,observed_at,asset);

-- projection_format：运行时仅接受 3（稀疏）；旧格式 1/2 须显式重建。
-- DEFAULT 1 保留迁移 004 的原始定义；CreateAccount 显式写入 3。
-- 格式 3 使用迁移 004 已有的发布列，不需要另改 DDL。
-- 结果行与检查点的状态格式均为 2；保留稀疏初始维度行及
-- 逐日恢复检查点，通过显式重建转为发布格式 3。
