# 多计价币规则与接口契约

> 当前统一结论见[M2验收报告](m2-acceptance.md)：M2本地后端已验，incremental按v2规则/仓储能力声明；本页原有测量、false能力值及未完成描述保留对应历史范围，不能覆盖当前结论。查询全量内容校验与显式来源/金融审计的区别以统一报告为准。

日期：2026-12-12 · 契约修订：HTTP v0.5（增量定义） · 运行能力：M1兼容 + v2完整回放、检查点、追加与历史尾部

## 1. 生效范围

规则解析/校验、完整规则指纹、生成DTO、schema2、002迁移、显式重建及HTTP/CSV均已实现，验证见[持久化与接口报告](multi-quote-persistence.md)。v0.5仅是协议修订号；14个REST、路径和query/body账户载体保持。缺省生产config仍为zeng-pnl-v1/schema1/M1_P07，M1字段集合和金额保持；v2策略配置输出stage=MULTI_QUOTE、multi_quote=true，incremental=false。

统一使用pnl.New。运行前显式migrate至004，旧账户NULL指纹须人工核对规则并显式rebuild；跨规则或同版本改内容不可直接读取/导入。D05为IMPLEMENTED_AND_VERIFIED（完整回放/SQL/API/CSV），检查点、普通追加和历史尾部重算已实现，稀疏查询及整体验收待完成。

## 2. 规则契约

完整示例见[规则文件](../testdata/rules/v2.json)。trade_allocation含policy和weights_by_base，两个键都必须提供；policy精确为FIXED_WEIGHT_V1。按已配置symbol的base分组：

| 条件 | 校验/规范化 |
|---|---|
| 单个base币对，未列该base权重 | 规范化为该symbol权重1 |
| 单个base币对，显式给权重 | 必须列全，整数1–1000000000 |
| 多个base币对 | 必须显式列全，包括权重为0的symbol；每项0–1000000000，至少一项正数 |
| 错base、未知symbol、缺项、多项、全0、负数或越界 | 拒绝 |
| JSON重复键、未知键、null、字符串权重、小数或指数数字 | 拒绝 |

资产数量精度及symbol价格/结算精度沿用0–18，资产上限100，价格年龄为正且不溢出time.Duration。base/quote必须已配置且互不相同，symbol必须为BASE-QUOTE；USDT不可作base，BTC仍必须配置以支持基准。v2允许资产只作quote或费用币，不强制每个非USDT资产都有base币对。全局固定权重适用于全部账户，没有事件覆盖。

旧规则缺省trade_allocation，既有合法自定义版本仍可用于M1；保留zeng-pnl-v1给旧规则，zeng-pnl-v2必须带新策略，旧版本不能承载新权重。权重对应D05的统计归因，完整参考计算现已按该规则执行数量最小单位分配及金融计算，schema2已按相同分配规则持久化。

## 3. 规则身份

`pnl.RulesDigest`先校验，再深拷贝并补齐单币对默认权重。将以下结构用Go encoding/json紧凑编码，不带换行，计算SHA-256，输出64字符小写hex：

```text
{"format":"pnl-rules-v1","rules":<normalized Rules>}
```

结构字段顺序冻结为：format、rules；Rules内部依次rules_version、assets、symbols、price_max_age_seconds、daily_price_max_age_seconds、trade_allocation（v1省略）。AssetRules只有quantity_scale；SymbolRules依次base、quote、price_scale、settlement_scale；TradeAllocation依次policy、weights_by_base；所有map键按encoding/json排序。数字均十进制整数。确切字节见[规范内容](../testdata/rules/v2-canonical.json)，独立摘要见[SHA-256](../testdata/rules/v2.sha256)。改变格式须另起format版本。

指纹包含版本、完整资产/币对/精度、两类价格年龄、policy与完整权重。字段/map输入顺序不影响结果；省略单币对权重和显式1等价。保留权重整数原值，3:1与6:2即使比例相同也视为规则内容变化，不做公约数化简。任何内容变化都要求新rules_version和显式重建。

`CheckRulesIdentity`核对给定的版本与digest，缺失、大小写不同、改权重/精度/年龄或版本都拒绝。这是纯校验函数；运行时由账户projection_rules_digest、schema2逐行指纹、Domain就绪检查和显式重建共同落实跨重启绑定，证据见持久化报告。

## 4. REST新增字段

均为现有业务Thrift中新增的optional字段，原field id及类型不变；使用原生hz/thriftgo生成，没有手写DTO。没有新增接口或更改请求/CSV格式。

| 位置 | 新字段 | v1行为 | v2目标含义 |
|---|---|---|---|
| /config/get的data | rules_digest | 省略 | 完整规范规则SHA-256 |
| 同上 | trade_allocation | 省略 | policy及补齐唯一币对默认1的完整weights_by_base |
| 账户分析响应meta | rules_digest、allocation_policy | 省略 | 已发布规则内容与分配策略；与账户一致快照的发布身份绑定 |
| TradePNL的symbol行 | raw_quote | 省略 | asset、buy_amount、sell_amount，仅该symbol的实际成交原币quote数量 |
| TradePNL | base_market_values | 省略 | buy_value_usdt、sell_value_usdt、issues，纯成交gross base量按事件市场价估值 |

raw_quote不含期初、OPENING、充提或费用，不因base过滤重分配；asset行及totals省略，不能跨不同quote相加。base_market_values在symbol、同base资产汇总和totals可输出；含未知值的相关方向为null并汇集issues，0笔该方向成交为字符串0。它是市场诊断，不替换quote换算的成交USDT值，也不含分配流量；相关缺价不把已知的成交quote价值变成未知。

原total_buy_value_usdt/total_sell_value_usdt仍为该统计范围含期初/充提的Bv/Sv。新金额仍为字符串，展示用Decimal.Format(18)。v1整个可选对象缺席；v2对象存在但估值未知时内部键显式null，issues始终数组。该区别由go.tag及完整JSON/Thrift往返测试固定。

[完整响应样例](../testdata/contract/p081.json)含配置、ETH-BTC行、诊断缺价及资产行。它们用于验证Controller/PostProcess、生成DTO和Thrift序列化；AnalysisService在测试中使用fixture替身，不代表v2交易已被生产计算器算出。完整账户离线输入和独立预期已补齐，见[计算报告](multi-quote-reference.md)；真正v2 Service/SQL/CSV闭环及39个完整响应现已在[报告](multi-quote-persistence.md)验证。原M1的28组HTTP、5组CLI和107场景预期不改写。

## 5. schema2结构

[完整状态样例](../testdata/contract/p081-state.json)约束状态JSON形状，不代表已落库。AssetState新增rules_digest；TradeState新增rules_digest、allocation_policy和allocated_flows：

| allocated_flows字段 | 含义 |
|---|---|
| cum_in_base_amount、cum_in_value_usdt | 从分析起点累计分给本symbol的OPENING及TRANSFER_IN数量/价值 |
| cum_out_base_amount、cum_out_value_usdt | 累计分给本symbol的TRANSFER_OUT数量/价值 |

原cum_buy/cum_sell字段仅存实际成交，quote_amount保留各symbol原币，quote_value为USDT换算，base_value为独立诊断。按周期取累计差后，再加入一次周期初真实持仓的D05分配；周期初不写入累计流量，避免每日重复初始化。状态数值用Decimal.String精确字符串，禁止由18位显示值恢复。

schema2要求正确版本/digest，TradeState还要求固定policy和完整allocated_flows；读取/发布已实现：v1继续生成schema1并省略新增字段，v2生成schema2。Mapper可验证两种格式，账户内禁止混合，Domain再按当前规则核对预期schema与指纹；schema1混入v2身份/流量仍拒绝。002新增账户指纹，003检查点表和004范围/发布元数据现已实现，见[恢复报告](checkpoint-recovery.md)与[历史更正](historical-tail.md)。

## 6. 负载冻结与后续预算

[负载清单](../testdata/performance/p081-workloads.json)冻结1k/10k物理事件、追加100条、中段事件修订及v2 quote价格更正/撤回。当前可执行M1全回放生成器在tests/integration/p081_baseline_integration_test.go，复用原性能数据生成器；生产M1仍限10000记录，10100的基线只在无仓储限额的纯计算器测量，不扩大API保护配置。

本次基线及原M1预算见[P08.1报告](p081-report.md)。读取记录/重算边界暂为null：输入数组长度不是SQL读取计数，M1没有增量或尾部重算。quote价格更正/撤回现已完成v2纯完整回放测量，见[计算报告](multi-quote-reference.md)，实际SQL范围读取和增量边界计数现见[追加报告](append-incremental.md)及[历史更正报告](historical-tail.md)。

优化前固定P09/P10本机单账户预算：1k/10k历史下追加100条的SQL+HTTP中位耗时分别<=1000/2000ms，中段修订<=2000/5000ms，进程峰值RSS<=512MiB；3次测量、同机同版本、非race。普通追加在可信检查点前旧事件读取数及旧边界重算数必须为0；读取/重算计数必须来自实际范围查询/计算器，不能用估算值替代。缺点/损坏时的显式全回放单独报告。原M1预算继续保持，最终M4 SLO另验。
