# pnl-engine

用Go实现现货资产与交易PNL分析后端，最终业务口径和工程能力与Zeng文档对齐。前端由用户在独立项目实现，本仓库不提供页面或静态资源服务。

M0–M2本地后端已验：完整金融指标、MySQL原子发布、14 REST、CSV、多计价币/费用、检查点、范围增量、历史更正及稀疏查询。Kafka 实时导入、WebSocket 通知、Redis 缓存、ClickHouse 镜像和历史批处理已通过本地验证。独立前端及 M4 运行目标待交付。详见[M3统一验收](docs/m3-acceptance.md)和[M4实现计划](docs/implementation-plan.md#4-m4-实现计划)。

工程规范见[Agents](docs/Agents.md)，完整设计与验收目录见[正式文档](docs/README.md)。文档随代码版本管理。测试源码与预期数据在仓库外本地维护，运行产物写入忽略的 `artifacts/`。

## 接口代码生成

根目录 `.hz` 保存 Hertz 生成目录配置。修改 `idl/<业务>/<业务>.thrift` 或 `idl/api.thrift` 后执行 `make update`，主入口为 `idl/api.thrift`，Makefile 会在仓库中直接调用 `hz update`，再核对并实现 Controller/Service。用 `make check-generated` 检查生成结果是否一致，工具安装与完整流程见 [Agents](docs/Agents.md)。运行依赖版本见 [go.mod](go.mod)，生成工具版本见全局规范。

## 快速启动（Compose）

```bash
python3 script/init_env.py
docker compose up --build --detach --wait
```

服务地址为http://127.0.0.1:8080，可用curl访问/healthz、/readyz及带Bearer认证的业务接口；根路径不提供页面。生成脚本以0600创建随机凭据，不覆盖已有.env或打印值。Compose依次等待MySQL健康、显式迁移成功和HTTP就绪，以非root运行，数据保存在项目卷中；MySQL不暴露宿主端口。PNL_HTTP_PORT可修改默认8080。

停止用docker compose stop；docker compose down保留数据卷。使用不同project-name可从空卷独立复现；不要把已有数据目录当成新环境演示。原生Go运行仍使用自备MySQL及环境DSN，程序不自动读.env或执行迁移。

## WebSocket 提交通知

通过 `ws://127.0.0.1:8080/notification/stream?account_id=demo` 订阅已创建的账户。非浏览器客户端使用 Bearer，浏览器在升级后 5 秒内发送认证帧。若前端使用不同的 Host，可将 `PNL_WS_ORIGINS` 设为精确来源列表。版本消息、重连和刷新规则见[通知接口](docs/api.md#api-15-get-notificationstream)。

## Kafka 实时导入

先完成数据库迁移和账户创建。使用独立 Kafka 集群，确保 broker 广播地址对消费者可达。预建两个主题，以下命令适用于单节点开发环境。

```bash
export PNL_KAFKA_BROKERS=127.0.0.1:9092
kafka-topics.sh --bootstrap-server "$PNL_KAFKA_BROKERS" --create --topic pnl.ingest.v1 --partitions 3 --replication-factor 1 --config max.message.bytes=3145728
kafka-topics.sh --bootstrap-server "$PNL_KAFKA_BROKERS" --create --topic pnl.ingest.v1.failed --partitions 3 --replication-factor 1 --config max.message.bytes=4194304
go run ./cmd/pnl-consumer
```

原生运行需要 `PNL_MYSQL_DSN`，可通过 `PNL_RULES_FILE` 指定与 HTTP 服务一致的规则。Compose 使用 `docker compose --profile kafka up -d --build consumer`，此时 `PNL_KAFKA_BROKERS` 应指向容器可达的地址。默认启动只运行原有服务。当前消费者使用明文 Kafka 连接，部署在受信任的隔离网络中。

生产者按账户 ID 设置消息键，正文直接采用导入接口的 JSON，另附四个协议头。错误消息处理、人工重放及位点语义见[实时导入契约](docs/technical-design.md#101-kafka-实时导入)。

## Redis 与 ClickHouse 读模型

默认只用 MySQL。启用两个读模型时，在已有 `.env` 中配置 `PNL_CLICKHOUSE_PASSWORD`。新环境由 `script/init_env.py` 生成该值。

```bash
export PNL_REDIS_URL=redis://redis:6379/0
export PNL_CLICKHOUSE_URL=http://clickhouse:8123
docker compose --profile readmodel up --build --detach --wait
```

两个 URL 可分别配置，空值关闭对应后端。Compose 首次初始化 ClickHouse 数据卷时建表。外部部署先创建 `pnl` 数据库，再执行 [ClickHouse 建表脚本](biz/infra/readmodel/clickhouse.sql)。HTTP 用户默认 `pnl`，可用 `PNL_CLICKHOUSE_USER` 设置，需要对镜像表有 SELECT 和 INSERT 权限。

HTTP 进程启动后扫描已提交版本，自动补送缺失数据。查询保留 MySQL 全历史校验，读模型落后或故障时使用本次已校验快照。读写边界和恢复策略见[技术方案](docs/technical-design.md#103-redis-与-clickhouse-读模型)。

## CSV 导入

准备自己的 `prices.csv` 和 `events.csv`，然后在仓库根目录创建账户并导入。

```bash
set -a
. ./.env
set +a
curl -sS -H "Authorization: Bearer $PNL_OPERATOR_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"account_id":"demo","name":"演示账户"}' \
  http://127.0.0.1:8080/account/create
docker compose cp ./prices.csv app:/tmp/prices.csv
docker compose cp ./events.csv app:/tmp/events.csv
docker compose exec -T app /app/pnl-cli import --kind prices --file /tmp/prices.csv --account demo
docker compose exec -T app /app/pnl-cli import --kind events --file /tmp/events.csv --account demo
```

查询时把下面的区间和持仓时点替换为你导入数据所覆盖的 UTC 日期。结束日不包含在区间内。

```bash
curl -sS -H "Authorization: Bearer $PNL_OPERATOR_TOKEN" \
  'http://127.0.0.1:8080/analysis/asset_summary?account_id=demo&from_date=2026-12-08&to_date=2026-12-09'
curl -sS -H "Authorization: Bearer $PNL_OPERATOR_TOKEN" \
  'http://127.0.0.1:8080/analysis/trade_pnl?account_id=demo&from_date=2026-12-08&to_date=2026-12-09'
curl -sS -H "Authorization: Bearer $PNL_OPERATOR_TOKEN" \
  'http://127.0.0.1:8080/analysis/balances?account_id=demo&at=2026-12-09T00:00:00Z'
```

原生CLI命令为：

```bash
export PNL_OPERATOR_TOKEN='YOUR_PRIVATE_OPERATOR_TOKEN'
go run ./cmd/pnl-cli import --kind prices --file ./prices.csv --account demo --url http://127.0.0.1:8080
go run ./cmd/pnl-cli import --kind events --file ./events.csv --account demo --url http://127.0.0.1:8080
go run ./cmd/pnl-cli ready --url http://127.0.0.1:8080
```

事件表头event_id,revision,type,occurred_at,sequence,payload；价格表头asset,observed_at,revision,voided,price_usdt。UTF-8，可选开头BOM，payload按CSV规则转义JSON；空物理行忽略但保留行号，多行记录按起始物理行报错。每文件<=32MiB、每批事件500/价格1000/正文2MiB；同身份下一修订进入下一批。失败立即停止，保留之前已提交批次；修复后用原身份重跑。跨文件/跨批不承诺原子，未知提交结果不能换新ID。CSV边界见[技术方案](docs/technical-design.md)。

## 离线回放

最低Go 1.25.5，本次验证使用Go 1.25.5/darwin/arm64，直接依赖锁定apd/v3 v3.2.3。无需数据库或交易所密钥。

```bash
go run ./cmd/pnl-cli replay --input ./portfolio.json
go run ./cmd/pnl-cli replay --input ./portfolio.json --expect ./expected.json
```

回放结果输出为 JSON。提供预期文件时，校验信息输出到 stderr，不符时以非零状态退出。

输入文件显式提供now、from_date、to_date和完整events/prices历史；at可选，默认now。`--at`可覆盖持仓/占比截止点，期间指标仍使用日期区间。规则默认由纯函数提供，也可使用`--rules etc/rules.json`；规则文件通过CLI读取，不由计算核心加载。

默认规则为`zeng-pnl-v3`（BTC/ETH各一个USDT币对，权重1），单币与多币共用FIXED_WEIGHT_V1计算；独立多币fixture仍使用其既有`zeng-pnl-v2`规则与指纹。版本代表完整规则身份，不代表里程碑。输入文件上限32MiB，单个JSON值、禁止重复/未知字段和null，嵌套最多64层。多计价币及第三币费用见[需求](docs/requirements.md)，HTTP/CSV导入限额不变。

`--expect`检查独立expected文件明确列出的字段；数组长度/顺序必须一致，未列字段不算覆盖。没有完整事件历史时，不可把离线结果视为已证明源数据齐全。

## 数据库维护

目标MySQL 8.4.x，驱动锁定go-sql-driver/mysql v1.10.1。先创建专用空数据库，通过环境变量提供DSN；程序不会自动读取.env。

```bash
export PNL_MYSQL_DSN='pnl:YOUR_PASSWORD@tcp(127.0.0.1:3306)/pnl_engine'
go run ./cmd/pnl-db migrate
go run ./cmd/pnl-db rebuild --account demo --rules etc/rules.json
```

迁移至004，建立原五张业务表、projection_checkpoints派生表和schema_migrations运维表；重复迁移校验版本/checksum，部分DDL失败保留dirty并拒绝继续。重建仅替换现有账户的派生结果/规则，保持输入和data_version；规则改变必须使用新版本。迁移、重建及恢复校验命令均支持--timeout，默认2分钟。

账户创建/输入通过HTTP或CSV适配器进入同一Service；rebuild要求账户已存在。迁移、规则切换和恢复边界见[技术方案](docs/technical-design.md)。

## 历史批处理与调度

完成迁移后，使用与在线服务相同的规则和 `PNL_MYSQL_DSN`。以下命令分别核对单个账户、全部账户及按间隔调度的全部账户。

```bash
go run ./cmd/pnl-db batch --account demo --rules etc/rules.json
go run ./cmd/pnl-db batch --dir artifacts/batch
go run ./cmd/pnl-db batch --interval 1h --timeout 2m
```

每次读取已发布的账户历史，完整回放并核对实时投影。默认执行一次，省略 `--account` 时遍历全部账户。每轮默认限时 2 分钟。设置正数 `--interval` 后立即运行首轮，结束后等待指定时长再执行下一轮。

核对成功后在 `--dir` 下生成按发布身份区分的 JSON 报告，默认目录为 `artifacts/batch`。标准输出逐账户列出路径、窗口数、是否复用及恢复诊断。单次运行有失败账户时返回非零退出码。定时运行在下一轮重试，按 Ctrl+C 停止。

Compose 可通过 `docker compose --profile batch up -d --build batch` 启用独立调度进程。默认间隔为 1 小时，可用 `PNL_BATCH_INTERVAL` 调整。报告保存在 `batch-data` 卷的 `/app/batch`。核对与故障恢复见[技术方案](docs/technical-design.md#104-历史批处理与调度)。

## 原生HTTP服务

完成迁移后，在仓库根目录运行：

```bash
export PNL_MYSQL_DSN='pnl:YOUR_PASSWORD@tcp(127.0.0.1:3306)/pnl_engine'
export PNL_OPERATOR_TOKEN="$(python3 -c 'import secrets; print(secrets.token_hex(32))')"
go run .
```

默认127.0.0.1:8080；/healthz、/readyz无需Token，业务接口使用Authorization: Bearer。Token为32–256位字符，不放进URL；配置示例见[.env.example](.env.example)，程序不会自动读取该文件。服务不自动迁移或重建。

14 REST覆盖账户、配置、事件历史/修订、输入、实际持仓、两类PNL、收益率、ROI、摊薄成本、占比和BTC基准。严格JSON、2MiB正文、批次/日期/分页版本、缺价null和阶段能力遵循[API](docs/api.md)。迁移/规则/投影未就绪时readyz=503，单账户缺价不影响就绪。SIGINT/SIGTERM有界关闭。

默认窗口随实际时钟变化，超出已导入行情的区间时，相关字段可能返回 null。CSV与Compose可按上文运行；独立前端按[前端设计](docs/frontend-design.md)对接API。

## 多计价币与可信恢复

使用与账户发布时一致的规则文件。配置字段见[规则与数据契约](docs/rules.md)。

```bash
go run ./cmd/pnl-cli replay --rules ./rules-multi.json --input ./portfolio.json
go run ./cmd/pnl-db verify-recovery --account demo --rules ./rules-multi.json
```

正常持久化统一state schema2、checkpoint schema2和稀疏publication format3；旧规则配置缺少trade_allocation时拒绝启动，旧派生格式正常查询/导入拒绝，必须显式重建。先迁移至004，再按目标规则逐账户执行rebuild；不自动清库或修改输入。恢复校验只读，verified须结合full_replay/recovered_from/rejected解释。SQL范围写仓储的incremental=true，内存参考后端false；查询仍保留全量内容校验。

## 开发与文档

生成、竞态、MySQL和性能检查见[验证与复现](docs/verification.md)。需求、技术方案、规则/数据契约、API、数据库、验收、实施计划、工程规范及独立前端设计统一从[docs目录](docs/README.md)进入。
