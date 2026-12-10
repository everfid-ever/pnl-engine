# P06实现报告与HTTP运行

日期：2026-12-10 · 基线：v0.3 · rules_version：zeng-pnl-v1 · 阶段：M1/P06

工程结构已迁移为architecture-v2；下文仅保留该阶段业务证据，当前生成/装配流程以Agents为准，代码链接已映射到现位置。当前统一构造、DTO和接口规范见[Agents](Agents.md)，迁移证据见[重构报告](refactoring-report.md)。
本文保留P06的历史范围和证据；当前P07 CSV与M1后端本地自动检查已完成，见[P07报告](p07-report.md)，下一步为P08关闭D05。
当前交付边界按用户要求调整：本仓库仅后端API、CSV与Compose，内置Web已移除；文中的早期Web计划属于历史范围，独立前端见[前端设计](frontend-design.md)。
## 1. 完成范围

基于P05提交f5b2150，实现API-01–14全部REST操作、单操作员Bearer认证、严格输入、统一信封/错误、事件历史分页、金融查询、健康/就绪及实际服务进程。API-15返回503 FEATURE_UNAVAILABLE，WebSocket留M3。

没有新增第三方依赖，没有改动SQL迁移、金融公式、规则版本、canonical输入格式或六组金样例。核心只提取既有交易汇总与占比计算为可复用函数，供选中范围和独立时点查询使用；五组原独立fixture继续通过。

未自动提交Git。CSV/Web、M1负载和完整交付留P07；D05及M2–M4未完成，不能据此宣称项目最终对齐。

## 2. 代码与职责

| 位置 | 责任 |
|---|---|
| [api.go](../biz/adaptor/httpcompat/api.go) | 当前由Hertz生成业务路由，认证、服务生成request_id、信封/错误、日志、健康特例 |
| [input.go](../biz/application/service/binding.go) | 严格对象、类型、时间、整数范围、金额语法与2MiB正文 |
| [分组Controller](../biz/adaptor/controller/pnl_api/analysis_service.go) | 14 REST及阶段声明，协议DTO/参数转换 |
| [configuration.go](../biz/domain/portfolio/configuration.go) | 只读规则副本与配置查询 |
| [readiness.go](../biz/domain/portfolio/readiness.go) | 就绪检查及消费方ReadinessStorage契约 |
| [events.go](../biz/domain/portfolio/events.go) | 事件最高修订、筛选、排序及版本分页 |
| [query.go](../biz/domain/portfolio/query.go) | 一致快照内默认/显式/累计周期、持仓、占比、交易汇总与每日查询编排 |
| [analyze.go](../biz/domain/pnl/analyze.go) / [trade.go](../biz/domain/pnl/trade.go) | 提取Allocations和SummarizeTrades，金额/比率唯一计算位置 |
| [check.go](../biz/infra/mapper/mysql/check.go) | 只读检查迁移元数据、五张InnoDB业务表 |
| [jsonstrict](../pkg/jsonstrict/json.go) | 重复键/null/UTF-8/嵌套/单值扫描；复用于HTTP、离线CLI和规则文件 |
| [cmd/pnl-engine](../cmd/pnl-engine/main.go) / [config.go](../biz/conf/config.go) | 环境/规则校验、构造、监听、超时及信号关闭 |

当前依赖Controller→Application接口→PortfolioDomain→pnl；Mapper实现Domain消费方IPortfolioRepository和IReadinessRepository。当前HTTP Controller使用Provider中的Application Service及生成Req/Resp调用PortfolioDomain，没有SQL/事务对象或金融运算。当前由Provider/Wire装配Service，Controller经Provider.Get调用，协议输出集中httpx；httpcompat保留原HTTP生命周期和认证。

事件分页在Service对一次Snapshot进行最高修订、过滤、排序和切页，不在Handler再查一次版本。资产占比独立调用时点持仓，不再要求先有完整日；交易范围过滤后由pnl重新汇总，未选中资产缺价不会污染选中范围。

## 3. 实际协议

- REST金融字段、14个操作和错误以[API文档](api.md)为准。metric_basis和交易value_basis位于meta，实际from/to/at位于data。版本为uint64十进制字符串；金额/比率为字符串或null。
- 字段名精确区分大小写；未知/重复字段、null、第二个顶层值、无效UTF-8或超过64层拒绝。HTTP正文最多2097152字节，含未知长度流式正文。批次500/1000，超过返回413。
- JSON整数revision按uint32且从1起；sequence为uint64正整数字符串，data_version允许0。时间必须Z结尾，最多6位小数秒。普通小数字符串语法错误/JSON number为400；合法数值超过输入精度/幅度或业务约束为422。
- 不接受重复Content-Type或压缩正文；支持application/json及charset=utf-8。查询参数未知/重复或格式错误400；业务日期范围错误422。未支持的方法/路径404，认证先于业务分发。
- Token为32–256位ASCII Bearer字符，通过PNL_OPERATOR_TOKEN注入；仅接受一个Authorization头，固定长度SHA-256后常量时间比较。不会回显或记录Token、DSN、原始URL/query/Header/body/内部错误。
- request_id由服务生成，req-加32位十六进制，不信任调用方自带ID。X-Request-ID与成功meta或错误request_id相同；所有响应no-store。
- history=false仍包含最高VOID，VOID业务字段为null；history=true保留所有修订。第二页必须带data_version，过期409 DATA_CHANGED。服务不保存分页会话。
- scope为all/asset/symbol；all和symbol返回币对桶，asset返回基础资产桶，非适用身份字段为null。累计模式起点固定为分析起点，M1仍有366日保护，不能静默截掉历史。

## 4. 就绪和生命周期

GET /healthz、GET /readyz为根路径，无需Token且不使用业务信封。存活不访问数据库；就绪在3秒上下文内检查迁移version/checksum/dirty、五业务表及当次枚举账户的完整投影/规则版本。缺价/陈旧价只影响金融金额，不使全局就绪失败。

就绪不执行迁移或修复。账户规则未匹配或投影损坏保持不就绪，需用P05显式维护。未启用Kafka/Redis/ClickHouse不被假装为已运行依赖。M1就绪仍逐账户扫描快照，后续规模验证和优化留M2/M4。

默认监听127.0.0.1:8080；不自动读取.env，不自动迁移或重建。初次数据库不可连接时启动失败；已连接但尚未迁移可启动，readyz=503，直到外部迁移完成。

| 配置 | 默认/约束 |
|---|---|
| PNL_MYSQL_DSN | 必填；数据库需存在 |
| PNL_OPERATOR_TOKEN | 必填；32–256字符 |
| PNL_RULES_FILE | config/rules.json；严格JSON、最多1MiB |
| PNL_ADDR | 127.0.0.1:8080；可用端口0作隔离测试 |
| PNL_REQUEST_TIMEOUT | 30s；正值且<=5m，传递context取消 |
| PNL_SHUTDOWN_TIMEOUT | 10s；正值且<=5m |

HTTP Header读取5秒、完整读取10秒、WriteTimeout=请求预算+5秒、空闲60秒、头部32KiB。计算仍为有界完整回放，context在用例边界检查，不承诺抢占CPU计算。SIGINT/SIGTERM先Shutdown等待请求；预算耗尽则取消并关闭连接，最后关闭数据库。

日志是JSON，只记录request_id、路由模板、账户、发布版本、错误分类及耗时，不输出配置集合或原始异常。详细配置见[.env.example](../.env.example)。

## 5. 本地运行与G演示

先创建空MySQL 8.4.x数据库，并填写自己的DSN。Token只在环境/内存中使用。

```bash
export PNL_MYSQL_DSN='pnl:YOUR_PASSWORD@tcp(127.0.0.1:3306)/pnl_engine'
export PNL_OPERATOR_TOKEN="$(python3 -c 'import secrets; print(secrets.token_hex(32))')"
go run ./cmd/pnl-db migrate
go run ./cmd/pnl-engine
```

另一个终端使用相同Token；例如从同一启动环境将服务置于后台，或提前设置相同的环境变量。以下命令按fixture保留稳定身份，先导价格再导事件：

```bash
curl -sS http://127.0.0.1:8080/healthz
curl -sS http://127.0.0.1:8080/readyz
curl -sS -H "Authorization: Bearer $PNL_OPERATOR_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"account_id":"demo","name":"演示账户"}' \
  http://127.0.0.1:8080/account/create
python3 -c 'import json; v=json.load(open("testdata/g/input.json")); print(json.dumps({"account_id":"demo","prices":v["prices"]}))' | \
  curl -sS -H "Authorization: Bearer $PNL_OPERATOR_TOKEN" \
  -H 'Content-Type: application/json' --data-binary @- \
  http://127.0.0.1:8080/valuation_price/import
python3 -c 'import json; v=json.load(open("testdata/g/input.json")); print(json.dumps({"account_id":"demo","events":v["events"]}))' | \
  curl -sS -H "Authorization: Bearer $PNL_OPERATOR_TOKEN" \
  -H 'Content-Type: application/json' --data-binary @- \
  http://127.0.0.1:8080/event/import
curl -sS -H "Authorization: Bearer $PNL_OPERATOR_TOKEN" \
  'http://127.0.0.1:8080/analysis/asset_summary?account_id=demo&from_date=2026-12-08&to_date=2026-12-09'
curl -sS -H "Authorization: Bearer $PNL_OPERATOR_TOKEN" \
  'http://127.0.0.1:8080/analysis/trade_pnl?account_id=demo&from_date=2026-12-08&to_date=2026-12-09'
```

期望价格版本1、事件版本2、账户PNL=9、交易closing=-1/U=10/total=9/ROI=0.09。重复原事件返回duplicates=2、版本仍2。demo已有其他修订时不能按空库版本预期签收，使用新账户/新专用库。

演示必须显式指定固定日期；实际服务时钟会前进，默认30完整日可能包含fixture没有行情的后续日期，相关金额为null符合缺价协议。持仓/占比可显式at=2026-12-08T23:59:01Z。

## 6. 验证记录

环境Go1.25.5/darwin/arm64；专用mysql:8.4.7容器。无新增依赖，SQL迁移和canonical金样例未改变。下列检查在相同工作副本执行，写入仓库后再复核：

```bash
go fmt ./...
go test ./...
go test -race ./...
go vet ./...
go vet -tags=integration ./biz/infra/mapper/mysql
go test -race -tags=integration ./biz/infra/mapper/mysql ./tests/integration -count=1 -v -timeout=120s
go build ./cmd/...
go list -f '{{.ImportPath}}: {{join .Imports ", "}}' ./biz/adaptor/controller/pnl_api ./biz/domain/portfolio ./biz/infra/mapper/mysql
```

适用检查PASS。集成检查需要PNL_TEST_MYSQL_DSN，仅创建随机pnl_test_专用库并清理自己创建成功的库，忽略DSN已有数据库名；缺配置仍明确BLOCKED/失败。构建二进制和运行临时文件没有加入仓库。

| 范围 | P06证据 |
|---|---|
| Z12/Z13接口 | BTC起始缺价/null与独立正收益0.1样例、无BTC持仓基准、实际持仓占比/空权益 |
| Z18/Z19 HTTP部分 | G重试、trade-2改价95得到PNL14、旧修订不复活、标准语法及canonical回归 |
| Z20/Z22 HTTP部分 | 真实SQL触发器使发布失败，HTTP500不泄露驱动文本，输入/结果/版本不变；重试成功；分页旧版本409，一页只读一次Snapshot |
| Z23/Z24协议部分 | 2MiB精确边界与超限、未知长度正文、500/501事件与1000/1001价格、366/367日；嵌套重复键/大小写未知键/null/额外值、金额number/科学计数、uint溢出、微秒/UTC、Content-Type |
| Z25本阶段 | 全部14 REST、API-15阶段503、400/401/404/409/413/422/500/503、默认/显式/累计范围、空账户/当天输入、已知/未知金额与指标元数据 |
| Z28本阶段 | 根健康特例、迁移未就绪/dirty、规则切换、投影损坏、缺价不降全局就绪、配置/日志无凭据 |
| 过滤和计算回归 | 多资产交易总PNL=0；BTC范围PNL10/ROI0.1；ETH缺价使全部总额null，但BTC范围保持10。旧五组fixture及六组canonical金样例通过 |

HTTP单测使用测试文件内Storage，但Service和pnl为真实实现。MySQL integration使用真实TCP HTTP服务、真实Storage和事务；包括服务重装配后读取相同版本/业务值，并回归P05故障/并发/快照测试。

额外实际启动pnl-engine二进制，经HTTP创建账户、导入G，得到PNL=9/ROI=0.09/data_version=2，重试duplicates=2。暂停本次数据库容器时readyz=503而healthz=200；恢复后readyz=200。发送SIGTERM退出码0并记录server stopped。检查运行日志无Token/DSN/密码，测试进程和专用样例库已清理。此证据不扩大为M4完整故障/负载验收。

## 7. 下一步和限制

P07实现CSV批次/稳定身份/准确物理行号、Web完整指标与版本一致展示、运行配置/Compose、M1的1000/10000事件性能和新环境复现。本次没有把curl样例冒充CSV或页面交付。

读查询、写入及就绪校验仍以完整扫描/回放为正确性基线；M2增量、稀疏、第三币和多计价币必须按计划实施并关闭D05。Kafka/WS/Redis/ClickHouse/批调度、多来源、多实例和最终恢复/负载未完成。P06通过不代表M1或Z01–Z40最终验收通过。
