# pnl-engine

用Go实现现货资产与交易PNL分析后端，最终业务口径和工程能力与Zeng文档对齐。前端由用户在独立项目实现，本仓库不提供页面或静态资源服务。

已完成M0–M1（P00–P07）后端范围的实现与本地自动检查：纯计算、MySQL/14 REST、CSV及Compose。当前证据见[P07与M1报告](docs/p07-report.md)。D05完整回放/SQL/API/CSV已通过本地后端验收；M2本地后端已验；M3–M4及最终项目签收尚未完成，阶段简化不删除最终目标。

工程组织逐条采用psych-core-api的Agents规范：Thrift/Hertz按业务生成DTO和路由、薄Controller、Provider/Wire与生成Req/Resp。开发生成命令见[全局规范](docs/Agents.md)。工程组织统一采用psych-core-api主模板，规范见[Agents](docs/Agents.md)，目标目录和实施步骤见[重构计划](docs/refactoring-plan.md)，迁移证据见[重构报告](docs/refactoring-report.md)。

Provider保持独立，业务服务统一从 `provider.Get().<Feature>Service` 获取；HTTP启动一次初始化，维护/离线入口直接使用Wire生成构造函数及cleanup。测试装配只在tests/testutil。

M1每个接口的请求及完整响应JSON、正常/异常场景和实际测试结果见[M1接口验收报告](docs/m1-api-acceptance.md)。

## 接口代码生成

根目录 `.hz` 保存 Hertz 生成目录配置。修改 `idl/<业务>/<业务>.thrift` 或 `<业务>_svc.thrift` 后执行 `make update`，主入口为 `idl/api.thrift`，Makefile 会在仓库中直接调用 `hz update`，再核对并实现 Controller/Service。用 `make check-generated` 检查生成结果是否一致，工具安装与完整流程见 [Agents](docs/Agents.md)。运行依赖版本见 [go.mod](go.mod)，生成工具版本见全局规范。

## 快速启动（Compose）

```bash
python3 scripts/init_env.py
docker compose up --build --detach --wait
```

服务地址为http://127.0.0.1:8080，可用curl访问/healthz、/readyz及带Bearer认证的业务接口；根路径不提供页面。生成脚本以0600创建随机凭据，不覆盖已有.env或打印值。Compose依次等待MySQL健康、显式迁移成功和HTTP就绪，以非root运行，数据保存在项目卷中；MySQL不暴露宿主端口。PNL_HTTP_PORT可修改默认8080。

停止用docker compose stop；docker compose down保留数据卷。使用不同project-name可从空卷独立复现；不要把已有数据目录当成新环境演示。原生Go运行仍使用自备MySQL及环境DSN，程序不自动读.env或执行迁移。

## CSV导入与G演示

先在仓库根目录创建账户并导入样例：

```bash
set -a
. ./.env
set +a
curl -sS -H "Authorization: Bearer $PNL_OPERATOR_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"account_id":"demo","name":"演示账户"}' \
  http://127.0.0.1:8080/account/create
docker compose exec -T app /app/pnl-cli import --kind prices --file testdata/csv/g-prices.csv --account demo
docker compose exec -T app /app/pnl-cli import --kind events --file testdata/csv/g-events.csv --account demo
```

价格批次版本1，事件批次版本2。通过API查询固定区间2026-12-08至2026-12-09（不含）及对应持仓时点：

```bash
curl -sS -H "Authorization: Bearer $PNL_OPERATOR_TOKEN" \
  'http://127.0.0.1:8080/analysis/asset_summary?account_id=demo&from_date=2026-12-08&to_date=2026-12-09'
curl -sS -H "Authorization: Bearer $PNL_OPERATOR_TOKEN" \
  'http://127.0.0.1:8080/analysis/trade_pnl?account_id=demo&from_date=2026-12-08&to_date=2026-12-09'
curl -sS -H "Authorization: Bearer $PNL_OPERATOR_TOKEN" \
  'http://127.0.0.1:8080/analysis/balances?account_id=demo&at=2026-12-09T00:00:00Z'
```

预期资产PNL9、交易closing−1/U10/total9、ROI0.09、权益110。日期固定；默认窗口会随实际时钟前进，未导入行情的后续日返回null是正常的。

再次导入原事件为duplicates=2、版本仍2。导入g-correction.csv后第一笔成交修订为95，PNL14、权益115、版本3；旧revision1重跑不复活。脚本不会重新生成业务ID。

原生CLI命令为：

```bash
export PNL_OPERATOR_TOKEN='YOUR_PRIVATE_OPERATOR_TOKEN'
go run ./cmd/pnl-cli import --kind prices --file testdata/csv/g-prices.csv --account demo --url http://127.0.0.1:8080
go run ./cmd/pnl-cli import --kind events --file testdata/csv/g-events.csv --account demo --url http://127.0.0.1:8080
go run ./cmd/pnl-cli ready --url http://127.0.0.1:8080
```

事件表头event_id,revision,type,occurred_at,sequence,payload；价格表头asset,observed_at,revision,voided,price_usdt。UTF-8，可选开头BOM，payload按CSV规则转义JSON；空物理行忽略但保留行号，多行记录按起始物理行报错。每文件<=32MiB、每批事件500/价格1000/正文2MiB；同身份下一修订进入下一批。失败立即停止，保留之前已提交批次；修复后用原身份重跑。跨文件/跨批不承诺原子，未知提交结果不能换新ID。完整契约见[P07报告](docs/p07-report.md)。


## 运行M0

最低Go 1.25.5，本次验证使用Go 1.25.5/darwin/arm64，直接依赖锁定apd/v3 v3.2.3。无需数据库或交易所密钥。

```bash
go run ./cmd/pnl-cli replay --input testdata/g/input.json --expect testdata/g/expected.json
go run ./cmd/pnl-cli replay --input testdata/g/corrected.json --expect testdata/g/corrected-expected.json
go run ./cmd/pnl-cli replay --input testdata/cases/fees.json --expect testdata/cases/fees-expected.json
```

输出JSON到stdout，预期校验信息到stderr；不符时非零退出。G的账户PNL为9，交易closing为−1、U为10；更正后账户/交易总PNL为14。费用分配独立样例得到closing7/U10，而非旧口径8/9。

输入文件显式提供now、from_date、to_date和完整events/prices历史；at可选，默认now。`--at`可覆盖持仓/占比截止点，期间指标仍使用日期区间。规则默认由纯函数提供，也可使用`--rules config/rules.json`；规则文件通过CLI读取，不由计算核心加载。

M0支持配置中的BASE/USDT，默认BTC/ETH；BTC用于基准。输入文件上限32MiB，单个JSON值、禁止重复/未知字段和null，嵌套最多64层。真实导入API的条数/正文限额属于M1。多计价币及第三币费用的[离线完整参考计算](docs/multi-quote-reference.md)已按D05实现，服务端持久化/入口闭环已通过本地验证。

`--expect`检查独立expected文件明确列出的字段；数组长度/顺序必须一致，未列字段不算覆盖。[fixture清单](testdata/manifest.json)含G、更正、费用、买卖交错和转入转出五组样例。没有完整事件历史时，不可把离线结果视为已证明源数据齐全。

## 数据库维护（P05）

目标MySQL 8.4.x，驱动锁定go-sql-driver/mysql v1.10.1。先创建专用空数据库，通过环境变量提供DSN；程序不会自动读取.env。

```bash
export PNL_MYSQL_DSN='pnl:YOUR_PASSWORD@tcp(127.0.0.1:3306)/pnl_engine'
go run ./cmd/pnl-db migrate
go run ./cmd/pnl-db rebuild --account demo --rules config/rules.json
```

迁移至004，建立原五张业务表、projection_checkpoints派生表和schema_migrations运维表；重复迁移校验版本/checksum，部分DDL失败保留dirty并拒绝继续。重建仅替换现有账户的派生结果/规则，保持输入和data_version；规则改变必须使用新版本。迁移、重建及恢复校验命令均支持--timeout，默认2分钟。

账户创建/输入通过HTTP或CSV适配器进入同一Service；rebuild要求账户已存在。迁移恢复、锁/快照、测试和限制见[P05报告](docs/p05-report.md)。

## 原生HTTP服务

完成迁移后，在仓库根目录运行：

```bash
export PNL_MYSQL_DSN='pnl:YOUR_PASSWORD@tcp(127.0.0.1:3306)/pnl_engine'
export PNL_OPERATOR_TOKEN="$(python3 -c 'import secrets; print(secrets.token_hex(32))')"
go run ./cmd/pnl-engine
```

默认127.0.0.1:8080；/healthz、/readyz无需Token，业务接口使用Authorization: Bearer。Token为32–256位字符，不放进URL；配置示例见[.env.example](.env.example)，程序不会自动读取该文件。服务不自动迁移或重建。

14 REST覆盖账户、配置、事件历史/修订、输入、实际持仓、两类PNL、收益率、ROI、摊薄成本、占比和BTC基准。严格JSON、2MiB正文、批次/日期/分页版本、缺价null和阶段能力遵循[API](docs/api.md)。迁移/规则/投影未就绪时readyz=503，单账户缺价不影响就绪。SIGINT/SIGTERM有界关闭。

[HTTP运行与G样例](docs/p06-report.md)提供完整curl流程和实际进程证据。G查询需显式固定日期2026-12-08至09；实际时钟的默认窗口可能含未导入行情的后续日，不应把null误认为计算失败。P07已提供CSV与Compose；独立前端按[前端设计](docs/frontend-design.md)对接API。

## 检查

```bash
go fmt ./...
go test ./...
go test -race ./...
go vet ./...
go build -o bin/pnl-cli ./cmd/pnl-cli
go build -o bin/pnl-db ./cmd/pnl-db
go build -o bin/pnl-engine ./cmd/pnl-engine
```

实际覆盖和未完成范围见[M0实现报告](docs/m0-report.md)。Service用例和新的结果状态检查见[P04报告](docs/p04-report.md)。默认测试不含MySQL集成。真实SQL证据见[P05报告](docs/p05-report.md)；HTTP证据见[P06报告](docs/p06-report.md)，P07 CSV/Compose与M1后端自动检查见[P07报告](docs/p07-report.md)，最终系统验收尚未完成。

```bash
export PNL_TEST_MYSQL_DSN='root:YOUR_TEST_PASSWORD@tcp(127.0.0.1:3306)/'
go test -race -tags=integration ./biz/infra/mapper/mysql ./tests/integration -count=1 -v -timeout=120s
```

测试账户需能创建/删除专用新库；测试不使用DSN中已有的数据库，只创建随机pnl_test_库并清理自己创建的库。缺DSN时显式失败，不会skip后报成功。

## 文档

- [Zeng对齐基线与决策](docs/zeng-alignment.md)
- [需求](docs/requirements.md)
- [技术方案](docs/technical-design.md)
- [统一架构重构计划](docs/refactoring-plan.md)
- [统一架构重构报告](docs/refactoring-report.md)
- [接口](docs/api.md)
- [独立前端设计](docs/frontend-design.md)
- [数据库结构](docs/schema.sql)
- [验收标准](docs/acceptance-criteria.md)
- [实现路径](docs/implementation-plan.md)
- [M0实现报告](docs/m0-report.md)
- [P04实现报告与存储契约](docs/p04-report.md)
- [P05实现报告与数据库运行](docs/p05-report.md)
- [P06实现报告与HTTP运行](docs/p06-report.md)
- [P07实现报告与M1验收](docs/p07-report.md)
- [全局实现规范](docs/Agents.md)
- [设计审查与调整记录](docs/design-review.md)

v0.3替代此前局部MVP基线。M1运行命令和性能实测已提供；M2增量及本地后端验收已完成；M3实时和M4完整系统运行按后续阶段推进。


## M1后端性能与后续阶段

显式性能检查：

```bash
go test -tags=integration,performance ./tests/integration -run TestM1Performance -count=1 -v -timeout=5m
```

需要专用可达MySQL和PNL_TEST_MYSQL_DSN；仅创建/清理自己新建的随机测试库，不能使用已有开发库作清理对象。M1实测10000物理记录（含修订）导入约4.28秒、查询约63–64毫秒、完整参考计算约21毫秒；同一Go测试进程累积峰值约64MiB，包含客户端/服务/驱动/生成器/参考计算，非单独服务器或MySQL内存。预算、范围、原始JSON和自动检查边界见P07报告，不是M4最终SLO。

已完成P08.1[规则与契约](docs/m2-contract.md)，见[实现报告](docs/p081-report.md)。多计价币[完整参考计算](docs/multi-quote-reference.md)已实现并接入离线replay。[持久化与接口闭环](docs/multi-quote-persistence.md)也已完成；[检查点持久化与恢复](docs/checkpoint-recovery.md)已实现；[普通追加范围读取与累计](docs/append-incremental.md)已实现；[历史更正尾部重算](docs/historical-tail.md)已实现，[稀疏状态与查询补齐](docs/sparse-state-query.md)也已实现，M2整体验收已完成，见[统一验收报告](docs/m2-acceptance.md)；[D05分配规则](docs/d05-multi-quote-allocation.md)已完成设计澄清，采用固定整数权重、先分配后过滤，完整回放/SQL/API/CSV及追加/历史尾部实现已完成，稀疏查询已实现，M2本地后端验收已通过。最终Z01–Z40仍需按M2–M4逐项实际验证。

### 多计价币离线回放

```bash
go run ./cmd/pnl-cli replay \
  --rules testdata/rules/v2.json \
  --input testdata/multi-quote/input.json \
  --expect testdata/multi-quote/expected.json
```

[完整实际输出](docs/examples/multi-quote-report.json)包含逐币对与按base汇总、原币quote数量、USDT成交值、市场诊断及规则指纹。该命令使用同一Engine的完整参考计算；默认生产规则文件仍保持M1；HTTP/CSV与数据库重建按规则支持v1/v2，部署须显式迁移至004、核对规则并重建旧账户，详见持久化报告。

## 检查点恢复校验

```bash
go run ./cmd/pnl-db verify-recovery --account demo --rules testdata/rules/v2.json
```

这是只读校验：从最近可信检查点续算，并与完整参考逐项核对，返回恢复边界和坏点/回退原因；不发布或修复结果。003升级不自动生成检查点，显式rebuild或下一次有效导入生成；M1继续完整回放。HTTP/CSV路径、字段及金融口径保持；已有incremental能力字段按规则及仓储支持输出。状态、可信性、迁移与实际证据见[检查点报告](docs/checkpoint-recovery.md)。

## 普通追加增量

多计价币的新事件/新价格满足追加边界时，HTTP和CSV已走真实范围读取及检查点累计；只写新完成日，不改写历史前缀。历史修订/撤回/补录从可信安全点原子重算尾部；OPENING/分析起点变化或无可信点同事务完整回放，重复仍完整审计且不写入。M1完整路径、接口字段、金额/null/收益率口径保持；incremental按v2规则及范围增量仓储能力输出（M1/完整回放后端为false），稀疏查询已局部验收，M2本地后端验收已通过。

部署先执行`go run ./cmd/pnl-db migrate`至004，旧v2账户可显式`rebuild`初始化可信发布，或由下一次有效导入完成完整初始化；普通请求不执行DDL。来源摘要链、覆盖变化、实际1k/10k差分/读算量、运行与限制见[追加设计和验收](docs/append-incremental.md)。

## 历史更正尾部重算

事件改价、移动、VOID、改币对/费币，以及价格修订/撤回已复用检查点和范围读取。仅替换安全点之后的派生行，保留前缀；必需历史价撤回导致候选不合法时整批拒绝。复用001–004，无新API或配置开关。金融差分、真实SQL故障/并发、HTTP/CSV、性能与Compose证据见[报告](docs/historical-tail.md)。

## 稀疏状态与每日查询

新多计价币完整发布只保存变化的资产/交易状态；无交易日查询仍输出完整日序列，按当日价格和年龄重新估值。缺价日累计收益率保持null，后续恢复报价不会自动修复此前链接；换一个已知估值的查询起点可重新链接。既有全量输入/结果摘要校验保留。格式切换、读写范围、完整JSON、性能与重启证据见[报告](docs/sparse-state-query.md)。

## M2验收结论

多计价币、费用/分配、检查点、范围追加、历史尾部和稀疏查询已通过统一的本地后端验收。`incremental=true`仅表示v2规则结合范围增量仓储支持这些写入策略和安全回退；默认M1和完整回放后端仍false。查询仍读取全量输入/结果做内容摘要校验，金融回放从最近状态接续。实际读取量、验证边界、能力JSON唯一变化及后续M3/M4范围见[报告](docs/m2-acceptance.md)。
