# P04实现报告与存储契约

日期：2026-12-10 · 基线：v0.3 · rules_version：zeng-pnl-v1 · 阶段：M1/P04

工程结构已迁移为architecture-v2；下文保留该阶段业务证据，代码链接已映射到现位置。当前统一构造、DTO和接口规范见[Agents](Agents.md)，迁移证据见[重构报告](refactoring-report.md)。
本文保留本阶段的历史范围与检查；当前已完成P07与M1后端本地自动检查，见[P07报告](p07-report.md)，下一步为P08关闭D05。
当前交付边界按用户要求调整：本仓库仅后端API、CSV与Compose，内置Web已移除；文中的早期Web计划属于历史范围，独立前端见[前端设计](frontend-design.md)。
## 1. 已完成范围

已完成Service用例、消费方Storage契约、规范化/幂等/修订/限额、完整候选结果生成、默认周期与时点查询。代码基于M0提交94f0512；本次未自动提交Git。

金融公式继续由pnl统一实现，没有变更Zeng对齐决策或规则版本。M0离线CLI和五组独立预期继续通过。D05、多计价币、第三币费用仍留M2。

当前只有测试用内存Storage，位于`*_test.go`，不是生产存储。没有MySQL实现、HTTP或CSV写入入口；测试中的回滚/并发/快照证据只证明用例契约，不代表SQL事务或隔离已经验收。

## 2. 实现位置与依赖

| 位置 | 责任 |
|---|---|
| [storage.go](../biz/domain/portfolio/repository.go) | Account、输入记录、Snapshot/Change/WriteResult与四个Storage方法 |
| [service.go](../biz/domain/portfolio/portfolio.go) | 构造注入、账户创建/列表、错误分类、限额与发布就绪检查 |
| [canonical.go](../biz/domain/portfolio/canonical.go) | 克隆/规范化输入、canonical-v1与SHA-256 |
| [import.go](../biz/domain/portfolio/import.go) | 批次、幂等、修订、候选合并和结果Change编排 |
| [query.go](../biz/domain/portfolio/query.go) | 一次快照的默认/显式周期与实际持仓查询 |
| [projection.go](../biz/domain/pnl/projection.go) | 完整输入合法性、资产/交易结果及完整精度状态 |
| [canonical金样例](../testdata/canonical/v1.json) | 六组独立canonical字节和SHA-256 |

实际依赖Service→pnl；没有具体Store、HTTP类型、SQL或DI框架。当时构造函数为`service.New(storage, rules, limits, now)`（历史P04落点；当前规则归PortfolioDomain，生产装配见[Agents](Agents.md)，已无service.New），limits使用DefaultLimits或显式配置。时钟/规则由调用者注入；规则映射由计算核心复制。

## 3. canonical输入格式v1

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

## 4. Storage的执行约束

### 4.1 创建与读取

CreateAccount在一个原子过程处理同ID同名称重试、同ID异名冲突和账户上限；满额时原账户同名重试仍成功。账户创建版本0，规则元数据初始化为当前规则。Service校验ID与Unicode名称，Storage不负责HTTP状态。

Snapshot必须在同一读事务返回账户、**全部输入修订**及结果头部From/Through，数据归该次读取所有。不能只返回最新修订，否则旧修订重试、冲突和历史候选校验不完整。

Account.RulesVersion对应SQL的projection_rules_version；ProjectedVersion对应projected_data_version。Service拒绝输入/投影版本不一致或规则未就绪的快照，不混用版本。P05应验证结果头部完整性，结果损坏/缺失不能冒充无事件账户。

### 4.2 Update回调

Store在账户锁下装载Snapshot，再调用Service提供的纯内存回调。回调可重试，不读时钟、不调用Storage、不修改Snapshot；测试双执行和快照不变检查已通过。

Service返回的Change含：追加输入及SHA-256、每行提交版本/接收时间、重复数、目标版本、规则版本、完整投影替换标志和结果。Store负责输入插入、旧派生结果删除/替换、账户发布元数据的同事务提交或全回滚。

| 情况 | 必须行为 |
|---|---|
| 至少一个新修订 | 目标版本=current+1，全部新增记录同版本，ReplaceProjection=true |
| 全重复 | 不改输入/结果/规则/版本，保留原投影；只返回重复数 |
| 全部事件被VOID | 保留修订历史，完整替换为空结果，From=nil |
| 价格先于事件导入 | 允许提交价格，结果为空、From=nil |
| 当天首笔事件 | 校验当前日余额，保存UTC初始边界；周期默认查询仍可NO_COMPLETE_DAYS |
| 业务/存储错误或取消 | 不发布部分输入、结果或版本 |

写入口捕获一次UTC微秒时钟，先校验新增记录。等待账户锁时可能读到较晚接收的记录，候选回放验证上界取请求时刻与快照已接收时间的最大值，不把合法旧记录误当成未来输入。读用例在一次快照返回后捕获时钟；未再读一次Storage或混合新旧版本。

当前契约的无新增Change是严格no-op；规则维护/投影修复不是幂等重试的副作用。P05需要建立明确的维护重建路径，再验证规则升级和删除投影后的恢复；本步没有宣称完成该能力。

## 5. 结果状态和精度

pnl.Project不依赖查询日期区间，验证完整候选（含当前日）后生成从最早有效事件UTC日到当前已接收日边界的结果。资产状态有实际数量、选价、外部流累计、日金额；交易状态只累计成交原始量/额、费用及PT子集，期初/充提不重复记入原始成交累计。

AssetState/TradeState的state_schema_version=1；内部数值为完整Decimal字符串。Store序列化State，不把整行Decimal的显示JSON用作内部状态；列值用Decimal.String写入。小于18位显示精度的非零值在状态JSON往返后仍保留。

交易状态分别保存quote成交额的USDT值和base市场值；后者无合格事件价时为null并保留原因，不将二者默认为相等，也不阻止合法BASE/USDT成交。后续回放补价可更新该状态。

M1完整重算默认保护两类结果合计100000行，包含初始边界。预算在分配结果前检查，超限为LIMIT_EXCEEDED/PROJECTION_ROWS，整批拒绝。它与366日查询范围独立，防止跨长历史生成无界结果；限额是可配置工程保护，不削减最终目标。M2增量/稀疏和M4规模验证仍未完成。

## 6. 已运行验证

环境：Go1.25.5/darwin/arm64，原有apd/v3 v3.2.3；无新增依赖。对相同工作副本检查后写回仓库复核，实际命令为：

```bash
go fmt ./...
go test ./...
go test -race ./...
go vet ./...
go build ./cmd/pnl-cli
go list -f '{{.ImportPath}}: {{join .Imports ", "}}' ./...
```

上述检查均PASS；构建文件定向到工作目录，未将二进制加入仓库。

| 对应项 | P04证据 |
|---|---|
| Z18/Z19用例部分 | 事件/价格重试、同键冲突、连续修订、旧修订不复活、混合新增/重复只推进一次、canonical金样例 |
| Z20/Z21用例部分 | 非法更正/撤价拒绝，测试存储提交失败/取消不改状态；并发同内容新增/重复、不同内容一胜一冲突，账户隔离 |
| Z22用例部分 | 只读一次快照，期间有新写入也返回旧版本旧值；下次查询新版本；规则/投影不就绪明确拒绝 |
| Z23用例部分 | 默认500/501事件、1000/1001价格；账户并发上限；记录满额不妨碍纯重试；投影预算临界与超限 |
| Z29状态计算部分 | G的资产日金额/原始成交累计、价格改正重算、全VOID清空、完整精度JSON、空账户和当天输入 |
| M0回归 | 五组独立fixture、原文口径、价格/余额/收益率等已有核心测试继续通过 |

Snapshot/Update的内存实现只在测试文件中，它的mutex不能证明真实MySQL的行锁、隔离、回滚或跨进程协调。上述项中所有SQL/HTTP步骤保持未执行，不把用例通过计为整项最终PASS。

## 7. 下一步

P05实现MySQL五表迁移与Storage，严格按本契约执行锁/一致读取、输入和完整投影原子发布、状态精度写入、默认限额及错误映射。随后用真实SQL故障注入、并发和重启验证，并补齐明确的规则/投影维护恢复路径。P06再将HTTP绑定到这些用例，不在Handler或Store重写金融规则。
