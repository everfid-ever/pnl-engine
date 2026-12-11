# M1接口验收报告

日期：2026-12-11 · HTTP v0.4 · 金融v0.3 / zeng-pnl-v1 · 固定时钟：2026-12-09T12:00:00Z

## 1. 验收结论

M1的14个REST操作均有正常及异常场景，合计104个用例；另有3个M3通知占位用例，合计107个。每个用例均在内存存储+真实TCP HTTP、MySQL8.4.7+真实TCP HTTP两套环境执行，通过107/107；两套环境共214次目标场景验证。每套还执行40次写入后查询，共417次HTTP请求（含前置步骤、目标及后置检查）。完整响应JSON、状态码和固定协议头符合预期。

生产实现、IDL、路由、DTO、数据库迁移、规则、CSV、依赖及既有测试未修改；旧28组HTTP响应和5组CLI报告未重采。本次新增验收用例与测试执行器，不改变API行为或金融口径。M1后端本地自动验收通过；独立人工审计、前端、D05、多计价币/增量、实时链路和M4最终签收不在此次结论内。

## 2. 请求与完整响应在哪里

每个接口对应一个[JSON用例文件](../testdata/contract/m1)，包含method/path和cases；每个case包含id、说明、setup、request、response，写入/拒绝场景按需带checks。下表可逐接口直接打开，不需要从Go代码拼接输入。

- request保存method、path、query、headers和完整body。正常GET的body为null，表示不发送正文；GET正文异常用例明确保存其非法正文。POST保存实际JSON；重复键等原始非法JSON使用body_text，优先于body，避免整理时丢失错误字节。
- query数组保留重复参数。Authorization中的 `<operator-token>` 是占位符，执行器替换为测试Token；样例与报告不保存真实凭据。
- response保存预期status、固定协议headers和完整JSON body，无省略号。金额/比率字符串、数字类型、null、空数组、字段集合与数组顺序均做整体比较；JSON对象键顺序和排版不参与比较。
- 唯一替换的响应字段是服务生成的request_id：先检查req-加32位十六进制格式以及与X-Request-ID一致，再规范成 `<request_id>`。创建时间、行时间、版本、金额及错误细节均不排除。Date/Content-Length等传输层头不固定为协议样例。
- [setups.json](../testdata/contract/m1/setups.json)保存全部前置HTTP请求与其完整预期响应。none/account/prices/g/empty/corrected/voided/benchmark独立重放，每个case使用新内存状态或独立随机MySQL库，不依赖上一条case。

时钟、默认窗口和创建时间固定在2026-12-09。直接对实际当前时钟运行生产服务时，默认日期、创建时间和价格年龄可能不同；应通过下述测试命令复现本报告，不能把固定样例的默认窗口当成实时服务时钟。

## 3. 逐接口覆盖

“正常 / 异常”是用例数量；PASS / PASS依次表示内存HTTP和MySQL HTTP。M3通知不计入14个M1操作。

| ID | 接口 | 正常 / 异常 | 预期HTTP状态 | 内存 / MySQL | 请求及完整响应 |
|---|---|---:|---|---|---|
| API-01 | `POST /account/create` | 2 / 6 | 200/201/400/401/409 | PASS / PASS | [完整JSON](../testdata/contract/m1/api-01-account_create.json) |
| API-02 | `GET /account/list` | 2 / 2 | 200/400/401 | PASS / PASS | [完整JSON](../testdata/contract/m1/api-02-account_list.json) |
| API-03 | `GET /config/get` | 1 / 2 | 200/400/401 | PASS / PASS | [完整JSON](../testdata/contract/m1/api-03-config_get.json) |
| API-04 | `POST /event/import` | 5 / 10 | 200/400/401/404/409/413/500 | PASS / PASS | [完整JSON](../testdata/contract/m1/api-04-event_import.json) |
| API-05 | `GET /event/list` | 5 / 5 | 200/400/401/404/409 | PASS / PASS | [完整JSON](../testdata/contract/m1/api-05-event_list.json) |
| API-06 | `POST /valuation_price/import` | 4 / 8 | 200/400/401/404/413/422/500 | PASS / PASS | [完整JSON](../testdata/contract/m1/api-06-valuation_price_import.json) |
| API-07 | `GET /analysis/balances` | 3 / 6 | 200/400/401/404 | PASS / PASS | [完整JSON](../testdata/contract/m1/api-07-analysis_balances.json) |
| API-08 | `GET /analysis/asset_summary` | 2 / 5 | 200/400/401/404/422 | PASS / PASS | [完整JSON](../testdata/contract/m1/api-08-analysis_asset_summary.json) |
| API-09 | `GET /analysis/asset_daily` | 3 / 5 | 200/400/401/404/422 | PASS / PASS | [完整JSON](../testdata/contract/m1/api-09-analysis_asset_daily.json) |
| API-10 | `GET /healthz` | 2 / 1 | 200/400 | PASS / PASS | [完整JSON](../testdata/contract/m1/api-10-healthz.json) |
| API-11 | `GET /readyz` | 1 / 2 | 200/400/503 | PASS / PASS | [完整JSON](../testdata/contract/m1/api-11-readyz.json) |
| API-12 | `GET /analysis/trade_pnl` | 5 / 4 | 200/400/401/404 | PASS / PASS | [完整JSON](../testdata/contract/m1/api-12-analysis_trade_pnl.json) |
| API-13 | `GET /analysis/asset_allocation` | 2 / 4 | 200/400/401/404 | PASS / PASS | [完整JSON](../testdata/contract/m1/api-13-analysis_asset_allocation.json) |
| API-14 | `GET /analysis/btc_benchmark` | 2 / 5 | 200/400/401/404/422 | PASS / PASS | [完整JSON](../testdata/contract/m1/api-14-analysis_btc_benchmark.json) |

通知占位另见[API-15完整JSON](../testdata/contract/m1/api-15-notification_stream.json)：503 M3_REQUIRED、401未认证、400未知query均PASS；未进行WebSocket升级或通知推送验收。

## 4. 独立预期核对

既有冻结响应用于保持协议；新写入/分页/故障响应按已发布契约显式编写，不由本轮实际HTTP返回值自动覆盖。金融值同时对照既有独立[输入](../testdata/g/input.json)、[预期](../testdata/g/expected.json)与[更正预期](../testdata/g/corrected-expected.json)。下面用独立Python Decimal80/HalfEven18位复算主要金额与比率，不调用Go计算器生成预期。完整响应仍由两套测试逐字段核对。

| 核对项 | 推导/依据 | 预期 | 结果 |
|---|---|---|---|
| G账户资产PNL | 110 - 0 - 101 + 0 | `9` | PASS |
| G账户日链接收益率 | 9 / (0 + 101)，HalfEven18位 | `0.089108910891089109` | PASS |
| 交易closing独立扣费 | min(1,0) × (卖均价-100) - 1 = -1 | `-1` | PASS |
| 交易未实现盈亏 | (110 - 100) × 1 | `10` | PASS |
| 交易总盈亏 | -1 + 10 | `9` | PASS |
| 交易ROI | 9 / 100；买入费不加入Bv | `0.09` | PASS |
| 更正后权益 | 现金 101 - 95 - 1 = 5；BTC价值110；合计115 | `115` | PASS |
| 更正后资产PNL | 115 - 101 | `14` | PASS |
| 更正后资产累计率 | 14 / 101 | `0.138613861386138614` | PASS |
| 更正后交易PNL | -1 + (110 - 95) × 1 | `14` | PASS |
| 更正后交易ROI | 14 / 95，HalfEven18位 | `0.147368421052631579` | PASS |
| BTC资产每日PNL | BTC市值110 - 0；不扣内部买入流 | `110` | PASS |
| ETH零持仓日PNL | 0 - 0 - 0 + 0 | `0` | PASS |
| BTC资产占比 | 110 / 110 | `1` | PASS |
| 完整BTC基准率 | (110 - 100) / 100 | `0.1` | PASS |
| 缺起点价格的BTC基准 | 缺必需端点价格，不能填0 | null | PASS |
| 陈旧估值权益 | BTC数量仍为1，但市值未知使账户权益null | null | PASS |
| 初始价格批次版本 | 创建版本0，成功价格批次推进一次 | `1` | PASS |
| 初始事件批次版本 | 价格批次版本1，成功事件批次推进一次 | `2` | PASS |
| 旧修订重跑版本 | 更正版本3，旧修订重跑不推进、不复活 | `3` | PASS |

## 5. 异常与原子性

认证、非法Content-Type、必填/类型、未知或重复字段/参数、GET非空body、POST query账户冲突、未知账户、异名账户、同修订异内容、修订跳号、旧修订重跑、500/1000条批次上限、分页缺版本/版本过期、缺事件、日期/资产格式与业务约束均有明确预期。

事件/价格写入失败案例使用真实SQL触发器，在更新账户版本时抛出包含测试秘密标记的错误。此时输入和派生结果写入已在事务内执行；最终响应必须严格等于不带内部细节的500错误JSON，随后完整查询事件历史及资产汇总，确认输入、结果、版本仍是G的原状态。内存环境注入相同分类的存储写失败，用于验证同一对外错误契约。所有故障开关与触发器仅存在于测试fixture和各自临时库。

陈旧估值与BTC基准缺端点价格返回200但依赖值null，不能当作非法请求或填0。估值撤回后仍保留BTC真实数量1，旧观测陈旧导致权益null。依赖不就绪时healthz仍200，readyz为503；config仍声明csv=true、web=false、未启用的M2/M3能力为false。

本报告覆盖列出的正常和异常场景，保留并通过原有更广泛的限额、精度、交易费用、SQL并发/事务/损坏/重建和CSV测试；不声称穷举所有参数排列或完成生产负载验收。

## 6. 逐场景实际结果

每行的预期完整响应在第3节对应JSON文件内；两套实测body哈希与对应预期哈希一致。故障注入场景返回的是预期错误HTTP状态，用例判定仍为PASS。

| 用例 | 核对目标 | 预期HTTP | 内存HTTP | MySQL HTTP |
|---|---|---:|---|---|
| API-01/create | 名称去空白，创建201、版本0 | 201 | PASS | PASS |
| API-01/idempotent | 相同账户和规范名称重试200，版本不变 | 200 | PASS | PASS |
| API-01/name_conflict | 同ID异名409，原账户不变 | 409 | PASS | PASS |
| API-01/missing_name | 缺少必填name，400 | 400 | PASS | PASS |
| API-01/account_type | 账户必须为字符串，400 | 400 | PASS | PASS |
| API-01/content_type | 拒绝text/plain，400 | 400 | PASS | PASS |
| API-01/unauthorized | 缺少Bearer返回401且不泄露业务数据 | 401 | PASS | PASS |
| API-01/post_query | POST禁止query账户与body账户冲突，且不写入 | 400 | PASS | PASS |
| API-02/empty | 无账户返回items=[] | 200 | PASS | PASS |
| API-02/list | 返回账户版本2与固定创建时钟 | 200 | PASS | PASS |
| API-02/unexpected_account | 全局列表不接收account_id | 400 | PASS | PASS |
| API-02/unauthorized | 缺少Bearer返回401且不泄露业务数据 | 401 | PASS | PASS |
| API-03/config | 配置完整，14 REST/csv=true/web=false，未启用能力false | 200 | PASS | PASS |
| API-03/unknown_query | 未知查询参数400 | 400 | PASS | PASS |
| API-03/unauthorized | 缺少Bearer返回401且不泄露业务数据 | 401 | PASS | PASS |
| API-04/import | 两条事件首次导入added2/duplicates0/version2 | 200 | PASS | PASS |
| API-04/duplicate | 原文件重跑duplicates2/version2 | 200 | PASS | PASS |
| API-04/correct | revision2更正至95，版本3、资产PNL14 | 200 | PASS | PASS |
| API-04/void | 撤销成交revision2，新增1条、版本3 | 200 | PASS | PASS |
| API-04/missing_account | 账户字段缺失，400且原版本不变 | 400 | PASS | PASS |
| API-04/duplicate_json | 重复JSON键400，禁止JSON解析覆盖原字段 | 400 | PASS | PASS |
| API-04/revision_gap | 跳到revision3，409且原状态不变 | 409 | PASS | PASS |
| API-04/content_conflict | 相同身份与修订异内容409，原状态不变 | 409 | PASS | PASS |
| API-04/invalid_batch | 第二条sequence是JSON数字，整批拒绝且第一条不落库 | 400 | PASS | PASS |
| API-04/batch_limit | 501条事件触发413，版本不变 | 413 | PASS | PASS |
| API-04/unknown_account | 不存在账户404 | 404 | PASS | PASS |
| API-04/unauthorized | 缺少Bearer返回401且不泄露业务数据 | 401 | PASS | PASS |
| API-04/post_query | POST禁止query账户与body账户冲突，且不写入 | 400 | PASS | PASS |
| API-04/old_revision | 更正后重跑旧修订不复活，版本3保持 | 200 | PASS | PASS |
| API-04/write_failure | SQL发布失败500，响应隐藏内部错误，输入/投影/版本整批回滚 | 500 | PASS | PASS |
| API-05/history | 完整事件历史、排序、创建时间及行版本 | 200 | PASS | PASS |
| API-05/page1 | 第一页返回快照版本2 | 200 | PASS | PASS |
| API-05/page2 | 第二页带version2返回第二条事件 | 200 | PASS | PASS |
| API-05/void_latest | 最高VOID仍可查，业务字段为null | 200 | PASS | PASS |
| API-05/void_history | history=true保留原成交和VOID两条修订 | 200 | PASS | PASS |
| API-05/missing_version | 第二页不带版本400 | 400 | PASS | PASS |
| API-05/stale_version | 更正后用旧版本翻页409 | 409 | PASS | PASS |
| API-05/unknown_account | 不存在账户404 | 404 | PASS | PASS |
| API-05/missing_account | 缺少账户400 | 400 | PASS | PASS |
| API-05/unauthorized | 缺少Bearer返回401且不泄露业务数据 | 401 | PASS | PASS |
| API-06/import | 两条估值价首次导入added2/version1 | 200 | PASS | PASS |
| API-06/duplicate | 重复估值价duplicates2/version2，不推进版本 | 200 | PASS | PASS |
| API-06/correct | 估值修订至120，版本3、权益120 | 200 | PASS | PASS |
| API-06/invalid_decimal | 科学计数法400，原状态不变 | 400 | PASS | PASS |
| API-06/negative_price | 负价格422 INVALID_PRICE，原状态不变 | 422 | PASS | PASS |
| API-06/missing_account | 缺少账户400 | 400 | PASS | PASS |
| API-06/batch_limit | 1001条价格触发413，原版本不变 | 413 | PASS | PASS |
| API-06/unknown_account | 不存在账户404 | 404 | PASS | PASS |
| API-06/unauthorized | 缺少Bearer返回401且不泄露业务数据 | 401 | PASS | PASS |
| API-06/post_query | POST禁止query账户与body账户冲突，且不写入 | 400 | PASS | PASS |
| API-06/void_price | 撤回最新估值，旧观测陈旧，数量保留且权益null | 200 | PASS | PASS |
| API-06/write_failure | 价格发布失败500，输入/投影/版本整批回滚 | 500 | PASS | PASS |
| API-07/balances | 实际BTC数量1、权益110；ETH和USDT数量0 | 200 | PASS | PASS |
| API-07/empty | 空账户items=[]、权益0 | 200 | PASS | PASS |
| API-07/stale_mark | 陈旧价保留数量与观测，但权益和依赖金额null | 200 | PASS | PASS |
| API-07/invalid_at | 时间小数超过微秒400 | 400 | PASS | PASS |
| API-07/get_body | GET拒绝非空JSON body | 400 | PASS | PASS |
| API-07/duplicate_account | 重复account_id不允许覆盖 | 400 | PASS | PASS |
| API-07/missing_account | 缺少账户400 | 400 | PASS | PASS |
| API-07/unknown_account | 不存在账户404 | 404 | PASS | PASS |
| API-07/unauthorized | 缺少Bearer返回401且不泄露业务数据 | 401 | PASS | PASS |
| API-08/summary | 110-0-101=9，日链接率9/101 | 200 | PASS | PASS |
| API-08/corrected | 115-0-101=14，版本3 | 200 | PASS | PASS |
| API-08/no_events | 空账户无事件422，不能伪造收益 | 422 | PASS | PASS |
| API-08/date_pair | 日期只给一端422 INVALID_DATE_RANGE | 422 | PASS | PASS |
| API-08/missing_account | 缺少账户400 | 400 | PASS | PASS |
| API-08/unknown_account | 不存在账户404 | 404 | PASS | PASS |
| API-08/unauthorized | 缺少Bearer返回401且不泄露业务数据 | 401 | PASS | PASS |
| API-09/daily | 账户每日PNL9，日率及累计率均9/101 | 200 | PASS | PASS |
| API-09/btc | BTC资产变化110，不扣内部买卖流 | 200 | PASS | PASS |
| API-09/zero_asset | 零持仓ETH资产日值和收益率均0 | 200 | PASS | PASS |
| API-09/invalid_asset | 小写资产语法400 | 400 | PASS | PASS |
| API-09/unsupported_asset | 未配置资产DOGE，422 | 422 | PASS | PASS |
| API-09/missing_account | 缺少账户400 | 400 | PASS | PASS |
| API-09/unknown_account | 不存在账户404 | 404 | PASS | PASS |
| API-09/unauthorized | 缺少Bearer返回401且不泄露业务数据 | 401 | PASS | PASS |
| API-10/healthy | 免认证存活200 | 200 | PASS | PASS |
| API-10/unready_dependency | 依赖损坏仍存活200 | 200 | PASS | PASS |
| API-10/unknown_query | 健康接口未知参数400 | 400 | PASS | PASS |
| API-11/ready | 免认证就绪200，真实检查依赖 | 200 | PASS | PASS |
| API-11/unready | 依赖异常503 not_ready | 503 | PASS | PASS |
| API-11/unknown_query | 就绪接口未知参数400 | 400 | PASS | PASS |
| API-12/all | 费用独立扣减：closing=-1/U=10/total=9/ROI=.09 | 200 | PASS | PASS |
| API-12/asset | 按基础资产汇总，asset=BTC、symbol=null | 200 | PASS | PASS |
| API-12/symbol | 按BTC-USDT汇总，asset=null | 200 | PASS | PASS |
| API-12/cumulative | 累计模式，周期起点来自分析起点 | 200 | PASS | PASS |
| API-12/corrected | 买价95，closing=-1/U=15/total=14/ROI=14/95 | 200 | PASS | PASS |
| API-12/invalid_mode | 未知mode返回400 | 400 | PASS | PASS |
| API-12/missing_account | 缺少账户400 | 400 | PASS | PASS |
| API-12/unknown_account | 不存在账户404 | 404 | PASS | PASS |
| API-12/unauthorized | 缺少Bearer返回401且不泄露业务数据 | 401 | PASS | PASS |
| API-13/allocation | 权益110，BTC占比1，ETH/USDT占比0 | 200 | PASS | PASS |
| API-13/empty | 空账户权益0、items=[] | 200 | PASS | PASS |
| API-13/invalid_at | 非法at400 | 400 | PASS | PASS |
| API-13/missing_account | 缺少账户400 | 400 | PASS | PASS |
| API-13/unknown_account | 不存在账户404 | 404 | PASS | PASS |
| API-13/unauthorized | 缺少Bearer返回401且不泄露业务数据 | 401 | PASS | PASS |
| API-14/missing_start | 起点缺价，基准收益率null并说明缺价 | 200 | PASS | PASS |
| API-14/complete | 边界价格100→110，基准收益率0.1 | 200 | PASS | PASS |
| API-14/no_events | 空账户422 NO_EVENTS | 422 | PASS | PASS |
| API-14/invalid_date | 非法日期400 | 400 | PASS | PASS |
| API-14/missing_account | 缺少账户400 | 400 | PASS | PASS |
| API-14/unknown_account | 不存在账户404 | 404 | PASS | PASS |
| API-14/unauthorized | 缺少Bearer返回401且不泄露业务数据 | 401 | PASS | PASS |
| API-15/unavailable | 通知属于M3，当前固定503 M3_REQUIRED | 503 | PASS | PASS |
| API-15/unknown_query | 占位接口也拒绝未知query | 400 | PASS | PASS |
| API-15/unauthorized | 缺少Bearer返回401且不泄露业务数据 | 401 | PASS | PASS |

## 7. 执行与原始证据

新增入口为[内存HTTP测试](../biz/adaptor/httpcompat/m1_contract_test.go)、[MySQL HTTP测试](../tests/integration/m1_contract_test.go)，共享[只读执行器](../tests/testutil/m1_contract.go)。执行器只读取预期，不提供捕获/覆盖金样例模式。测试Provider隔离只用于fixture，不进入生产路径。

```bash
go test -race ./...
go vet ./...
go vet -tags=integration,performance ./biz/infra/mapper/mysql ./tests/integration
go build ./cmd/...
make check-generated

# 专用MySQL测试实例，账户需有创建/删除随机测试库的权限
export PNL_TEST_MYSQL_DSN='test_admin:YOUR_TEST_PASSWORD@tcp(127.0.0.1:3307)/'
go test -race -tags=integration ./biz/infra/mapper/mysql ./tests/integration -count=1 -timeout=240s

# 单独复验逐接口JSON；可用PNL_M1_API_REPORT指定结果清单输出文件
go test -race ./biz/adaptor/httpcompat -run '^TestM1APIContracts$' -count=1 -v
go test -race -tags=integration ./tests/integration -run '^TestM1APIContractsMySQL$' -count=1 -v -timeout=240s
```

上述实际检查通过。Go1.25.5/darwin/arm64，MySQL8.4.7；本轮独立容器及随机库与已有项目数据隔离。源HEAD为 `69c834ac9113` 加既有未提交工作和本轮新增测试/文档，未自动commit。

- [内存HTTP逐场景证据](evidence/m1-api-memory.json)：请求哈希、完整预期/实际body哈希、状态码及后置查询数量。
- [MySQL HTTP逐场景证据](evidence/m1-api-mysql.json)：同一组场景在真实SQL下的结果。
- [独立核对及保留清单](evidence/m1-api-review.json)：金融推导、环境、样例文件哈希、原始非Markdown文件保留哈希及执行范围。

本次只增加测试与文档，未重复运行Compose和性能测量；此前相关结果仍见[P07报告](p07-report.md)与[Provider精简报告](refactoring-report.md)，不冒用为本次重新测量。
