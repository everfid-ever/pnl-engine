# pnl-engine 文档

本目录为随代码版本管理的正式项目文档。金融基线 v0.3，HTTP 协议 v0.7。M0–M3 本地后端已验，独立前端及 M4 待交付。

| 文档 | 职责 |
|---|---|
| [需求](requirements.md) | R01–R13、金融公式、输入及空值语义；业务口径权威 |
| [Zeng来源与决策](zeng-alignment.md) | A01–A08来源映射、D01–D14解释及最终目标 |
| [固定权重分配决策](d05-multi-quote-allocation.md) | 多quote期初/充提归因、精度守恒、筛选/汇总反例 |
| [规则与数据契约](rules.md) | 配置校验、规则指纹、精确状态和canonical-v1 |
| [技术方案](technical-design.md) | 分层、数据流、事务、增量/恢复、稀疏查询和部署 |
| [数据库结构](schema.sql) | 001–004后的业务/派生结构；实际迁移以源码为准 |
| [接口](api.md) | 路径、账户载体、生成字段、错误、版本与能力 |
| [错误分类目标](error-taxonomy.md) | 目标 code/status/reason 分类与迁移映射；待 Step 3 实施 |
| [独立前端设计](frontend-design.md) | psych-admin结构映射、页面/请求/状态组织及联调目标 |
| [工程规范](Agents.md) | 分层、Provider/Wire、IDL生成、DTO、错误和检查约束 |
| [实施计划](implementation-plan.md) | 当前完成范围、M3/M4交付顺序及关闭条件 |
| [验收标准](acceptance-criteria.md) | Z01–Z40、固定基准、各阶段与最终门槛 |
| [M1接口验收](m1-api-acceptance.md) | 14 REST的正常/异常场景及完整契约索引 |
| [M2统一验收](m2-acceptance.md) | 逐项结论、查询全量校验边界、关键指标和剩余目标 |
| [M3统一验收](m3-acceptance.md) | Z32–Z35、联合链路、故障复测、来源映射与剩余范围 |
| [验证与复现](verification.md) | 生成/竞态/SQL/性能检查、产物与历史记录查询 |

需求、规则、接口和实现必须同步维护，状态明确区分“已验”“未实现”“未验”。设计文档不冒充运行结果，本地后端签收与独立前端、M4 运行验收分别记录。固定输入、测试代码及独立预期在仓库外维护，运行产物放Git忽略的artifacts/；本目录不维护输出副本、临时草稿或阶段流水账。
