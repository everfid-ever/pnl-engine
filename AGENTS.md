# pnl-engine 开发入口

分层与装配以 `psych-core-api/docs/Agents.md` 为主模板，IDL 使用 inno-agent 的业务拆分 Thrift 方式，具体规定见 [全局实现规范](docs/Agents.md)。修改前阅读 [重构计划](docs/refactoring-plan.md) 与 [Zeng对齐](docs/zeng-alignment.md)。

- 根目录 `.hz` 管理生成目录，`make update` 直接执行 `hz update`；生成说明与工具版本统一见 docs/Agents.md。
- IDL 按 account/config/ingest/analysis 拆为模型和 *_svc.thrift，api.thrift 只聚合；生成 DTO 同样分业务包。
- IDL → 生成 DTO/Router → Controller → Service → 按需 Domain → Mapper；生产统一 Provider/Wire。
- Controller及就绪检查统一使用无参数provider.Get()取得具体Service；Provider只在HTTP启动前Init一次，无请求级容器或聚合Services。Controller使用httpx.PostProcess；Service 直接使用生成 Req/Resp、字段注入和 Wire Set。不得新增镜像 DTO、手工生产装配图或空 Domain。
- 金融v0.3、canonical-v1、SQL保持；HTTP v0.4采用业务/用例路径，无公共前缀，account_id只放GET query或POST body；D05设计规则已澄清，P08实现验收与M2–M4尚未完成；下一步按docs/m2-implementation-plan.md推进。
- 前端独立，本仓库保留 API、CSV 与 Compose；不自动提交。

P08.1规则/契约已落成，见docs/m2-contract.md与docs/p081-report.md；完整参考计算现已实现，见docs/multi-quote-reference.md；下一步持久化与入口闭环。离线replay可用v2，HTTP/数据库门禁及M1兼容保持，D05尚未整体签收。
