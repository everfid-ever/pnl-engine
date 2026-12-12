# 检查点持久化与恢复

> 当前统一结论见[M2验收报告](m2-acceptance.md)：M2本地后端已验，incremental按v2规则/仓储能力声明；本页原有测量、false能力值及未完成描述保留对应历史范围，不能覆盖当前结论。查询全量内容校验与显式来源/金融审计的区别以统一报告为准。

> 后续实现状态：稀疏结果与每日查询补齐已实现，查询仍全量校验输入/存储行摘要；本文测量与行数保留当时范围，当前口径见[稀疏报告](sparse-state-query.md)。incremental仍false。

> 后续实现状态（2026-12-12）：普通追加和历史更正尾部重算已接入；本文原有检查/测量记录保留当时范围。当前规则与证据见[历史更正报告](historical-tail.md)。查询仍完整、稀疏查询待完成，incremental仍false。

> 本文保留当时验收范围；当前部署至004，普通追加与新来源契约见[追加报告](append-incremental.md)。

## 实现契约

本次提供多计价币规则的每日检查点、同版本恢复续算及显式校验；HTTP/CSV仍完整读取和回放，`incremental=false`。M1/schema1不创建检查点，完整回放、接口字段及金融口径保持。检查点不是权威输入，损坏不得阻断现有完整回放接口。

检查点边界为UTC零点T，事件覆盖`occurred_at < T`，估值允许价格`observed_at <= T`。保存真实余额、各资产外部市值流量累计、逐symbol实际成交/分配流量/原币费用/USDT费用、边界估值及来源、从最早投影日开始的账户和资产日收益链接乘积。该链接起点不等于任意HTTP查询的起点。

独立checkpoint schema=1，所恢复的projection schema=2；完整Decimal.String保存精度，禁止显示值回灌。覆盖绑定完整输入集摘要、有效事件数量和最后事件身份；当前仅复用相同data_version、rules_version、rules_digest和输入集的检查点，不支持跨版本追加恢复。

003迁移新增projection_checkpoints，以(account_id,as_of)为主键，保存account/version/rules/schema、JSON状态、前点摘要和本点摘要；accounts保存检查点数量及链头。001/002字节不变。单点规范JSON上限1MiB，总状态上限16MiB，精确数值字符串最多1024字符，超过预算原子拒绝，不截断状态。空账户/仅价格账户不产生检查点。升级不自动回填，显式rebuild或下一次有效导入生成。

可信性分两层：Mapper在同一RR快照读取账户、不可变输入和检查点，核对账户身份、版本、摘要链及数量；领域严格解析状态、核对规则/输入覆盖/有效游标/价格来源/完整资产和交易对集合，再恢复真实余额与累计量处理边界后的事件。显式校验命令还与独立完整回放逐项比较尾部状态及日收益链接，拒绝语义不一致的点。

按时间逆序选择，坏点记录原因后尝试更早点；链头或数量异常显式告警，只有结构完整的可信前缀可用；无点可用则完整回放。损坏原始输入、迁移未完成、账户规则不匹配仍拒绝操作，不能用回退掩盖权威输入错误。摘要用于发现意外损坏，不是抵御拥有数据库写权限者的签名。

恢复校验为只读维护操作，不发布结果、不修复损坏点、不改变版本。显式rebuild负责同事务重建派生结果与检查点；正常导入在原账户锁内原子替换输入、结果、检查点及账户元数据。重复导入保持只读，不能借此修复检查点。

## 数据与调用约定

| 内容 | 保存方式与边界 |
|---|---|
| 账户身份 | SQL外壳绑定account_id/data_version/rules_version/rules_digest；外壳摘要包含账户与版本，禁止跨账户借用 |
| 输入覆盖 | 完整物理事件/价格记录数及摘要；有效事件按时间/sequence选择边界前数量与最后ID/revision/time/sequence；先验证完整修订再排除VOID |
| 实际余额与外部流量 | 每资产quantity与外部流入/流出数量、市值累计；不能用统计holding代替 |
| 交易与分配 | 各symbol实际成交数量、原币quote/USDT值、base诊断、原币费用/F/PT及独立分配流量累计；无跨桶重新配对 |
| 边界估值 | value、mark、mark_at、issues和逐资产最近有效价格的revision/value/observed_at；缺价保持null |
| 日收益链接 | 从from开始的账户和每资产乘积；与任意查询from的链接分别解释；未知值后续维持null |
| 摘要链 | 规范typed JSON摘要覆盖previous_digest，SQL外壳再绑定账户/版本，accounts保存数量与链头；不哈希MySQL重排后的原始JSON文本 |
| 状态版本 | checkpoint_schema=1、projection_schema=2；两者不能混用 |

生成与恢复共用原投影累加实现；恢复入口恢复真实余额及各累计量，不重新应用边界前事件。续算返回严格晚于T的每日结果，仍校验当前未完成日的资金充足性。状态小数使用独立的受控完整精度解析器，原输入18位限制和显示舍入不变。

```mermaid
sequenceDiagram
    participant CLI as pnl-db verify-recovery
    participant D as PortfolioDomain
    participant DB as MySQL Mapper
    participant E as Engine
    CLI->>D: 账户与完整规则
    D->>DB: RecoverySnapshot
    DB->>DB: 同一RR快照读取账户、校验不可变输入、检查摘要链
    DB-->>D: 输入、可信前缀、拒绝原因
    D->>E: Project完整参考
    loop 从最近边界倒序尝试
        D->>E: 验证同版本状态并ResumeProjection
        E-->>D: 恢复后尾部状态
        D->>D: 对照种子及尾部的完整精确状态
    end
    D-->>CLI: 恢复边界/回退原因/验证结果，不写数据库
```

## 迁移与使用

```bash
# PNL_MYSQL_DSN通过现有环境配置提供；普通HTTP请求不会迁移。
go run ./cmd/pnl-db migrate
# 旧v2账户在003后没有检查点，校验会明确全量回放。
go run ./cmd/pnl-db verify-recovery --account demo --rules testdata/rules/v2.json
# 需要生成或修复派生状态时显式重建；data_version不变。
go run ./cmd/pnl-db rebuild --account demo --rules testdata/rules/v2.json
go run ./cmd/pnl-db verify-recovery --account demo --rules testdata/rules/v2.json
```

三个命令均支持--timeout，默认2分钟。migrate成功输出schema_version=3。M1默认规则使用config/rules.json，校验输出full_replay=true和M1_REFERENCE_ONLY，不创建检查点。规则内容变更仍须新版本；同版本不同内容拒绝，检查点不能绕过账户规则门禁。

校验成功的verified=true包括安全完整回放；必须结合full_replay/recovered_from判断是否使用检查点。asset_rows/trade_rows为实际比较的尾部行数；最近点等于当前UTC边界时可为0，此时仍精确核对种子全部状态，不能用空尾部比较绕过语义校验。坏点只读，不隐式修复。CHECKSUM/CHAIN/IDENTITY/JSON/SIZE说明持久化点被拒绝；MANIFEST_COUNT/HEAD说明清单异常；reference_mismatch说明与完整参考不符；NO_VALID_CHECKPOINT说明全回放。链中断后的点不作为独立可信点使用，完整前缀仍须参考校验。只有链头损坏而行数完整时，整链回退全回放。

完整CLI实际输出见[JSON样例](examples/checkpoint-recovery.json)。该样例由真实容器命令生成；执行日期为2026-12-12（Asia/Kuala_Lumpur），状态边界始终是UTC日期。

## 验证结果

在实际仓库完成make update、make wire、make check-generated、go test -race ./...、go vet ./...及go build ./cmd/...；IDL、生成DTO/Router和Wire产物没有新增协议差异。[检查证据](evidence/checkpoint-checks.json)

真实MySQL 8.4.7的两个integration包通过，共551个test/subtest，其中检查点11个顶层测试、30个test/subtest。M1内存+TCP和MySQL+TCP各107场景，v2共39个完整HTTP响应逐项比较；金融独立预期和全部既有golden未修改。[SQL恢复证据](evidence/checkpoint-integration-tests.json)、[M1内存](evidence/checkpoint-m1-memory.json)、[M1 MySQL](evidence/checkpoint-m1-mysql.json)、[多计价币](evidence/checkpoint-multi-quote-mysql.json)

| 验证范围 | 实际结果 |
|---|---|
| 每个边界恢复 | 真实余额、流量、symbol统计、费用、每日PNL及日链接与完整参考精确一致；半开事件和等时价格通过 |
| 80位/未知值 | 循环小数分配经SQL重载、恢复续算不舍入；缺价及未知链接不转0 |
| 可信性 | schema/rules/digest/版本/账户/游标/输入覆盖、非法精确数值、估值来源、未知JSON字段、超大JSON、摘要链及清单异常均覆盖 |
| 损坏回退 | 首点/末点/全缺失、链中断、带重算摘要的语义错误分别回退早前点或完整回放；不悄悄修改派生状态 |
| 权威输入与派生损坏 | 输入哈希损坏和规则不符拒绝；结果表损坏仍能独立校验恢复，显式rebuild后就绪 |
| 原子性与重试 | 删除/插入检查点、更新清单、commit中断及取消全部回滚；提交成功丢响应后重试不重发/不增版本 |
| 历史与并发 | 价格修订、事件VOID重新绑定完整覆盖；并发提交期间恢复看到同一旧快照，不混合新版本检查点 |
| 旧库与空历史 | 001/002升级、003重复迁移/dirty、无检查点升级账户、空账户/仅价格账户和M1路径通过 |
| 实际交付 | 标准Dockerfile全新Compose、M1→v2切换、真实容器CLI/CSV/HTTP、MySQL和应用进程重启、只读校验与显式重建通过 |

[Compose M1](evidence/checkpoint-compose-m1.json)、[Compose多计价币](evidence/checkpoint-compose-v2.json)、[Compose恢复与数据库重启](evidence/checkpoint-compose-recovery.json)。只使用本次专用数据库/卷，测试后清理，不修改开发数据库。

1k/10k既有性能预算全部通过；10k真实CSV/HTTP/MySQL导入及查询测量如下（查询为三次中位数，RSS为该测试进程累计峰值；不代表并发吞吐）：

| 路径 | 导入ms | summary ms | trade ms | 峰值RSS MiB |
|---|---:|---:|---:|---:|
| M1 | 4200.748 | 64.964 | 66.434 | 77.72 |
| 多计价币 | 4561.105 | 71.491 | 76.005 | 77.61 |

[全部M1测量](evidence/checkpoint-performance-m1.json)、[多计价币持久化](evidence/checkpoint-performance-multi-quote.json)、[参考计算/追加/历史修订基准](evidence/checkpoint-performance-reference.json)。读取/重算增量计数仍为null，没有伪造范围读证据。

本次只签收检查点持久化与同版本恢复。HTTP/CSV仍完整扫描和回放，incremental=false。跨版本追加、范围读取、受影响历史尾部和稀疏结果仍待实现，Z30/Z31与M2整体尚未签收。

