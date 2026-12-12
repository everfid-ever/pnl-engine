# M2统一验收报告

日期：2026-12-12 · 基线提交：fd0bb3a · 规则：zeng-pnl-v1 / zeng-pnl-v2 · 结论：本地后端M2验收PASS。

多计价币、固定权重分配、第三币/PT费用、精确持久化与显式重建、检查点恢复、普通追加范围计算、历史更正尾部替换、稀疏结果及每日查询补齐均已完成。M1、输入canonical-v1和金融v0.3/zeng-pnl-v1保持。既有incremental能力字段在v2规则且实际仓储支持范围写时启用，M1与完整回放后端保持false。

该结论限定本报告的M2/本地后端范围。独立前端、Kafka/WS、Redis/ClickHouse、历史调度与批实时核对、多来源/多实例、最终并发SLO和完整冷备恢复仍须按原M3/M4/跨仓库目标完成。未执行项不计为通过。

## 验收依据与关闭条件

依据[需求R01–R13](requirements.md)、[Z01–Z40标准](acceptance-criteria.md)、[M2计划](m2-implementation-plan.md)及[来源A01–A08/D05决策](zeng-alignment.md)。D05的比例是本项目已冻结的统计归因工程决策，不声称为作者唯一指定。统一Engine仍负责全部入口，不新建计算器/Provider/镜像DTO。

| M2门槛 | 审计结果 | 核对要点 |
|---|---|---|
| 规则/口径 | PASS | 默认单币对、完整整数权重、最小单位/价值守恒、先分配后过滤、先币对后资产汇总 |
| 多quote/费用 | PASS | 原币quote数量不跨币种相加；quote-USDT与base诊断独立；base/quote/第三币费用及PT只计一次 |
| 真实余额与统计 | PASS | 实际quantity与统计holding分开；Sq>Bq不借其他桶成本；充提市场价值与申报成本分开 |
| 持久化/迁移 | PASS | 001–004、schema2、规则指纹、同版本改规则拒绝；显式重建保持输入/版本 |
| 可信恢复 | PASS | 完整Decimal80、数量/分配/成交/费用/链接/价格来源、账户/规则/schema/游标/覆盖/链校验；坏点明确回退 |
| 普通追加 | PASS | 批次身份/最近点与必要尾部真实范围读取，不全读旧事件正文；跨日实际读算/写量与参考一致 |
| 历史更正 | PASS | 时间移动、VOID/重新生效、币对/费币、价格修订/撤回；最早新旧依赖边界及原子尾部删除/替换 |
| 稀疏/查询 | PASS | 变化才存、初始维度保留、每个查询日重新估值、未知链接不自动修复，旧密集格式与新稀疏格式均兼容 |
| 事务/并发 | PASS | 单账户锁/RR、各写边界故障/取消、提交丢响应重试；同一查询跨并发历史提交仍保持一个版本 |
| M1/API/CSV | PASS | 两套M1完整契约、39个v2完整响应、真实CSV/HTTP和默认配置保持；唯一允许的当前协议差异是v2能力布尔值 |
| 规模/运行 | PASS | 冻结1k/10k和365日稀疏负载、精确差分、RSS/时间预算、标准Dockerfile新环境及MySQL/应用重启 |

## 查询全量校验的准确边界

原技术方案曾用“M2请求必须范围读取”统称所有请求。本次明确：范围增量写入受该硬约束；正常查询为了保留现有损坏检测仍读取全量内容。冻结Z30要求真实范围追加、变化才存、最近状态和无交易日估值补齐，并没有将所有查询SQL必须只访问窗口作为单独通过条件。原始输入SQL范围读查询尚未实现，继续作为明确后续性能事项，不以本报告声称完成。该决定已同步需求/技术方案/计划与D12工程记录，未改变金融公式或删去最终性能目标。

| 路径 | 读取/验证范围 | 金融计算范围 | 不包含的保证 |
|---|---|---|---|
| M1查询/写入 | 原全部输入/结果及全局摘要 | 原完整回放 | 不能称为M2范围优化 |
| v2普通追加 | 相关身份、可信最近头/直接前点、T后有效输入及新增记录 | 从T恢复，累计必要尾部/新完成日 | 未读历史的外部损坏不承诺即时发现 |
| v2历史更正 | 安全点至当前头的旧链、相应输入范围、相关身份 | 原子替换受影响尾部；无安全点完整回退 | 不保证每笔都只处理新传入记录 |
| v2稀疏查询 | 一个RR内全部事件/价格与已存资产/交易行 | 最近数量状态至请求所需边界，逐日新估值/期间统计 | 不是原始输入SQL范围读，也不是完整金融复算 |
| Ready/重复 | 原全部输入/结果的内容校验；Ready逐账户执行 | 不据此做完整历史金融差分；重复不发布/修复 | 不是恒定成本健康检查/来源链审计 |
| verify-recovery | 全部权威输入及检查点，按物理版本重建来源覆盖 | 完整参考与实际存储恢复状态/尾部精确对照 | 只读，不修复；不能仅凭verified=true判断恢复可信 |
| rebuild | 同锁读取权威输入，明确绕过坏派生行 | 完整重算并原子发布 | 不修改输入身份/数据版本，不还原外部篡改的原始记录履历 |

有效查询的“全量”指记录覆盖，实际检查是：

- 输入规范哈希、数量与0<data_version<=账户版本。canonical绑定账户、身份、修订、业务时间及载荷，不包含created_at和发布data_version。
- 投影规则/schema、行日期/数量等元数据、逐行摘要与发布清单；M1另保留旧全局投影SHA。
- 单一RR视图保证账户头、输入、结果来自同一版本。最新修订选择后排除VOID，金融计算沿原Engine执行。

它不重建INPUT_CHAIN_V1、不逐点验证可选检查点，也不重放整个历史核对财务语义。若仅将输入发布版本改为另一个合法范围值，canonical内容哈希不变；显式来源审计会拒绝不再匹配的检查点覆盖。摘要是完整性校验，不是防数据库写权限持有者伪造全部元数据的认证机制。

新增真实驱动Rows.Next计数证明：查询12月8日至9日的样例实际读取7事件（含7日OPENING）、13价格、12资产状态、9交易状态、0检查点；金融起点为8日零点。以上是返回/解码记录数，不是ROWS_EXAMINED。窗口前输入/结果损坏仍被查询拒绝；坏检查点不影响正常PNL查询。并发测试中读版本2后暂停，历史更正提交版本3，原查询仍返回323/版本2，下一次返回324/版本3。

## 审计发现与修复

| 编号 | 发现 | 处理/证据 |
|---|---|---|
| F01 | v2验证逐行/发布摘要后仍计算不会使用的M1全局投影SHA | 仅M1再计算旧全局SHA；v2内容覆盖不减少，原损坏检测/JSON/性能回归保持 |
| F02 | incremental一直默认false，缺少规则/实际后端能力的明确判定 | 增加共享Domain能力方法，Service填写已有生成布尔字段；仅v2+范围写仓储为true，M1/内存参考/序列化后端false |
| F03 | “全量审计”“恢复验证”容易被解释为查询已验证来源链及全部金融状态 | 以真实读取、窗口外损坏和来源版本故障测试明确两种边界；细分verified/full_replay/rejected解释 |
| F04 | 独立局部报告缺少同一账户跨追加、作废、重新生效、跨日及行情缺口的组合证据 | 新增完整生命周期差分：混合quote及四种费币、PT、VOID/重激活/移日、改quote价/撤诊断价、新日、无交易日后恢复报价；每步验证持久状态/可信恢复及多个查询起点 |
| F05 | 活动文档同时存在“未实现/仍false”和“局部已实现”，无法直接判断当前阶段 | 统一当前R/A/Z状态与能力定义；历史报告保留原数据/当时flag，不自动改写历史证据 |

特别地，verify-recovery返回verified=true且full_replay=true时，只能说明原始内容可完整回放，不能当作可信检查点续算通过。对发布版本分组的故障注入，本次查询仍得到正确期间PNL323；维护输出明确拒绝INPUT_COVERAGE并完整回退。可信恢复需同时核对full_replay=false、recovered_from及rejected；正常M1本来就走参考回放。

## incremental启用决策

判断：本报告M2门槛全部通过后，可以启用已有能力声明。实现条件为`rules.TradeAllocation != nil && storage implements IAppendRepository`，当前真实MySQL适配器已通过范围/尾部/事务验收；纯完整回放后端不满足该条件。M1仍false。

该布尔值声明已支持的写入策略，不是算法开关。实际写入原本已按规则/仓储/输入边界选择append、tail_replay、full_replay或duplicate；启用声明不强迫不安全输入走增量，不绕过迁移/规则/余额校验。配置能力与账户就绪分别判断，capability=true时仍可能因旧账户未重建或迁移不就绪而503。没有新增IDL字段、生成DTO、路由、参数或环境开关。

唯一有意变化：实际v2增量仓储的/config/get响应data.capabilities.incremental从false变true。原M1完整JSON、全部金融字段、规则digest、canonical与001–004保持。无真实增量仓储的历史序列化fixture仍false；它不代表当前MySQL运行结果。JSON变化由结构化差异白名单单独核对，不用实际输出重写金融golden。

## 逐项核对与运行证据

Z01–Z40逐项核对：31项在明确列出的M2/继承后端范围PASS，9项NOT_RUN。该计数不表示31项的M3/M4子范围全部关闭，更不以通过率替代必验项。Z01/Z21/Z23/Z28/Z39的后续子目标继续保留。机器可核对清单见[m2-criteria.json](evidence/m2-criteria.json)。

| 标准 | 结果及范围 | 核对结论 | 代表性依据/测试 |
|---|---|---|---|
| Z01 | PASS（M2范围） | R/A/D来源、金融版本、接口与实现映射；A06–A08继续保留后续目标 | [依据](zeng-alignment.md) |
| Z02 | PASS（继承M0/M1） | 周期聚合及买卖交错独立预期保持 | [依据](../biz/domain/pnl/analyze_test.go)；`TestTradeAggregateGoldenCases` |
| Z03 | PASS（继承并扩展） | 费用不资本化、独立扣除一次，PT为子集 | [依据](../biz/domain/pnl/multi_quote_test.go)；`TestMultiQuoteHistoricalDependencies` |
| Z04 | PASS（继承并扩展） | 充提统计与市值流量独立，撤必需价拒绝 | [依据](../biz/infra/mapper/mysql/tail_integration_test.go)；`TestHistoricalTailRequiredPriceAndBalanceErrorsAreAtomic` |
| Z05 | PASS（继承并扩展） | OPENING申报价值与账户外部市值不同 | [依据](../biz/domain/pnl/multi_quote_test.go)；`TestMultiQuoteRevisionsAndBoundaries` |
| Z06 | PASS（继承并扩展） | 按查询期初持仓/估值分配，过滤不重分配 | [依据](../biz/domain/pnl/multi_quote_test.go)；`TestD05AllocationExamples` |
| Z07 | PASS（继承M1） | 单资产不扣J，账户汇总符合固定G | [依据](../tests/integration/m1_contract_test.go)；`TestM1APIContractsMySQL` |
| Z08 | PASS（M2扩展） | 无交易日完整输出，稀疏状态不省略查询日 | [依据](../tests/integration/sparse_integration_test.go)；`TestSparseCSVHTTPDailyValuationAndGapLinkContract` |
| Z09 | PASS（M2扩展） | 原日链接公式；缺价后不自动修复同窗口累计率 | [依据](../biz/domain/pnl/sparse_test.go)；`TestSparseDailyFillRevaluesEveryBoundaryAndPreservesUnknownLinks` |
| Z10 | PASS（继承并扩展） | 0与null、零分母与缺价分别保持 | [依据](../biz/domain/pnl/analyze_test.go)；`TestOpeningTransfersAndZeroCost` |
| Z11 | PASS（继承并扩展） | ROI/摊薄/统计holding及先币对后资产聚合 | [依据](../biz/domain/pnl/multi_quote_test.go)；`TestMultiQuoteD05CompleteAccount` |
| Z12 | PASS（继承并扩展） | BTC独立基准，缺价原因完整 | [依据](../tests/integration/sparse_integration_test.go)；`TestSparseCSVHTTPDailyValuationAndGapLinkContract` |
| Z13 | PASS（继承并扩展） | 实际数量/估值/占比与完整参考一致 | [依据](../tests/integration/multi_quote_persistence_test.go)；`TestMultiQuoteHTTPMySQLContractsAndCSV` |
| Z14 | PASS（M2核心） | 固定权重守恒、最小单位、原币/换算/诊断、过滤与归集 | [依据](../biz/domain/pnl/multi_quote_test.go)；`TestD05AllocationExamples` |
| Z15 | PASS（M2核心） | base/quote/第三币费用、PT、余额与独立估值 | [依据](../biz/domain/pnl/multi_quote_test.go)；`TestMixedCurrencyWalletConservation` |
| Z16 | PASS（M2扩展） | UTC微秒、半开事件、<=价格及300/900s多1us边界 | [依据](../biz/domain/pnl/sparse_test.go)；`TestM2AuditSparsePriceAgesAtOneMicrosecondResolution` |
| Z17 | PASS（M2核心） | 已知数量、0仓、陈旧价、缺价链接及新窗口重算 | [依据](../biz/domain/pnl/sparse_test.go)；`TestSparseDailyFillRevaluesEveryBoundaryAndPreservesUnknownLinks` |
| Z18 | PASS（M2扩展） | 最高修订后排除VOID，移动/重新生效及价格撤销 | [依据](../biz/infra/mapper/mysql/m2_audit_integration_test.go)；`TestM2AuditSparseStateRoundTripMatchesReferenceAfterMixedCorrections` |
| Z19 | PASS（M2扩展） | 原canonical、幂等/版本、重复不修复不采用 | [依据](../biz/infra/mapper/mysql/sparse_integration_test.go)；`TestSparseAdoptionKeepsDenseCompatibilityAndRequiresPublication` |
| Z20 | PASS（M2扩展） | 事务、各写边界失败、取消、未知提交重试保持原子性 | [依据](../biz/infra/mapper/mysql/tail_integration_test.go)；`TestHistoricalTailDeletionPublicationAndCancellationRollBack` |
| Z21 | PASS（M2单进程/真实SQL） | 并发修订与账户锁/隔离；跨实例部分M4另验 | [依据](../biz/infra/mapper/mysql/tail_integration_test.go)；`TestHistoricalTailSerializesWithAppendAndRetriesUnknownCommit` |
| Z22 | PASS（M2扩展） | 读v2暂停、历史提交v3后仍读v2，下次v3；规则/分页保留 | [依据](../biz/infra/mapper/mysql/m2_audit_integration_test.go)；`TestM2AuditSparseQueryKeepsOneVersionAcrossConcurrentHistoricalCommit` |
| Z23 | PASS（M2保护配置） | 默认保护值/物理修订/投影/检查点预算保持；最终规模M4另验 | [依据](../biz/domain/portfolio/service_test.go)；`TestRecordAndProjectionLimitsAllowPureRetries` |
| Z24 | PASS（M2兼容） | 严格JSON、金额字符串/精度/错误、Decimal80及显示边界 | [依据](../biz/domain/portfolio/canonical_test.go)；`TestCanonicalV1IndependentBytesAndHashes` |
| Z25 | PASS（M2兼容） | 14REST、未启用stream、默认/显式窗口与完整JSON | [依据](../tests/integration/multi_quote_persistence_test.go)；`TestMultiQuoteHTTPMySQLContractsAndCSV` |
| Z26 | PASS（M2兼容） | 真实CSV经REST，行号/批次/重试/失败原子性保持 | [依据](../tests/integration/csv_integration_test.go)；`TestCSVRealHTTPRetryCorrectionAndBatchFailure` |
| Z27 | NOT_RUN（跨仓库页面） | 后端JSON/版本契约已验；独立前端展示及联调不在M2验收内 | [依据](frontend-design.md) |
| Z28 | PASS（M2启动部分） | 全新Compose/认证/就绪/缺价与规则切换；M3依赖另验 | [依据](evidence/m2-compose-m1.json) |
| Z29 | PASS（M2扩展） | schema2、80位SQL状态、重建/重启及两类结果 | [依据](../biz/infra/mapper/mysql/append_integration_test.go)；`TestExactAllocatedFlowsSurviveAppendAndHistoricalSQLContinuation` |
| Z30 | PASS（M2核心） | 真实范围写、可信恢复、稀疏状态、最近数量与每日估值；查询全量摘要边界明确 | [依据](../tests/integration/sparse_performance_test.go)；`TestSparseQuietYearPerformance` |
| Z31 | PASS（M2核心） | 历史日期/币对/费币/VOID/行情修订撤回，原子尾部替换与参考一致 | [依据](../biz/infra/mapper/mysql/tail_integration_test.go)；`TestHistoricalTailRevisionsMatchIndependentFinancialAndFullReference` |
| Z32 | NOT_RUN（M3） | Kafka提交/重复/分区消费尚未实现，保持目标 | [依据](m2-implementation-plan.md) |
| Z33 | NOT_RUN（M3） | WS提交后通知和断线恢复尚未实现，保持目标 | [依据](m2-implementation-plan.md) |
| Z34 | NOT_RUN（M3） | Redis/ClickHouse一致/降级未实现，保持目标 | [依据](m2-implementation-plan.md) |
| Z35 | NOT_RUN（M3） | 历史作业/调度/实时核对未实现，保持目标 | [依据](m2-implementation-plan.md) |
| Z36 | NOT_RUN（M4） | 至少两个Go实例/共享发布/网关未验，保持目标 | [依据](acceptance-criteria.md) |
| Z37 | NOT_RUN（M4） | 多来源映射、身份归并策略未验，保持目标 | [依据](acceptance-criteria.md) |
| Z38 | NOT_RUN（M4） | 最终运行指标和故障演练未验，保持目标 | [依据](acceptance-criteria.md) |
| Z39 | PASS（M2本地负载） | 1k/10k、追加/历史更正、365日稀疏查询预算；最终吞吐并发M4另验 | [依据](evidence/m2-performance-sparse.json) |
| Z40 | NOT_RUN（M4完整备份恢复） | 本轮已验全新Compose/进程及MySQL重启/重建；完整冷备异库恢复等最终步骤仍待M4 | [依据](acceptance-criteria.md) |

### 需求与来源追踪

| 需求 | M2核对结果 | 对应标准/来源 |
|---|---|---|
| R01 账户与隔离 | 继承后端PASS；当前单进程/数据库事务，不代替跨实例最终验收 | Z21–Z25；A01 |
| R02 输入及纠错 | PASS；普通追加/历史修订/VOID/价格更正及撤回 | Z16/Z18–Z20/Z31；A03/A05 |
| R03 日/期间资产收益 | PASS；稀疏存储仍逐日估值和链接 | Z07–Z10/Z17；A01 |
| R04 交易统计 | PASS；按symbol计算再汇总，ROI/摊薄成本与查询窗口保持 | Z02/Z06/Z11/Z14；A02 |
| R05 期初及充提 | PASS；固定权重统计归因、真实数量/外部市值分开 | Z04–Z06/Z14；A03 |
| R06 多币种/费用 | PASS；base/quote/第三币/PT、实际余额守恒 | Z03/Z14/Z15；A02 |
| R07 BTC/占比/前端输出 | 后端PASS；独立前端页面与联调NOT_RUN | Z12/Z13/Z25/Z27；A04/D10 |
| R08 幂等/修订/原子/版本 | M2后端PASS；多实例部分留M4 | Z18–Z24；A05/A08 |
| R09 两类结果/累计/历史重算 | PASS；精确持久状态、可信恢复、真实范围写及稀疏补齐 | Z29–Z31；A05 |
| R10 实时/缓存/数仓 | NOT_RUN，M3 | Z32–Z34；A06 |
| R11 批计算/调度/核对 | NOT_RUN，M3/M4 | Z35/Z40；A07 |
| R12 多来源/多实例/运行 | NOT_RUN，M4 | Z36–Z38；A08 |
| R13 CSV/运行/恢复 | M2 CSV、新环境、重启、显式重建PASS；完整冷备异库恢复仍NOT_RUN | Z26/Z28/Z39/Z40；A05/A08 |

A01–A04对应后端金融及指标输出通过；A05的M2累计/最近状态/增量及历史尾部通过。A06–A08不因本次后端验收被删除或标记完成。D05已冻结的工程解释继续保留，D12/D13分别记录查询校验与能力声明，均不改变作者金融公式。

### 最终实际仓库运行记录

基线fd0bb3a，本轮未自动提交，实际源码位于`/Users/everfid/pnl-engine`；[兼容证据](evidence/m2-compatibility.json)记录变更Go源码SHA256及冻结文件，避免将基线commit误认作本轮未提交实现。工具链Go1.25.5/darwin-arm64、MySQL8.4.7、Hertz0.9.7、thriftgo0.4.3、Wire0.7.0。最终检查在实际仓库运行；中间候选树结果不代替最终结果。

| 检查 | 实际结果 | 证据 |
|---|---|---|
| make update / make wire / make check-generated | 全部PASS；真实工具生成后无DTO/Router/Wire变化 | [检查记录](evidence/m2-checks.json) |
| go test -race ./... / go vet ./... / go build ./cmd/... | 全部PASS；包含分层架构与新微秒边界/后端能力测试 | [检查记录](evidence/m2-checks.json) |
| 两包真实MySQL竞态集成 | 669测试/子测试、74顶层测试，0失败 | [命令/包结果/新增测试清单](evidence/m2-integration.json) |
| M1完整HTTP JSON | 内存、真实MySQL各107例；两次均与本轮前固定完整请求/响应摘要一致 | [兼容记录](evidence/m2-compatibility.json)、[M1完整JSON来源](m1-api-acceptance.md) |
| v2真实SQL/HTTP/CSV | 39例完整响应与预期一致；仅config.incremental允许差异 | [兼容记录](evidence/m2-compatibility.json)、[完整请求/响应](../testdata/contract/multi-quote.json) |
| 全部原性能门槛 | M1/参考/v2持久化/追加/历史HTTP/历史SQL/365日稀疏全部PASS | 下表及对应原始JSON |
| 全新实际Dockerfile Compose | M1、v2规则切换/旧账户503→显式重建、恢复、追加、历史、稀疏、重启/重建全部PASS | [检查记录](evidence/m2-checks.json)、下述运行证据 |
| 资源清理 | 专用MySQL与本轮Compose容器/卷已移除且核查剩余0；未操作用户开发数据库 | [清理记录](evidence/m2-checks.json) |

77个冻结文件逐字节保持：IDL/生成DTO/Router、原testdata（唯一批准的现有能力布尔值除外）、001–004、canonical-v1、依赖与生成配置等。金融golden未由实际输出重写；M1两套完整JSON与本轮前摘要再次一致。v2 fixture的结构化差异严格仅`/cases/2/response/body/data/capabilities/incremental: false→true`。无新增迁移/路由/DTO字段。能力的完整请求/响应见[能力JSON](examples/m2-capability.json)。

### 规模与性能复核

| 历史物理事件 | 稀疏/密集结果行 | 日检查点 | 输出天数 | HTTP三次中位ms | 进程累计峰值MiB |
|---:|---:|---:|---:|---:|---:|
| 1,000 | 20 / 2569 | 367 | 365 | 34.927 | 73.31 |
| 10,000 | 20 / 2569 | 367 | 365 | 86.259 | 75.06 |

[原始测量及预算](evidence/m2-performance-sparse.json)：每次查询≤5000ms、累计峰值≤512MiB。20行是结果状态，367个每日检查点另计；不能把省结果行描述成检查点也稀疏。金融恢复点后有效事件为0，不代表原始SQL读取为0。查询全量内容校验仍O(历史)，本地10k表现不代替最终大规模/并发SLO。

| 负载 | 本轮核对 | 原始证据 |
|---|---|---|
| M1 1k/10k CSV→HTTP→MySQL | 导入/重试、查询、完整参考与RSS均在冻结预算内 | [M1](evidence/m2-performance-m1.json) |
| v2独立参考/真实持久化 | 1k/10k完整、追加参考、更正/撤价，独立金额与完整JSON保持 | [参考](evidence/m2-performance-reference.json)、[SQL/HTTP](evidence/m2-performance-multi-quote.json) |
| 普通追加100条/新日 | 不重读旧事件前缀；最多2个检查点、新日100事件/1边界/3资产+3交易行，≤3s/512MiB；每步精确参考一致 | [追加计数/EXPLAIN/时延](evidence/m2-performance-append.json) |
| 1日历史更正HTTP | 1k/10k三次修订，中位20.881/86.491ms，在2s/5s预算内 | [HTTP](evidence/m2-performance-tail-http.json) |
| 10日历史后半更正 | 只重算受影响5日、保留前缀字节；500/5000事件，20资产+15交易行；事件价/quote价/VOID及必需价撤回原子拒绝通过 | [真实SQL范围/计划](evidence/m2-performance-tail-sql.json) |

追加/尾部使用测试2万条限额以容纳10k+后续修订，生产默认1万不变。返回/解码计数与EXPLAIN ANALYZE分别保留，不以估算或内部计数冒充ROWS_EXAMINED。RSS为整个测试进程累计峰值，包含驱动/HTTP/fixture/参考；上述单机负载不代表生产容量承诺。

### 标准镜像部署闭环

[M1](evidence/m2-compose-m1.json)验证14个操作、认证、CSV及版本/修订；[v2](evidence/m2-compose-v2.json)验证旧账户阻断、同版本显式重建、CSV重复与PNL323/ETH-BTC99/ETH归集333；[恢复](evidence/m2-compose-recovery.json)验证跨重启可信续算；[追加](evidence/m2-compose-append.json)验证版本4及旧结果不重写；[历史更正](evidence/m2-compose-history.json)验证版本5、PNL324及安全前缀；[稀疏](evidence/m2-compose-sparse.json)验证实际UTC日下26/84行、五天完整输出、PNL50、日PNL[10,null,null,null,10]、同窗口累计率null和独立后续窗口0.04。查询只读、重复版本不变，MySQL/应用重启与显式重建保持金融结果及版本，日志无凭据。

Compose只覆盖部署/运行闭环，不代替固定时钟下的全部金融契约和故障测试；全部并行证据共同支持M2签收。测试容器/卷已经清理，报告不依赖保留运行中的演示服务。

## 签收结论与剩余事项

本轮未发现需要改变金融口径、数据模型或API金融字段的阻断问题。已修复冗余摘要计算，补齐组合、并发、读取边界、损坏及精确时限证据，并统一文档。M2本地后端验收PASS，v2+实际范围写仓储可以启用incremental能力声明，代码已按该条件填写现有字段；默认M1和完整回放后端仍false。

后续明确保留：查询原始输入SQL范围读取优化，以及独立前端/M3/M4实际能力和最终并发/备份恢复验收。查询优化必须单独说明如何维持窗口外损坏检测/可信来源边界，不能通过删除完整性校验隐式提速。任何未来规则、持久格式或输出变化应重新执行关联金融、恢复、事务、完整JSON和规模门槛；本报告不提前豁免这些项目。

