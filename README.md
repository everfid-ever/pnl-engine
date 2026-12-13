# pnl-engine

用Go实现现货资产与交易PNL分析后端，最终业务口径和工程能力与Zeng文档对齐。前端由用户在独立项目实现，本仓库不提供页面或静态资源服务。

M0–M2本地后端已验：完整金融指标、MySQL原子发布、14 REST、CSV、多计价币/费用、检查点、范围增量、历史更正及稀疏查询。前端、Kafka/WS/数仓链路及M4最终运行目标仍待交付，范围见[M2验收](docs/m2-acceptance.md)。

工程规范见[Agents](docs/Agents.md)，完整设计与验收目录见[正式文档](docs/README.md)。docs随代码版本管理；测试预期保存在testdata，运行产物写入忽略的artifacts/。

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

事件表头event_id,revision,type,occurred_at,sequence,payload；价格表头asset,observed_at,revision,voided,price_usdt。UTF-8，可选开头BOM，payload按CSV规则转义JSON；空物理行忽略但保留行号，多行记录按起始物理行报错。每文件<=32MiB、每批事件500/价格1000/正文2MiB；同身份下一修订进入下一批。失败立即停止，保留之前已提交批次；修复后用原身份重跑。跨文件/跨批不承诺原子，未知提交结果不能换新ID。CSV边界见[技术方案](docs/technical-design.md)。

## 离线回放

最低Go 1.25.5，本次验证使用Go 1.25.5/darwin/arm64，直接依赖锁定apd/v3 v3.2.3。无需数据库或交易所密钥。

```bash
go run ./cmd/pnl-cli replay --input testdata/g/input.json --expect testdata/g/expected.json
go run ./cmd/pnl-cli replay --input testdata/g/corrected.json --expect testdata/g/corrected-expected.json
go run ./cmd/pnl-cli replay --input testdata/cases/fees.json --expect testdata/cases/fees-expected.json
```

输出JSON到stdout，预期校验信息到stderr；不符时非零退出。G的账户PNL为9，交易closing为−1、U为10；更正后账户/交易总PNL为14。费用分配独立样例得到closing7/U10，而非旧口径8/9。

输入文件显式提供now、from_date、to_date和完整events/prices历史；at可选，默认now。`--at`可覆盖持仓/占比截止点，期间指标仍使用日期区间。规则默认由纯函数提供，也可使用`--rules config/rules.json`；规则文件通过CLI读取，不由计算核心加载。

默认规则为`zeng-pnl-v3`（BTC/ETH各一个USDT币对，权重1），单币与多币共用FIXED_WEIGHT_V1计算；独立多币fixture仍使用其既有`zeng-pnl-v2`规则与指纹。版本代表完整规则身份，不代表里程碑。输入文件上限32MiB，单个JSON值、禁止重复/未知字段和null，嵌套最多64层。多计价币及第三币费用见[需求](docs/requirements.md)，HTTP/CSV导入限额不变。

`--expect`检查独立expected文件明确列出的字段；数组长度/顺序必须一致，未列字段不算覆盖。[fixture清单](testdata/manifest.json)含G、更正、费用、买卖交错和转入转出五组样例。没有完整事件历史时，不可把离线结果视为已证明源数据齐全。

## 数据库维护

目标MySQL 8.4.x，驱动锁定go-sql-driver/mysql v1.10.1。先创建专用空数据库，通过环境变量提供DSN；程序不会自动读取.env。

```bash
export PNL_MYSQL_DSN='pnl:YOUR_PASSWORD@tcp(127.0.0.1:3306)/pnl_engine'
go run ./cmd/pnl-db migrate
go run ./cmd/pnl-db rebuild --account demo --rules config/rules.json
```

迁移至004，建立原五张业务表、projection_checkpoints派生表和schema_migrations运维表；重复迁移校验版本/checksum，部分DDL失败保留dirty并拒绝继续。重建仅替换现有账户的派生结果/规则，保持输入和data_version；规则改变必须使用新版本。迁移、重建及恢复校验命令均支持--timeout，默认2分钟。

账户创建/输入通过HTTP或CSV适配器进入同一Service；rebuild要求账户已存在。迁移、规则切换和恢复边界见[技术方案](docs/technical-design.md)。

## 原生HTTP服务

完成迁移后，在仓库根目录运行：

```bash
export PNL_MYSQL_DSN='pnl:YOUR_PASSWORD@tcp(127.0.0.1:3306)/pnl_engine'
export PNL_OPERATOR_TOKEN="$(python3 -c 'import secrets; print(secrets.token_hex(32))')"
go run ./cmd/pnl-engine
```

默认127.0.0.1:8080；/healthz、/readyz无需Token，业务接口使用Authorization: Bearer。Token为32–256位字符，不放进URL；配置示例见[.env.example](.env.example)，程序不会自动读取该文件。服务不自动迁移或重建。

14 REST覆盖账户、配置、事件历史/修订、输入、实际持仓、两类PNL、收益率、ROI、摊薄成本、占比和BTC基准。严格JSON、2MiB正文、批次/日期/分页版本、缺价null和阶段能力遵循[API](docs/api.md)。迁移/规则/投影未就绪时readyz=503，单账户缺价不影响就绪。SIGINT/SIGTERM有界关闭。

G查询需显式固定日期2026-12-08至09；实际时钟的默认窗口可能含未导入行情的后续日，不应把null误认为计算失败。CSV与Compose可按上文运行；独立前端按[前端设计](docs/frontend-design.md)对接API。

## 多计价币与可信恢复

```bash
go run ./cmd/pnl-cli replay --rules testdata/rules/v2.json \
  --input testdata/multi-quote/input.json --expect testdata/multi-quote/expected.json
go run ./cmd/pnl-db verify-recovery --account demo --rules testdata/rules/v2.json
```

正常持久化统一state schema2、checkpoint schema2和稀疏publication format3；旧规则配置缺少trade_allocation时拒绝启动，旧派生格式正常查询/导入拒绝，必须显式重建。先迁移至004，再按目标规则逐账户执行rebuild；不自动清库或修改输入。恢复校验只读，verified须结合full_replay/recovered_from/rejected解释。SQL范围写仓储的incremental=true，内存参考后端false；查询仍保留全量内容校验。

## 开发与文档

生成、竞态、MySQL和性能检查见[验证与复现](docs/verification.md)。需求、技术方案、规则/数据契约、API、数据库、验收、实施计划、工程规范及独立前端设计统一从[docs目录](docs/README.md)进入。
