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
