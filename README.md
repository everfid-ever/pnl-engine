# pnl-engine

用Go实现现货资产与交易PNL分析，最终业务口径和工程能力与Zeng文档对齐。

当前仅有文档，没有可运行应用或已通过验收。按M0–M4推进：纯计算 → 完整业务指标与本地闭环 → 多币种/增量 → 实时与数仓 → 多来源、多实例及最终验收。阶段简化不删除最终目标。

## 文档

- [Zeng对齐基线与决策](docs/zeng-alignment.md)
- [需求](docs/requirements.md)
- [技术方案](docs/technical-design.md)
- [接口](docs/api.md)
- [数据库草案](docs/schema.sql)
- [验收标准](docs/acceptance-criteria.md)
- [实现路径](docs/implementation-plan.md)
- [全局实现规范](docs/Agents.md)
- [设计审查与调整记录](docs/design-review.md)

v0.3替代此前局部MVP基线。启动、迁移、CSV和运行命令将在对应实现阶段补齐，当前不能把规划命令当作已实现功能。
