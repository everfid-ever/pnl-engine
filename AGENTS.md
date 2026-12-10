# pnl-engine 开发入口

本文件适用于整个仓库。修改前阅读[全局实现规范](docs/Agents.md)及[Zeng对齐基线](docs/zeng-alignment.md)。完整规范只在docs/Agents.md维护。

- 项目最终必须与Zeng文档对齐，阶段简化不能删除最终业务或工程目标。
- 开发顺序见[实现路径](docs/implementation-plan.md)，最终签收见[验收标准](docs/acceptance-criteria.md)。
- 原文歧义按对齐基线记录并关闭，不能擅自改变金融口径。
- 当前已完成M0–M1/P00–P07的后端范围，包含Service/MySQL/HTTP/CSV及本地自动验收；M2–M4和最终签收未完成。当前进度见docs/p07-report.md，M0历史记录见docs/m0-report.md，未执行的验收不得宣称完成。
- 本仓库仅交付Go后端、API、CSV与Compose，不托管前端；前端由用户在独立项目实现，设计见docs/frontend-design.md。
