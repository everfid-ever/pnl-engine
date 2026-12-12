# 多计价币完整参考计算与验证

> 当前统一结论见[M2验收报告](m2-acceptance.md)：M2本地后端已验，incremental按v2规则/仓储能力声明；本页原有测量、false能力值及未完成描述保留对应历史范围，不能覆盖当前结论。查询全量内容校验与显式来源/金融审计的区别以统一报告为准。

> 后续实现状态：稀疏结果与每日查询补齐已实现，查询仍全量校验输入/存储行摘要；本文测量与行数保留当时范围，当前口径见[稀疏报告](sparse-state-query.md)。incremental仍false。

> 后续实现状态（2026-12-12）：普通追加和历史更正尾部重算已接入；本文原有检查/测量记录保留当时范围。当前规则与证据见[历史更正报告](historical-tail.md)。查询仍完整、稀疏查询待完成，incremental仍false。

日期：2026-12-12 · 规则：zeng-pnl-v2 / FIXED_WEIGHT_V1 · 运行范围：离线完整回放

## 1. 已实现行为

- 按完整base币对集合固定权重分配期初、OPENING与充提。数量用big.Int最小单位最大余数法、同余数按ASCII symbol排序；价值按实际分到的数量，以Decimal80顺序计算、末个非零桶接残差。0权重/0数量不分成本，未知估值只使非零桶为null。
- 原始quote数量按事件时有效USDT观测换算；USDT恒1，USDC等按真实观测值。base市场价值独立诊断，缺价为null+issue；必需quote/非零费用历史价格缺失或过期则拒绝整个参考报告。
- base费用按fee_amount×申报成交单价×quote事件价估值；quote费用用quote事件价，第三币费用用对应币事件价；0费用不要求额外价格。PT作为总费用子集。成交USDT值使用已结算quote_amount，不能用gross base市场值或费用价格覆盖。
- 实际base、quote、fee资金腿按资产合并后一次检查余额。费用只扣一次；成交仍按gross quantity进入对应symbol。统计桶Sq>Bq时按min规则计算，真实余额足够即可成交。
- 逐symbol共用原金融公式；base汇总加总已算出的closing/U/total、matched/holding，ROI=sum(total)/sum(Bv)，摊薄成本按各桶剩余成本求和。完整规则分配后再筛选，不能跨桶重新配对或相加异币quote数量。
- 复用原有效修订、VOID、边界估值、半开区间、资产收益与日链接计算。历史事件/价格改变时执行完整回放。

## 2. 入口与实现位置

| 位置 | 职责 |
|---|---|
| [rules.go](../biz/domain/pnl/rules.go) | NewReference构造同一个Engine并展开唯一币对默认权重；New保留生产门禁 |
| [allocation.go](../biz/domain/pnl/allocation.go) | 最小单位及价值精确分配，不接收查询过滤器 |
| [trade_valuation.go](../biz/domain/pnl/trade_valuation.go) | quote/费用事件价与独立base诊断 |
| [allocated_trade.go](../biz/domain/pnl/allocated_trade.go) | 分symbol归集、已算结果按base汇总 |
| [balance.go](../biz/domain/pnl/balance.go) / [trade.go](../biz/domain/pnl/trade.go) | 唯一真实余额回放与共享逐桶公式 |
| [Wire入口](../provider/wire.go) | NewOfflineService由原生Wire注入NewReference，Controller/生产装配保持原规范 |

可复现命令：

```bash
go run ./cmd/pnl-cli replay \
  --rules testdata/rules/v2.json \
  --input testdata/multi-quote/input.json \
  --expect testdata/multi-quote/expected.json
```

[完整输入](../testdata/multi-quote/input.json)具备真实资金腿、时钟和事件有效价格；[独立预期](../testdata/multi-quote/expected.json)由手算金额约束，不从计算器输出生成。[完整实际输出](examples/multi-quote-report.json)是上述命令执行结果，用于审阅，不取代独立预期。固定时钟为2026-12-09T12:00:00Z。

v2离线报告新增rules_digest/allocation_policy/value_basis，trades包含symbol行，asset_trades包含base汇总；raw_quote只在symbol行输出，base_market_values分别保留成交市场诊断。金额用字符串展示最多18位，计算保持80位内部精度。M1报告不输出新增可选字段，原报告字节保持。

## 3. 独立核对结果

| 范围 | Bv / Sv（USDT） | closing / U | total / ROI |
|---|---|---|---|
| ETH-USDT | 610 / 405 | 99 / 135 | 234 / 0.38360655737704918 |
| ETH-BTC | 290 / 110 | 22 / 77 | 99 / 0.341379310344827586 |
| ETH汇总 | 900 / 515 | 121 / 212 | 333 / 0.37 |
| 全部币对 | 20900 / 515 | 121 / 212 | 333 / 0.015933014354066986 |

完整账户另外用1 BTC与USDT/BNB为成交和费用供资。BTC-USDT期初统计Bv=20000、PNL=0，所以全部币对ROI的分母20900；不能将D05的ETH统计片段分母900冒充完整账户分母。

真实期末余额：USDT1169、BTC0.99725、ETH4.5、BNB0.99；权益从21500到21933，期间市场流入250/流出140，账户PNL=323。ETH交易统计总收益333与账户收益差10，来自本例转入申报成本240与市场流入250的口径差异。

ETH-BTC原始quote买0.0065 BTC/卖0.00375 BTC，USDT成交价值130/75，gross base市场诊断125/72.5；第三币费用0.01 BNB估值1、PT=1，完整报告没有再扣一次PT。

修正了旧可选DTO形状样例testdata/contract/p081.json中的资产摊薄成本：原86误计费用，按需求应为(900−515)/4.5=85.555555555555555556。仅修正这一新契约样例字段，原M1的28组HTTP/5组CLI及107接口场景预期未修改。

## 4. 测试及运行验证

[领域测试](../biz/domain/pnl/multi_quote_test.go)覆盖D05分配样例、零权重、最大余数/ASCII、80位残差、100组守恒/有理数误差界、20次物理顺序置换、跨桶反例、独立100笔多币费用余额账、第三币不足、必需缺价/诊断null、事件/价格revision/VOID、期初成本、边界时间和结算舍入。CLI用完整输入及独立预期执行真实replay；HTTP启动与数据库rebuild继续拒绝v2，Reference.Project同样拒绝，避免向schema1误写。

实际检查均通过：

```bash
make update
make wire
make check-generated
go test -race ./...
go vet ./...
go build ./cmd/...
# 提供本次专用数据库PNL_TEST_MYSQL_DSN
go test -race -tags=integration ./... -count=1 -timeout=180s
go test -tags=integration,performance ./tests/integration \
  -run 'Test(M1Performance|MultiQuoteReferencePerformance)$' -count=1 -timeout=240s
```

内存+TCP和真实MySQL+TCP各107场景（104个M1、3个M3占位），每套417 HTTP请求，完整响应匹配既有expected且两套一致。原规则、canonical、SQL、IDL/生成DTO、路由/Controller及M1金样例保持；SHA见[总证据](evidence/multi-quote-reference.json)。

标准Dockerfile已成功完成全新Compose构建/空卷验证：CSV G导入PNL9/version2、重复不增版本、更正PNL14/version3、缺价null/日链接、重启恢复、显式重建、非root与日志保密均通过。此前镜像站超时这次未复现，没有临时构建override。只清理本次测试资源。

## 5. 负载测量

环境Go1.25.5/darwin/arm64，非race；表中均为纯v2完整回放耗时，资产PNL/交易PNL使用独立现金或有理数预期：

| 历史物理事件数 | 场景 | 耗时 | 资产PNL / 交易PNL（USDT） |
|---|---|---:|---|
| 1000 | full | 4.891ms | 3993 / 3993 |
| 1000 | append_100_full_replay | 4.707ms | 4393 / 4393 |
| 1000 | middle_event_revision_full_replay | 4.218ms | 3994 / 3994 |
| 1000 | quote_price_correction_full_replay | 4ms | 3993 / 4068 |
| 1000 | quote_price_withdrawal_rejected | 2.083ms | 拒绝 / MISSING_HISTORICAL_PRICE |
| 10000 | full | 30.582ms | 39993 / 39993 |
| 10000 | append_100_full_replay | 30.108ms | 40393 / 40393 |
| 10000 | middle_event_revision_full_replay | 31.513ms | 39994 / 39994 |
| 10000 | quote_price_correction_full_replay | 29.549ms | 39993 / 40068 |
| 10000 | quote_price_withdrawal_rejected | 21.481ms | 拒绝 / MISSING_HISTORICAL_PRICE |

峰值RSS为同一进程累计峰值，最大约65.5MB；原完整参考预算1k<=2s、10k<=10s、512MiB均通过。原M1 CSV/HTTP预算也保持通过，详见[M1性能](evidence/multi-quote-m1-performance.json)和[v2完整回放性能](evidence/multi-quote-reference-performance.json)。

[可执行负载生成器](../tests/integration/multi_quote_reference_performance_test.go)补入OPENING时刻的有效价格，修订原仅列00:00/10:00观测的负载说明，避免09:00输入依赖过期价格。生产M1的10000记录限额保持，10100条只在纯参考计算器中测量。

quote价格更正使历史成交USDT统计变化、原币余额保持；撤回必需quote价格明确失败并且不产生报告。该测量没有SQL发布或增量路径，实际SQL读取/重算边界仍为null，不能据此宣称追加优化或尾部重算完成。

## 6. 交付边界与下一步

已完成规则与完整参考计算，离线replay可用v2。HTTP/CSV、数据库重建及Project仍保留v2门禁；multi_quote=false、incremental=false、schema1/001与生产config不变。

下一步完成每symbol累计状态、schema2读写、002规则指纹迁移、显式重建及真实SQL/API/CSV闭环，验证版本/回滚/重启一致性后再启用服务能力。D05整体实现验收和增量/检查点/历史尾部优化保持待完成。

## 后续状态

本报告保留离线参考计算落成时的范围。现已统一使用pnl.New，并完成schema2、002迁移、显式重建和HTTP/CSV；当前入口、切换命令和验收以[持久化报告](multi-quote-persistence.md)为准，原独立金融预期保持。
