# pnl-engine 技术方案

版本：v0.4（技术设计） · 日期：2026-12-12 · 状态：M1运行实现不变；D05设计已澄清；多计价币完整回放/持久化/API完成，检查点/追加/历史尾部已实现，稀疏查询及M2本地后端验收已完成，M3–M4待完成

## 1. 目标与阶段

最终业务和工程能力以[Zeng对齐基线](zeng-alignment.md)为约束，计算口径见[需求](requirements.md)。Go分层继续保持简洁；三表、查询全量回放仅是M0验证手段，不再作为最终架构限制。

| 阶段 | 计算和存储 | 外部能力 |
|---|---|---|
| M0 | 纯函数、JSON样例、完整回放参考结果 | 无数据库即可运行 |
| M1 | MySQL三类输入＋两类结果；先完整计算再原子写入 | 14个REST操作、CLI/CSV和完整BASE/USDT指标；前端独立 |
| M2 | 累计增量、按日状态、历史更正尾部重算、无变化不增结果 | 多计价币/多币费用；按D05已澄清规则完成P08实现验收 |
| M3 | Kafka输入；MySQL发布，Redis/ClickHouse同步；批实时比对 | WebSocket、Spark/Airflow历史链路 |
| M4 | 多实例共享数据库与消费组，恢复和负载验证 | 多来源、网关/负载均衡、监控与追踪 |

M0/M1限额用于保护初期实现；最终负载目标须在M4之前用实际基准确定。不能把单机演示标为原文能力全部实现。

## 2. 工程结构与生成链路

按本地 psych-core-api 的 Agents 原规范实现，见 [全局规范](Agents.md)、[重构计划](refactoring-plan.md) 与 [报告](refactoring-report.md)。

```text
.hz                               # hz 生成的目录配置
idl/                              # api.thrift 聚合 + base.thrift + 四组业务模型/*_svc.thrift
cmd/                              # pnl-engine / pnl-cli / pnl-db
biz/
  adaptor/
    controller/pnl_api/            # *_service.go：account/config/ingest/analysis 薄 Controller
    router/pnl_api/                # Hertz 生成 Router 与 middleware scaffold
    httpcompat/                   # v0.3 net/http 生命周期/认证/日志 → Hertz
    csvimport/                    # 有界 CSV → HTTP
  application/
    dto/{base,account,config,ingest,analysis,pnl_api}/ # 真实 Thrift 生成代码
    service/                      # IFeatureService / 实现 / FeatureServiceSet
  domain/
    portfolio/                    # IPortfolioDomain / DomainSet / 输入修订与发布
    pnl/                          # 跨离线与 HTTP 复用的纯金融内核
  infra/mapper/mysql/             # SQL/事务/迁移/私有事务集成测试
  conf/                           # 配置读取与规则验证
provider/                         # Provider / wire.go / wire_gen.go
pkg/{httpx,errorx,jsonstrict,authn}/
tests/integration/                # 原 HTTP/CSV/MySQL/性能端到端测试
tests/architecture_test.go        # 分层与构造约束，随 go test ./... 执行
scripts/check_generated.py        # 只读核验：复制后执行相同的 make update
Makefile                          # 直接 hz update / wire / check-generated / check
```

根目录 .hz + make update 直接驱动 hz update（Thrift/extends），生成分业务 DTO、Router 和 Controller scaffold；Controller 绑定后从 provider.Get() 取得具体 Service，统一经 httpx.PostProcess 输出。Service 接收/返回生成 Req/Resp，完成格式/业务校验、领域调用和 DTO 组装；按业务组注册 wire.Struct/wire.Bind。Domain 负责已有跨接口不变量，不为 CRUD 增加空转发层。Provider 汇总 ApplicationSet/DomainSet/InfrastructureSet，并由 Wire 真实生成运行时图。 HTTP启动在处理请求前Init一次，Controller和就绪检查统一通过Get()访问业务Service；不保留请求上下文Provider或Services聚合。维护/离线命令直接调用生成构造函数，数据库资源使用Wire返回的cleanup释放；规则默认值/校验直接调用领域入口。测试隔离装配只存在于tests/testutil。

v0.3 专用 httpx 与 net/http→Hertz 适配保持重复头/严格 JSON/原始 query 诊断、认证、错误信封、null、字符串金额及退出/超时；运行时业务路由只来自 IDL。Service/Domain 不依赖框架或反查 Provider。领域 Decimal/事件/Report 真实跨 HTTP、SQL 状态和离线入口复用；HTTP 显示转换只在 Service，不能回写精确状态。没有镜像 Application DTO 或独立 convert 层。

Mapper 保持 SQL、锁、事务和 schema；新增 Client 通过 Provider 注入。未来 Kafka、Redis/ClickHouse 按真实阶段接入，不提前创建空目录。生成/维护流程见 Agents。

## 3. 计算模型

```mermaid
flowchart LR
    I[有效输入与时点] --> B[真实余额回放]
    I --> A[资产边界与外部流]
    I --> T[周期交易聚合]
    A --> R[金额、日收益与累计收益]
    T --> P[交易PNL、ROI、摊薄成本]
    B --> V[持仓与资产占比]
    V --> A
```

三种结果不能混用：真实quantity扣实际费用；交易holding按统计公式；资产PNL按市值变化扣外部流。不得继续以v0.2的剩余成本C、永久累计R、T/J替代这些结果。

交易输入累计保存原始成交数量/金额、quote换算值、base市场值、分币种费用；查询从周期边界状态与期间累计差构造Bq/Bv/Sq/Sv/F，再按需求计算。M2多币对的期初/充提按[D05固定权重](d05-multi-quote-allocation.md)先完整分配，再过滤并按桶计算；不能按base重复追加到每symbol。

资产计算保存边界数量、市值、外部流及累计外部流；单资产买卖增减直接进入该资产变化。账户收益率从汇总值计算，不能汇总单资产收益率。期间金额独立求端点，累计收益率依赖全部日收益。

## 4. 输入与结果的持久化

MySQL结构见[schema.sql](schema.sql)，可执行迁移位于[001_init.sql](../biz/infra/mapper/mysql/migrations/001_init.sql)，已通过真实MySQL 8.4.7验证。M1共有五张业务表：accounts、events、prices、asset_pnl、trade_pnl。结果表不是不可替代的真相，原始输入可重建；但最终系统必须实际维护它们及增量语义。

| 表 | 内容与键 |
|---|---|
| accounts | 账户、输入/投影版本、规则、输入计数、投影From/Through与行数/SHA-256清单 |
| events | 不可变修订，键(account,event_id,revision) |
| prices | 不可变修订，键(account,asset,observed_at,revision) |
| asset_pnl | UTC边界状态及前一日资产金额、流量/累计流，键(account,asset,as_of) |
| trade_pnl | 币对累计成交原始量、换算额、费用，键(account,symbol,as_of) |

结果as_of为UTC零点边界T，累计输入均为时间<T；asset_pnl.daily_pnl表示[T−1日,T)。初始边界仅有状态，前一日金额可null，不能假装已计算了不存在的历史日。

asset_pnl.state和trade_pnl.state保存计算所需的完整Decimal字符串、选价时间与来源、缺价原因及累计字段；state必须有固定版本化结构，不是任意map堆放业务。展示列只为读取方便。所有用于下次计算的内部值从未舍入state恢复；不能读取展示列反推内部成本或累计值。

P04的pnl.AssetState/TradeState为schema version 1，JSON数值使用完整Decimal字符串；Store只序列化State及用String写展示列，不能把整行Decimal的显示JSON当作内部状态。PortfolioDomain快照只返回结果头部From/Through用于当前参考查询。P05将头部和输入/结果计数、投影SHA-256清单存入accounts；Store在同一RR事务验证输入哈希、结果行/状态版本及清单，缺失/损坏返回不可用。当前完整扫描校验是M1正确性基线，M2再结合增量改进成本。

JSON状态的最小字段：

- 资产：quantity、value_usdt、mark_at、cum_external_in/out_amount、cum_external_in/out_value、issues。
- 交易：cum_buy_base_amount、cum_buy_quote_amount、cum_buy_quote_value_usdt、cum_buy_base_value_usdt、对应sell字段、fees_by_asset、cum_fee_value_usdt、cum_pt_fee_value_usdt。
- 两者都含state_schema_version、规则标识、计算边界。交易状态只含成交累计；期初/充提由同版本资产/事件数据在查询时按既定分配规则纳入一次，避免重复累计。

不要照搬按月/用户取模分表，先以索引支持账户+币种/币对+边界前最近状态。分片需要M4实测证据，并保持同样语义。

## 5. 同步写入与发布

P04已实现Service和消费方Repository契约，见[P04报告](p04-report.md)；P05已实现MySQL、迁移和显式重建，见[P05报告](p05-report.md)。M1的IPortfolioRepository.Update管理账户锁与事务。PortfolioDomain回调合并候选修订、规范化去重、验证真实余额、计算受影响结果，并返回Change：追加输入、替换/删除受影响结果行、目标版本及规则版本。Mapper只持久化该Change。

```mermaid
sequenceDiagram
    participant C as HTTP或消息适配
    participant S as PortfolioDomain
    participant D as Mapper/MySQL
    participant P as pnl
    C->>S: 规范化输入命令
    S->>D: Update(account, callback)
    D->>D: BEGIN，锁账户，读取同一状态
    D->>S: callback(Snapshot)
    S->>P: 候选校验与受影响结果计算
    P-->>S: 状态与结果或错误
    S-->>D: Change或业务错误
    alt 成功且有新增输入
        D->>D: 输入+结果+版本在同一事务提交
        D-->>S: 已提交版本
        S-->>C: 成功
    else 重复或失败
        D->>D: 重复不推进版本；错误回滚
        D-->>C: 重复结果或错误
    end
```

回调只做内存运算，不能联网、嵌套事务或写Kafka。读用例在一致快照返回后捕获一次时钟；写用例在入口捕获一次，新输入据此校验，候选回放上界结合锁定快照已接收时间，避免等待锁时把已接收记录误判为未来。完整结果默认最多100000行，生成前检查预算，失败不产生Change。提交完成前不回成功；已提交但响应丢失依靠稳定输入身份重试。M1完整重算是正确性基准，M2改为从受影响日之前的有效检查点重算尾部。

账户创建上限由MySQL命名锁协调，锁绑定固定连接并在结束时释放；普通导入不获取这个全局创建锁，只以SELECT FOR UPDATE锁目标账户。迁移使用另一把数据库范围命名锁；DDL失败保留dirty，不能用事务回滚承诺DDL原子性。

显式PortfolioDomain.RebuildProjection通过消费方ProjectionStorage边界加载原始输入，忽略损坏的旧结果并重新计算，在同一账户事务替换结果/规则；输入、data_version保持不变。命令为pnl-db rebuild --account ID，普通重复导入仍严格no-op。规则内容改变必须使用新版本，不能复用同一规则标识。M1不自动按时钟滚动投影，新边界在新增输入或显式重建时生成；查询仍用同快照输入完整回放。

同一规则下发布完成时projected_data_version=data_version。规则变更须在启动/维护步骤完成全部相关结果重建后才就绪，不提供混合规则结果；可以使用临时工作文件或事务内替换，不先建通用任务平台。

### M2目标补充：分配、规则指纹及状态

M1仍为zeng-pnl-v1、HTTP v0.4响应、canonical-v1与schema1状态；部署迁移新增002，默认config仍为M1。目标规则zeng-pnl-v2采用配置中的trade_allocation整数权重；同一资产的每个周期初始量、OPENING及充提只进入分配器一次。数量按原币最小单位最大余数法分配，价值按所得数量比例与固定次序残差守恒；分配器只处理纯值，不访问HTTP/SQL或行情网络。

成交和费用按实际symbol归属；quote_amount×quote-USDT价与quantity×base市场价分列。原始quote数量仅在symbol维度保存，不在异币聚合中相加。base/全部交易输出从已计算的symbol结果求和，禁止合并买卖量后跨币对重新配对。规则权重不会改变资产真实余额或I/O，统计holding不能作余额校验。

在已有五张业务表上实现002迁移，为accounts增加发布规则digest；schema2状态和发布清单共同校验完整规则内容。003增加最小派生检查点元数据表，以保存恢复状态、覆盖游标与摘要链；这是解决原M1全局哈希/完整Snapshot读扫描问题所需的可重建数据，不增加第二份权威输入。002已实现并验证001升级，003检查点迁移已实现；当前docs/schema.sql描述001+002+003部署结构。

每symbol状态把真实成交累计、分配流入/流出累计、费用、quote换算及base市场估值分开；查询周期通过边界差与一次期初组合。规则/权重变化全历史显式重建，输入和data_version不变。State、发布头、检查点必须匹配schema/rules_version/rules_digest；不能只改meta。新增依赖沿用现有Service→Domain→Mapper与Provider/Wire，不先建空M2包或通用任务平台。

分步文件落点、未来输出契约、切换与验证见[M2实现计划](m2-implementation-plan.md)，金融规范以[需求5.3](requirements.md)及D05为准。

## 6. 一致读取与增量

IPortfolioRepository.Snapshot在一个REPEATABLE READ只读事务中取得账户版本、输入及相应结果，关闭事务后由PortfolioDomain组合查询。M1可同时比较结果表与纯回放；不得返回旧版本号配新结果。

M1完整替换时所有结果行data_version等于账户发布版本。M2增量后，结果行data_version表示该行最近一次计算的输入版本，可能小于账户当前发布版本；未受影响的旧行才可继续有效。PortfolioDomain必须确认检查点规则一致且未落入待重算范围，meta.data_version使用账户已发布快照版本，不以单行旧版本代替。结果跨多个规则时必须重建，不能仅改meta。

M2根据新输入的有效日期、旧修订日期及价格影响范围确定保守的最早受影响边界，重算至最新边界，删除不再有效的派生行。普通追加从有效检查点继续累计；历史修订不得只改当天而遗漏之后的累计值。

无变化不新增相同状态。查某日之前最近状态时只可直接承接可累计的数量/流量，市值仍须验证该边界价格和年龄；不能把昨日有效价格无限当成今日有效估值。没有事件的日期仍要输出每日结果，必要时根据状态与价格补齐。

M2增量写入请求必须使用范围读取及可信检查点校验；来源链重建及完整金融差分在显式维护执行。普通查询保留全量内容摘要校验，不能把查询称作原始输入SQL范围读；这一兼容性策略见M2统一验收报告。该校验覆盖变化须单独验收，不删除M1规则路径的损坏检查。细节见M2计划。

M2开始提供增量与全回放的差分验证：金额、比率、数量、缺价原因及有效修订一致；不比较request_id等非业务字段。

## 7. 实时、数仓与批处理

M3输入主题按account_id分区，至少覆盖事件/资金流水、成交和价格三种来源；每个消息转换为同一Service命令。事务成功后再确认Kafka消费，重复投递不重复生效。修订乱序的消息明确重试/隔离，不通过随机改revision解决。

MySQL为发布依据；Redis缓存和ClickHouse镜像携带account/data_version/rules_version/as_of。读模型未追上时回退权威MySQL或明确不可用，不混合版本。事务后失败的通知/镜像通过已提交版本扫描与消费者恢复补送，不能只依赖一次进程内回调。

WebSocket推送提交后版本/受影响范围，客户端重新查询；不承诺消息只送一次。重连先取当前版本再刷新，允许重复、禁止用未提交事件展示成功结果。

历史批处理由Airflow调度Spark作业或经记录验证的等价批处理适配；Go参考计算器是验算基线。Spark实现同一口径时必须通过独立fixture与批实时差分，不能长期维护无对照的两套公式。Kafka、Redis、ClickHouse、WebSocket在M3是明确交付项，不再无限期延期。

## 8. 多实例和运行能力

M4新增数据源时只在适配层完成身份、资产/币对、费用、时间、顺序和修订映射。保留来源名和原始记录身份用于诊断；模拟源与已验证的真实源分别列明。

跨实例并发由数据库行锁、唯一键、条件版本写入和Kafka消费组保证，不能使用进程mutex作为最终账户上限或写入协调方案。账户创建计数可在数据库使用独立命名锁保护窄临界区，连接释放前显式释放；不得串行化所有账户导入。

部署包含网关/负载均衡、多个Go实例、输入/分析存储、缓存和消息组件。Prometheus/Grafana覆盖请求、消费滞后、投影版本差、镜像滞后和错误；追踪记录request_id/消息身份/账户版本。SkyWalking或替代追踪组件须在来源映射中说明并验证。

组件离线、提交响应丢失、消息重放、实例退出、批处理重跑及备份恢复均进入验收；故障注入只在测试环境。具体负载目标、运行命令和组件版本随实施锁定并记录，文档不能预报测试通过。

## 9. 技术选择和检查

Go、net/http、database/sql、MySQL 8.4、apd/v3；依赖和工具链在建工程时锁定。Decimal80位、HalfEven，结果状态保留完整内部精度，API显示最多18位；SQL数值列不能导致累计值溢出或精度反馈。

计算单测不启动数据库；Service用内存Storage；Store通过真实MySQL证明锁/事务/发布；协议用httptest；M2差分，M3系统集成，M4多实例/恢复。最终检查[Z01–Z40](acceptance-criteria.md)，不沿用旧32项全部通过即完成的标准。


## P06运行补充

服务读取PNL_MYSQL_DSN、PNL_OPERATOR_TOKEN、PNL_RULES_FILE、PNL_ADDR及请求/关闭超时；规则先完整校验，默认监听127.0.0.1:8080。不会自动读取.env或执行迁移/规则重建。Token为32–256个Bearer字符，保存在进程环境/内存；配置响应和日志不输出凭据。

healthz不访问数据库；readyz用3秒上下文检查迁移版本/checksum/dirty、五业务表和当前枚举账户的投影/规则一致性。缺价是金融数据状态，不使全局就绪失败。M1就绪检查仍扫描账户快照，规模优化随M2/M4推进，不伪装轻量缓存检查。

HTTP请求默认30秒上下文，Header/正文读取超时5/10秒、WriteTimeout为请求超时+5秒，空闲60秒，头部32KiB。SIGINT/SIGTERM先停止监听并等待请求，默认10秒关闭预算；超时取消请求并关闭连接，再关闭数据库。请求日志只记服务生成的request_id、路由模板、账户、版本、错误分类和耗时，不记原始URL/query/Header/body/数据库错误。实际进程故障与关闭证据见[P06报告](p06-report.md)。


## P07适配与本地交付

CSV在biz/adaptor/csvimport维护有界流式读取、物理行号和HTTP批次；cmd/pnl-cli只解析参数/环境、打开文件并调用适配器。所有真实写入进入既有REST→Application→PortfolioDomain，不连接SQL或复制金融校验/计算。事件500、价格1000、正文2MiB；同身份遇新记录先结束上一批。按原文件顺序，格式/服务端失败停止，已提交批次保留；单文件32MiB是M1资源保护，与最终规模目标无关。

前端按D10独立实现和部署，后端无web包、Go embed静态壳或SPA fallback。API继续提供完整财务字符串/null、版本和实际时间边界，供外部客户端一致取数。capabilities.web=false表示不托管页面；独立前端设计见[frontend-design.md](frontend-design.md)。开发代理/生产网关按/account/、/config/、/event/、/valuation_price/、/analysis/、/notification/转发到Go，当前不为拆分预先增加CORS/BFF/用户系统。

Dockerfile仅生成非root的三个Go命令；Compose使用独立MySQL数据卷、数据库健康依赖、一次性migrate和应用HTTP就绪检查。scripts/init_env.py以0600且不覆盖已有.env生成本地凭据；环境文件不进入镜像。全新后端Compose和M1性能证据见[P07报告](p07-report.md)。这不是M3消息链路或M4部署方案的替代。

## P08.1落地边界

2026-12-12：[规则与接口契约](m2-contract.md)已落实。规则校验/规范化/digest在biz/domain/pnl，严格JSON在biz/conf，Service仅组装生成配置DTO；IDL仍按原业务拆分，未新增Provider、空Domain或平行计算器。该次规则契约落成时曾保护尚未接入持久化的v2入口；现已统一为pnl.New并由完整持久化/接口报告确认启用。

早期schema2仅定义形状，现已通过002迁移与每symbol累计状态落地；M1/schema1格式保持，跨重启绑定及拒绝混合状态见持久化报告。测试结果见[P08.1报告](p081-report.md)。

## 多计价币完整参考计算

[计算报告](multi-quote-reference.md)记录实现与验证。现统一由New构造Engine，Wire的离线与Portfolio/SQL入口都使用同一实现。Analyze/Positions复用有效修订、资产回放、边界估值和日收益链接；Project按规则生成schema1或schema2。

allocation.go负责完整规则下的big.Int最小单位分配和Decimal80价值残差；trade_valuation.go在事件时换算quote/费用并保存base诊断；allocated_trade.go构造分symbol统计并求和为base结果。原trade.go提取共享的逐桶公式，M1走原统计输入路径。应用层不复制金融公式，HTTP可选DTO已在持久化闭环接线，服务能力随规则启用，M1字段集合保持。

## 持久化发布与迁移运行

[多计价币持久化报告](multi-quote-persistence.md)定义状态、002迁移、规则绑定、显式重建、兼容和切换。保留五张业务表和可重建检查点表；输入与实际更新的派生状态、发布清单、账户版本和规则指纹同事务发布。读取一次RR快照核对每行schema/规则/digest；M1沿用全局哈希，v2以逐行摘要及发布/来源链覆盖；查询当前仍完整回放，不提前宣称按状态增量读取。全局Ready要求所有账户与服务规则一致。

## 检查点与只读恢复校验

[检查点设计与验证](checkpoint-recovery.md)定义schema、覆盖边界、大小预算及恢复流程。Engine.Project沿用完整回放，在每个UTC边界生成恢复状态与摘要链；ResumeProjection恢复真实余额/累计量，只对边界之后事件应用资金变化，边界后的每日状态继续计算日PNL与链接。完整输入仍用于修订选择、身份与覆盖验证，此处描述完整参考/维护入口；范围读优化见下节。

MySQL新增projection_checkpoints与accounts.checkpoint_count/checkpoint_head_hash；checkpoint JSON使用字符串金额，账户/版本外壳摘要避免跨账户挪用。writeProjection在原账户事务内写入结果、检查点与清单；任一步失败连同追加输入回滚。001/002迁移字节不改，003失败保留dirty并要求人工修复；普通请求不执行DDL。

RecoverySnapshot在一个只读RR事务读取账户、校验原始输入并读取检查点，允许已有派生结果损坏。VerifyRecovery先计算完整参考，再逐点验证检查点及其续算结果；schema2以来源链审计支持跨版本恢复，按时间倒序回退；原始输入哈希损坏或账户规则不符直接拒绝。恢复校验不发布、不修复，重建负责原子修复。现有Snapshot对全部输入/结果的校验覆盖保持；HTTP/CSV写入已按后文使用跨版本检查点。

## 普通追加范围读取与累计（当前实现）

[追加设计与验收](append-incremental.md)冻结边界、发布格式和覆盖。004新增events.idx_event_boundary、prices.idx_price_boundary、两类结果state_hash及accounts的projection_format/input_chain_hash/input_accepted_at/checkpoint_bytes。只有迁移不会采用旧行；显式重建或有效导入完成完整初始化。原六张业务/派生表不新增权威副本，001–003迁移不改。

UpdateAppend在元数据就绪检查后开始RR并首先锁账户，再读取相关身份、可信最近头和边界后有效记录；最新修订选择发生在VOID排除之前。检查点已保存<=T的最近有效价格，范围查询只读>T价格，跨资产使用新增时间索引。输入和累计由既有Engine处理；修订等不符合追加条件时，在同一锁内选择可信安全点重算；无法安全恢复再转原完整候选/发布，回退不丢失等待期间已提交的新版本。

v2发布头摘要覆盖账户/规则/输入版本、输入摘要链、边界及结果计数；每个结果行摘要绑定账户、该行版本、规则与完整精确行。正常追加保留<=T行的原版本/摘要，只插入新边界，检查点头CAS重绑后追加新点。输入、结果、检查点/字节预算、来源链及版本一次事务提交。旧全局SHA只用于M1/旧格式，v2普通追加不重新扫描维护它。

来源链以source.base_version为完整重建基点，此后的每个输入版本按新增canonical哈希延长。完整审计按不可变记录data_version分组重建根/数量；没有按巨大用户版本值循环的路径。verify-recovery验证来源链后，只规范化覆盖元数据以对照参考，保留并实际恢复已存金融值。显式重建可重置来源基点，金额、输入与数据版本保持；不要求不同基点的检查点摘要字节相同。

新格式采用稀疏结果，查询保留全量输入/结果摘要校验；多次同日追加会重复读取检查点后的当前日尾部，不能宣称只处理最后一批。范围写校验与完整审计覆盖见报告；历史尾部优化已实现，稀疏查询已实现，总体incremental启用留M2整体验收。

## 历史更正范围恢复（当前实现）

PortfolioDomain在同一IAppendRepository回调中根据相关身份的旧有效修订和新输入生成TailPlan；Mapper选择事件<=D、价格<D的最近日点，验证候选到发布头的完整链及直接前点，然后只读>=T有效事件和>T价格。按最高修订选择后排除VOID，领域覆盖同身份旧记录，复用Engine.AppendProjection；PublishedVersion绑定当前账户，允许恢复点来源版本更旧，不放松连续发布版本。

范围SQL外层使用时间索引；反修订子查询强制使用现有PRIMARY身份索引，避免MySQL在10k负载误选时间索引、对每条尾部事件扫描整个账户。无新增DDL。结果删除行数必须与旧边界/维度一致；种子检查点按其实际来源版本CAS更新，点后结果和新检查点同事务插入，再更新账户清单/来源链/字节预算。未影响前缀逐字节保持，完整审计仍能按不可变输入版本重建来源根。

```mermaid
sequenceDiagram
    participant S as Ingest Service
    participant D as PortfolioDomain
    participant M as MySQL Mapper
    participant E as PNL Engine
    S->>D: 原导入请求
    D->>M: UpdateAppend(纯领域回调)
    M->>M: 检查迁移，RR事务，锁账户
    M->>D: 相关身份与可信发布头
    D-->>M: 最早影响约束TailPlan
    M->>M: 选择安全点T，验证至当前头的链
    M->>D: T状态 + 有效范围输入
    D->>E: 恢复精确状态，覆盖修订，重算尾部
    E-->>D: T之后结果/检查点
    D-->>M: 输入、目标版本与投影
    M->>M: 删除>T派生行，CAS种子，写尾部与发布头
    M-->>S: 同事务提交；失败整体回滚
```

普通追加和历史更正尾部重算已实现；稀疏状态/查询已实现，查询仍全量校验输入/存储行，M2本地后端验收已通过，incremental按v2规则及范围增量仓储能力输出（M1/完整回放后端为false）。详见[历史更正设计与验收](historical-tail.md)。

## 稀疏结果与查询恢复（当前实现）

复用004的projection_format：1为原全局投影摘要、2为密集结果/逐行摘要、3为稀疏结果/逐行摘要。格式3发布摘要使用publication-v3-sparse标识，防止只改格式位就混用两种行数语义；输入链、结果schema2和checkpoint schema2保持。新多计价币完整发布采用3，旧2普通追加仍用2；显式rebuild在同锁事务内采用3并保留输入/版本。没有新增表、迁移或HTTP字段。

Engine.Project仍产生每日完整参考；Mapper按状态结构相等去重，保存真实状态及其实际日期。资产比较忽略AsOf和边界估值Issue.At，交易比较仅忽略AsOf，保留真实成交诊断时刻、标记、费币/PT和价格来源。每日PNL是派生的区间值，不能把重复行省略后最后一条daily_pnl向前使用。初始完整维度始终保留。

普通追加以可信头金融状态作为压缩种子，计数记录真实存储行；历史更正依据已验证的旧检查点链推导应删除的稀疏行数，不再套用日数×维度，缺失旧行依然拒绝。边界重算数量继续按实际日计算，资产/交易写行数按去重后计算，检查点仍逐日保存并原子更新预算/链头。

Snapshot在原RR校验循环同时保留已验资产状态，PortfolioDomain核对初始维度和规则；Engine.AnalyzeSparse/PositionsSparse选择每资产<=T最近状态，恢复完整精确数量，过滤T前事件的金融回放，继续复用replayFrom、value、periodPoint、linkRate和tradePNL。查询仍选择/校验全部修订与价格，保留原完整性覆盖，不声称已实现原始输入SQL范围读查询。查询不读检查点，因此坏检查点不阻断原查询；恢复维护独立处理坏点。

```mermaid
sequenceDiagram
    participant C as Controller / Service
    participant D as PortfolioDomain
    participant M as MySQL Mapper
    participant E as PNL Engine
    C->>D: 现有查询及UTC窗口
    D->>M: Snapshot
    M->>M: 单一RR视图，验证输入/结果/发布摘要
    M-->>D: 账户、输入、已验稀疏资产状态
    D->>D: 核对规则/schema及初始维度
    D->>E: AnalyzeSparse / PositionsSparse
    E->>E: T前最近数量，重放>=T事件
    E->>E: 每日重新估值、流量/收益链接、交易统计
    E-->>C: 原报告/生成DTO，无新JSON字段
```

稀疏状态与每日查询补齐已实现；总体incremental按v2规则及范围增量仓储能力输出（M1/完整回放后端为false），M2本地后端已统一验收。见[稀疏状态与查询验收](sparse-state-query.md)。

## M2审计后的当前运行边界

[统一验收报告](m2-acceptance.md)关闭M2本地后端门槛；增量支持由PortfolioDomain根据规则及IAppendRepository判定，ConfigService填既有生成布尔字段。它是可用写入策略声明，实际执行仍可能append/tail_replay/full_replay/duplicate，M1保持原路径。

查询保留O(该账户全部物理输入+已存结果)的读取/内容摘要成本，再从最近状态接续金融回放；未实现原始输入SQL范围读查询，不宣称零全扫描。该完整性兼容选择不是Z30“追加不得全读旧输入”的例外：写入快速路径仍按真实范围读取；M1/旧格式/重复/回退/Ready的范围分别见统一表。去除v2查询中已不使用的M1全局投影SHA，仍核对逐行及发布摘要。

全量内容校验不重建来源链，范围合法的发布版本改动不由canonical哈希覆盖；显式verify-recovery才按物理版本分组重建INPUT_CHAIN_V1并与完整金融参考对照。verified=true既可能是可信恢复，也可能是完整回放成功，须结合full_replay/rejected解释。新测试以真实Rows.Next计数、窗口外损坏、同一RR跨历史提交及混合修订全生命周期证明上述边界。
