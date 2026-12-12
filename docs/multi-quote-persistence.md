# 多计价币持久化与接口闭环

> 当前统一结论见[M2验收报告](m2-acceptance.md)：M2本地后端已验，incremental按v2规则/仓储能力声明；本页原有测量、false能力值及未完成描述保留对应历史范围，不能覆盖当前结论。查询全量内容校验与显式来源/金融审计的区别以统一报告为准。

> 后续实现状态：稀疏结果与每日查询补齐已实现，查询仍全量校验输入/存储行摘要；本文测量与行数保留当时范围，当前口径见[稀疏报告](sparse-state-query.md)。incremental仍false。

> 后续实现状态（2026-12-12）：普通追加和历史更正尾部重算已接入；本文原有检查/测量记录保留当时范围。当前规则与证据见[历史更正报告](historical-tail.md)。查询仍完整、稀疏查询待完成，incremental仍false。

> 本文保留当时验收范围；当前部署至004，普通追加与新来源契约见[追加报告](append-incremental.md)。

日期：2026-12-12 · 结论：完整回放/SQL/API/CSV通过本地后端验收 · 输入canonical：pnl-input-v1

## 1. 当前能力

统一使用pnl.New和同一个Engine。无分配策略时保持M1金融v0.3/zeng-pnl-v1、schema1和v0.4响应；配置FIXED_WEIGHT_V1后支持schema2及v0.5可选字段，stage=MULTI_QUOTE、multi_quote=true、incremental=false。默认config/rules.json仍为M1；14个REST及GET query/POST body的account_id约定保持，IDL/生成DTO/Router未改。

固定权重、完整回放与真实SQL发布、HTTP/CSV和重建已闭环，D05更新为IMPLEMENTED_AND_VERIFIED，Z14/Z15在本地后端范围PASS。这不代表检查点/增量、历史尾部、稀疏状态或最终M2–M4系统验收完成。查询当前仍读取一致快照、核验全部输入/状态并使用完整参考计算。

## 2. schema2与原子发布

| 位置 | 保存内容 |
|---|---|
| accounts.projection_rules_digest | 完整规范规则SHA-256；包括版本、资产/币对/精度、价格年龄、策略及规范权重 |
| asset_pnl.state | schema2、rules_version/digest、真实quantity/边界市值/mark、累计市场外部流及issues |
| trade_pnl.state（按symbol） | schema2、rules_version/digest、policy；实际成交base/原币quote/USDT换算/base市场诊断；分币种费用/F/PT |
| trade_pnl.state.allocated_flows | 分给本symbol的OPENING/TRANSFER_IN与TRANSFER_OUT累计数量/统计成本，独立于成交累计 |

周期开始前真实持仓仅为该次查询初始化，不写进永久累计流量。完整算例在9日边界：ETH-BTC累计流入1.5/162.5、流出0.25/35，实际成交买1/0.0065 BTC/130 USDT、卖0.5/0.00375 BTC/75 USDT。前日OPENING申报成本410分得102.5，但周期初按市场价只初始化100，所以8–9日查询Bv仍为290，不能把累计申报成本直接当周期初市值。

状态用Decimal.String完整精度；SQL中80位有效数字的分配值已验证往返和重建不变。DTO只在显示处Format(18)。资产I/O使用市场值，分配流量使用申报/重置统计成本，quote价值与base市场诊断分别保存。

```mermaid
sequenceDiagram
    participant C as HTTP/CSV
    participant S as Service
    participant D as PortfolioDomain
    participant M as MySQL Mapper
    participant P as PNL Engine
    C->>S: 严格JSON或CSV转REST
    S->>D: 统一用例
    D->>M: Update（纯内存回调）
    M->>M: 事务外核对迁移，再Begin RR并锁账户
    M->>M: 验证输入/发布状态及哈希
    M->>D: 账户一致快照
    D->>D: 核对版本/digest、幂等及完整候选
    D->>P: Project完整回放
    P-->>D: schema1或schema2精确结果
    D-->>M: 新输入与完整替换计划
    M->>M: 输入、状态、哈希/计数、版本/digest同事务提交
    M-->>S: 已提交版本与规则身份
    S-->>C: 生成DTO响应
```

每个账户内schema统一；状态版本、digest、policy、必需精确字段或全局哈希不符即拒绝。不同schema/指纹不能拼接。同版本不同规则内容在读/导入时拒绝，并且显式rebuild也拒绝RULES_VERSION_REUSED，须先提供新的rules_version。新建空账户和仅有价格的账户同样绑定规则身份。

## 3. 002迁移与规则切换

[001](../biz/infra/mapper/mysql/migrations/001_init.sql)原内容/校验和保持；[002](../biz/infra/mapper/mysql/migrations/002_rules_identity.sql)只为accounts增加可空projection_rules_digest，不改输入、旧state或data_version。新旧数据库均需显式migrate；pnl-db migrate现在输出schema_version=2。

迁移器在数据库命名锁下核对001/002的连续顺序、全部checksum和dirty；DDL失败保留dirty并拒绝自动重试/接管。业务操作先在事务外核对迁移就绪，再开始账户事务；不能让元数据一致读提前固定RR视图，造成等锁后账户与输入版本不一致。缺迁移/dirty时业务返回503，普通请求不执行DDL。

旧库002迁移后的NULL指纹明确表示未绑定，不用普通导入或重试自动补齐。先备份输入、原规则文件及数据库，控制写入窗口，再按账户显式重建。以下使用仓库v2示例，实际目标规则须经业务确认并有独立版本：

```bash
# PNL_MYSQL_DSN保持私密；HTTP进程另需PNL_OPERATOR_TOKEN
go run ./cmd/pnl-db migrate
go run ./cmd/pnl-db rebuild --account ACCOUNT_ID --rules testdata/rules/v2.json
# 对所有账户完成重建后再开放写入
PNL_RULES_FILE=testdata/rules/v2.json go run ./cmd/pnl-engine
```

仅升级工具而保持M1时，用原config/rules.json逐账户rebuild绑定原规则，仍输出schema1/M1响应。重建只更新派生结果、规则身份和发布清单，输入及data_version不变。重建可修复损坏的派生状态，但输入哈希损坏不会被重建掩盖；NULL绑定要求人工核对目标规则来源，不能把缺失身份当规则内容未变的证明。

切换期间旧规则与目标规则不匹配的账户返回503，全局/readyz在全部账户与目标配置一致前为503。重建不通过HTTP普通导入触发，没有新增HTTP维护路径。已经接收多计价币输入后，使用M1规则重建会因完整输入不合法而失败且不改已发布结果；保留兼容代码修复或按完整备份恢复，不能删除输入伪装回滚。DDL dirty恢复需核对实际结构、历史校验和及备份，不能盲目清标志。

## 4. HTTP和CSV完整契约

v2账户创建、导入及账户读meta附rules_digest/allocation_policy；全局配置在data给出规范权重/digest，全局账户列表meta仍仅request_id。原M1字段省略行为保持。symbol行提供raw_quote，asset行与totals不相加异币quote量；base_market_values独立返回诊断，未知为null+issues，不覆盖已知成交USDT金额。

[39个完整HTTP请求与预期响应](../testdata/contract/multi-quote.json)覆盖14个REST操作及资产/币对/全部/累计查询、重复、价格修订/撤回、事件修订/VOID、第三币余额不足、整批回滚、诊断与期末缺价。预期来自既有独立金融样例及显式Decimal算术，未由HTTP实际输出自动回填；只规范化已核对格式和响应头一致的request_id，其余完整JSON逐字段比较。[实际响应摘要](evidence/persistence-v2-http.json)逐例记录expected与actual的SHA。

正常完整账户的资产PNL=323，ETH-USDT/ETH-BTC交易PNL=234/99，ETH汇总333、ROI0.37；全部账户另含BTC供资桶，Bv=20900、ROI=333/20900。quote改价后ETH-BTC的PNL=86，撤回必需历史价被拒绝且版本不变；只撤回base诊断价可成功并输出诊断null，撤回期末价保留数量和已知closing，U/total为null。

CSV复用原表头/JSON payload及真实REST，先导入完整事件依赖价格，再导事件：[价格CSV](../testdata/multi-quote/multi-prices.csv)、[事件CSV](../testdata/multi-quote/multi-events.csv)。v2成功摘要和批次进度追加可选指纹/策略；M1省略。摘要描述最后确认批次；原批次提交边界保持，整份文件不承诺单事务。成功响应的指纹/策略格式不完整则客户端将末批结果标为未知，仍按原身份重试。

## 5. 实际测试与运行结果

- 原生make update/wire/check-generated、go test -race ./...、vet和cmd构建通过。统一构造和分层规范保持，无新增DTO镜像、Provider包装或空业务层。
- go test -race -tags=integration ./... -count=1 -timeout=180s通过。真实001升级、NULL绑定、新旧规则重建、同版本内容复用拒绝、空/price-only账户、新池重启、schema损坏/混合、80位精度均通过。
- 新输入在input/asset/trade/account四个SQL边界造故障全部回滚；规则重建在asset/trade/account三个边界失败也不发布部分schema/身份。两个写入/重建顺序都观察到了真实performance_schema.data_lock_waits，再验证版本/状态一致。
- 内存+TCP与MySQL+TCP的M1各107场景（104个M1及3个M3占位），每套417个HTTP请求，完整响应与旧预期匹配。原28组HTTP/5组CLI、canonical、001、IDL/生成DTO/路由均保持，SHA见[总证据](evidence/multi-quote-persistence.json)。
- 39个v2完整HTTP场景、同版本错规则的HTTP读/重复导入503、未完成迁移的业务503、真实CSV与失败批次、新池重启/重建均通过。
- 标准Dockerfile全新Compose空卷先验证M1；再只挂载v2运行规则，在真实进程切换中观察旧账户未就绪，三个旧账户显式重建保持原版本2/2/3。容器内pnl-cli真实导入、重复不增版本、重启、pnl-db重建保持版本2、拒绝不兼容M1重建、全库指纹/schema一致及日志保密均通过。非root/旧路径/缺价回归保持。

[SQL/HTTP/CSV测试](../tests/integration/multi_quote_persistence_test.go)、[迁移/规则/故障/锁测试](../biz/infra/mapper/mysql/rules_identity_integration_test.go)及[精确投影测试](../biz/domain/pnl/persistence_test.go)均在实际仓库执行。只清理本次创建的测试库、Compose卷和容器，没有对用户开发库运行迁移/重建；未自动commit。

## 6. 性能及后续工作

Go1.25.5/darwin/arm64，非race，本机专用MySQL。查询为3次中位；RSS是包含客户端、服务、驱动、生成器的同一Go测试进程累计峰值，不是独立服务器/MySQL内存：

| 规则 | 物理事件记录 | CSV/HTTP导入 | summary中位 | trade中位 | 进程峰值RSS |
|---|---:|---:|---:|---:|---:|
| M1 | 1000 | 466.966ms | 9.578ms | 10.35ms | 65.6MB |
| M1 | 10000 | 5969.85ms | 66.077ms | 69.065ms | 74.6MB |
| v2 | 1000 | 375.52ms | 10.217ms | 10.256ms | 37.1MB |
| v2 | 10000 | 4160.169ms | 77.795ms | 74.736ms | 71.6MB |

两种规则均满足原本地预算：1k/10k导入<=15/120秒、查询<=3/5秒、RSS<=512MiB。v2每账户14条schema2行、物理输入1000/10000、版本3/21与规则指纹均核对；独立现金预期PNL3993/39993通过。原多计价币1k/10k完整回放、追加100、事件/quote修订及撤价负载也复验通过。

性能复现：

```bash
go test -tags=integration,performance ./tests/integration \
  -run 'Test(M1Performance|MultiQuoteReferencePerformance|MultiQuotePersistencePerformance)$' \
  -count=1 -timeout=240s
```

原始证据：[M1性能](evidence/persistence-m1-performance.json)、[v2 SQL性能](evidence/persistence-v2-performance.json)、[参考回放](evidence/persistence-reference-performance.json)、[M1 Compose](evidence/persistence-compose-m1.json)、[v2切换](evidence/persistence-compose-v2.json)。没有以这些数字冒充最终并发SLO。当前仍全扫描/全回放，actual read/recompute counters保持null；下一步按M2计划实现可信检查点、范围读取、追加增量，再处理历史尾部及稀疏查询。
