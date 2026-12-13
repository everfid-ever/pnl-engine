# 规则与数据契约

版本：v0.6 · 日期：2026-12-13 · 状态：统一当前规则、state/checkpoint schema2与publication format3。

本文件规定配置、完整规则身份、内部精确状态和canonical-v1；金融公式见[需求](requirements.md)，固定权重解释见[D05](d05-multi-quote-allocation.md)，HTTP字段见[接口](api.md)。默认规则为`zeng-pnl-v3`（BTC/ETH各一个USDT币对，权重1），单币与多币共用FIXED_WEIGHT_V1计算；独立多币fixture仍使用其既有`zeng-pnl-v2`规则与指纹。版本代表完整规则身份，不代表里程碑。

仅开发测试数据、无外部客户端；不提供旧规则运行模式或旧格式查询兼容。旧派生结果通过显式重建转为当前格式；权威输入、data_version、canonical-v1及001–004迁移保持。

## 1. 配置校验

完整示例见[规则文件](../testdata/rules/v2.json)。trade_allocation含policy和weights_by_base，两个键都必须提供；policy精确为FIXED_WEIGHT_V1。按已配置symbol的base分组：

| 条件 | 校验/规范化 |
|---|---|
| 单个base币对，未列该base权重 | 规范化为该symbol权重1 |
| 单个base币对，显式给权重 | 必须列全，整数1–1000000000 |
| 多个base币对 | 必须显式列全，包括权重为0的symbol；每项0–1000000000，至少一项正数 |
| 错base、未知symbol、缺项、多项、全0、负数或越界 | 拒绝 |
| JSON重复键、未知键、null、字符串权重、小数或指数数字 | 拒绝 |

资产数量精度及symbol价格/结算精度沿用0–18，资产上限100，价格年龄为正且不溢出time.Duration。base/quote必须已配置且互不相同，symbol必须为BASE-QUOTE；USDT不可作base，BTC仍必须配置以支持基准。v2允许资产只作quote或费用币，不强制每个非USDT资产都有base币对。全局固定权重适用于全部账户，没有事件覆盖。

trade_allocation及其policy/weights_by_base必须提供，缺省或null均拒绝；zeng-pnl-v1不能承载新策略。默认zeng-pnl-v3完整指纹为`af25ac84b9d30a36c1b5f9dbab56aaa4dc0ecd45e7fae9684d6fd98c54e59f39`；v2多币fixture的既有指纹不变。权重对应D05统计归因，单币对自动补权重1。

## 2. 规则指纹

`pnl.RulesDigest`先校验，再深拷贝并补齐单币对默认权重。将以下结构用Go encoding/json紧凑编码，不带换行，计算SHA-256，输出64字符小写hex：

```text
{"format":"pnl-rules-v1","rules":<normalized Rules>}
```

结构字段顺序冻结为：format、rules；Rules内部依次rules_version、assets、symbols、price_max_age_seconds、daily_price_max_age_seconds、trade_allocation。AssetRules只有quantity_scale；SymbolRules依次base、quote、price_scale、settlement_scale；TradeAllocation依次policy、weights_by_base；所有map键按encoding/json排序。数字均十进制整数。确切字节见[规范内容](../testdata/rules/v2-canonical.json)，独立摘要见[SHA-256](../testdata/rules/v2.sha256)。改变格式须另起format版本。

指纹包含版本、完整资产/币对/精度、两类价格年龄、policy与完整权重。字段/map输入顺序不影响结果；省略单币对权重和显式1等价。保留权重整数原值，3:1与6:2即使比例相同也视为规则内容变化，不做公约数化简。任何内容变化都要求新rules_version和显式重建。

`CheckRulesIdentity`核对给定的版本与digest，缺失、大小写不同、改权重/精度/年龄或版本都拒绝。这是纯校验函数；运行时由账户projection_rules_digest、schema2逐行指纹、Domain就绪检查和显式重建共同落实跨重启绑定。

## 3. 精确状态格式

[完整状态样例](../testdata/contract/p081-state.json)约束状态JSON形状，真实持久化与恢复由MySQL集成测试核对。AssetState新增rules_digest；TradeState新增rules_digest、allocation_policy和allocated_flows：

| allocated_flows字段 | 含义 |
|---|---|
| cum_in_base_amount、cum_in_value_usdt | 从分析起点累计分给本symbol的OPENING及TRANSFER_IN数量/价值 |
| cum_out_base_amount、cum_out_value_usdt | 累计分给本symbol的TRANSFER_OUT数量/价值 |

原cum_buy/cum_sell字段仅存实际成交，quote_amount保留各symbol原币，quote_value为USDT换算，base_value为独立诊断。按周期取累计差后，再加入一次周期初真实持仓的D05分配；周期初不写入累计流量，避免每日重复初始化。状态数值用Decimal.String精确字符串，禁止由18位显示值恢复。

schema2要求正确版本/digest，TradeState还要求固定policy和完整allocated_flows。所有正常读写统一schema2，schema1或混合格式拒绝；publication仅接受format3，旧1/2格式只允许从已校验权威输入显式重建。002–004保持原字节，空账户由应用显式写format3，不修改旧迁移默认值。

## 4. 输入规范化与幂等

格式标识固定为`pnl-input-v1`。下列键按所列顺序进行紧凑JSON编码，无空白和换行，UTF-8，再取SHA-256原始32字节；数据库为BINARY(32)。不是对客户端原始JSON文本计算哈希。

| 种类 | 固定键顺序 |
|---|---|
| 事件 | format、kind、account_id、event_id、revision、type、occurred_at、sequence、payload |
| 价格 | format、kind、account_id、asset、observed_at、revision、voided、price_usdt |

kind分别为event/price。account_id参与哈希；revision为整数，sequence为数值化后的十进制字符串。时间规范为UTC RFC3339、最多微秒、去无意义尾零；数值为不带科学计数法和无意义尾零的普通小数字符串，负零为0。

- VOID省略occurred_at/sequence/payload；voided价格省略price_usdt，正常价格始终包含voided=false。
- OPENING的holdings按asset排序，每项键序asset/quantity/basis_mode/total_cost_usdt；重复资产在规范化前已拒绝。
- 充提payload同上述单项键序；REBASE_AT_MARK省略成本，PROVIDED的显式0保留。
- TRADE payload键序symbol/side/quantity/price/quote_amount/fee_asset/fee_amount/fee_category；省略费用类别归一为STANDARD。
- request_id、created_at、data_version、规则版本不参与业务内容哈希。改变创建时间或拆分批次不能生成新业务身份。

六组金样例覆盖期初、成交、转出、VOID、价格和撤价；预期canonical文本及哈希在运行Go实现前独立定义。JSON键序、合法尾零、UTC等价表示、默认值差异均可归一。修改格式必须版本化并迁移/兼容已保存哈希，不能直接更新金样例掩盖破坏。

