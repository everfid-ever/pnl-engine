# P07实现报告与M1阶段验收

日期：2026-12-10 · 基线：v0.3 · rules_version：zeng-pnl-v1 · 阶段：M1/P07

## 1. 阶段结论

基于P06提交8acc5dc，完成CSV真实导入、Web完整指标、Docker/Compose、配置生成、全新环境复现和1000/10000物理事件记录性能检查。M0–M1/P00–P07的实现与本地自动验收已完成；没有自动提交Git。

P07没有改变金融公式、Decimal规则、SQL迁移、canonical-v1或六组金样例，没有新增项目运行依赖。静态页面无需npm安装、前端构建或CDN。CSV和页面复用既有REST/Service/pnl，没有第二套金融计算。

这不是项目最终签收。D05仍待关闭，M2多计价币/第三币/增量、M3实时与数仓、M4多来源/多实例/最终负载和恢复均未完成。新环境由自动化在全新Compose项目和空数据卷验证；尚无另一位人工开发者独立签字的记录，不能把本报告写成独立人工审计。

## 2. 实现位置

| 位置 | 责任 |
|---|---|
| [CSV适配器](../internal/csvimport/import.go) / [HTTP发送](../internal/csvimport/client.go) | CSV/UTF-8/表头、物理行号、有界批次、原身份HTTP写入及错误映射 |
| [CLI入口](../cmd/pnl-cli/import.go) | import/ready参数、文件/环境、取消及输出 |
| [Web静态壳](../web/index.html) / [嵌入服务](../web/embed.go) | 同源页面和精确资源白名单，静态内容无运行凭据 |
| [Web取数模型](../web/model.mjs) / [展示](../web/app.mjs) | 一致版本/区间/时点、取消旧请求、完整指标与缺价图形 |
| [Dockerfile](../Dockerfile) / [Compose](../compose.yaml) | 三个Go命令、非root运行、MySQL/迁移/HTTP就绪与数据卷 |
| [配置生成](../scripts/init_env.py) | 0600、只创建不覆盖.env，不打印凭据 |
| [CSV样例](../testdata/csv/g-events.csv) / [价格](../testdata/csv/g-prices.csv) / [更正](../testdata/csv/g-correction.csv) | 与既有G相同稳定身份和revision=2改价95 |

源码依赖为CLI→csvimport→HTTP，HTTP→Service→pnl，Store实现Service消费方契约。Web只请求API；图形坐标可转换Number，金额/比率文本保持服务端字符串，不回算PNL、成本、收益率或占比。

## 3. CSV契约与失败边界

```bash
export PNL_OPERATOR_TOKEN='YOUR_PRIVATE_OPERATOR_TOKEN'
go run ./cmd/pnl-cli import --kind prices --file testdata/csv/g-prices.csv --account demo
go run ./cmd/pnl-cli import --kind events --file testdata/csv/g-events.csv --account demo
go run ./cmd/pnl-cli import --kind events --file testdata/csv/g-correction.csv --account demo
```

可选--url为HTTP(S)源地址，默认http://127.0.0.1:8080；不能含凭据、查询、片段或API路径。Token只读PNL_OPERATOR_TOKEN，不接受Token命令参数，也不跟随认证请求重定向。--timeout默认每批30秒，正值且<=5分钟。账户须先存在；CLI没有直写数据库路径。

| 文件 | 完整表头（顺序可调整，列名精确匹配） |
|---|---|
| events | event_id,revision,type,occurred_at,sequence,payload |
| prices | asset,observed_at,revision,voided,price_usdt |

UTF-8，仅允许文件开头BOM；未知/重复/缺失列拒绝。真正空物理行忽略，空白字符行仍是记录。payload为CSV引号转义后的JSON对象，可跨物理行；null/重复JSON键拒绝。VOID的时间/sequence/payload必须为空；正常价格voided为空等于false，撤价true且price_usdt为空。其他数值、精度、余额和历史价约束仍由同一API/Service检查，不把空字符串转成0。

事件每批<=500、价格<=1000，编码后正文<=2MiB；同逻辑身份遇下一条记录时结束上一批。价格身份把合法微秒UTC表示归一，事件不重新生成ID。按文件原顺序，不自动排序、跳过错误或重试。当前CSV文件最多32MiB，是M1读取保护而非最终规模目标；只缓冲一个批次，既有离线replay仍独立保留。

成功摘要JSON写stdout：account_id/kind/records/batches/added/duplicates/data_version/rules_version；批次进度写stderr，含batch/first_line/last_line/added/duplicates/data_version。有效表头但无数据行为0批，不发送空API批次，也不伪造账户版本。

错误映射为记录**起始物理行**，包含表头/BOM/空行影响；CSV语法使用ParseError.StartLine，成功记录用FieldPos(0)。服务端field数组索引或event_id可定位时报告确切行；候选依赖已有输入而无法归因某新记录时，只报告准确批次范围，不猜一行。未知读中断只报告已知批次起点，不虚构物理行0。

失败批次不算已确认，立即停止、退出码非零。前面已提交批次保留，未发送的当前批次整体丢弃。HTTP超时/网络错误/5xx可能发生在COMMIT后，明确标记结果未知；5xx即使返回非JSON正文也保持此提示，不打印原始正文。用原文件身份/修订重试，不生成新ID。500成功+第501条失败的实测错误行为502，修复重跑前500条均重复，只有最后1条新增。

## 4. Web完整指标与一致性

同源根路径/提供静态壳，业务仍由Bearer认证API读取。支持账户选择/创建、UTC日期和实际持仓时点、账户/资产日序列筛选、两种PNL、真实数量、分币种费用及PT、ROI/摊薄成本、BTC基准和占比。交易详情展开后给出全部买卖量/额、均价、配对/统计剩余量与费用，统计holding明确区别于实际quantity。

Token只在模块变量保留，连接后清空密码框；不入URL/localStorage/sessionStorage。退出/刷新清除Token与快照，静态HTML没有环境变量/运行凭据。资源精确白名单，CSP只允许同源脚本/样式/连接，无内联脚本/样式或远程字体。

取数先固定positions返回的at，再固定summary实际from/to，随后并行读取daily/trade/benchmark/allocation。只有整组data_version/rules_version、期间边界与时点一致才展示；不一致整组丢弃，最多重试3次。切换账户或编辑筛选使旧请求失效，避免旧请求覆盖新条件；持续更新时明确要求稍后刷新，不合并卡片。

空账户/仅当天输入允许展示实际持仓，期间PNL保持未知并说明原因。所有未知显示—；不变成0，曲线在null处断开。已知零值仍是点。示例期间盈亏40但中间缺价，累计率保持null，不用端点金额回算收益率。页面标明仅含已导入数据，不宣称来源历史完整或已实时接入。

实际Chrome截图：[桌面G](evidence/ui-desktop.png)、[交易详情](evidence/ui-trades.png)、[390px移动端](evidence/ui-mobile.png)、[缺价断线](evidence/ui-gap.png)。截图仅为合成样例，无凭据。

## 5. 全新Compose交付

```bash
python3 scripts/init_env.py
docker compose up --build --detach --wait
# 打开 http://127.0.0.1:8080
```

init_env拒绝覆盖已有.env，生成随机MySQL root/app密码及操作员Token，文件0600、不打印值；Compose读取.env，Go命令自身仍只读进程环境。浏览器从本地.env复制PNL_OPERATOR_TOKEN。默认只映射本机8080，MySQL不暴露宿主端口；PNL_HTTP_PORT可调整。原生Go运行继续使用自行提供的PNL_MYSQL_DSN。

Compose先等待MySQL健康，再运行pnl-db migrate，成功后启动app；app以UID65532运行，pnl-cli ready检查真实/readyz。数据在项目数据卷中，普通stop/down不删除卷；新环境可用不同project-name隔离。规则内容改变须新版本并显式重建，不能靠重启改标签。

实际从空项目、空卷和源码构建，容器内真实CLI导入G得到9、重跑duplicates=2/版本2，更正后14/版本3；重启app后原数据/版本不变。运行日志检查无Token/密码。具体结果见[Compose证据](evidence/compose-evidence.json)。没有把已运行的宿主Go环境当作容器复现证据。

## 6. M1性能：预先预算和实测

在执行前声明本地预算：1000记录导入15秒/查询3秒/完整计算2秒；10000记录导入120秒/查询5秒/完整计算10秒；同一测试进程累计峰值RSS<=512MiB。这是本地M1自动检查预算，不是M4吞吐/并发/恢复SLO。

输入为1000/10000**物理事件记录**，包含期初、499/4999对买卖、USDT费用/PT子集及一次修订。每对买100、卖110、两次各费1，第一笔买入以revision2改为99；独立现金预期=8×对数+1，分别3993/39993。修订计入物理限额，不能删掉修订来凑10000。

| 物理事件数 | CSV→HTTP→SQL导入 | 重跑 | summary中位数 | trade中位数 | 完整参考计算 | 累积进程峰值RSS |
|---|---:|---:|---:|---:|---:|---:|
| 1000 | 360.289ms | 37.927ms | 8.428ms | 8.899ms | 2.313ms | 24.25MiB |
| 10000 | 4281.280ms | 1114.103ms | 62.856ms | 64.136ms | 21.146ms | 63.97MiB |

全部预算通过，实际PNL/Bv/总费/PT/余额/修订记录数和重跑版本均符合独立预期。数据版本分别3和21，重跑不推进。10k过程中累计分配约2.52GB，属于完整读取/重算带来的分配开销，不等于常驻内存；M2仍须做真实增量，不能因本次速度达标取消。

环境Go1.25.5/darwin/arm64、10逻辑CPU，独立MySQL8.4.7。导入测适配器通过真实TCP HTTP写入，包含CSV解析/网络/SQL，不含独立CLI进程启动/磁盘读取/迁移；查询为导入后三次中位数、一完整UTC日。RSS是同一个Go测试进程的累积峰值，包含CSV客户端、HTTP服务器、SQL驱动、输入和参考计算，不是单独生产服务器RSS，也不包含MySQL VM/浏览器。完整原始指标/预算见[性能JSON](evidence/m1-performance.json)，用例见[performance_integration_test.go](../internal/store/performance_integration_test.go)。

```bash
export PNL_TEST_MYSQL_DSN='test_admin:YOUR_TEST_PASSWORD@tcp(127.0.0.1:3307)/'
go test -tags=integration,performance ./internal/store -run TestM1Performance -count=1 -v -timeout=5m
```

使用单独可访问、允许创建/删除新库的MySQL测试实例；测试只创建随机pnl_test_库并清理自己创建成功的库。性能不放入默认integration回归，需显式performance标签；PNL_PERF_REPORT可指定JSON输出文件。缺DSN仍明确失败，不skip成PASS。

## 7. 本步检查与M1证据

```bash
go fmt ./...
go test ./...
go test -race ./...
go vet ./...
go vet -tags=integration,performance ./internal/store
go test -race -tags=integration ./internal/store -count=1 -timeout=120s
node --test web/model.test.mjs
go build ./cmd/...
docker compose config --quiet
```

以上适用检查通过，默认CSV单测使用本机临时HTTP端口。额外执行全新Compose、实际CLI和Chrome158.0.8127.108桌面/390px浏览器检查：G=9、交易9、权益110，移动页面宽390/scrollWidth390，无页面脚本错误；缺价曲线为两个独立已知段，Token输入/浏览器存储和退出/刷新清理通过。浏览器证据见[browser-evidence.json](evidence/browser-evidence.json)。

| 既定项 | M1证据与签收范围 |
|---|---|
| Z01 | A/D/R/Z映射和文档同步；A05仅完成M1持久化，A06–A08和D05未关闭，最终项不记全PASS |
| Z02–Z11 | M0五组独立fixture/核心测试持续回归；P04用例、P06 HTTP和P07 CSV/Web复用同一公式，未引入旧费用资本化/J扣减 |
| Z12/Z13 | 既有0.2基准/0.3与0.7占比核心证据、P06接口和P07页面；已知/未知/零权益按同一协议 |
| Z14/Z15 | Z14留M2；Z15的base/USDT费用与PT子集已验，真实0.99和统计1区别有核心测试，第三币留M2 |
| Z16/Z17 | UTC/价格年龄/缺价既有回归；P07实际页面期间40、累计null、曲线断线，不补0 |
| Z18–Z22 | P04幂等/修订、P05真实SQL故障/并发/RR、P06分页；P07稳定CSV重跑和整组版本/规则/时点一致展示；M4跨进程最终部分未签 |
| Z23–Z25 | 原限额/严格JSON/14 REST及阶段503继续回归；P07表头、UTF-8/BOM、正文大小拆批、同身份拆批和取消 |
| Z26 | 500成功+501失败、物理行502、已提交前缀保持、修复重跑只新增1条；真实HTTP/MySQL多行/BOM行号及整批回滚 |
| Z27/Z28 | M1完整页面、版本一致、无凭据静态壳、实际桌面/移动；全新Compose依赖/迁移/非root/认证/重启；M3实时部分未签 |
| Z29 | P05两类完整精度状态/损坏拒绝/显式重建及重启持续回归 |
| Z30–Z40 | Z39的M1上述实测通过；其他M2–M4系统项和Z39最终SLO未实施，不因阶段完成扩大通过范围 |

## 8. 下一步

进入P08前先关闭D05：明确同一基础资产跨计价币的期初/充提分配、输入/查询约定和去重独立算例；然后扩展多计价币、第三币及增量。不能擅自复制期初到每个币对，不能用M1单USDT闭环替代最终目标。

尚无独立人工签字、M4目标负载或全部40项最终PASS记录。M1实现与本地自动验收完成，最终项目保持未签收。
