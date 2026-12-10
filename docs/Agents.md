# pnl-engine 统一实现规范

版本：architecture-v1 · 日期：2026-12-10 · 适用：整个仓库

## 1. 唯一工程基线

以psych-core-api为唯一主模板，统一采用Adaptor → Application Service → Domain → Repository/Mapper及Provider装配。本文替代此前“各处自行简化目录、Service直接供HTTP使用、领域结果直接输出”的结构约定。WeKnora/inno-agent仅作背景参考，不再产生另一套实现模式。完整目标目录、迁移门槛和核验清单见[重构计划](refactoring-plan.md)。

金融业务仍以[Zeng对齐基线](zeng-alignment.md)、[需求](requirements.md)和[API](api.md)为准，规则版本、canonical-v1、SQL schema、请求/响应及错误行为不能因结构迁移改变。M0–M1后端已实现，M2–M4/D05仍未完成；前端按D10独立交付。

## 2. 固定目录和命名

- biz/adaptor/controller/pnlapi：HTTP请求绑定、格式校验、调用应用接口、响应。文件按accounts/config/inputs/history/analysis等操作组组织。
- biz/adaptor/router：HTTP入口构造；保留标准库ServeMux，不引入第二套路由框架。
- biz/adaptor/csvimport：有界CSV流、物理行号、稳定身份及HTTP提交，不直写数据库。
- biz/application/dto：明确的输入/输出DTO及转换。金额输出为字符串/null，不嵌入或别名领域结果；不依赖SQL、HTTP或Provider。
- biz/application/service：按account/config/ingest/analysis/maintenance用例组定义I<Feature>Service及实现；同一用例组统一构造、转换和错误边界。接口按业务组定义，不为每个函数单建空目录。
- biz/domain/pnl：纯金融模型、Decimal和参考计算；不依赖Application/Adaptor/Infra/Provider，不加载配置或读取时钟。
- biz/domain/portfolio：账户、输入修订、规范化、快照/发布与金融查询领域编排；定义IPortfolioDomain及消费方存储契约。输入输出是领域对象，无HTTP/SQL对象。
- biz/infra/mapper/mysql：SQL行/持久化模型、会话、锁、事务、迁移和状态存取，实现金融领域消费方契约，不调用金融计算器。
- biz/conf：服务环境配置加载和规则校验，不创建运行时客户端。
- biz/application/convert：DTO/Domain显式字段映射，按输入、分析、配置及应用元数据分组；不允许反射或JSON往返转换。
- pkg/authn：统一Bearer字符语法，供配置和协议边界复用。
- pkg/jsonstrict、pkg/errorx：项目共享的严格JSON边界和结构化错误。辅助代码按明确能力建包，不建utils/common杂物集合。
- provider：唯一生产运行时装配入口，构建Mapper、Domain、Application、Controller并持有资源清理。cmd只解析命令、启动关闭、输出和调用Provider；不自行拼出另一套依赖图。Adaptor/CLI可复用Application公开的纯DTO解析/校验函数，不得调用其构造函数创建依赖；依赖型业务用例一律由Provider注入。

各业务组先保持一个包，按真实职责拆文件；跨组有复用才提取能力。已有纯金融内核作为一个聚合计算包保留，不能为了目录数量改变跨资产计算顺序和精度。未来多业务域在domain下分别建包；禁止恢复顶层biz/domain/portfolio/store/httpapi并行结构。

## 3. 接口、模型及转换

所有Application服务按I<Feature>Service接口消费领域IPortfolioDomain；具体实现编译期断言接口。领域消费Repository契约；Mapper实现同一契约。Controller只能持有Application接口，不导入Domain/Mapper/Provider，不在请求中创建Service或客户端。

DTO、领域对象、持久化行分别定义；类型别名不构成边界隔离。转换使用显式字段映射，不用反射/Marshal再Unmarshal冒充转换。所有API与离线报告在序列化前转换成DTO，金额按现有18位HalfEven输出；内部完整精度永不从DTO恢复。

领域中的版本化投影state和canonical编码属于已经发布的内部持久化协议，必须保留精确字段、顺序/哈希、精度和兼容性；其JSON契约不授权Controller直接序列化领域结果。新增持久化格式需版本化，不能借重构改变旧状态。

输入格式校验留Adaptor/DTO边界，业务精度、余额、修订和计算规则继续在领域执行。HTTP错误信封和request_id/日志集中处理，Application/Domain返回结构化Go error，不写HTTP响应；禁止解析中文message分类。

## 4. Provider与构造规范

采用psych-core-api的集中Provider模式。Provider显式构造完整依赖图、注入不可变规则/时钟/接口，并返回Close；Application/Domain不可反查Provider或使用包级业务单例。测试可显式构造内存替身。

本项目统一使用显式Go构造函数，不混用Wire、运行时反射容器或全局Get。Wire官方已归档并标明不再维护（https://github.com/google/wire），本次不新增它；参考的是Provider装配职责，而非照搬停维生成工具。若未来更换生成方案，必须整体更新此约定和装配检查，不允许局部自选。

同样保留已有net/http、database/sql和apd依赖，不复制Hertz、Proto生成链、心理业务DTO或code/msg信封。API文档是当前已发布的传输契约；主模板决定工程组织，不覆盖PNL业务和协议。

## 5. 金融模型约束

金融公式唯一权威在requirements.md；这里规定边界，不再复制一套公式。

- 实际quantity、交易统计holding、资产PNL是三个不同概念，DTO/代码名必须区分。不能把旧版移动成本R/C改名后充当Zeng聚合结果。
- 买入费用不资本化到交易Bv，总费用在closing独立扣除；转出进入统计卖出；单资产不扣内部成交流J。旧T/J算法不再作为业务基线。
- 账户日收益率从汇总金额计算；累计率链接每天的率；ROI按总PNL/总买入估值；零/未知分母按需求分别返回0/null。
- 周期期初、OPENING申报成本、充提市值与交易申报值明确区分，不强制账户PNL等于交易PNL。
- M2多计价币归集前必须关闭D05；不得将同一份期初复制到多个币对。
- 全部财务使用Decimal80位、HalfEven；输入普通小数、范围/精度明确。内部状态不从显示舍入值恢复；允许必要的受控舍入，拒绝非法运算/溢出/除零。
- 事件采用半开区间，估值价格可等于目标时刻。不得沿用v0.2“所有价格必须严格早于at”的旧断言。
- 缺价保持已知数量，依赖值null，不用0冒充未知；默认估值年龄是工程策略，不冒称原文唯一规定。

## 6. 事务、版本和运行

输入只追加修订；有效选择、幂等、规范化与候选校验由领域完成。Mapper拥有账户锁和事务，在锁内执行领域提供的纯内存回调；输入、投影与data_version/rules_version同事务发布，重复不增版本。RR快照一次取得一致状态；SQL事务、连接和框架Context不可穿过端口。

规则内容变更须新版本并显式验证/重建；普通重复导入不能修复投影。缺价返回null及issues，不能变0。API输出必须保留实际UTC区间/at、metric_basis、data_version/rules_version。CSV、HTTP、CLI遵守同一业务/身份基线。原限额、503阶段能力、健康/认证、退出和日志保密保持。

本仓库仅后端API、CSV、Compose，无内置前端/静态资源。M3才增加Kafka/WS/缓存/数仓实际适配，M4才签收多实例和最终负载；架构迁移不能冒充新增业务阶段完成。

## 7. 检查与完成条件

每步按Router/Controller → DTO → Application接口/实现 → Domain接口/实现 → Mapper → Provider → 现有测试核对。检查导入方向、接口实现、构造入口、显式DTO映射和SQL/协议类型泄漏。用可执行架构检查约束，不能只靠目录名称宣称符合规范。

保留全部原有金融/事务/故障断言，不降低精度/删测试以通过。执行格式、现有单测/竞态、vet、构建、canonical金样例、CLI及HTTP差分；使用专用真实MySQL回归事务/并发/重建/CSV。集成缺DSN明确失败；只清理本次成功创建的库/卷。

结构迁移须先锁定基线、计划及行为对照，再按阶段验证；保留用户未提交工作，不自动commit。重构报告记录实际已执行检查、差异和未执行项；历史报告标明旧路径到新路径映射，不保留失效链接或两份相互矛盾的活动规范。
