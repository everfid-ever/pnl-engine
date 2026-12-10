# 设计审查与统一架构记录

日期：2026-12-10 · 金融/API基线v0.3 · 工程规范architecture-v1

## 1. 当前唯一结论

按用户明确要求，以psych-core-api为唯一工程主模板，采用biz/adaptor、biz/application、biz/domain、biz/infra及Provider。此前“参考多个项目但各处采用不同简化”的活动结构决定已撤销，不再将cmd零散装配、具体Service直连Controller、领域结果直接序列化作为现行规范。

规范见[Agents](Agents.md)，目录和步骤见[重构计划](refactoring-plan.md)，已执行结果见[重构报告](refactoring-report.md)。金融公式、SQL和API仍以Zeng、需求和接口为准；工程模板不覆盖业务口径。

## 2. psych-core-api对应关系

| 参考项目职责 | pnl-engine当前对应 |
|---|---|
| adaptor/controller、router | Controller按账户/配置/输入/历史/分析分组，Router定义REST操作 |
| application/service | 六组应用接口/实现，处理DTO/领域转换和用例入口 |
| application/dto | 独立结构，禁止别名/嵌入领域结果 |
| domain | PortfolioDomain负责输入/快照/发布，pnl纯计算器负责金融规则 |
| infra/mapper | MySQL Mapper拥有SQL、事务、锁和版本化状态 |
| Provider/Wire装配职责 | Provider集中显式构造图和Close，所有生产入口统一使用 |

参考本地psych-core-api HEAD 7251719的Agents、Dashboard/User链路及Provider。模板中Hertz/IDL、心理业务DTO和Wire不是现有PNL协议的组成部分，本次不引入；Wire已归档的工具选择在Agents统一说明。采用单一Provider构造方式，避免混用生成/反射/全局服务查找。

## 3. 接口和模型边界

Application按account/config/ingest/analysis/maintenance/offline用例组定义接口与实现，消费IPortfolioDomain/ICalculator；Domain定义持久化契约，Mapper实现。Controller不导入Domain或Mapper；cmd不直接打开SQL或创建Domain。接口实现用编译期断言，架构测试核验导入和构造边界。

DTO与Domain类型独立，显式转换保留nil、空集合、字符串Decimal和UTC/版本。既有领域state/canonical/Decimal的内部JSON兼容性保留，外部API和CLI报告必须先映射DTO。转换不使用反射或JSON往返，不从显示舍入值反推业务状态。

## 4. 金融和运行约束

沿用已关闭来源解释：费用不资本化、出账纳入统计卖出、单资产不扣J、真实quantity区别于统计holding，日链接/ROI/摊薄/BTC/占比完整输出。Decimal、规则文件、SQL迁移、canonical金样例及纯金融算法不因结构改变。

输入修订只追加、幂等版本、整批原子发布、RR快照、损坏拒绝/显式重建保持。CSV走HTTP同一用例链，Compose保持MySQL→迁移→服务就绪、非root及数据卷。前端仍由用户独立实现。

## 5. 参考范围和未完成项

WeKnora与inno-agent保留为背景参考，不再为本仓库增加另一套规范。此前对两者和psych-core-api代表链路的检查不是全仓库认证；参考项目自身可包含全局服务、框架DTO或持久化类型，这不自动成为PNL的实现要求。

本次统一结构不代表M2–M4业务完成。D05仍阻止多计价币签收，增量/消息/数仓/多来源/多实例/最终负载恢复及独立前端联调仍按既定阶段验证。不得因重构通过而宣称最终Z01–Z40全部PASS。
