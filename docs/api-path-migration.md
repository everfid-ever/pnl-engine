# HTTP v0.4 路径与账户范围迁移

日期：2026-12-11 · 用户授权的HTTP契约调整 · 金融v0.3/zeng-pnl-v1不变

当前接口直接使用业务/用例路径，不带公共前缀或URL版本段，多单词为snake_case。下面旧路径均已下线，合法Token访问返回404，没有别名和重定向。

| 方法 | 已下线路径 | 当前路径 | account_id |
|---|---|---|---|
| POST | /api/v1/accounts | /account/create | JSON body |
| GET | /api/v1/accounts | /account/list | 不接受 |
| GET | /api/v1/config | /config/get | 不接受 |
| POST | /api/v1/accounts/{id}/events | /event/import | JSON body |
| GET | /api/v1/accounts/{id}/events | /event/list | query |
| POST | /api/v1/accounts/{id}/prices | /valuation_price/import | JSON body |
| GET | /api/v1/accounts/{id}/positions | /analysis/balances | query |
| GET | /api/v1/accounts/{id}/summary | /analysis/asset_summary | query |
| GET | /api/v1/accounts/{id}/daily | /analysis/asset_daily | query |
| GET | /api/v1/accounts/{id}/trade-pnl | /analysis/trade_pnl | query |
| GET | /api/v1/accounts/{id}/allocation | /analysis/asset_allocation | query |
| GET | /api/v1/accounts/{id}/benchmark/btc | /analysis/btc_benchmark | query |
| GET | /api/v1/stream | /notification/stream | query；仍为M3占位 |

/healthz、/readyz保持原路径和免Token规则，其余请求仍先校验Bearer。

## 请求迁移

```http
GET /analysis/asset_summary?account_id=demo&from_date=2026-12-08&to_date=2026-12-09
Authorization: Bearer TOKEN
```

```http
POST /event/import
Authorization: Bearer TOKEN
Content-Type: application/json

{"account_id":"demo","events":[...]}
```

估值价正文对应 `{"account_id":"demo","prices":[...]}`。GET拒绝非空body；POST拒绝query；账户字段缺失、空、重复、错误类型或在错误载体中均被拒绝。未知/重复JSON与query、原限额、错误信封仍严格处理。CSV命令、文件格式与--account不变，CLI会按新路径和正文发送；正文2MiB上限包含account_id，拆批估算也计入该开销。

响应业务字段、金额/比率字符串、null、空数组、版本、状态与金融算法保持原行为；API文档版本v0.4只用于记录本次传输契约调整，不改变rules_version或canonical-v1。前端使用后端origin与完整业务路径，按业务前缀配置代理，详见[接口文档](api.md)和[前端设计](frontend-design.md)。

回归继续使用原28组完整响应金样例（仅更换请求路径/载体，不重采预期）以及原CLI报告、金融/SQL/幂等/CSV限额测试；另验证参数载体冲突、跨账户隔离和旧路径404。实际结果见[重构报告](refactoring-report.md)。
