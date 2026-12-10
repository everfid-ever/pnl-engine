# pnl-engine 开发入口

全仓库遵循[统一实现规范](docs/Agents.md)，以psych-core-api为主模板。修改前阅读[重构计划与目标目录](docs/refactoring-plan.md)及[Zeng对齐基线](docs/zeng-alignment.md)。docs/Agents.md是全局实现规范唯一正文。

- 统一biz/adaptor、biz/application、biz/domain、biz/infra和provider；接口、DTO转换、错误、构造遵守同一套规则。
- 金融口径、canonical-v1、SQL和API行为在结构迁移中保持不变。
- M0–M1后端已实现；M2–M4、D05及最终签收未完成。验收见docs/acceptance-criteria.md。
- 前端由用户独立实现；本仓库仅后端API、CSV和Compose，设计见docs/frontend-design.md。
