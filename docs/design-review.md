# 结构规范对照记录

日期：2026-12-11 · architecture-v2 · 金融v0.3 / HTTP v0.4

## 工程基线

原模板为本地 psych-core-api/docs/Agents.md。此前“仅参考目录、排除 Hertz/IDL/Wire、禁止 Provider.Get、强制镜像 DTO”的解释有误，已由 [Agents](Agents.md) 和 [重构计划](refactoring-plan.md) 替代。

| 原规范要求 | 本项目实现 |
|---|---|
| IDL 驱动 DTO 与 Router | 根目录 .hz + make update → hz update，idl/api.thrift 聚合四组业务 *_svc.thrift 为源，生成一致性只读核验 |
| 薄 Controller → Provider.Get → Service → httpx | controller/pnl_api，错误与固定协议序列化集中 pkg/httpx |
| IFeatureService/实现/ServiceSet | Account/Config/Ingest/Analysis；wire.Struct/wire.Bind 字段注入 |
| 常规 HTTP Service 使用生成 Req/Resp | 删除镜像 DTO 和 convert；业务组直接使用 pnl_api |
| Domain 按归属/复用而非机械分层 | 保留修订、隔离和原子发布的 PortfolioDomain；纯金融内核供离线复用 |
| DomainSet 与可注入 Mapper/Client | portfolio.DomainSet，MySQL 实现消费方接口，无 SQL 对象穿透 |
| Provider/Wire 生产装配 | 独立provider包、具体Service字段、Get()单例；启动Init一次，真实Wire图及cleanup；测试装配仅tests/testutil |
| 固定协议可以有专用 httpx | 保持 v0.3 金额/null/错误/严格 JSON，不改成心理项目 code/msg |
| 保留现有测试 | 全套断言保留，跨层端到端测试移 tests/integration 解决测试导入环 |

PNL IDL 存放本仓库而非心理项目的独立 IDL 仓库；原 net/http 连接生命周期经兼容层运行 Hertz 生成路由。这两点服务于当前独立后端和固定 API 契约，已明确文档化；不是排除生成链或维护另一套业务 Controller。前端仍独立，D05/M2–M4 仍待完成。

实际执行的行为和组件验证见 [重构报告](refactoring-report.md)。

生成入口与参考项目一致：根目录 `.hz` 管理目录，Makefile 直接 `hz update`；旧 Python 写回生成器已移除。IDL 按业务拆分 Thrift，维护说明与生成工具版本统一到 Agents，运行依赖版本以go.mod为准。

按最新用户要求，IDL 采用 inno-agent 的 api.thrift + base.thrift + 业务模型/*_svc.thrift。分层与 Provider/Wire 继续按 psych-core-api；项目不再维护 Proto 接口或 Proto 适配实现。
