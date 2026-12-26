# 错误分类目标与迁移

版本：已实施 · 日期：2026-12-14 · 状态：**Step 3 代码已实施**；现行 HTTP 契约见[接口 v0.7](api.md)。仓库外契约与 MySQL 集成测试已按本文预期重跑，结果见[验证与复现](verification.md)。

本文固定错误码的分类、HTTP 语义和旧→新迁移关系。接口文档和验收文档已同步到本分类。

## 1. 设计原则

1. `code` 是稳定的粗分类，`reason` 是具体原因；客户端按 code 决定大类，按 reason 决定细节。
2. code 是封闭集合。禁止把领域 reason 直接赋给 code，也禁止新增 code 时不补 HTTP 元数据。
3. 传输错误、临时基础设施故障、永久不支持/数据完整性问题、业务语义错误分开表达。
4. 只有能明确判断为临时故障的 code 才标记可重试；`UNAVAILABLE` 已收窄为临时故障并标记为可重试。
5. 错误码/原因定义在 `types/errno`，枚举定义在 `types/enum`；调用方直接使用这些常量。`pnl` 仅保留 `Basis`/`EventType` 类型别名，不再保留重复值别名。

## 2. 目标 code 表

| code | HTTP | 可重试 | 分类 | 含义 |
|---|---:|---|---|---|
| `INVALID_REQUEST` | 400 | 否 | 传输 | JSON/query 格式、未知/重复字段、Content-Type、请求形状错误 |
| `UNAUTHORIZED` | 401 | 否 | 传输 | Bearer 认证失败 |
| `ROUTE_NOT_FOUND` | 404 | 否 | 传输 | 未知路由、HEAD、非规范路径 |
| `NOT_FOUND` | 404 | 否 | 业务 | 账户等业务资源不存在 |
| `ACCOUNT_CONFLICT` | 409 | 否 | 业务 | 同一账户 ID 使用了不同名称 |
| `INPUT_CONFLICT` | 409 | 否 | 业务 | 同身份同修订内容冲突 |
| `REVISION_CONFLICT` | 409 | 否 | 业务 | 修订跳号、首修订 VOID 等修订链冲突 |
| `DATA_CHANGED` | 409 | 否 | 业务 | 翻页期间数据版本变化，需要重新取第一页 |
| `UNSUPPORTED_DATA` | 409 | 否 | 永久 | 已存 schema/检查点版本不支持，需要显式重建 |
| `PAYLOAD_TOO_LARGE` | 413 | 否 | 传输 | 请求体字节超过上限 |
| `VALIDATION_FAILED` | 422 | 否 | 业务 | 格式合法但违反业务约束 |
| `LIMIT_EXCEEDED` | 422 | 否 | 业务 | 账户、记录、行数或版本保护限额超出 |
| `BATCH_LIMIT_EXCEEDED` | 422 | 否 | 业务 | 事件/价格批次条数超限 |
| `INTERNAL_ERROR` | 500 | 否 | 内部 | 未预期内部错误或内部不变量失败 |
| `INTEGRITY` | 500 | 否 | 内部 | 检查点校验和、稀疏状态或追加安全性等数据完整性失败 |
| `UNSUPPORTED_OPERATION` | 501 | 否 | 永久 | 当前入口不支持迁移/恢复/重建/就绪检查等能力 |
| `NOT_IMPLEMENTED` | 501 | 否 | 产品 | 明确声明尚未启用的功能，例如通知路径的普通 GET |
| `UNAVAILABLE` | 503 | 是 | 临时 | 存储、当前规则发布或请求取消等临时不可用 |

`UNAVAILABLE` 只保留真正临时/客户端侧中止的场景。`REQUEST_CANCELLED` 仍作为其 reason，但不再与 schema 不支持、数据损坏等永久问题共用 code。

## 3. 旧→新 code 映射

| 旧 code | 新 code | 说明 |
|---|---|---|
| `INVALID_REQUEST` | `INVALID_REQUEST` | 保留 |
| `UNAUTHORIZED` | `UNAUTHORIZED` | 保留 |
| `NOT_FOUND` | `NOT_FOUND` / `ROUTE_NOT_FOUND` | 业务资源与路由分开 |
| `ACCOUNT_EXISTS` | `ACCOUNT_CONFLICT` | 仅“同 ID 异名”冲突；同名重试仍是成功 |
| `INPUT_CONFLICT` | `INPUT_CONFLICT` | 保留 |
| `REVISION_CONFLICT` | `REVISION_CONFLICT` | 保留 |
| `DATA_CHANGED` | `DATA_CHANGED` | 保留 |
| `BATCH_TOO_LARGE` | `PAYLOAD_TOO_LARGE` / `BATCH_LIMIT_EXCEEDED` | 字节数 413；批次条数 422 |
| `VALIDATION_FAILED` | `VALIDATION_FAILED` | 保留 |
| `LIMIT_EXCEEDED` | `LIMIT_EXCEEDED` | 保留 |
| `FEATURE_UNAVAILABLE` | `NOT_IMPLEMENTED` | 当前阶段未启用是永久状态，改用 501 |
| `UNAVAILABLE` | `UNAVAILABLE` / `UNSUPPORTED_DATA` / `UNSUPPORTED_OPERATION` / `INTEGRITY` / `INTERNAL_ERROR` | 按 reason 拆开 |
| `INTERNAL_ERROR` | `INTERNAL_ERROR` | 保留 |

新增 code：`ROUTE_NOT_FOUND`、`ACCOUNT_CONFLICT`、`UNSUPPORTED_DATA`、`PAYLOAD_TOO_LARGE`、`BATCH_LIMIT_EXCEEDED`、`INTEGRITY`、`UNSUPPORTED_OPERATION`、`NOT_IMPLEMENTED`。

## 4. 现有 reason 的目标归类

| reason | 目标 code |
|---|---|
| `INVALID_FORMAT` | `INVALID_REQUEST` |
| `INVALID_ACCOUNT_ID`、`INVALID_ACCOUNT_NAME`、`INVALID_PAGINATION`、`MUTUALLY_EXCLUSIVE_FILTERS` | `INVALID_REQUEST` |
| `ROUTE` | `ROUTE_NOT_FOUND` |
| `ACCOUNT` | `NOT_FOUND` |
| `NAME_MISMATCH` | `ACCOUNT_CONFLICT` |
| `CONTENT_CHANGED` | `INPUT_CONFLICT` |
| `NON_CONTIGUOUS_REVISION`、`VOID_WITHOUT_HISTORY` | `REVISION_CONFLICT` |
| `SNAPSHOT_VERSION` | `DATA_CHANGED` |
| `UNSUPPORTED_STATE_SCHEMA`、`UNSUPPORTED_CHECKPOINT_SCHEMA` | `UNSUPPORTED_DATA` |
| `BODY_BYTES` | `PAYLOAD_TOO_LARGE` |
| `EVENTS`、`PRICES` | `BATCH_LIMIT_EXCEEDED` |
| `UNSUPPORTED_ASSET`、`UNSUPPORTED_SYMBOL`、`INVALID_FEE`、`INVALID_BASIS`、`INVALID_OPENING`、`INSUFFICIENT_BALANCE`、`MISSING_HISTORICAL_PRICE`、`AMBIGUOUS_EVENT_ORDER`、`INVALID_DATE_RANGE`、`BEFORE_ANALYSIS_START`、`NO_EVENTS`、`NO_COMPLETE_DAYS`、`INVALID_AT`、`INVALID_PRICE`、`PRECISION_EXCEEDED`、`DUPLICATE_BATCH_ID`、`INVALID_EVENT`、`INVALID_QUOTE_AMOUNT` | `VALIDATION_FAILED` |
| `EVENT_RECORDS`、`PRICE_RECORDS`、`DATA_VERSION`、`PROJECTION_ROWS`、`CHECKPOINT_SIZE`、`ACCOUNTS` | `LIMIT_EXCEEDED` |
| `M3_REQUIRED` | `NOT_IMPLEMENTED` |
| `RECOVERY_UNSUPPORTED`、`REBUILD_UNSUPPORTED`、`READINESS_UNSUPPORTED`、`MIGRATION_UNSUPPORTED` | `UNSUPPORTED_OPERATION` |
| `CHECKPOINT_CHECKSUM`、`INVALID_SPARSE_STATE`、`UNSAFE_TAIL_EVENT`、`UNSAFE_TAIL_PRICE` | `INTEGRITY` |
| `INVALID_SNAPSHOT`、`INVALID_CLOCK`、`STORAGE_OR_CALCULATION_FAILURE` | `INTERNAL_ERROR` |
| `STORAGE`、`RULES_OR_PROJECTION_NOT_READY`、`REQUEST_CANCELLED` | `UNAVAILABLE` |

`INVALID_REQUEST` 与 `VALIDATION_FAILED` 的边界固定为：

- 请求形状/格式错误：400 `INVALID_REQUEST`
- 格式合法但业务约束失败：422 `VALIDATION_FAILED`

## 5. 兼容与实施约束

- 当前项目基线没有外部客户端，已按 clean break 实施；接口文档升到 v0.7。
- 若后续出现外部客户端，改为新增 code 并保留旧 code 一个版本，再按迁移表下线；不得静默改变同一 code 的状态码。
- `docs/api.md` 和验收文档已同步；仓库外契约/集成测试仍需按新预期重跑。
- `script/check_errors.py` 继续作为门禁：所有新 code 必须有 `codeMeta`，不允许字面量 code，不允许未知 code。
- 客户端迁移时优先按 `code` 分支；`reason` 仅用于展示和细分，不承担 HTTP 状态判断。

## 6. Step 3 实施记录（已完成）

1. 更新 `pkg/errorx/code.go` 与 `pkg/httpx/response.go` 的目标 code/status/message。
2. 按第 4 节把 `biz/domain/portfolio`、`biz/application/service`、`biz/infra/mapper` 的 code 重新归类。
3. 路由错误改用 `ROUTE_NOT_FOUND`；请求体超限改用 `PAYLOAD_TOO_LARGE`；批次条数改用 `BATCH_LIMIT_EXCEEDED`。
4. M3 通知流改用 `NOT_IMPLEMENTED`；账户异名冲突改用 `ACCOUNT_CONFLICT`。
5. 拆分 `UNAVAILABLE` 的永久/完整性/取消 reason。
6. 更新 `docs/api.md`、验收文档、前端设计文档和仓库外集成预期。
7. 运行 `make check`、仓库外契约/集成测试，并确认旧 code 无残留。
