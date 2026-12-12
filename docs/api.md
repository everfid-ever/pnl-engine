# pnl-engine 接口文档

版本：v0.5 · 日期：2026-12-12 · 状态：M1兼容；多计价币REST/CSV/SQL已实现并本地验证；独立前端另行实现；M3 WebSocket待实现；M1金融v0.3/zeng-pnl-v1保持，v2规则为zeng-pnl-v2

业务定义见[需求](requirements.md)，来源决策见[对齐基线](zeng-alignment.md)。当前已提供本地可运行HTTP服务，命令和证据见[P06报告](p06-report.md)，未部署为公共服务。接口名和JSON结构是本项目补充，指标含义受对齐基线约束。

逐接口可重放请求、完整预期响应与实际验收结果见[M1接口验收报告](m1-api-acceptance.md)。GET按query及无正文描述，POST保存实际JSON；固定时钟与request_id规范化规则在报告中说明。

M2规划见[D05分配规则](d05-multi-quote-allocation.md)及[M2实现计划](m2-implementation-plan.md)。M1的v0.4响应集合保持；v0.5新增字段见[规则与接口契约](m2-contract.md)。[持久化与接口报告](multi-quote-persistence.md)给出39个真实SQL/HTTP完整请求响应、CSV和迁移运行说明。multi_quote只在v2分配规则下为true；incremental在v2+范围增量仓储下为true，M1/完整回放后端仍false。

## 1. 操作清单与阶段

路径采用业务/用例命名，无公共前缀；多单词使用 snake_case。M1为14个REST操作，M3增加1个WebSocket升级入口；不能继续按旧“11接口即完成”验收。

| ID | 方法及路径 | 用途 | 阶段 |
|---|---|---|---|
| API-01 | POST /account/create | 创建账户 | M1 |
| API-02 | GET /account/list | 账户列表 | M1 |
| API-03 | GET /config/get | 资产、币对、规则和阶段能力 | M1 |
| API-04 | POST /event/import | 事件及完整修订 | M1 |
| API-05 | GET /event/list | 输入/修订历史 | M1 |
| API-06 | POST /valuation_price/import | 价格及修订 | M1 |
| API-07 | GET /analysis/balances | 实际持仓与市值 | M1 |
| API-08 | GET /analysis/asset_summary | 账户资产期间金额与收益率 | M1 |
| API-09 | GET /analysis/asset_daily | 账户/资产每日金额与收益率 | M1 |
| API-10 | GET /healthz，根路径 | 存活 | M1 |
| API-11 | GET /readyz，根路径 | 已启用依赖、迁移和规则就绪 | M1 |
| API-12 | GET /analysis/trade_pnl | 币对/基础资产/全部币对交易统计 | M1/M2 |
| API-13 | GET /analysis/asset_allocation | 资产占比 | M1 |
| API-14 | GET /analysis/btc_benchmark | BTC同期基准 | M1 |
| API-15 | GET /notification/stream，WebSocket升级 | 提交后版本通知 | M3 |

## 2. 通用协议

后端不托管HTML/CSS/JS、无SPA fallback；除GET /healthz与GET /readyz，其他请求先校验Bearer。访问/、/index.html、/styles.css、/app.mjs、/model.mjs、/icon.svg等旧页面路径，无Token返回401，合法Token返回404，均无页面内容。当前未配置跨源CORS；独立前端通过开发代理或部署网关访问各业务路径，不应自行假定浏览器可直接跨源调用。

### 2.1 路径与账户范围

所有业务路径直接从根开始，例如 `/account/create`、`/analysis/asset_summary`，没有 API 公共前缀或 URL 版本段。旧路径已经下线，不提供别名或重定向，合法 Token 访问旧路径返回404。路径对大小写和末尾斜杠敏感。本文 v0.5 是协议文档修订号，不写入 URL。

- `GET /event/list` 和六个 `/analysis/` 查询必须在 query 提供且仅提供一个非空 `account_id`；GET 不接受非空正文。
- `POST /account/create`、`POST /event/import`、`POST /valuation_price/import` 的 `account_id` 必须是 JSON body 的顶层字符串。POST 不接受查询参数，不从 URL、GET body、请求头或其他位置补齐账户。
- `GET /account/list`、`GET /config/get` 是全局查询，不接受 `account_id` 或其他未定义参数。
- `GET /notification/stream` 仍是 M3 占位；账户范围放 query，当前未启用时返回503 FEATURE_UNAVAILABLE。
- 缺失、空、重复、非字符串账户字段以及重复/未知 query 均为400。账户语法与不存在账户的处理仍遵守后文规则。

例：`GET /analysis/asset_summary?account_id=demo&from_date=2026-12-08&to_date=2026-12-09`；事件导入正文为 `{"account_id":"demo","events":[...]}`，估值价导入正文为 `{"account_id":"demo","prices":[...]}`。

### 2.2 输入类型

- REST业务接口使用Bearer操作员Token，运行配置为PNL_OPERATOR_TOKEN（32–256位ASCII Bearer字符）；写入Content-Type为application/json。Token、DSN不得出现在日志或配置响应中。
- 账户ID为1–64位ASCII：字母数字开头，后续字母数字/`_`/`-`。事件ID为1–96位，可增加`._:`，区分大小写。资产为`[A-Z][A-Z0-9]{0,15}`，币对由配置定义base/quote，标准显示为BASE-QUOTE。
- revision为JSON整数1–4294967295；sequence/data_version为uint64范围的十进制字符串，sequence从1起。超范围在应用边界拒绝，不等待SQL溢出。
- 金额/价格/数量为普通十进制字符串，最多18位小数、绝对值<10^20，满足资产与币对精度。不接收科学计数法、JSON number、NaN或Infinity。输出金额/比率为字符串或null。
- 时间RFC3339 UTC、Z结尾、最多微秒，范围1000-01-01至本次请求捕获时钟；日期YYYY-MM-DD。发生时间不能在未来，系统创建时间不参与业务去重。
- 未知/重复JSON字段、额外顶层JSON值、错误类型、非法null拒绝；HTTP字段名区分大小写，UTF-8且嵌套最多64层，未知或重复查询参数同样400。不支持压缩请求体；Content-Type允许application/json或带charset=utf-8，重复该头拒绝。输入格式错误400，合法格式但违反精度/业务约束422。

### 2.3 信封、版本与空值

```json
{"data":{"added":2,"duplicates":0},"meta":{"request_id":"req-1","data_version":"2","rules_version":"zeng-pnl-v1"}}
```

```json
{"error":{"code":"VALIDATION_FAILED","message":"历史估值缺失","details":{"reason":"MISSING_HISTORICAL_PRICE","field":"/events/0/payload/asset","event_id":"in-1"}},"request_id":"req-2"}
```

响应设置X-Request-ID和Cache-Control:no-store。request_id由服务生成（req-加32位十六进制），不回显客户端自带ID；成功的meta.request_id或错误的request_id与响应头一致。金融metric_basis及交易value_basis位于meta，实际from/to/at位于data。账户读取/输入返回data_version；金融结果同时返回rules_version、metric_basis及实际业务边界，账户外接口不伪造账户版本。rates均为比率字符串，0.1表示10%。

issues统一为`{asset,at,reason}`，reason仅MISSING_PRICE/STALE_PRICE。查不到价时mark_price_usdt、mark_at均null；陈旧价时这两字段保留最近观测供诊断，market_value等依赖金额为null。零仓位市值0、无需价，非USDT mark字段可null。未知不填0。

### 2.4 状态和错误

| HTTP | code | 情况 |
|---|---|---|
| 400 | INVALID_REQUEST | JSON/字段/格式/范围类型错误、错误Content-Type |
| 401 | UNAUTHORIZED | 认证失败 |
| 404 | NOT_FOUND | 路由/账户不存在 |
| 409 | ACCOUNT_EXISTS | 同账户ID不同名称 |
| 409 | INPUT_CONFLICT | 同身份同修订不同规范内容 |
| 409 | REVISION_CONFLICT | 新修订跳号或不从1开始 |
| 409 | DATA_CHANGED | 翻页版本不一致 |
| 413 | BATCH_TOO_LARGE | 正文/批次数量超限 |
| 422 | VALIDATION_FAILED | 有效格式的业务约束失败 |
| 422 | LIMIT_EXCEEDED | 配置保护限额超出 |
| 503 | FEATURE_UNAVAILABLE | 当前明确声明的阶段尚未启用该操作 |
| 503 | UNAVAILABLE | 依赖/当前规则发布不可用 |
| 500 | INTERNAL_ERROR | 未预期内部错误 |

VALIDATION_FAILED.reason：UNSUPPORTED_ASSET、UNSUPPORTED_SYMBOL、INVALID_FEE、INVALID_BASIS、INVALID_OPENING、INSUFFICIENT_BALANCE、MISSING_HISTORICAL_PRICE、AMBIGUOUS_EVENT_ORDER、INVALID_DATE_RANGE、BEFORE_ANALYSIS_START、NO_EVENTS、NO_COMPLETE_DAYS、INVALID_AT、INVALID_PRICE、PRECISION_EXCEEDED、DUPLICATE_BATCH_ID、INVALID_EVENT、INVALID_QUOTE_AMOUNT。例如价格字符串不可解析为普通小数是400，合法小数<=0是422 INVALID_PRICE。

## 3. 账户与配置

### API-01 POST /account/create

请求`{"account_id":"demo","name":"演示账户"}`。name去首尾空白后1–128个Unicode码点。初始data_version=0，201；同ID同规范名称重试200，异名409。返回account_id/name/data_version/created_at。暂不提供改名/删除。

### API-02 GET /account/list

返回`{items:[{account_id,name,data_version,created_at}]}`，按account_id排序。M1默认100账户、一次返回；最终上限随M4目标负载锁定，任何调整同步配置与验收。

### API-03 GET /config/get

返回stage、capabilities、valuation_asset=USDT、rules_version、rate_method、assets、symbols、估值策略及limits。assets包含asset/quantity_scale；symbols包含symbol/base/quote/price_scale/settlement_scale。M1默认USDT18、BTC8、ETH8，BASE-USDT价格/结算8位。

默认M1规则下stage=M1_P07，capabilities.rest_operations=14、csv=true、web=false。web仅表示本后端是否托管内置页面，不限制独立前端调用API；默认M1的multi_quote/incremental/kafka/websocket/redis/clickhouse仍为false；v2的multi_quote=true，incremental按已验证仓储能力声明。

默认limits：accounts100/assets100/events_per_batch500/prices_per_batch1000/body_bytes2097152/event_records_per_account10000/price_records_per_account100000/query_days366/projection_rows_per_account100000。投影限额包含两类结果及初始UTC边界，不以366日查询上限截断输入历史；超限为422 LIMIT_EXCEEDED、reason=PROJECTION_ROWS。价格年龄普通/入账300秒、日边界900秒。配置变更影响输入兼容性时，重建/验证完成前readyz不可就绪。

## 4. 输入接口

### API-04 POST /event/import

请求`{"account_id":"demo","events":[...]}`，1–500条、正文<=2MiB。事件公共字段：event_id、revision、type；非VOID还必须有occurred_at、sequence、payload。VOID只允许已有身份的新修订，必须省略其余业务字段。

| type | payload | 规则 |
|---|---|---|
| OPENING | holdings数组，每项asset/quantity/basis_mode/total_cost_usdt? | 1–100项、资产不重复、quantity>0；最多一个且最早 |
| TRANSFER_IN | asset/quantity/basis_mode/total_cost_usdt? | quantity>0，统计买入侧 |
| TRANSFER_OUT | asset/quantity/basis_mode/total_cost_usdt? | quantity>0，余额足够，统计卖出侧 |
| TRADE | symbol/side/quantity/price/quote_amount/fee_asset/fee_amount/fee_category? | 已成交结果、全部币种已配置 |
| VOID | 无 | 先选最高修订再排除，不恢复旧记录 |

basis_mode为PROVIDED或REBASE_AT_MARK。PROVIDED必须给出非负total_cost_usdt，REBASE_AT_MARK必须省略；该字段表示本次统计入/出账的总成本/估值。USDT必须PROVIDED且等于quantity。所有非USDT期初/转入/转出仍需事件时价格，用于资产侧外部流；两种视图分别取值。

TRADE.side为BUY/SELL。quantity/price/quote_amount>0，quote_amount等于quantity×price按结算精度HalfEven所得；fee_amount>=0。M1允许base/USDT费用，M2允许配置资产；fee_category默认STANDARD，可为PT，PT是总费用子集。实际余额扣费用，但不将费用加到交易统计Bv。合并成交各腿与费用后余额不得为负；不以卖出收入必须覆盖全部费用等单腿限制拒绝已有余额足够的真实成交。费用必须有余额与估值。

同批同逻辑身份出现两次为422 DUPLICATE_BATCH_ID。成功同步200，data={added,duplicates}；有新增时一次推进版本并发布相应结果，纯重复不推进。任意失败整批输入/结果/版本回滚。修订可以改类型、时间、sequence和完整payload，不是patch。

```json
{"account_id":"demo","events":[{"event_id":"opening-1","revision":1,"type":"OPENING","occurred_at":"2026-12-08T09:00:00Z","sequence":"1","payload":{"holdings":[{"asset":"USDT","quantity":"101","basis_mode":"PROVIDED","total_cost_usdt":"101"}]}},{"event_id":"trade-2","revision":1,"type":"TRADE","occurred_at":"2026-12-08T10:00:00Z","sequence":"1","payload":{"symbol":"BTC-USDT","side":"BUY","quantity":"1","price":"100","quote_amount":"100","fee_asset":"USDT","fee_amount":"1"}}]}
```

提交未知/超时后原身份、原修订、原内容重试；不要生成新ID。没有通用幂等回执表。

### API-05 GET /event/list

参数account_id（必填）、event_id?、history=false、page=1、page_size=100（1–500）、data_version?（第二页起必填）。按event_id/revision排序，返回items/total/page/page_size。history=false取各身份最高修订，包含VOID；true包含所有修订。新增字段created_at、该行data_version、is_latest；VOID业务字段返回null。

meta.data_version来自当前一致快照，客户端传入版本不等则409 DATA_CHANGED，不保留服务器分页会话。账户不存在404，event_id无匹配为空。

### API-06 POST /valuation_price/import

请求`{"account_id":"demo","prices":[{asset,observed_at,revision,price_usdt,voided?}]}`，1–1000条、正文<=2MiB。非USDT已配置资产，价格>0，时间不未来；正常记录voided省略等于false。撤销已有观测用voided=true，并省略price_usdt。

身份为asset/observed_at；先取最高修订再过滤撤销。可同批撤销错误时间、添加正确时间。价格候选集合必须使已有事件的必需估值仍有效，否则422回滚；查询日末缺价本身允许null。成功200返回added/duplicates，与事件共用账户版本。

## 5. 查询范围与实际持仓

所有本节查询必须提供 query.account_id。日期查询from_date/to_date同时提供或都省略。默认最近30个完整UTC日，默认起点收敛到最早有效事件所在UTC日；显式区间不收敛。from<to，to<=当前UTC日期、最长366日、from不早于分析起点。无有效事件422 NO_EVENTS，无完整日422 NO_COMPLETE_DAYS。

金融查询均返回metric_basis。账户/资产为ZENG_ASSET_CHANGE，交易为ZENG_PERIOD_AGGREGATE；不能让客户端猜测字段属于哪个模型。

### API-07 GET /analysis/balances

at可选，默认请求捕获时刻。事件<at、价格<=at；显式at未来或早于分析起点422。空账户默认查询返回items=[]、equity_usdt="0"；空账户显式历史at为422 NO_EVENTS。

data={at,equity_usdt,items,issues}；items按asset排序，每项asset/quantity/market_value_usdt/mark_price_usdt/mark_at/valuation_status。valuation_status为COMPLETE/MISSING_PRICE/STALE_PRICE。数量为真实余额，包含费用影响；不再返回旧版移动成本C/R/U/basis字段。需要交易统计使用API-12，不能把两种holding混用。

## 6. 资产金额与收益率

### API-08 GET /analysis/asset_summary

日期参数遵循第5节。data包含from_date/to_date、start_equity_usdt/end_equity_usdt、external_in_usdt/external_out_usdt、pnl_usdt、cumulative_pnl_rate、rate_method、issues。期间金额按端点与外部流计算，累计比率按完整日序列链接，不能用金额除单个本金替代。

中间日缺价但端点可知时pnl仍可有值，cumulative_pnl_rate为null；端点未知则pnl为null。metric_basis=ZENG_ASSET_CHANGE。

### API-09 GET /analysis/asset_daily

日期参数同summary，asset可选；省略为账户汇总，提供为该资产。每天一项、不分页。data包含from_date/to_date/asset/items/rate_method。

items字段：date、opening_value_usdt、closing_value_usdt、external_in_usdt、external_out_usdt、pnl_usdt、daily_pnl_rate、cumulative_pnl_rate、issues。累计比率从本次查询from开始链接；不再输出或扣除internal_flow_usdt。无交易日仍估值，未知值为null且曲线断开。

## 7. 交易PNL与附加指标

### API-12 GET /analysis/trade_pnl

日期参数同第5节，另有asset或symbol，互斥；都省略为全部币对。mode默认period；mode=cumulative时from固定为分析起点，只接受可选to_date（省略取当前UTC日），不能额外提供from_date；M1同样受366日查询保护限制，不能静默截短累计起点。M1每个base仅一个USDT币对；v2按D05全规则分配后筛选，symbol返回原币quote对象，asset返回已算各桶之和并省略raw_quote；全部/资产/币对的ROI均用所纳入总PNL除以总Bv。

data包含from_date/to_date/scope/items/totals/issues。scope为all、asset或symbol；all/symbol输出币对桶（asset=null、symbol有值），asset输出基础资产桶（asset有值、symbol=null）。过滤后重新按选中桶计算totals和issues，不受其他未选中桶缺价影响。items中的每个统计桶有：

| 字段 | 含义 |
|---|---|
| asset、symbol | 资产/币对视图的身份，非适用项null |
| total_buy_base_amount、total_buy_value_usdt | 含一次期初/转入分配的Bq/Bv |
| total_sell_base_amount、total_sell_value_usdt | 含转出分配的Sq/Sv |
| average_buy_price_usdt、average_sell_price_usdt | 统计均价，不含费用资本化 |
| matched_base_amount、holding_base_amount | 公式配对/统计剩余量，不是真实quantity |
| fee_by_asset、total_fee_value_usdt、pt_fee_value_usdt | 分币种费用与USDT估值，PT是子集 |
| closing_pnl_usdt、unrealized_pnl_usdt、total_pnl_usdt | 需求第5节公式 |
| roi、diluted_cost_usdt | 零分母null，摊薄成本可负 |
| last_price_usdt、issues | 期末估值与原因 |

totals只汇总可相加的USDT金额和费用，roi=总PNL/总Bv，不汇总跨币种数量、均价或各桶ROI。返回metric_basis=ZENG_PERIOD_AGGREGATE、value_basis=QUOTE_CONVERTED；未知任一必要桶会使相关总额null。

### API-13 GET /analysis/asset_allocation

at规则同positions，data={at,equity_usdt,items,issues}，items为asset/market_value_usdt/ratio。权益>0且全部估值可用时ratio为市值/权益；权益0或未知时ratio=null，不能返回全部0冒充完整占比。

### API-14 GET /analysis/btc_benchmark

日期参数同第5节，data={from_date,to_date,start_price_usdt,end_price_usdt,btc_return_rate,issues}。使用该账户BTC价格，起始不可用时比率null；不需要账户持有BTC。M1配置必须包含BTC，才能签收该必需指标。

## 8. 健康与实时通知

### API-10 /healthz；API-11 /readyz

根路径，无Token。存活200`{"status":"ok"}`；就绪200`{"status":"ready"}`，依赖/迁移/规则重建未就绪503`{"status":"not_ready"}`。不使用业务信封，不公开秘密。单账户查询缺价不影响全局就绪；尚未启用的阶段组件不被伪装为已就绪。

### API-15 GET /notification/stream

M3启用WebSocket，query.account_id必填，URL中不得包含Token。非浏览器客户端可使用Authorization；浏览器客户端升级后5秒内发送authenticate消息提供Token，仅留内存，不写静态页面、URL或日志。通过认证前不订阅、不下发业务消息；检查允许的Origin，认证失败关闭连接。该协议是本项目补充，不引入用户注册系统。

认证成功先发送当前account/data_version/rules_version，随后推送`{type:"pnl_changed",account_id,data_version,rules_version,affected_from}`。只推送已提交版本；通知可重复，客户端按版本刷新。重连不得假设补齐每条历史通知，先查当前快照再刷新。

## 9. 固定演示预期

固定测试时钟2026-12-09T12:00:00Z。先创建账户，导入BTC10:00价格100、23:59价格110，再导入第4节事件。价格批次版本1、事件批次版本2。

查12月8日至9日：账户流入101、期末110、资产PNL=9、累计日收益率=9/101；BTC资产PNL=110、USDT资产PNL=−101。交易Bq=1/Bv=100/Sq=0/F=1，closing=−1、U=10、total=9、ROI=0.09、diluted_cost=100。持仓BTC实际quantity=1、USDT=0；占比BTC=1。BTC同期基准在另一个样例账户补足查询起点价格，避免改变本例版本计数。

把trade-2以revision=2改为价/金额95，其他不变：现金5、权益115、资产PNL=14；交易closing=−1、U=15、total=14、ROI=14/95、diluted_cost=95，账户版本3。旧版C=96/U=14的示例撤销。

这些金额已由M0离线CLI、独立expected字段及P06 HTTP验证，G、修订、幂等和SQL失败链路已通过真实MySQL；实际服务进程也复现G。CSV及Compose由P07实际验证，见[P07报告](p07-report.md)；M2本地后端已通过[统一验收](m2-acceptance.md)，M3–M4尚未完成。内置页面已移除，独立前端的组织和联调要求见[前端设计](frontend-design.md)，其实现与验收尚未完成。CSV与外部客户端复用同一模型和版本。

## 多计价币运行约定

v2的账户创建、事件/价格导入以及账户读响应meta增加rules_digest/allocation_policy；config的data增加指纹与完整规范权重，stage=MULTI_QUOTE、multi_quote=true。全局账户列表meta仍仅request_id；M1全部可选字段省略。TradePNL/TradeTotals增加base_market_values，symbol行另有raw_quote，字段含义与null规则见契约。

HTTP不迁移或自动重建。缺迁移、未绑定旧账户或配置/发布身份不匹配时返回503；同版本修改权重不可用重试修复，维护命令重建也拒绝RULES_VERSION_REUSED。规则切换和已发布结果损坏使用显式pnl-db rebuild，14个REST路径不新增维护入口。CSV沿用原表头，在v2成功摘要和进度中增加可选指纹/策略；批次仍各自原子，不把整份文件描述为一个事务。

## 检查点部署与兼容

数据库须显式迁移至004；缺迁移时现有就绪/业务接口继续按原约定拒绝。检查点只供多计价币维护恢复，未新增HTTP操作、参数或响应字段，也未手改生成DTO；M1完整JSON和v2可选字段保持。检查点损坏不影响现有HTTP/CSV完整回放，原输入/投影损坏仍按原规则拒绝。只读维护命令`pnl-db verify-recovery --account ID --rules FILE`的输出及回退说明见[检查点报告](checkpoint-recovery.md)。multi_quote仍随规则启用，incremental按v2规则及范围增量仓储能力输出。

## 普通追加部署与协议兼容

当前部署须显式迁移至004。合格多计价币新事件/价格经原/event/import和/valuation_price/import及CSV进入范围追加；补录、修订和撤回按历史尾部选择安全点，不可信或起点变化时同锁完整回放；重复完整校验输入/结果内容但不写。14个REST操作、IDL/生成字段、CSV表头、写响应和所有金融/null定义保持。未初始化旧账户的首次有效导入完整初始化，普通请求不迁移。

内部ExecutionStats/来源链不进入响应；M2本地后端整体验收通过，incremental在v2+范围增量仓储下为true。普通追加即时范围校验、查询/就绪的全量内容校验和显式维护的来源/金融校验分别说明，见[追加设计与证据](append-incremental.md)。缺迁移/规则身份不匹配按原503处理，资金不足/限额等仍沿原错误映射且不提交部分结果。

## 历史更正与协议兼容

现有/event/import、/valuation_price/import及CSV修订输入不变，没有新增路由、字段或客户端开关。相同修订重复仍原响应/版本；新修订仅改变既有data_version和相应金额。内部tail_replay、恢复边界和删除计数不暴露为HTTP字段，因此本次IDL及生成产物保持原字节。必需价撤回仍返回原422错误信封且整批不提交；可选诊断缺价仍null+issues。普通追加、历史尾部及稀疏查询已通过M2本地验收；查询保留全量内容摘要校验，金融回放从最近状态接续；incremental按v2/仓储能力声明。详见[历史更正设计与验收](historical-tail.md)。

## 稀疏存储与查询兼容

14个REST操作、路径、query/body载体及响应字段保持；IDL/生成DTO/Router不变。多计价币格式3从最近状态恢复后按每日边界重新估值，asset_daily仍逐日完整返回，不能用稀疏行数代替天数；金额/收益率仍字符串或显式null。无交易日的价格过期、缺价及收益链接继续原口径。查询不推进data_version、不写派生行、不延长through；默认窗口、366日限制、错误信封和M1保持。内部稀疏格式不出现在JSON，incremental按v2/仓储能力声明。见[稀疏状态与查询验收](sparse-state-query.md)。

## M2能力声明与查询校验范围

/config/get现有capabilities.incremental为true的条件是：v2固定权重规则已配置，且当前仓储实现已验收的IAppendRepository（现为MySQL）。M1、纯参考/序列化后端和不支持范围写的内存仓储为false；不增加字段或输入开关。声明不表示账户都已重建/就绪，也不承诺每请求仅访问新记录；未初始化、OPENING/起点变化或不可信检查点仍按原规则完整回退/拒绝，Ready与503规则保持。

有效分析查询仍在一个RR视图读取该账户全部事件/价格及已存资产/交易行，核对规范内容哈希、版本取值范围、计数、状态规则/schema、逐行摘要及发布头。金融回放从最近状态接续。查询不读取检查点，不重建输入来源链，也不执行完整历史金融差分；这些由只读verify-recovery专门验证。查询成本仍包含全历史内容校验，不能用366日窗口推断SQL只读366日。

原始内容/结果行在窗口外损坏仍会被全量内容校验发现；仅改成合法范围的输入发布版本不改变canonical内容哈希，属于显式来源审计范围。verify-recovery须结合verified/full_replay/rejected/recovered_from解释，不能只看verified=true。完整边界、并发快照和真实驱动读取数见[统一报告](m2-acceptance.md)。
