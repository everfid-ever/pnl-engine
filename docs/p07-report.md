# P07实现报告与M1后端阶段验收

日期：2026-12-10 · 基线：v0.3 · rules_version：zeng-pnl-v1 · 阶段：M1/P07

工程结构已迁移为architecture-v2；下文保留该阶段业务证据，代码链接已映射到现位置。当前统一构造、DTO和接口规范见[Agents](Agents.md)，迁移证据见[重构报告](refactoring-report.md)。
当前逐接口输入/完整响应、正常异常及真实MySQL复验已补齐，见[M1接口验收报告](m1-api-acceptance.md)；下文保留原P07的性能和Compose测量范围。

## 1. 阶段结论

基于P06提交8acc5dc，完成CSV真实导入、Docker/Compose、配置生成、全新环境复现和1000/10000物理事件记录性能检查。内置Web已按用户后续明确要求移除，前端由用户在独立项目实现；M0–M1/P00–P07的后端实现与本地自动验收已完成。

P07和本次前端移除都没有改变金融公式、Decimal规则、SQL迁移、canonical-v1或六组金样例，没有新增项目运行依赖。后端不再携带页面、静态资源服务或Node检查。CSV继续复用既有REST/Service/pnl，没有第二套金融计算。

这不是项目最终签收。D05仍待关闭，M2多计价币/第三币/增量、M3实时与数仓、M4多来源/多实例/最终负载和恢复均未完成。新环境由自动化在全新Compose项目和空数据卷验证；尚无另一位人工开发者独立签字的记录，不能把本报告写成独立人工审计。

## 2. 实现位置

| 位置 | 责任 |
|---|---|
| [CSV适配器](../biz/adaptor/csvimport/import.go) / [HTTP发送](../biz/adaptor/csvimport/client.go) | CSV/UTF-8/表头、物理行号、有界批次、原身份HTTP写入及错误映射 |
| [CLI入口](../cmd/pnl-cli/import.go) | import/ready参数、文件/环境、取消及输出 |
| [独立前端设计](frontend-design.md) | 参考psych-admin的目录/路由/API/状态组织、快照一致性、独立构建部署及F01–F06计划；前端未实现 |
| [Dockerfile](../Dockerfile) / [Compose](../compose.yaml) | 三个Go命令、非root运行、MySQL/迁移/HTTP就绪与数据卷 |
| [配置生成](../scripts/init_env.py) | 0600、只创建不覆盖.env，不打印凭据 |
| [CSV样例](../testdata/csv/g-events.csv) / [价格](../testdata/csv/g-prices.csv) / [更正](../testdata/csv/g-correction.csv) | 与既有G相同稳定身份和revision=2改价95 |

当前链路为CLI→csvimport→HTTP→Application→PortfolioDomain→pnl，Mapper实现Domain消费方契约。HTTP不再依赖web包；外部客户端消费完整字符串/null和版本元数据，不回算PNL、成本、收益率或占比。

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

本次拆分基于已提交P07的f646470；当前后端Compose证据已更新为移除前端后的实测，原性能JSON保持历史范围。

## 4. 前端移除与后端边界

用户明确后续单独实现前端，D10记录该交付边界。删除web/全部HTML/CSS/JS、图标、embed及页面测试，删除浏览器JSON和四张截图；旧截图不再作为当前交付证据。HTTP移除静态分支和web包依赖，API-03保留web字段但改为false，csv=true、14个REST和全部金融协议不变。

本仓库不提供根页面或SPA fallback。GET/HEAD访问/、/index.html、/styles.css、/app.mjs、/model.mjs、/icon.svg，无Token为401，合法Token为404，无HTML资源；GET /healthz和/readyz仍公开，业务API仍Bearer认证。没有因拆分自动增加CORS、BFF或账户权限系统。

独立前端设计见[frontend-design.md](frontend-design.md)，参考psych-admin当前目录、文件路由、Query、API封装与UI分工；适配PNL信封、Bearer、精确字符串/null及版本/时间一致性，不照搬其角色与Token持久化。前端实现、浏览器交互和跨仓库联调仍未执行，Z27页面部分保持NOT_RUN。

## 5. 全新Compose交付

```bash
python3 scripts/init_env.py
docker compose up --build --detach --wait
curl -sS http://127.0.0.1:8080/readyz
```

init_env拒绝覆盖已有.env，生成随机MySQL root/app密码及操作员Token，文件0600、不打印值；Compose读取.env，Go命令自身仍只读进程环境。API调用使用本地.env中的PNL_OPERATOR_TOKEN作为Bearer凭据。默认只映射本机8080，MySQL不暴露宿主端口；PNL_HTTP_PORT可调整。原生Go运行继续使用自行提供的PNL_MYSQL_DSN。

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

环境Go1.25.5/darwin/arm64、10逻辑CPU，独立MySQL8.4.7。导入测适配器通过真实TCP HTTP写入，包含CSV解析/网络/SQL，不含独立CLI进程启动/磁盘读取/迁移；查询为导入后三次中位数、一完整UTC日。RSS是同一个Go测试进程的累积峰值，包含CSV客户端、HTTP服务器、SQL驱动、输入和参考计算，不是单独生产服务器RSS，也不包含MySQL VM/浏览器。完整原始指标/预算见[性能JSON](evidence/m1-performance.json)，用例见[performance_integration_test.go](../tests/integration/performance_integration_test.go)。

```bash
export PNL_TEST_MYSQL_DSN='test_admin:YOUR_TEST_PASSWORD@tcp(127.0.0.1:3307)/'
go test -tags=integration,performance ./tests/integration -run TestM1Performance -count=1 -v -timeout=5m
```

使用单独可访问、允许创建/删除新库的MySQL测试实例；测试只创建随机pnl_test_库并清理自己创建成功的库。性能不放入默认integration回归，需显式performance标签；PNL_PERF_REPORT可指定JSON输出文件。缺DSN仍明确失败，不skip成PASS。

## 7. 本步检查与M1证据

```bash
go fmt ./...
go test ./...
go test -race ./...
go vet ./...
go vet -tags=integration,performance ./biz/infra/mapper/mysql
go test -race -tags=integration ./biz/infra/mapper/mysql ./tests/integration -count=1 -timeout=120s
go build ./cmd/...
docker compose config --quiet
```

原P07检查覆盖CSV真实HTTP/MySQL、全新Compose及性能；前端移除后重跑Go单测/竞态、vet、构建及隔离Compose的就绪、认证、G导入/重复/更正和重启检查。默认CSV单测使用本机临时HTTP端口。TestBackendDoesNotServeFrontend覆盖旧页面GET/HEAD的401/404以及web=false、csv=true、14 REST；不再依赖Node或浏览器。

性能表与[evidence/m1-performance.json](evidence/m1-performance.json)保留原P07的后端实测，未将本次文档/路由删除伪装为新一轮性能测量；金融、SQL和CSV实现未变。独立前端设计不是已运行页面的证据。

| 既定项 | M1证据与签收范围 |
|---|---|
| Z01 | A/D/R/Z映射和文档同步；A05仅完成M1持久化，A06–A08和D05未关闭，最终项不记全PASS |
| Z02–Z11 | M0五组独立fixture/核心测试持续回归；P04用例、P06 HTTP和P07 CSV复用同一公式，未引入旧费用资本化/J扣减 |
| Z12/Z13 | 既有0.2基准/0.3与0.7占比核心证据、P06接口；独立前端展示未验；已知/未知/零权益按同一协议 |
| Z14/Z15 | Z14留M2；Z15的base/USDT费用与PT子集已验，真实0.99和统计1区别有核心测试，第三币留M2 |
| Z16/Z17 | UTC/价格年龄/缺价既有回归；既有HTTP/Compose样例期间40、累计null；曲线断线由独立前端另验 |
| Z18–Z22 | P04幂等/修订、P05真实SQL故障/并发/RR、P06分页；P07稳定CSV重跑，后端继续返回版本/规则/时点，独立前端一致展示另验；M4跨进程最终部分未签 |
| Z23–Z25 | 原限额/严格JSON/14 REST及阶段503继续回归；P07表头、UTF-8/BOM、正文大小拆批、同身份拆批和取消 |
| Z26 | 500成功+501失败、物理行502、已提交前缀保持、修复重跑只新增1条；真实HTTP/MySQL多行/BOM行号及整批回滚 |
| Z27/Z28 | Z27仅后端完整指标/元数据及移除静态路由已验，独立前端页面NOT_RUN；Z28的全新Compose依赖/迁移/非root/认证/重启已验；M3实时部分未签 |
| Z29 | P05两类完整精度状态/损坏拒绝/显式重建及重启持续回归 |
| Z30–Z40 | Z39的M1上述实测通过；其他M2–M4系统项和Z39最终SLO未实施，不因阶段完成扩大通过范围 |

## 8. 下一步

进入P08前先关闭D05：明确同一基础资产跨计价币的期初/充提分配、输入/查询约定和去重独立算例；然后扩展多计价币、第三币及增量。不能擅自复制期初到每个币对，不能用M1单USDT闭环替代最终目标。

尚无独立人工签字、M4目标负载或全部40项最终PASS记录。M1后端实现与本地自动验收完成；独立前端和跨仓库联调另验，最终项目保持未签收。
