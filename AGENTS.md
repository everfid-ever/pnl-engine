# pnl-engine 开发入口

分层与装配以 `psych-core-api/docs/Agents.md` 为主模板，IDL 使用 inno-agent 的业务拆分 Thrift 方式，具体规定见 [全局实现规范](docs/Agents.md)。修改前阅读 [重构计划](docs/refactoring-plan.md) 与 [Zeng对齐](docs/zeng-alignment.md)。

- 根目录 `.hz` 管理生成目录，`make update` 直接执行 `hz update`；生成说明与工具版本统一见 docs/Agents.md。
- IDL 按 account/config/ingest/analysis 拆为模型和 *_svc.thrift，api.thrift 只聚合；生成 DTO 同样分业务包。
- IDL → 生成 DTO/Router → Controller → Service → 按需 Domain → Mapper；生产统一 Provider/Wire。
- Controller及就绪检查统一使用无参数provider.Get()取得具体Service；Provider只在HTTP启动前Init一次，无请求级容器或聚合Services。Controller使用httpx.PostProcess；Service 直接使用生成 Req/Resp、字段注入和 Wire Set。不得新增镜像 DTO、手工生产装配图或空 Domain。
- M1金融v0.3、canonical-v1和001原DDL保持；部署新增002规则指纹迁移；HTTP v0.4采用业务/用例路径，无公共前缀，account_id只放GET query或POST body；D05完整回放/SQL/API/CSV已验，增量与M3–M4仍待完成；下一步按docs/m2-implementation-plan.md推进。
- 前端独立，本仓库保留 API、CSV 与 Compose；不自动提交。

多计价币持久化与接口闭环已完成，见docs/multi-quote-persistence.md。统一使用pnl.New，按规则生成schema1或schema2；新旧数据库均须显式migrate至003，旧账户空指纹须显式rebuild。指纹不匹配拒绝读取和导入，同版本不同内容拒绝重建；重建保留输入与data_version。multi_quote按规则启用，incremental仍false。

多计价币检查点已实现，见docs/checkpoint-recovery.md：003派生表、同版本可信恢复与只读verify-recovery。HTTP/CSV继续完整回放，incremental=false；M1不生成检查点。检查点schema1与projection schema2独立；坏点回退更早完整前缀/完整回放，原始输入损坏不得回退掩盖。
