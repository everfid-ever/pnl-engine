# pnl-engine 文档

当前活动基线v0.3，M0纯计算与离线CLI已实现，M1/P04已完成，M1其余步骤与M2–M4尚未完成。最终目标是与Zeng文档对齐，M0–M4只区分开发和阶段签收。

| 文档 | 用途 |
|---|---|
| [对齐基线与决策](zeng-alignment.md) | A01–A08来源索引、D决策、最终约束和待关闭D05 |
| [需求](requirements.md) | R01–R13、两类PNL、收益率/ROI/摊薄/基准/占比 |
| [技术方案](technical-design.md) | Go分层、五表发布、增量、实时/数仓、多实例 |
| [接口](api.md) | M1的14个REST操作与M3的WebSocket，字段/错误/空值 |
| [数据库草案](schema.sql) | 三类输入＋两类结果，尚未迁移验证 |
| [验收标准](acceptance-criteria.md) | Z01–Z40、阶段门槛、G样例和最终证据要求 |
| [实现路径](implementation-plan.md) | P00–P15开发顺序、文件落点和完成条件 |
| [M0实现报告](m0-report.md) | 已运行检查、5组独立fixture及未覆盖范围 |
| [P04报告与存储契约](p04-report.md) | Service、canonical-v1、完整精度结果、内存契约测试和P05要求 |
| [全局实现规范](Agents.md) | 职责、依赖、金融/事务边界和开发检查 |
| [设计审查](design-review.md) | 纠正此前裁剪、保留简洁工程与最终对齐 |

旧版三表/11接口/32项不再定义最终完成。文档一致性检查不是应用测试；来源解释不等于作者确认。
