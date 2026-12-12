# pnl-engine 需求文档

版本：v0.4（需求设计） · 日期：2026-12-11 · 状态：M1运行金融v0.3不变；D05设计已澄清；M2–M4实现及最终签收未完成

## 1. 产品目标与依据

使用Go实现与Zeng现货PNL文档最终对齐的分析后端。通过API提供账户/资产维度和交易维度的日级、累计及期间指标，用户在独立前端查看；最终具备批量与实时输入、持久化结果、增量计算、通知和多实例能力。

[对齐基线](zeng-alignment.md)给出来源索引、解释决策和待关闭项；公式以本文件展开的基线为准。当前有M0–M1后端范围的纯计算、CLI/CSV和Service/MySQL/HTTP；本仓库不托管页面。阶段证据见[M0](m0-report.md)、[P04](p04-report.md)、[P05](p05-report.md)、[P06](p06-report.md)及[P07/M1报告](p07-report.md)；M2–M4与最终签收尚未完成。M0–M4是实现顺序，M1业务演示不能代替最终完成。

## 2. 范围与需求编号

| ID | 最终要求 | 主要阶段 |
|---|---|---|
| R01 | 分析账户、资产配置、账户隔离和查询元数据 | M1 |
| R02 | 成交、期初、充提、行情输入及可追踪纠错 | M1/M2 |
| R03 | 账户/单资产日与期间金额、日收益率和累计收益率 | M0/M1 |
| R04 | 币对、基础资产、全部币对的交易统计PNL、ROI、摊薄成本 | M0–M2 |
| R05 | 期初与转入计入统计买入，转出计入统计卖出 | M0/M1 |
| R06 | 手续费分币种数量、USDT估值及PT类别子集；支持多计价币 | M1/M2 |
| R07 | BTC基准、资产估值占比、独立前端所需完整指标与版本/时间元数据 | M1 |
| R08 | 输入幂等、不可变修订、批次原子性及版本一致性 | M1–M4 |
| R09 | 资产和交易结果持久化、累计状态、增量及历史更正重算 | M1/M2 |
| R10 | Kafka实时输入、WebSocket通知、Redis和ClickHouse适配 | M3 |
| R11 | 历史批计算、调度、批实时结果核对和恢复 | M3/M4 |
| R12 | 多来源、多实例、负载均衡和可观测运行 | M4 |
| R13 | CSV、样例、新环境运行、备份恢复及可复现验收 | M1–M4 |

按用户明确的D10边界，独立前端由用户另行实现，本仓库交付后端API、CSV和Compose。页面交互、图形和前端部署见[前端设计](frontend-design.md)，不作为已完成的后端页面能力；整体联调另验。金融、增量、实时通知和最终运行目标不变。

不承担撮合、下单、真实资产转账或私钥管理。USDT是系统估值单位，按1计值。内部划转按分析账户边界视为入/出账；系统记录其成本/估值，不执行转账。实时接入前不要求交易所真实账户，最终多来源适配可由可重放的模拟源证明协议能力，并明确哪些真实源已接入。

M1支持BASE/USDT，M2扩展已配置的非USDT BASE/QUOTE及手续费资产；D05设计按[固定权重决策](d05-multi-quote-allocation.md)已澄清，多计价币按已通过的完整回放/持久化/接口验收启用，增量仍待实现。P08.1已实现[规则与增量契约](m2-contract.md)，完整参考计算和[持久化/接口闭环](multi-quote-persistence.md)已实现；M1的zeng-pnl-v1/HTTP v0.4响应及输入canonical保持，部署包含002账户规则指纹与003派生检查点迁移；M2目标规则为zeng-pnl-v2，步骤见[M2计划](m2-implementation-plan.md)。M1默认最多100账户、100资产，每账户10000事件/100000价格修订，单批500事件/1000价格、2MiB正文、366日查询、每账户两类结果合计100000行；这是初期保护配置，不是最终规模目标。结果行数上限在P04按完整重算路径补充，包含初始UTC边界；超限明确拒绝且不提交，不用查询366日上限截断历史。M4按实测确定并记录目标负载和边界，不能把M1上限称为原文要求。

## 3. 输入、时间与身份

- 事件类型OPENING、TRANSFER_IN、TRANSFER_OUT、TRADE、VOID；价格为资产/时刻的USDT观测。
- 同逻辑身份修订从1连续增加；同修订同规范内容为重复，不同内容为冲突。每批同逻辑身份只出现一次，旧修订不重新生效。
- 先选择最高修订再排除撤销项；有效事件按UTC微秒时间、数值sequence排序。同时间不得碰撞，跨时间可复用、不要求连续。最多一个且最早的有效OPENING。
- 事件与价格写入成功批次使账户data_version只加1，纯重复/失败不变。导入批次只保证单批原子，不宣称全CSV原子。
- 查询事件采用[from,to)，时点数量使用occurred_at<at；价格允许observed_at<=目标时刻。日初/日末为UTC零点。默认普通/入账估值最大年龄300秒，日边界900秒，最大年龄本身有效；这些是可配置工程策略。
- 当前结果只能说明已导入数据；最终来源接入须提供映射和恢复证据，不能仅凭无新消息宣称源数据齐全。

## 4. 账户与资产维度

对单资产a、UTC日d，记V为边界市值，I/O为该分析账户的充提/划转估值：

```text
daily_pnl[a,d] = V[a,d+1] - V[a,d] - I[a,d] + O[a,d]
period_pnl[a] = V[a,to] - V[a,from] - sum(I[a]) + sum(O[a])
daily_rate = daily_pnl / (opening_value + external_in)，分母>0时
daily_rate = 0，已知分母<=0时
cumulative_rate = product(1 + daily_rate) - 1
```

买卖不是外部流：买入导致base资产增加、quote减少，直接进入各自资产变化；不得再扣内部成交流J。账户金额和外部流按资产求和；账户日收益率使用汇总后的分子/分母，不能加总各资产收益率。

所有率用十进制比率输出，0.1表示10%，rate_method=ZENG_DAILY_LINKED。缺失市值使相关金额/收益率为null，不使用“分母<=0返回0”掩盖未知值。期间金额可在端点已知时独立求得；累计收益率需要期间每个日收益率都已知。

## 5. 交易统计维度

本节是查询周期的统计模型，不是旧版逐笔剩余成本账本。每个查询显式给出[from,to)、scope和metric_basis=ZENG_PERIOD_AGGREGATE。

### 5.1 统计输入

将周期前持仓、周期内OPENING/转入和成交买入形成统计买入数量Bq/估值Bv；成交卖出和转出形成统计卖出数量Sq/估值Sv。费用独立统计F，不进入Bv。

- 周期开始前已有数量按边界市值作为该周期初始买入估值；不能因区间只有卖出而漏掉期初。
- 周期内首次OPENING可PROVIDED申报总成本，或REBASE_AT_MARK按市值初始化；期初事件在资产侧的外部流始终按当时市值计算。
- 转入/转出均明确basis_mode。REBASE_AT_MARK使用事件时市值；PROVIDED显式给出总估值/成本，用于有申报依据的场景。外部充提默认业务实践为REBASE_AT_MARK，不能隐式将未知成本填0。
- 充提的资产维度I/O始终为事件时市值；交易侧声明成本和资产流市值可以不同，两个视图无需强行相等。
- M1每个base只对应USDT统计桶。M2按完整规则集合的FIXED_WEIGHT_V1分配期初、OPENING及充提；单币对默认权重1，多币对须显式提供完整整数权重，详见5.3。
- M1交易桶的base不为USDT，现金期初不会进入BTC/ETH桶的Bv。现金在资产视图照常计算；不可把USDT101期初再加到BTC买入100而将ROI分母错算为201。

### 5.2 指标定义

以下公式逐symbol计算。M1每个base只有一个symbol，M2按base/全部币对聚合遵守5.3的先算桶再汇总规则。

```text
avg_buy = Bv / Bq，Bq=0时null
avg_sell = Sv / Sq，Sq=0时null
matched = min(Bq, Sq)
holding = Bq - matched
closing_pnl = matched * (avg_sell - avg_buy) - F
unrealized_pnl = (last_price_usdt - avg_buy) * holding
total_pnl = closing_pnl + unrealized_pnl
roi = total_pnl / Bv，Bv=0时null
diluted_cost = (Bv - matched * avg_sell) / holding，holding=0时null
```

matched=0时毛已实现项为0，再扣F；Sq=0时卖出乘积为0，不因avg_sell=null把结果污染。holding=0时U=0，无需期末价格；Bq=0且holding=0时均价null。摊薄成本可以为负，不钳制为0。

成交和充提按实际数量恢复余额，但费用不减统计Bq/Sq：因此交易holding与实际quantity可能不同，API必须分别命名。买入费用不资本化，不从R/U重复扣费。后续买入可能改变同一统计周期的avg_buy和closing_pnl，这符合本次选择的汇总公式；不能沿用旧版“历史R永不改变”的断言。

全部币对的总PNL是所纳入交易统计结果之和，ROI使用总PNL/总Bv，不平均各币对ROI。跨币对初始化分配和去重按5.3及D05的设计/实现验收门槛执行。

### 5.3 M2期初、充提与多币对归集（完整回放/持久化/API已实现）

采用[D05固定权重规则](d05-multi-quote-allocation.md)。配置trade_allocation.policy=FIXED_WEIGHT_V1及weights_by_base；权重为0–1000000000的整数，总和>0。只有一个base币对时可省略并等价于权重1；多个时必须列全合法symbol，含0权重项。该规则对全部使用此规则的账户一致，无事件级覆盖。权重只表达统计归属，不代表真实资金子账户或上游已知成本来源。

1. 资产真实数量与外部流唯一入账。每次分配的总Q与总V只计算一次，再按完整base币对集合分配；查询symbol/asset前已分配，不重归一化权重。
2. 周期期初用from前的实际quantity及from市值；期间OPENING/流入进入Bq/Bv，流出进入Sq/Sv。统计V沿用basis_mode，资产I/O始终用市场值，不将PROVIDED成本冒充外部流市值。
3. 数量转为资产最小单位N，先floor(N×w/W)，剩余单位按余数降序、ASCII symbol升序分给正权重桶。金额按实际qi/Q拆分，前桶Decimal80受控舍入、最后非零桶取残差；零数量桶无成本。数量/已知价值内部守恒，显示舍入不反向修改状态。
4. 有效成交和全部费用只归实际symbol，不按权重拆散。quote资金腿、第三币费用更新真实余额，不伪造成另一个symbol的成交/充提或重复费用。
5. 各symbol先独立计算5.2，再按base或全部币对汇总closing/U/total及USDT金额；不能合并Bq/Sq后跨symbol重新配对。base聚合matched/holding为各桶求和，avg_buy/avg_sell为展示汇总，不用来反推聚合PNL。base聚合摊薄成本=sum(Bv_i-matched_i×avg_sell_i)/sum(holding_i)，分母0为null；全部币对不汇总异base或异quote的原币数量。
6. 某统计桶Sq>Bq仍按min处理，不拒绝账户实际余额足够的成交，不暗中从别的桶借成本。权重会影响交易PNL的归因；统计holding与quantity可能因费用、quote用途、归属和min配对不同，交易汇总不能作为账户净收益。资产视图不受权重影响。
7. 修改权重或完整币对集合须新rules_version及完整rules_digest，并显式重建。分配不新增事件字段；旧输入身份/canonical哈希不变。M1配置/能力字段保持；v2配置、输出、schema2状态与002规则指纹已按独立契约落地，incremental仍false。

独立算例：ETH-USDT/ETH-BTC权重3:1，期初4 ETH/400 USDT分为3/300和1/100；转入2/240分为1.5/180和0.5/60；转出1/140分为0.75/105和0.25/35。两桶加入各自成交和费用后closing分别99/22，U分别135/77，total234/99；汇总closing121、U212、total333、Bv900、ROI0.37。完整输入片段、精度、过滤及不等于账户收益的反例见[D05决策](d05-multi-quote-allocation.md)与[参考JSON](examples/d05-allocation-cases.json)。

## 6. 多计价币与费用

成交保留原始base数量、quote数量、成交价、fee_asset/fee_amount；quote_amount须符合该币对结算精度。M2目标将quote价值和base市场价值分别保留，不能默认两者在非USDT市场相等；交易均价的Bv/Sv使用quote成交额的USDT换算，明确标注value_basis=QUOTE_CONVERTED。

USDT换算价为1；其他资产使用事件发生时的有效USDT观测，不假定其他稳定币等于1。quote换算及非零费用需要的历史价缺失时整批拒绝；仅诊断性的base市场值缺价可为null+issue，不污染已知quote换算值。base成交费用可按该成交的隐含USDT价格估值，其他费用币使用该币事件价，必须有可追踪来源。费用为0时不要求额外行情。PT费用是总费用的子集，通过显式fee_category标记，不推测资产名称，不再额外扣一次。

实际余额一次应用成交各腿和费用，不能负现金/负持仓；第三币费用须有余额。base买费可使真实到账少于gross quantity。来源必须提供稳定身份和实际顺序，不能为迁就入账而伪造事件。

## 7. BTC基准、占比与空值

- BTC基准比率为边界价格变化/起始价格；起始价缺失或不可用则null，不能用账户交易收益替代。
- 占比为资产市值/账户权益；权益为0时占比null，全部估值已知且权益>0时按未舍入值求和为1。
- 非零资产缺价时数量仍可知，市值和依赖汇总为null；零数量无需价。交易视图的持有量是否需要价格按统计holding判断。
- Decimal采用80位有效数字、HalfEven；输入普通小数字符串，最多18位小数、绝对值<10^20，满足资产/币对精度。结果显示最多18位，内部值不读取显示舍入结果。

## 8. 最终交付

最终交付依据[验收标准](acceptance-criteria.md)的Z01–Z40，覆盖M0–M4。历史批处理和实时处理必须遵循同一规则代码与输入边界；结果可按输入版本和规则版本解释。缺少实时、增量、多实例或任一必需指标时，只能签收已完成阶段。

## P08.1阶段说明

2026-12-12：D05配置校验、规范化指纹、optional字段及schema2数据形状完成，细则见[契约](m2-contract.md)；HTTP/数据库v2现已按[持久化报告](multi-quote-persistence.md)接入；本节保留早期规则契约范围。D05守恒、跨桶汇总、真实余额、多币费用、修订和SQL发布要求保持，不能用序列化测试替代P08.2/P08.3金融验收。

## 多计价币参考计算实施说明

2026-12-12：固定权重数量/价值分配、quote换算、第三币/PT费用和先币对后base汇总已由完整参考计算实现，见[报告](multi-quote-reference.md)。base费用估值明确采用fee_amount×申报成交单价×quote事件USDT价格；原quote_amount按其结算精度直接换算成交价值，base市场价另为诊断。现已接入SQL状态、v2 API/CSV及显式重建，D05完整回放/SQL/API/CSV通过本地后端验收，增量与系统最终签收仍待完成。

## 多计价币持久化与接口验收

2026-12-12：schema2分别保存原始成交累计与分配流量，002将发布绑定到完整规则内容。缺指纹/不匹配不可读写；同版本内容变更必须新规则版本及显式重建。重建保留输入身份与data_version。HTTP/CSV/离线共用同一Engine，正常/异常、回滚、跨进程重启与M1兼容证据见[报告](multi-quote-persistence.md)。D05完整回放范围IMPLEMENTED_AND_VERIFIED，不代替M2增量或最终系统验收。

## 检查点恢复的当前交付边界

多计价币每日检查点保存真实余额、外部市值流量累计、逐symbol成交/分配/费用、边界估值/价格来源、有效事件游标及日收益链接乘积。检查点schema1与金融投影schema2分别校验；完整Decimal.String、未知值null及链接起点必须保留。单点规范JSON≤1MiB、账户总状态≤16MiB；超限以LIMIT_EXCEEDED/CHECKPOINT_SIZE原子拒绝，不截断。

003仅新增可重建派生状态和账户检查点清单，不改变输入canonical、金融公式或API字段。检查点必须匹配账户、data_version、规则、完整输入摘要、有效游标与摘要链；当前仅同版本恢复，历史修订/价格修订由原完整回放原子替换全部检查点。无有效点明确回退更早点或完整回放；损坏权威输入仍拒绝。升级不自动回填；显式rebuild或有效导入生成。

只读pnl-db verify-recovery须将恢复状态及尾部结果与完整参考精确对照，并报告恢复点及拒绝原因；不能借校验发布或修复。M1/schema1不生成检查点，现有HTTP/CSV完整回放和响应口径保持，incremental仍false。范围读取、跨版本追加及历史尾部优化尚未交付，详见[检查点报告](checkpoint-recovery.md)。

## 普通追加的当前交付边界

多计价币的新增事件身份必须revision=1、非OPENING/VOID，时间与sequence顺序晚于已接收物理事件，且时间>=最近可信日边界T。新增价格须是同资产最近观测之后的新身份且时间>T。每批可按任意物理顺序传入，最终仍按既定事件/价格顺序处理；排序冲突保持原错误。该保守边界之外同锁完整回放，不能漏算历史依赖或返回旧版本。

合法追加只读取批次相关身份、最近可信检查点及T之后必要尾部，恢复精确数量、流量、分配、成交、费用和日链接；仅发布T之后新完成日，并重绑检查点来源版本。当前日尾部仍校验资金合法性，多次同日追加可能再次读取此尾部。固定权重、quote/第三币费用和金融公式不变。

004增加范围索引、v2逐行摘要与发布/来源元数据；001–003原字节不变。新checkpoint schema2保存source.base_version/data_version和输入摘要链，完整审计从不可变记录重建覆盖，不把元数据更新当作金融重算。初次完整发布/显式重建建立新摘要基点，输入与data_version不变；普通追加只延长链。M1/schema1原全局摘要保持。

普通追加即时验证所读范围、可信头和规则；不保证即时发现未读历史行的外部损坏。完整查询/就绪、重复输入及显式维护仍全量审计；verify-recovery进一步对照完整参考。内部读算量不新增公开JSON字段。普通追加已实现，历史尾部与稀疏查询未交付，总体incremental标志保持false。实际差分、规模与故障证据见[追加报告](append-incremental.md)。
