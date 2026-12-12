# pnl-engine 文档

服务端金融基线v0.3、HTTP协议v0.4；M0–M2本地后端已完成自动验收，覆盖参考计算、SQL持久化、增量及HTTP/CSV。前端由用户另行实现，M3–M4及项目最终签收尚未完成。最终目标是与Zeng文档对齐，M0–M4只区分开发和阶段签收。

| 文档 | 用途 |
|---|---|
| [对齐基线与决策](zeng-alignment.md) | A01–A08来源索引、D决策、最终约束、已关闭D05及查询/能力边界决策 |
| [D05多计价币分配决策](d05-multi-quote-allocation.md) | 固定权重、数量/价值守恒、过滤/聚合规则及设计参考算例；完整回放/SQL/API/CSV已验 |
| [M2统一验收报告](m2-acceptance.md) | Z01–Z40逐项核对、查询校验边界、修复及incremental启用结论 |
| [M2实现计划](m2-implementation-plan.md) | P08规则/多币种、P09检查点增量、P10历史修订/稀疏查询与验证门槛 |
| [P08.1规则与接口契约](m2-contract.md) | v2配置/digest、optional DTO、schema2形状、兼容门禁与负载冻结 |
| [P08.1实现报告](p081-report.md) | 实际检查、M1兼容证据和未实现范围 |
| [多计价币完整参考计算](multi-quote-reference.md) | 固定权重/币种换算/费用、完整输入输出、独立预期与运行范围 |
| [多计价币持久化与接口闭环](multi-quote-persistence.md) | schema2、002指纹迁移、重建与切换、39个完整HTTP场景及CSV/Compose证据 |
| [检查点持久化与恢复](checkpoint-recovery.md) | 003迁移、精确恢复、完整性/规则/覆盖校验、回退与只读维护命令；该报告记录当时incremental=false |
| [稀疏状态与查询补齐](sparse-state-query.md) | 发布格式3、相同状态去重、最近状态恢复、逐日估值/缺价链接、完整JSON与性能/重启证据 |
| [历史更正尾部重算](historical-tail.md) | 最早影响边界、安全检查点、尾部删除/重算、故障/并发、完整差分与范围证据 |
| [普通追加范围读取与增量累计](append-incremental.md) | 004迁移、跨版本来源摘要链、真实范围读/追加、同锁回退、完整差分和读算量 |
| [需求](requirements.md) | R01–R13、两类PNL、收益率/ROI/摊薄/基准/占比 |
| [统一架构重构计划](refactoring-plan.md) | psych-core-api主模板、目标目录、R01–R06及行为冻结 |
| [统一架构重构报告](refactoring-report.md) | 当前Provider精简、业务拆分Thrift/接口及实际回归证据 |
| [技术方案](technical-design.md) | Go分层、原五表及检查点发布、增量、实时/数仓、多实例 |
| [独立前端设计](frontend-design.md) | 参考psych-admin的目录/路由/API/状态组织、前后端契约和独立交付计划 |
| [接口迁移](api-path-migration.md) | 旧路径到业务/用例路径映射、query/body账户范围、客户端迁移 |
| [接口](api.md) | M1的14个REST操作与M3的WebSocket，字段/错误/空值 |
| [M1接口验收报告](m1-api-acceptance.md) | 14个REST逐接口请求/完整响应、正常异常场景、内存及真实MySQL验证 |
| [数据库结构](schema.sql) | 原五张业务表、检查点及发布清单；描述001+002+003+004部署结构，真实MySQL已验证 |
| [验收标准](acceptance-criteria.md) | Z01–Z40、阶段门槛、G样例和最终证据要求 |
| [实现路径](implementation-plan.md) | P00–P15开发顺序、文件落点和完成条件 |
| [M0实现报告](m0-report.md) | 已运行检查、5组独立fixture及未覆盖范围 |
| [P04报告与存储契约](p04-report.md) | Service、canonical-v1、完整精度结果和内存契约测试 |
| [P05报告与数据库运行](p05-report.md) | 迁移、原子发布、真实SQL故障/并发/快照、重启与重建 |
| [P06报告与HTTP运行](p06-report.md) | 14 REST、认证/严格JSON/分页、真实HTTP与进程运行证据 |
| [P07报告与M1验收](p07-report.md) | CSV、后端全新Compose、性能预算与实际证据、M1阶段边界 |
| [全局实现规范](Agents.md) | 职责、依赖、金融/事务边界和开发检查 |
| [设计审查](design-review.md) | 纠正此前裁剪、保留简洁工程与最终对齐 |

当前：M2本地后端验收PASS；v2+增量仓储的incremental能力声明启用，查询保留全量内容校验。见[M2统一验收报告](m2-acceptance.md)。

旧版三表/11接口/32项不再定义最终完成。文档一致性检查不是应用测试；来源解释不等于作者确认。

## 当前统一结论

M2本地后端自动验收PASS，见[M2统一验收报告](m2-acceptance.md)：Z01–Z40逐项限定阶段，M2范围全部通过；独立前端/M3/M4未执行项仍保留。incremental按v2规则与仓储能力声明，M1仍false。历史报告与evidence记录当时的配置值，不用来覆盖本报告的当前结论。
