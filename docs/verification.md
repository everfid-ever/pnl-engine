# 验证与复现

仓库维护正式验收结论。Go 测试、测试辅助代码、固定输入和独立预期保存在仓库外的本地自测副本。

## 仓库检查

在仓库根目录运行以下命令：

```bash
make check
make check-generated
make check-wire
```

`make check` 执行错误码一致性、分层依赖边界检查、`go vet` 与命令行程序构建。`make check-generated` 核对 Thrift 生成结果，`make check-wire` 核对 Wire 生成结果，工具版本见[工程规范](Agents.md)。修改依赖注入时执行 `make wire`。

## 本地自测

在具备测试代码和样例的隔离副本上运行 Go 竞态、完整 API 响应比对、MySQL 集成及性能检查。使用专用 MySQL，测试账号需要在该实例上创建和删除临时测试库的权限。既有验收范围见[M1 接口验收](m1-api-acceptance.md)和[M2 统一验收](m2-acceptance.md)。

部署自测使用空卷启动 Compose，再按照[README](../README.md)用本地 CSV 验证账户创建、导入与查询。规则切换、重建和恢复检查见[技术方案](technical-design.md)。测试日志和响应副本留在本地。

各链路的分项记录如下。当前联合回归、审计修复和复测命令见[M3统一验收](m3-acceptance.md)。

## Kafka 实时导入与 HTTP 回归

基线为 `edfb07b` 及工作区的分层检查和工程规范改动。自测使用 Go 1.25.5、Hertz 0.10.2、MySQL 8.4.13、Apache Kafka 4.1.1 和 franz-go 1.20.4。测试使用独立数据库、单 broker、三个输入分区、三个隔离分区和固定金融时钟。业务规则采用默认 `zeng-pnl-v3`，多计价币回归使用 `zeng-pnl-v2`。

| 核验项 | 实际结果 |
|---|---|
| HTTP v0.7 | Hertz TCP 与 MySQL 的 104 个业务场景和 3 个通知占位场景全部通过。仅规范化动态 request_id。修复无正文 GET 的长度判断后，Kafka 接入前后的完整契约比对结果逐字节一致 |
| MySQL 与 CSV | 事务回滚、重启、就绪、迁移、历史修订、多计价币、范围追加及稀疏查询通过 |
| Kafka 正常导入 | 资金流水、成交和价格走现有导入用例。六个分析接口的数据与 HTTP 导入同一输入的结果一致 |
| 提交前后退出 | 事务中退出后，账户版本和消费位点均未推进。提交后、确认前退出时，账户版本已推进，重投后仅确认位点。重复投递及更换消息 ID 重发相同输入均未重复入账 |
| 隔离与重放 | 修订跳号、账户键不匹配、重复 JSON 键、同修订异内容、非法批次和重复协议头均隔离，正常账户继续处理。补齐价格修订 2 后重投修订 3，期间 PNL 由 9 变为 19 USDT |
| 故障恢复 | 临时故障在第三次尝试成功。MySQL 写入失败或 Kafka 拒绝隔离消息时，位点未推进，恢复后重投成功 |

Z32 在上述本地环境通过。多 broker、副本故障及多实例重平衡仍需在部署验收中验证。Kafka 运行契约见[技术方案](technical-design.md#101-kafka-实时导入)。

复现时，将仓库外自测副本中的 `tests` 和 `testdata` 复制到隔离源码副本。使用新建的专用 Kafka 集群，按 [README](../README.md) 预建空主题，配置 `PNL_TEST_MYSQL_DSN` 和 `PNL_TEST_KAFKA_BROKER`。测试会注入数据库故障，并临时调整隔离主题的消息上限。

```bash
go build -o /tmp/pnl-consumer ./cmd/pnl-consumer
export PNL_TEST_CONSUMER_BIN=/tmp/pnl-consumer
go test -tags=integration -count=1 -timeout 200s ./tests/integration
```

## WebSocket 提交后通知

基线为 `800f763`。在独立 MySQL 8.4.13 和 Kafka 4.1.1 环境运行真实 Hertz 服务、独立消费进程和 WebSocket 客户端。服务端使用 hertz-contrib/websocket v0.2.0，外部自测客户端使用 gorilla/websocket v1.5.3。配置普通 HTTP 请求超时为 1 秒，确认订阅使用独立生命周期。

| 核验项 | 结果 |
|---|---|
| 握手与认证 | Bearer、同源浏览器及显式来源列表通过。拒绝未知来源、查询令牌、重复参数、无效或重复认证字段和超长帧。认证前无业务消息，5 秒超时断开，日志未出现令牌和 DSN |
| 提交边界 | 延迟提交跨越轮询周期时没有提前推送。回滚及重复导入没有新帧。HTTP 与独立 Kafka 进程写入后均收到对应版本，其他账户未收到变更 |
| 影响范围 | 事件改时取新旧时点的较早值，撤销取原时点，行情修订取观测时间。两次提交合并推送最新版本和整个区间的最早时点 |
| 恢复 | 提交后立即终止服务，重启并重新认证后先收到最新版本快照。断线期间写入同样可恢复。发布头摘要损坏时连接关闭，未发送成功帧 |
| 连接生命周期 | Ping/Pong 后继续推送，服务退出时连接释放。Go 竞态检测通过 |
| 兼容性 | 107 个 HTTP 场景的响应比对结果与 Kafka 接入后的基线逐字节一致。普通 GET 仍返回 501。独立算例的最终 PNL 为 19 USDT |

Z33 本地验收通过。独立前端联调、多实例部署及高并发连接容量仍待验收。消息格式见[接口](api.md#api-15-get-notificationstream)。

在仓库外自测副本中配置专用 MySQL 和 Kafka，沿用上节的 `PNL_TEST_MYSQL_DSN`、`PNL_TEST_KAFKA_BROKER` 和 `PNL_TEST_CONSUMER_BIN`，用以下命令复测。WebSocket 客户端的测试依赖只安装在自测副本中。

```bash
go get github.com/gorilla/websocket@v1.5.3
go build -race -o /tmp/pnl-engine-ws .
export PNL_TEST_HTTP_BIN=/tmp/pnl-engine-ws
go test -race -tags=integration -count=1 -timeout 120s -run '^TestWS' ./tests/integration
```

## Redis 与 ClickHouse 读模型

基线为 `5199b70`。使用独立 MySQL 8.4.13、Redis 7.4.11、ClickHouse 25.8.33.6 和 Go 1.25.5。Compose 的 `readmodel` 配置在空卷上成功建立镜像表。以下测试使用真实 Redis 和 ClickHouse，故障注入仅作用于专用环境。

| 核验项 | 结果 |
|---|---|
| 发布身份 | 两端分别命中同一批 8 行资产及交易状态，与 MySQL 逐行核对。跨账户同版本、旧版本迟到、同版本换规则重建均隔离。UInt64 最大值与高精度十进制字符串往返一致 |
| 一致性 | 缓存中的错误版本、账户、规则、时间或内容均被拒绝。镜像缺行或规则指纹错误时整体回退，补送后 `FINAL` 行数与 MySQL 一致。MySQL 行摘要损坏时查询仍失败 |
| 写入失败 | Redis 内存限制拒绝写入时 ClickHouse 正常发布，解除限制后缓存补齐。ClickHouse 写入返回 503 时 Redis 仍可读取。两端同时拒绝写入且镜像读取超时时，HTTP 返回已提交的版本 4 和 29 USDT |
| 恢复 | 恢复后两端收齐版本 4。停止补送期间由独立连接提交版本 5，重启扫描后两端收齐，PNL 为 39 USDT |
| 稀疏追加 | 多计价币 CSV 导入后，发布版本 5 同时保留版本 2 的历史行和版本 5 的新行。Redis 命中与删除缓存后的 ClickHouse 命中均返回 313 USDT，与完整回放一致 |
| 回归 | 4 组读模型测试和 17 组 HTTP、CSV、MySQL、WebSocket 集成测试通过 Go 竞态检测。107 组 HTTP 响应比对结果与 WebSocket 接入后的基线逐字节一致 |

Z34 本地验收通过。此次回归未启动 Kafka，Z32 与 WebSocket 的 Kafka 联动沿用前两节记录。多实例和持续负载属于 M4 验收。

复测时在仓库外自测副本配置专用 `PNL_TEST_MYSQL_DSN`、`PNL_REDIS_URL`、`PNL_CLICKHOUSE_URL`、`PNL_CLICKHOUSE_USER` 和 `PNL_CLICKHOUSE_PASSWORD`。预先执行 [ClickHouse 建表脚本](../biz/infra/readmodel/clickhouse.sql)。故障注入会清空测试 Redis 库和镜像表、调整 Redis 内存上限和修改镜像行，使用独立实例。

```bash
go build -race -o /tmp/pnl-engine-readmodel .
export PNL_TEST_HTTP_BIN=/tmp/pnl-engine-readmodel
go test -race -tags=integration -count=1 -timeout 95s -run '^TestReadModels' ./tests/integration
PNL_TEST_MODELS=1 go test -race -tags=integration -count=1 -timeout 200s -skip '^TestKafka|^TestWSKafka|^TestReadModels' ./tests/integration
```

## 历史批处理与调度

基线为 `8d8f032`。使用 Go 1.25.5、独立 MySQL 8.4.13、Kafka 4.1.1 和真实 HTTP、CSV、Kafka 导入。单币使用默认 `zeng-pnl-v3`，多计价币使用固定权重样例。固定时钟算例按实际发布日核对，Kafka 与 HTTP 对照使用同一 UTC 发布边界。

| 原能力 | Go 实现 | 验证结果 |
|---|---|---|
| Spark 历史重算 | `Engine.Project` 完整回放，`Analyze` 逐窗口计算 | 367 个完整日拆为 366 日和 1 日，无重叠或缺口。单币样例 PNL 为 9 USDT，交易 ROI 为 0.09 |
| 批实时一致性 | 逐行比较精确稀疏投影，比较完整报告与 `AnalyzeSparse` | Kafka 与 HTTP 批报告一致，首日 PNL 为 9 USDT。多计价币版本 5 核对 21 行历史和 6 行新增状态，PNL 为 313 USDT。历史更正及撤销后的版本 4 为 295 USDT。六日缺价样例通过 |
| Airflow 定时与重跑 | `pnl-db batch --interval` 顺序执行，按发布身份写入独立文件 | 重复执行与四个并发进程只保留一份报告。强制结束调度进程后提交版本 3，重启生成新报告，版本 2 文件内容不变。调度期间输出目录不可用时自动重试 |
| 故障恢复 | 原子写入、检查点回退、单账户失败隔离 | 报告损坏后重新生成，字节与原结果一致。检查点损坏时完整回放通过。输入摘要、来源覆盖或实时行损坏时拒绝发布，其他账户继续执行 |
| 版本隔离 | 单账户只读 RR 快照 | 回放期间提交版本 3，当前报告仍为版本 2 的 9 USDT，下一轮为版本 3 的 29 USDT。规则重建后同一数据版本使用新的发布标识 |

另将实时资产行的日盈亏改为 111 并重算有效摘要。普通快照校验通过，批实时核对发现数值差异，拒绝生成文件。显式重建后核对通过。

Z35 本地验收通过。7 组批作业自测及 17 组 HTTP、CSV、MySQL、WebSocket 集成测试通过 Go 竞态检测。另有 4 组 Kafka 与通知联动测试通过。107 组 HTTP 响应比对结果与上一轮逐字节一致。Compose 三个可选 profile 组合配置校验通过，批进程使用本地二进制验证。多实例、持续负载和冷备恢复由 M4 验收。

在仓库外自测副本配置专用 `PNL_TEST_MYSQL_DSN` 和全新 Kafka 测试主题。沿用前文的 `PNL_TEST_KAFKA_BROKER`，安装 WebSocket 测试依赖后运行以下命令。

```bash
go build -race -o /tmp/pnl-db-batch ./cmd/pnl-db
go build -race -o /tmp/pnl-engine-batch .
go build -o /tmp/pnl-consumer ./cmd/pnl-consumer
export PNL_TEST_DB_BIN=/tmp/pnl-db-batch
export PNL_TEST_HTTP_BIN=/tmp/pnl-engine-batch
export PNL_TEST_CONSUMER_BIN=/tmp/pnl-consumer
go test -race -tags=integration -count=1 -timeout 210s -skip '^TestReadModels|^TestKafka|^TestWSKafka' ./tests/integration
go test -tags=integration -count=1 -timeout 180s -run '^TestKafkaReal|^TestKafkaTransient|^TestKafkaIsolationFailure|^TestWSKafka' ./tests/integration
```
