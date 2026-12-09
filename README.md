# pnl-engine

用Go实现现货资产与交易PNL分析，最终业务口径和工程能力与Zeng文档对齐。

已完成M0（P00–P03）：纯计算核心、固定样例、离线replay CLI及阶段检查。M1/P04的Service、存储契约和候选结果生成已完成，见[P04报告](docs/p04-report.md)；数据库、HTTP、Web、CSV和实时能力按后续阶段推进，阶段简化不删除最终目标。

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

## 检查

```bash
go fmt ./...
go test ./...
go test -race ./...
go vet ./...
go build -o bin/pnl-cli ./cmd/pnl-cli
```

实际覆盖和未完成范围见[M0实现报告](docs/m0-report.md)。Service用例和新的结果状态检查见[P04报告](docs/p04-report.md)。上述测试不包含尚未建立的MySQL/HTTP/系统验收。

## 文档

- [Zeng对齐基线与决策](docs/zeng-alignment.md)
- [需求](docs/requirements.md)
- [技术方案](docs/technical-design.md)
- [接口](docs/api.md)
- [数据库草案](docs/schema.sql)
- [验收标准](docs/acceptance-criteria.md)
- [实现路径](docs/implementation-plan.md)
- [M0实现报告](docs/m0-report.md)
- [P04实现报告与存储契约](docs/p04-report.md)
- [全局实现规范](docs/Agents.md)
- [设计审查与调整记录](docs/design-review.md)

v0.3替代此前局部MVP基线。服务启动、迁移、CSV和系统运行命令在后续阶段补齐。
