# pnl-engine

用Go实现现货资产与交易PNL分析，最终业务口径和工程能力与Zeng文档对齐。

已完成M0（P00–P03）：纯计算核心、固定样例、离线replay CLI及阶段检查。M1/P04–P06的Service、MySQL和14 REST已完成，见[P04报告](docs/p04-report.md)、[P05报告](docs/p05-report.md)和[P06报告](docs/p06-report.md)；Web、CSV和实时能力按后续阶段推进，阶段简化不删除最终目标。

## 运行M0

最低Go 1.25.5，本次验证使用Go 1.25.5/darwin/arm64，直接依赖锁定apd/v3 v3.2.3。无需数据库或交易所密钥。

```bash
go run ./cmd/pnl-cli replay --input testdata/g/input.json --expect testdata/g/expected.json
go run ./cmd/pnl-cli replay --input testdata/g/corrected.json --expect testdata/g/corrected-expected.json
go run ./cmd/pnl-cli replay --input testdata/cases/fees.json --expect testdata/cases/fees-expected.json
```

输出JSON到stdout，预期校验信息到stderr；不符时非零退出。G的账户PNL为9，交易closing为−1、U为10；更正后账户/交易总PNL为14。费用分配独立样例得到closing7/U10，而非旧口径8/9。

输入文件显式提供now、from_date、to_date和完整events/prices历史；at可选，默认now。`--at`可覆盖持仓/占比截止点，期间指标仍使用日期区间。规则默认由纯函数提供，也可使用`--rules config/rules.json`；规则文件通过CLI读取，不由计算核心加载。

M0支持配置中的BASE/USDT，默认BTC/ETH；BTC用于基准。输入文件上限32MiB，单个JSON值、禁止重复/未知字段和null，嵌套最多64层。真实导入API的条数/正文限额属于M1。多计价币及第三币费用在M2关闭D05后实现。

`--expect`检查独立expected文件明确列出的字段；数组长度/顺序必须一致，未列字段不算覆盖。[fixture清单](testdata/manifest.json)含G、更正、费用、买卖交错和转入转出五组样例。没有完整事件历史时，不可把离线结果视为已证明源数据齐全。

## 数据库维护（P05）

目标MySQL 8.4.x，驱动锁定go-sql-driver/mysql v1.10.1。先创建专用空数据库，通过环境变量提供DSN；程序不会自动读取.env。

```bash
export PNL_MYSQL_DSN='pnl:YOUR_PASSWORD@tcp(127.0.0.1:3306)/pnl_engine'
go run ./cmd/pnl-db migrate
go run ./cmd/pnl-db rebuild --account demo --rules config/rules.json
```

迁移建立五张业务表和schema_migrations运维表；重复迁移校验版本/checksum，部分DDL失败保留dirty并拒绝继续。重建仅替换现有账户的派生结果/规则，保持输入和data_version；规则改变必须使用新版本。两个命令均支持--timeout，默认2分钟。

P06已提供账户创建/输入的HTTP入口；rebuild要求账户已存在，CSV留P07。迁移恢复、锁/快照、测试和限制见[P05报告](docs/p05-report.md)。

## HTTP服务（P06）

完成迁移后，在仓库根目录运行：

```bash
export PNL_MYSQL_DSN='pnl:YOUR_PASSWORD@tcp(127.0.0.1:3306)/pnl_engine'
export PNL_OPERATOR_TOKEN="$(python3 -c 'import secrets; print(secrets.token_hex(32))')"
go run ./cmd/pnl-engine
```

默认127.0.0.1:8080；/healthz、/readyz无需Token，/api/v1业务接口使用Authorization: Bearer。Token为32–256位字符，不放进URL；配置示例见[.env.example](.env.example)，程序不会自动读取该文件。服务不自动迁移或重建。

14 REST覆盖账户、配置、事件历史/修订、输入、实际持仓、两类PNL、收益率、ROI、摊薄成本、占比和BTC基准。严格JSON、2MiB正文、批次/日期/分页版本、缺价null和阶段能力遵循[API](docs/api.md)。迁移/规则/投影未就绪时readyz=503，单账户缺价不影响就绪。SIGINT/SIGTERM有界关闭。

[HTTP运行与G样例](docs/p06-report.md)提供完整curl流程和实际进程证据。G查询需显式固定日期2026-12-08至09；实际时钟的默认窗口可能含未导入行情的后续日，不应把null误认为计算失败。CSV、Web尚未实现，M1仍待P07。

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

实际覆盖和未完成范围见[M0实现报告](docs/m0-report.md)。Service用例和新的结果状态检查见[P04报告](docs/p04-report.md)。默认测试不含MySQL集成。真实SQL证据见[P05报告](docs/p05-report.md)；HTTP证据见[P06报告](docs/p06-report.md)，CSV/Web和最终系统验收尚未完成。

```bash
export PNL_TEST_MYSQL_DSN='root:YOUR_TEST_PASSWORD@tcp(127.0.0.1:3306)/'
go test -race -tags=integration ./internal/store -count=1 -v -timeout=120s
```

测试账户需能创建/删除专用新库；测试不使用DSN中已有的数据库，只创建随机pnl_test_库并清理自己创建的库。缺DSN时显式失败，不会skip后报成功。

## 文档

- [Zeng对齐基线与决策](docs/zeng-alignment.md)
- [需求](docs/requirements.md)
- [技术方案](docs/technical-design.md)
- [接口](docs/api.md)
- [数据库结构](docs/schema.sql)
- [验收标准](docs/acceptance-criteria.md)
- [实现路径](docs/implementation-plan.md)
- [M0实现报告](docs/m0-report.md)
- [P04实现报告与存储契约](docs/p04-report.md)
- [P05实现报告与数据库运行](docs/p05-report.md)
- [P06实现报告与HTTP运行](docs/p06-report.md)
- [全局实现规范](docs/Agents.md)
- [设计审查与调整记录](docs/design-review.md)

v0.3替代此前局部MVP基线。迁移/重建及HTTP启动命令已提供；CSV和完整系统运行命令在后续阶段补齐。
