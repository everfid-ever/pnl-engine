# 普通追加范围读取与增量累计

> 当前统一结论见[M2验收报告](m2-acceptance.md)：M2本地后端已验，incremental按v2规则/仓储能力声明；本页原有测量、false能力值及未完成描述保留对应历史范围，不能覆盖当前结论。查询全量内容校验与显式来源/金融审计的区别以统一报告为准。

> 后续实现状态：稀疏结果与每日查询补齐已实现，查询仍全量校验输入/存储行摘要；本文测量与行数保留当时范围，当前口径见[稀疏报告](sparse-state-query.md)。incremental仍false。

> 后续实现状态（2026-12-12）：普通追加和历史更正尾部重算已接入；本文原有检查/测量记录保留当时范围。当前规则与证据见[历史更正报告](historical-tail.md)。查询仍完整、稀疏查询待完成，incremental仍false。

本次为多计价币增加普通追加写路径；M1保持原完整校验/回放，HTTP字段和金融定义不变。多计价币查询仍完整回放，历史修订/撤回/补录仍完整重建；总体incremental能力暂不标记完成。

普通追加只允许新增revision=1且顺序晚于账户已接收事件的新身份；事件时间不得早于最近检查点T。新价格必须是同资产最近观测之后的新身份且严格晚于T，不能改变检查点估值。其他输入在同一账户锁内回退完整候选验证。重复不写入、不增版本。

004迁移增加事件和价格时间范围索引、v2逐结果行完整性摘要、账户发布格式/输入摘要链/已接收时间/检查点字节数。001–003不改。旧账户不自动采用新摘要格式；首次有效导入或显式重建建立初始可信发布。新检查点schema2把状态绑定来源版本和输入摘要链；金融投影仍schema2，旧checkpoint schema1可读。

普通追加只读账户头、批次身份、最近可信检查点及其直接前点、T之后的有效事件/价格。事件范围索引配合主键修订查找选最新再排除VOID；价格使用新增account/time/asset索引，身份修订使用原主键。检查点保存T之前最近价格来源，不重新扫描旧价格。按完整Decimal累计，仅写T之后的新边界行，并原子重绑当前检查点、追加新点和发布头。当前未完成日的事件也校验余额；多次同日追加可能重读该日尾部，不能宣称只处理最后一批。

v2发布采用逐行摘要、清单计数及发布头摘要；不重算旧全局SHA。历史行允许保留旧data_version，前缀有效性由追加边界证明。普通追加即时验证所读范围和可信头，不即时扫描发现所有历史外部损坏。完整Snapshot/就绪和显式verify-recovery仍审计全部输入/结果及参考差分，M1全局哈希校验不删。

## 版本、来源和完整性

| 类型 | 当前用途 |
|---|---|
| projection schema1 | M1金融状态，旧全局SHA和每行同版本，原行为保持 |
| projection schema2 | 多计价币精确数量、流量、成交、费用；金融字段未变 |
| checkpoint schema1 | 历史完整输入集、同版本恢复，维护仍可读取 |
| checkpoint schema2 | 来源基点/版本、输入摘要链及完整恢复状态，支持合格追加 |
| projection_format=1 | M1或未采用004新格式的旧账户，使用完整路径 |
| projection_format=2 | v2逐行摘要及发布头/计数，允许保留已证明未受影响的旧版本行 |

source.base_version记录最近完整重建的输入版本，source.data_version记录该检查点覆盖的发布版本，InputDigest记录INPUT_CHAIN_V1根。基点根从当时全部canonical content_hash集合计算；后续根从前根、新输入哈希集合和版本计算，不读取全部旧输入。完整审计按不可变记录data_version重建根和物理记录数，不只替换元数据。重建可重置基点，保留输入、数据版本和金融结果，不要求检查点摘要字节与旧基点相同。

每个v2结果摘要绑定账户、行版本、规则和完整typed row；发布头摘要绑定账户、规则、输入版本、来源根、边界及结果计数。检查点有typed JSON链和账户/版本外壳，最新头必须与当前来源根匹配，直接前点用于核对链接。可选检查点损坏不阻断完整查询；新有效写可同锁完整回退，重复审计但不修复。摘要检测意外损坏，不是抵御数据库写权限者的签名。

## 事务与读取范围

```mermaid
sequenceDiagram
    participant A as HTTP/CSV
    participant D as PortfolioDomain
    participant M as MySQL Mapper
    participant E as Engine
    A->>D: 既有导入用例
    D->>M: UpdateAppend及纯回调
    M->>M: 事务外检查迁移，再RR锁账户
    M->>M: 身份点查、最近检查点及边界后范围读取
    M->>D: 一致范围快照
    alt 合格普通追加
        D->>E: 恢复余额/统计/日链接并处理必要尾部
        E-->>D: 新日行、重绑种子及新检查点
        D-->>M: 新输入、增量结果和来源根
        M->>M: 插入新日、CAS重绑头、原子提交
    else 修订/补录/坏点
        M->>M: 保持账户锁，载入完整快照
        M->>D: 原完整候选回调
        D-->>M: 完整结果
        M->>M: 完整替换并建立新来源基点
    end
    M-->>A: 既有成功字段和版本
```

事件使用(account_id,occurred_at,event_order)范围索引，价格使用(account_id,observed_at,asset)范围索引，结合原主键选择最新修订，再排除VOID/voided。身份查询只取请求修订及该身份最新修订；顺序高水位只取一条物理事件元数据。高水位保守包含已修订的旧物理时刻，必要时完整回退。

T之前最近有效价格已在检查点中，不缓存永久有效的价格年龄，不允许未来价填旧边界。新价时间=T可能改变种子估值，必须完整回退；新事件时间=T属于尾部，顺序合格即可追加。只插入>T的新完成日；未完成日不创造日行，但仍校验真实资金。

内部ExecutionStats记录实际返回/解码源行、处理事件、重算边界及写入行；身份元数据单列，检查点及直接前点最多两行。它不是数据库ROWS_EXAMINED，EXPLAIN ANALYZE另给索引证据。执行计划在提交后采集，价格计划包含最后新提交的收盘记录，不能与提交前解码数混淆。DTO不增加调试字段。

## 覆盖范围与运行

普通追加不即时扫描未读历史；完整查询、Ready、重复输入仍核对全部输入与结果。verify-recovery还重建来源链并对照完整参考。生产追加不偷偷执行完整影子计算；差分在测试和显式维护中执行。M1全局SHA及损坏断言保持。多次同日追加会再读必要尾部，不能宣称只应用最后一批；历史受影响尾部及稀疏查询仍待实现。

```bash
go run ./cmd/pnl-db migrate  # schema_version=4
go run ./cmd/pnl-db rebuild --account demo --rules testdata/rules/v2.json
go run ./cmd/pnl-db verify-recovery --account demo --rules testdata/rules/v2.json
```

迁移不自动采用旧状态，首次有效导入也可完整初始化；重复不能初始化或修复。API/CSV路径、字段、canonical-v1、金额/收益率/null、指纹和M1默认配置保持。新增内部状态不属于HTTP字段，未手改生成DTO，native hz/Wire照常核验。总体incremental标志仍false，表示历史尾部/稀疏查询和M2整体未签收，普通追加路径已实际启用。

## 验证结果

实际仓库完成make update、make wire、make check-generated、go test -race ./...、go vet ./...和go build ./cmd/...。[生成/构建证据](evidence/append-checks.json)

真实MySQL 8.4.7的两个integration包共587个test/subtest通过，其中新增追加11个顶层测试、36个test/subtest。M1内存+TCP/MySQL+TCP各107场景、v2共39个完整HTTP响应保持原预期。未修改原金融golden、IDL/生成DTO/Router、001–003迁移。[SQL回归](evidence/append-integration.json)、[M1内存](evidence/append-m1-memory.json)、[M1 SQL](evidence/append-m1-mysql.json)、[多计价币](evidence/append-multi-quote-mysql.json)

| 验证 | 实际结果 |
|---|---|
| 精确差分 | 每资产数量/市值/流量、每symbol成交/分配/费用、每日PNL、游标/价格来源及日链接与完整参考一致 |
| 80位状态 | 循环小数分配及充提经SQL重载、增量续算保持完整精度；未知值/收益链接不转0 |
| 追加边界 | 事件=T、同刻后续sequence、乱序/冲突、价=T、旧捕获时钟、缺失诊断与未完成日资金校验通过 |
| 回退与来源 | 补录/修订/VOID/撤价/坏点完整回退；重算摘要后伪造的来源根、版本基点和记录数被完整审计拒绝 |
| 原子性 | 输入、新行、检查点头/新点、账户更新、commit中断和取消均回滚；超额出账不提交 |
| 并发/重试 | 真实InnoDB账户锁等待后读取最新提交状态；提交丢响应后重复不写、不增版本、不修复 |
| 重建与迁移 | 001/002/003升级至004、未初始化旧账户、显式重建重置来源基点后继续追加、已发布边界不倒退 |
| 实际入口 | 真实CSV/TCP HTTP使用追加路径，旧版本21行保持，仅新增7行；完整响应JSON可复核 |

固定独立样例先保留原账户PNL323，再追加100笔零毛现金变动的买卖、扣0.1 BNB费用=10 USDT，期末其余数量保持，跨两日账户PNL应为313；实际一致。当前日价格导入、100事件、次日收盘导入的内部读算量如下，历史前缀原字节及版本不变。[SQL追加证据](evidence/append-sql.json)、[CSV/HTTP执行与完整响应](evidence/append-http.json)、[可读JSON样例](examples/append-http.json)

| 操作 | 事件身份/高水位元数据行 | 读事件行 | 读价格行 | 检查点相关行 | 处理事件 | 重算日边界 | 写资产/交易行 |
|---|---:|---:|---:|---:|---:|---:|---:|
| 当前日价格 | 1 | 0 | 0 | 2 | 0 | 0 | 0 / 0 |
| 追加100事件 | 1 | 0 | 300 | 2 | 100 | 0 | 0 / 0 |
| 次日收盘 | 1 | 100 | 300 | 2 | 100 | 1 | 4 / 3 |

1k/10k历史加100事件均通过同样范围/写量断言。预算在测试编写时先冻结：单操作<=3000ms、进程累计峰值RSS<=512MiB；原M1及v2全部性能预算保留。10k+100使用2万事件测试限额，生产原1万限额不变。下表是实际CSV/HTTP/MySQL耗时，不包含事后完整参考/SQL状态差分；不是并发吞吐SLO。

| 历史物理事件 | 当前日价格ms | 100事件ms | 次日收盘ms | 进程峰值RSS MiB |
|---:|---:|---:|---:|---:|
| 1,000 | 127.093 | 46.974 | 13.750 | 36.44 |
| 10,000 | 120.754 | 58.948 | 13.998 | 78.73 |

追加批次没有读取检查点前事件正文，只读取1行顺序元数据；跨日读取100条当前日尾部，处理100事件/1个新日，写4条资产和3条交易状态，两种历史规模一致。执行计划对实际范围/修订选择给出索引范围与主键查找证据。[追加性能/计划](evidence/append-performance.json)

旧预算本轮同样通过：10k M1导入4255.697ms、summary/trade中位数65.606/68.619ms；10k v2完整基线导入6618.476ms、查询73.786/78.301ms。对应证据：[M1基准](evidence/append-performance-m1.json)、[v2完整基线](evidence/append-performance-multi-quote.json)、[参考/历史修订基准](evidence/append-performance-reference.json)。

标准Dockerfile全新Compose演练通过M1、v2切换、恢复/完整回退；容器CLI普通追加后42条历史结果仍保留原版本，来源链延长到版本4，两笔实际BNB手续费使数量由0.99变为0.988，历史期间PNL仍323。重复导入、只读恢复及MySQL/应用进程重启均保持发布和结果。[M1 Compose](evidence/append-compose-m1.json)、[v2 Compose](evidence/append-compose-v2.json)、[维护恢复](evidence/append-compose-recovery.json)、[实际普通追加](evidence/append-compose.json)

本次只签收普通追加范围读取与累计。当前日必要尾部仍可重读，查询和历史修订仍完整回放；历史尾部优化、稀疏查询、总体incremental标志及M2整体尚未签收。本次只使用并清理专用数据库/容器/卷，没有修改用户开发数据库，也未提交Git。
