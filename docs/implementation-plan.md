# pnl-engine 实现路径

版本：v0.4（计划） · 日期：2026-12-12 · 状态：M1、完整参考/持久化闭环、检查点、追加与历史尾部已验；稀疏查询已验，M2本地后端验收已通过

## 1. 最终目标和起点

当前已具备Go工程、纯计算核心、固定样例和offline replay CLI；M0报告见[m0-report.md](m0-report.md)，P04 Service及候选结果计算也已完成，见[p04-report.md](p04-report.md)，P05 MySQL、迁移、原子发布和重建也已完成，见[p05-report.md](p05-report.md)；P06 HTTP已完成，见[p06-report.md](p06-report.md)；P07 CSV、Compose与M1后端检查也已完成，见[p07-report.md](p07-report.md)。[对齐基线](zeng-alignment.md)约束最终交付，[需求](requirements.md)定义业务，[验收](acceptance-criteria.md)Z01–Z40定义通过证据。本文不把阶段演示当作最终完成，不再以三表/11操作/旧32项限定项目。

当前工程规范已统一为psych-core-api主模板，见[Agents](Agents.md)及[结构重构计划](refactoring-plan.md)；Provider/Wire装配、生成Req/Resp和薄Controller贯穿所有阶段；Service通过进程Provider的具体字段统一获取，HTTP启动前Init一次、命令入口直接使用生成构造函数及cleanup；外部组件按当前步骤需要加入。实现文件名可随实际代码量合并，职责和口径不可悄悄改变。以下每步均先验证行为再推进，不先建整棵空目录。

## 2. 阶段路径

```mermaid
flowchart TD
    M0[M0 口径参考计算与独立样例] --> M1[M1 完整业务指标与本地闭环]
    M1 --> D[D05设计已澄清]
    D --> M2[M2 多币种、增量与历史修订]
    M2 --> M3[M3 实时输入、读模型与批实时核对]
    M3 --> M4[M4 多来源、多实例与最终签收]
```

| 阶段 | 步骤 | 门槛 |
|---|---|---|
| M0（已完成） | P00–P03 | 原文口径计算、两个模型区分、独立预期通过；证据见M0报告 |
| M1 | P04–P07 | BASE/USDT完整指标、真实事务与结果、14 REST、CLI/HTTP可复现，前端独立交付 |
| M2 | P08–P10 | D05实现验收通过，多计价币/费用、增量与全回放一致；详见[M2计划](m2-implementation-plan.md) |
| M3 | P11–P13 | 实时/通知/读模型/历史批处理实际通过 |
| M4 | P14–P15 | 多来源、多实例、运行恢复和Z01–Z40全部PASS |

## 3. M0：先验证业务口径

### P00 工程与来源样例（DONE）

阅读全局规范和来源决策，建立module path、go.mod/go.sum、锁定工具链/依赖；只引入当步需要的库。建立testdata/g和独立算例，记录A/D/Z来源映射、固定时钟与未舍入预期。

先加入能区分旧新口径的样例：费用7/10而不是8/9；买卖交错closing−30/U60；转出进入统计卖出；单资产不减J。G采用API v0.3的预期，不能使用C101/U9等旧交易成本字段冒充新模型。落点testdata、biz/domain/pnl；此时不启HTTP/MySQL。

**完成条件：** 工程编译、样例格式可读、Z01和相关独立手算核对；不宣称应用测试通过。

### P01 Decimal和领域类型（DONE）

落点biz/domain/pnl/{decimal,types,rules}.go。实现80位HalfEven、输入范围/精度、错误条件、输出格式；明确定义可变Decimal的复制边界。领域类型区分真实余额、资产边界、交易累计、查询聚合和比率，不再用一个Position结构承担所有模型。

**完成条件：** Z24数值部分通过，循环小数/极小量/全扣无残留；任何显示量化结果不会反馈到内部状态。

### P02 有效输入、余额与估值（DONE）

落点biz/domain/pnl/{input,balance,rules}.go。先选最高修订再排除撤销，数字sequence排序，回放各实际资产变化与手续费；实现事件<边界、价格<=边界、价格年龄、零仓与缺价。

**完成条件：** Z04/Z05输入基础、Z16/Z17、Z18有效选择部分通过；余额校验与统计holding明确分开。

### P03 两种PNL及完整指标（DONE）

落点biz/domain/pnl/{analyze,trade,balance}.go和cmd/pnl-cli的offline replay。实现需求公式、周期期初、交易费用独立扣减、ROI/摊薄、日收益链接、BTC基准及占比。

**完成条件：** Z02–Z11、Z12/Z13核心、G离线值通过；CLI离线不连接数据库、不伪造data_version。先做BASE/USDT；M2多币对歧义不允许在此擅自猜测。

## 4. M1：完整业务闭环

### P04 Service用例与契约（DONE）

已建立biz/domain/portfolio/{portfolio,repository,canonical,import,query}.go，并增加biz/application/service与生成Req/Resp；结果金融计算由biz/domain/pnl/projection.go承担。定义Storage Snapshot/Update、账户创建/列表和实际消费的契约；注入不可变Rules与时钟。规范化、SHA-256内容哈希、幂等、修订、批内身份、保护限额归PortfolioDomain；pnl统一金融规则。

Update回调从锁定Snapshot生成输入追加和受影响结果Change；只做确定性内存处理。内存Storage仅为用例测试，不模拟SQL隔离证据。

**完成条件：** Z18/Z19、Z23用例部分通过；无HTTP/SQL事务对象泄漏，无Domain→具体Mapper依赖。已满足，证据及六组canonical-v1金样例见P04报告；真实事务留P05验证。

### P05 MySQL与原子发布（DONE）

从schema.sql建立版本化迁移，落点biz/infra/mapper/mysql。M1五表和发布版本实际验证：输入与结果/版本同事务提交，Snapshot同一RR读事务读取。先用完整计算发布结果，为M2建立可对照基线。

集成测试使用integration标签、PNL_TEST_MYSQL_DSN与本次新建测试库；显式运行缺配置失败，不能清理已有开发库。加入中途故障和可控并发屏障。账户总数窄临界区采用数据库协调，避免M4再依赖单进程锁。

**完成条件：** Z20–Z22、Z29和Z23存储部分通过真实MySQL；重启与未知提交结果重试可复现。已满足，真实MySQL 8.4.7的SQL故障、RR屏障、InnoDB等待锁取消、数据库重启和维护CLI证据见P05报告；HTTP分页/就绪已由后续M1回归覆盖，M4完整运行验收尚未完成。

### P06 14个REST操作（DONE）

落点cmd/pnl-engine与biz/adaptor/controller/pnl_api，由Provider统一装配依赖。按API-01–14实现认证、严格JSON、状态映射、元数据、日期范围、分页、查询和健康特例。positions只表达真实余额；交易模型在trade-pnl，不能沿用旧cost/R/U字段。

**完成条件：** Z12/Z13、Z25/Z28及G完整HTTP链路通过；ROI/收益率/摊薄/BTC/占比全部可查询，不把必需指标留成“以后再说”。已满足P06部分，协议/真实MySQL/实际服务进程证据见P06报告；P07后端CSV与M1性能/新环境交付现已完成，见P07报告；页面实现已移出本仓库。

### P07 CSV与M1后端交付（DONE）

落点cmd/pnl-cli、biz/adaptor/csvimport、README、Compose和配置样本。真实CSV通过HTTP写入同一Application→PortfolioDomain链路；HTTP提供两类PNL与完整指标、比率、统计holding、真实quantity及版本/时间元数据。按D10移除内置Web，前端由用户在独立项目实现，见[前端设计](frontend-design.md)。

CSV规范：UTF-8，可选仅文件开头BOM；事件表头`event_id,revision,type,occurred_at,sequence,payload`，payload是合法JSON文本；价格表头`asset,observed_at,revision,voided,price_usdt`。表头列名严格校验，未知/重复列拒绝。空物理行忽略但保留行号；CSV多行字段报告记录起始物理行号（含表头）。空字段按对应事件规则判缺省/错误，不能一律转0。

按文件记录顺序提交，事件最多500、价格1000且正文<=2MiB；同逻辑身份的新一条修订进入下一批，不能塞在同批。已提交前缀必须合法，跨批不承诺原子；失败停止、非零退出，不自动重排修订/跳过非法行。先导入必需价格，重复文件保持身份稳定。

**完成条件：** Z26、M1的Z15/Z23/Z24/Z28/Z39及Z27后端指标/元数据部分通过；另一开发者从空环境复现G。已完成本地自动检查，证据及人工独立复核边界见P07报告。Z27页面展示/跨仓库联调保持NOT_RUN，独立前端交付后另验。记录“完成M1后端实现与本地自动验收”，不能写“项目已最终完成”。

## 5. M2：累计增量与多币种

### P08 多计价币与费用（完整回放及入口闭环已实现）

[D05](d05-multi-quote-allocation.md)采用版本化固定整数权重：先全集合分配期初/充提，后筛选、分桶计算与加总。完整参考计算及SQL/HTTP/CSV已有独立预期验证。

P08.1的v2规则/digest、Thrift配置与输出契约已完成，见[契约](m2-contract.md)及[报告](p081-report.md)，当时尚未开启生产v2，后续完整闭环已补齐；P08.2完整参考分配、多quote/第三币费用已实现，详见[计算报告](multi-quote-reference.md)；P08.3的schema2/002迁移、SQL与HTTP/CSV闭环也已完成，详见[持久化报告](multi-quote-persistence.md)。单币对默认权重1保持M1，多币对缺权重拒绝；quote换算值与base市场值分别留存；不按成交量或查询筛选重分配。

**完成条件：** D05标记IMPLEMENTED_AND_VERIFIED，Z14/Z15独立预期及真实SQL通过；v1全部金样例与v2完整接口JSON均通过，才能启用multi_quote。

### P09 累计状态与追加增量

可信检查点元数据、003迁移、同版本恢复及只读校验已完成，见[检查点报告](checkpoint-recovery.md)。接下来实现范围读取与跨版本追加，再从有效状态处理新增输入。保存真实数量、独立成交/分配流量累计、费用、收益链接和规则/schema/digest；状态不从显示值恢复。不得继续每次读取全部输入/结果来维护旧全局哈希，同时宣称真正增量。

**完成条件：** Z30及完整回放差分通过，有读取记录/重算边界计数与基准；请求范围校验与历史全量审计的覆盖说明明确。无可用检查点时可显式回退全回放，不隐瞒。

### P10 历史更正与稀疏日查询

最早影响点覆盖新旧事件日期、币对/费币及价格有效区间；尾部重算并删除失效状态。必需历史价撤销使候选不合法时整批拒绝，不能以查询null替代输入校验。无交易日仍按有效边界价格和每日收益率补齐，缺价时不伪造0。

**完成条件：** Z31及受影响Z17与完整回放一致，保留修订/VOID/失败回滚；目标规模的读/算量、耗时/RSS和负载预算通过。详细步骤、文件落点、规则切换及验收清单以[M2实现计划](m2-implementation-plan.md)为准。

## 6. M3：实时与数仓

### P11 Kafka输入适配

仅此时建立biz/adaptor/stream；按账户分区，将资金/成交/行情映射为同一Service命令。SQL提交后再确认消费，处理重复、乱序修订、坏消息、重平衡与退出恢复。

**完成条件：** Z32通过，不能只测单个正常消息；不在Consumer中复制金融算法。

### P12 WebSocket、Redis和ClickHouse

建立通知协议及biz/infra/readmodel实际适配。权威发布版本、缓存/镜像追平检测、落后回退、失败补送和断线重连都落成可验证路径。

**完成条件：** Z33/Z34和Z27后端通知/快照契约通过；独立前端实时交互由前端项目另验。通知只表示已提交更新，不是新的业务真相；镜像不能混用不同输入/规则版本。

### P13 历史批处理与调度

落成Spark/Airflow历史链路，或先记录经过等价能力验证的替代实现；与Go参考计算器和实时链路共享输入契约/规则版本，逐项差分。建立重复调度与失败恢复流程。

**完成条件：** Z35通过；原文组件到实际组件的映射完整，实际批处理结果可复现。

## 7. M4：最终运行与签收

### P14 多来源、多实例和可观测运行

接入至少两个来源适配（明确模拟/真实），处理跨源重复身份归并。启至少两个Go实例、Kafka消费组与网关/负载均衡，验证跨实例写读和退出恢复。落地Prometheus/Grafana及追踪，记录原文工具替代关系。

**完成条件：** Z36–Z38通过，D05和新增来源歧义全部关闭；没有进程内锁冒充跨实例协调。

### P15 目标负载、备份恢复和最终验收

先锁定最终数据规模/查询并发/更新与恢复目标，再按实际环境测试。完成输入与规则配置备份恢复、投影重建、批实时比对、全部40项证据与缺陷重测。

**完成条件：** Z01–Z40全部实际PASS，A01–A08全部覆盖，M0–M4后端通过、没有未关闭后端歧义或未执行必需项。Z27页面与跨仓库联调由独立前端另附证据后，才能签收整体产品。未通过时如实保留阶段状态，不能降低目标来宣称对齐。

## 8. 检查命令与报告

M0已执行的命令和结果见阶段报告；以下检查按实际存在的包运行，Service与Store已建立；MySQL集成检查需要有新建/删除专用测试库权限的PNL_TEST_MYSQL_DSN，不能只运行默认单测：

```bash
go test ./biz/domain/pnl/... ./biz/domain/portfolio/...
go test -tags=integration ./biz/infra/mapper/mysql ./tests/integration/... -count=1
go test ./...
go test -race ./...
go vet ./...
go build ./cmd/...
go list -deps ./...
```

integration不包含在默认测试中，M3/M4还需独立系统/多实例测试说明。按步骤运行适用检查，不为满足命令造空包。每步报告行为、涉及A/D/Z、实际命令与结果、缺陷和未完成项；文档核对不能记为应用PASS。

## 普通追加实现补充

P09普通追加已实现真实范围读取、跨版本来源校验和精确累计，见[追加报告](append-incremental.md)。HTTP/CSV原接口不改，M1原完整校验不删；历史更正已按[报告](historical-tail.md)实现范围重算，查询保留全量内容校验，新格式金融回放从最近状态接续。稀疏查询已按[报告](sparse-state-query.md)完成，已完成M2统一验收，不能用普通追加局部通过替代整体签收。

## M2验收收尾完成

M2本地后端功能及统一验收完成，见[报告](m2-acceptance.md)。当前incremental按规则/仓储能力声明，查询全量内容校验的成本与显式维护职责已分开证明；后续按原计划推进M3/M4，不把阶段签收替代项目最终验收。
