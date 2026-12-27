# pnl-engine 技术方案

版本 v0.9 · M0–M3 本地后端已验，独立前端和 M4 待交付。

## 1. 目标与范围

以[需求](requirements.md)和[Zeng对齐决策](zeng-alignment.md)为业务基线。提供现货资产与交易PNL、MySQL结果、HTTP/CSV、精确状态恢复、范围增量及历史更正。前端独立实现。Kafka 实时导入、WebSocket 通知、Redis/ClickHouse 和历史调度已接入，多来源、多实例和最终运行目标待交付。

### 1.1 统一实现

M1/M2是里程碑，规则版本、协议修订、state/checkpoint/publication版本是不同概念。现行一个Engine统一计算：单quote默认权重1，USDT换算价恒1；与多quote共用分配、估值、费用和聚合。默认规则为`zeng-pnl-v3`（BTC/ETH各一个USDT币对，权重1），单币与多币共用FIXED_WEIGHT_V1计算；独立多币fixture仍使用其既有`zeng-pnl-v2`规则与指纹。版本代表完整规则身份，不代表里程碑。

| 边界 | 当前实现 |
|---|---|
| 金融计算 | 通用按symbol分桶、先分配后筛选、quote换算和费用估值；删除仅为单币模式保留的旧统计循环 |
| 配置与接口 | 默认采用现行规则和统一响应形状；不以M1_P07等开发阶段标签驱动运行，能力字段反映实际实现/仓储支持 |
| 持久化 | 正常读写只处理现行state schema2、checkpoint schema2和projection format3；不长期并行维护旧格式读写 |
| 版本治理 | 保留真实rules_version/digest及数据格式校验；同版本改规则仍拒绝，canonical-v1及001–004迁移字节保持 |
| 回归与回放 | M1独立金融算例继续执行；完整参考、重建和安全回退与增量实现共用现行语义，不删除这些执行策略 |

用户确认仅有开发测试数据且无外部客户端，因此不为历史协议建立双版本路由或长期适配层。开发数据按显式迁移/重建或重新导入测试输入收敛；不自动删除已有库/卷，不静默改写规则指纹或权威输入。后续引入外部用户后，协议和数据升级再按实际使用范围定义版本策略。

本轮已完成统一收敛；验证范围见[M2验收](m2-acceptance.md)，后续交付见[实施计划](implementation-plan.md)。

## 2. 工程结构与依赖

采用psych-core-api分层/Provider规范及inno-agent的业务拆分Thrift方式，具体约束见[Agents](Agents.md)。

```text
.hz                               # hz 生成的目录配置
main.go / router.go / router_gen.go # Hertz 入口与自定义路由
idl/                              # api.thrift 服务聚合 + base.thrift + 四组HTTP模型和通知模型/*.thrift（统一 pnl_api namespace）
cmd/                              # pnl-cli / pnl-db（维护、历史批处理与调度）/ pnl-consumer
biz/
  adaptor/
    kafka/                        # Kafka 消息校验、导入、隔离及位点提交
    controller/pnl_api/            # *_service.go：account/config/ingest/analysis 薄 Controller
    controller/                    # 健康检查与通知流自定义 handler
    middleware/                   # 认证、request_id、日志、超时与恢复
    router/pnl_api/                # Hertz 生成 Router 与 middleware scaffold
  application/
    app.go                        # 进程级初始化：Init/Publish/Get
    provider.go                   # Provider、Wire Set、Mapper/Rules/Limits/Clock 装配
    wire.go / wire_gen.go         # NewProvider / NewOfflineService 的 Wire 入口与生成代码
    dto/{base,pnl_api}/           # 真实 Thrift 生成代码：共享 base + 统一 API 模型/服务
    service/                      # 单一 package service：account/analysis/config/ingest/maintenance/notification/offline
  domain/
    portfolio/                    # IPortfolioDomain / DomainSet / 输入修订与发布
    pnl/                          # 跨离线与 HTTP 复用的纯金融内核
  infra/csvimport/                # 有界 CSV → HTTP
  infra/readmodel/                # Redis 缓存、ClickHouse 镜像及建表脚本
  infra/mapper/mysql/             # SQL、连接、锁、事务与已提交版本扫描
    internal/ledger/              # 事件与价格修订读写
    internal/rowcodec/            # 持久化行与事件载荷编码
    internal/migration/           # 版本化 SQL、迁移校验与执行
  conf/                           # 配置读取与规则验证
etc/rules.json                    # 运行规则文件
types/{errno,enum}/               # 错误码/原因和领域枚举源定义
pkg/{errorx,jsonstrict,authn,httpx}/ # errorx 错误类型与构造器
script/check_generated.py        # 只读核验：复制后执行相同的 make update
script/check_errors.py           # 错误码常量、HTTP 元数据和字面量 code 一致性
Makefile                          # 直接 hz update / wire / check-generated / check
```

IDL通过原生hz生成业务DTO/Router，Controller仅绑定请求和调用Service；Service直接组装生成DTO，复用现有PortfolioDomain。Domain负责账户、修订、余额及发布不变量；Mapper持有SQL、连接、迁移和事务。纯 pnl.Engine 跨在线、离线及维护入口复用。精确数值与规则分别在同包的 decimal.go 和 rules.go，规则指纹在 rules_identity.go。显示 DTO 不作为金融状态。

Provider/Wire在启动时装配并发布一次；`biz/application.Init` 统一构造并发布Provider，main保留配置加载、HTTP生命周期和cleanup。Controller统一`application.Get()`，Service/Domain不反查Provider。维护入口使用生成构造函数和cleanup；测试装配在仓库外的自测副本维护。DTO不建立单项/列表转发链，错误类型统一errorx.Error，错误码/原因定义在types/errno，严格请求适配和显示精度规则见Agents；错误分类目标与迁移映射见[错误分类](error-taxonomy.md)。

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

## 4. 数据结构与版本

部署结构见[schema.sql](schema.sql)，可执行迁移为001–004；请求不执行DDL。001包含accounts、events、prices、asset_pnl、trade_pnl，002绑定规则指纹，003新增projection_checkpoints，004增加范围索引、逐行摘要和发布元数据；schema_migrations只用于迁移运维。

| 数据 | 约束 |
|---|---|
| 输入 | events/prices不可变追加修订；最高修订先选出，再排除VOID/voided；账户/身份/修订参与canonical-v1 |
| 资产结果 | 主键(account,asset,as_of)，保存真实数量、外部流累计、估值及前一日收益 |
| 交易结果 | 主键(account,symbol,as_of)，保存实际成交、原币quote/USDT值、base诊断、费用及独立分配流累计 |
| 检查点 | 主键(account,as_of)，保存精确恢复状态、覆盖、来源版本和摘要链；可从权威输入重建 |
| 发布头 | 账户输入/投影版本、规则身份、结果与检查点数量/摘要、发布边界及来源根 |

as_of为UTC零点T，累计事件覆盖occurred_at<T，估值允许observed_at<=T；初始边界不虚构前一天收益。state采用完整Decimal.String，展示列和18位HTTP金额不用于续算。完整输入、精确字段及规则摘要字节见[规则与数据契约](rules.md)。

| 版本标识 | 当前含义 |
|---|---|
| state_schema_version=2 | 单/多币共用精确状态，完整规则指纹及分配流量 |
| checkpoint_schema=2 | 来源基点、跨版本延续及完整金融状态 |
| projection_format=3 | 稀疏结果、逐行与发布摘要；未受影响前缀可保留旧data_version |

三类版本相互独立；禁止混用规则、schema和发布头，禁止把旧行只改版本标签。旧格式正常查询/导入拒绝，只允许通过已校验的权威输入显式重建，不由普通请求静默采用。空账户由应用明确写format3，保留004的原迁移字节。

## 5. 写入、事务与发布

Mapper先在事务外校验迁移就绪，再开始RR事务并以SELECT FOR UPDATE锁账户，避免元数据一致读提前固定旧视图。Domain回调只做内存计算，不读时钟、联网、嵌套事务或修改传入快照。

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

输入、实际更新的结果、检查点及账户发布头同事务提交；失败/取消全部回滚。纯重复不推进版本、不修复派生数据；提交丢响应依靠稳定输入身份重试。默认事件/价格物理记录、结果行及检查点预算在发布前校验，不能用查询天数上限截断历史。

| 写入路径 | 条件与读取 | 更新范围 |
|---|---|---|
| 普通追加 | 新身份revision=1，非OPENING/VOID；事件顺序合格且时间>=可信日点T，新价晚于该资产已知观测且>T。点查批次身份、顺序高水位、最近点/直接前点及必要尾部 | 精确恢复后累计，仅发布>T的新完成日；未完成日仍校验真实余额 |
| 历史更正 | 同时覆盖新旧有效事件及价格依赖，批次采用最早且最严格边界。事件安全点<=影响时刻，价格安全点必须严格早于影响时刻 | 验证安全点至发布头的旧链，在同一锁下删除并替换点后尾部；点前结果字节/版本保持 |
| 完整回放 | OPENING/分析起点变化、未初始化或没有可信安全点 | 同锁完整候选校验和原子发布；不隐式迁移 |

有效修订先选择再排除撤销，改日期、币对、费币、VOID重新生效和价格撤回均覆盖其后依赖。必需行情撤回或资金不足整批拒绝；可选诊断缺价保留null与issues。多次同日追加可能重读当前日尾部，不宣称只处理最后一批。

事件使用(account_id,occurred_at,event_order)范围索引，价格使用(account_id,observed_at,asset)范围索引；身份修订使用主键反查询，不能让每条尾部记录扫描全账户。内部ExecutionStats为真实返回/解码与读算写计数，EXPLAIN ANALYZE另验索引，不冒充ROWS_EXAMINED，也不加入公开DTO。

### MySQL 事务与拆包边界

`mysql.Store` 是仓储实现和事务的所有者。区分三种边界：账户数据的读写事务、基于物理连接的命名锁、无需连接的持久化状态处理。

| 入口 | 锁与事务 | 同一边界内的工作 |
|---|---|---|
| `Update`、`UpdateAppend` | 迁移检查后开启 RR 写事务，先 `FOR UPDATE` 锁账户发布头 | 读取可信状态，执行领域回调，追加输入，写结果和检查点并更新发布头。追加转历史尾部或全量回放时沿用同一事务与账户锁。 |
| `RebuildProjection` | 同样先锁账户发布头 | 校验权威输入并完整重建派生结果，允许绕过坏派生行，维持输入版本。 |
| `Snapshot`、`RecoverySnapshot` | 各自开启一个只读 RR 事务 | 普通查询校验全历史输入、结果行与发布摘要。恢复读取校验权威输入和检查点来源链，随后由领域执行恢复差分。 |
| `CompareProjection` | 单账户只读 RR 事务 | 校验全部输入、实时投影和检查点。事务结束后在内存回放并比对，按该次快照发布批报告。 |
| `CreateAccount` | 在同一物理连接持有 `account-cap` 命名锁，再开启 RR 写事务 | 查同 ID 重试、检查账户上限、写入账户和初始发布摘要。`ListAccounts` 是一次查询。 |
| `Migrate` | 在同一物理连接持有 `migrations` 命名锁 | 校验并追加迁移，DDL 隐式提交，失败步骤保留 dirty。`Check` 独立只读检查，位于业务事务外。 |

账户发布头记录输入、结果、检查点的版本、数量和摘要，也是追加、历史更正及重建的串行化入口。事务入口、发布清单、投影及检查点验证留在 `mysql`。输入子包使用调用方传入的 `*sql.Tx`，仓储端口仍只接收领域数据和回调。

参照 inno-agent 将仓储职责与数据读写实现分开。MySQL 按入口查找事务流程，按数据职责查找具体实现。

1. **`mysql/internal/migration`** 持有 001–004 SQL、顺序和校验和、dirty 记录及 DDL 执行。迁移通过 `Store` 取得已持锁的专用连接，仓储就绪检查复用迁移历史校验。`Store` 保留连接生命周期、命名锁、业务表就绪检查和领域错误映射。SQL 原字节用于校验和计算。空库初始化、旧版本升级、失败留 dirty 及并发串行均由既有用例覆盖。
2. **`mysql/projection_compact.go`** 提供包内共享的状态等价比较与稀疏压缩。全量发布、范围写入和历史删除计数使用同一规则，候选状态在压缩前完成校验。

3. **`mysql/internal/ledger`** 负责事件和价格修订的全量读取、按身份点查、有效区间读取和追加。三个读取入口共用行解码及字段校验。事务编排按用例选择读取入口，读写在其持有的同一个事务内完成。
4. **`mysql/internal/rowcodec`** 集中处理输入和结果共用的严格 JSON 解码、精确数值字符串及存储损坏错误。事件载荷的编码与解码也在此处维护。

验收以真实 MySQL 的既有事务测试为准。并发查询和恢复应读到单一版本，写入失败或取消应回滚全部发布数据，丢失提交响应后重试仍保持幂等。运行方法见[验证与复现](verification.md#本地自测)。

## 6. 来源与可信恢复

INPUT_CHAIN_V1以source.base_version绑定最近完整发布/重建基点，其后每个输入版本以新canonical哈希延长来源根。source.data_version标明覆盖版本；显式审计按不可变记录的物理版本分组重建根和数量，不按巨大版本值逐次循环。重建可重置来源基点，输入、数据版本和金融结果保持，不要求不同基点摘要字节相同。

每行结果摘要绑定账户、行版本、规则和完整typed row；发布摘要绑定账户头、规则、来源根、边界和行数。检查点保存真实余额、外部市值流量、symbol成交/分配/费用、边界估值及价格来源、日收益链接，并由typed JSON前点链及账户/版本外壳校验。单点上限1MiB，总检查点16MiB，精确数值字符串上限1024字符，超限原子拒绝而不截断。

verify-recovery在一个只读RR快照验证权威输入、规则、schema、账户、链头/数量、覆盖和有效游标，按时间倒序尝试点，再将实际恢复值及尾部与完整参考逐项对照。坏点记录原因并回退到可信前缀或完整回放；权威输入损坏、规则不匹配或迁移未就绪仍拒绝。摘要检测意外损坏，不是数据库写权限持有者无法伪造的签名。

verified=true可能仅代表完整回放成功；可信检查点恢复还须full_replay=false，并核对recovered_from/rejected。最近点等于当前边界时，尾部行数可为0，种子完整金融状态仍须比较。校验不写入/修复；修复由显式rebuild原子执行。单币同样生成schema2检查点。纯参考回放不伪造账户来源（Source为空），BindProjection补入真实账户发布来源；范围追加要求Source非空且通过来源校验；校验恢复时仅归一来源/覆盖/链元数据，实际金融状态仍逐项比较。

## 7. 稀疏结果与每日补齐

format3仅在逻辑状态变化时保存资产/交易行，初始完整维度及逐日检查点保留。比较忽略AsOf标签和重复资产边界估值issue时刻，不忽略数量、累计、费用、估值状态或价格来源；成交诊断日期不可丢失。完整校验先于压缩，不能用去重隐藏坏行。

追加以可信头状态作为压缩种子；历史更正根据已验证旧检查点链推导应删除的稀疏行数，不使用日数×维度估算。输入、稀疏结果、每日检查点、来源链及预算同事务发布；旧format1/2拒绝，重复不修复；只接受显式重建为format3。

Engine取T=min(from,UTC日(at),published_through)，按资产恢复<=T最近精确数量，复用原replayFrom接续；每个查询日重新估值及链接，不前填旧mark、市值或收益。查询超出through时补齐输出但不延长发布头或推进版本。普通价龄300s、日估值900s均含等号；已知数量、零仓、过期与缺价按原协议区分。缺价后的同窗口累计率持续null，独立后续窗口可从自身起点链接；已知端点期间金额可以独立可知。

## 8. 查询一致性与校验边界

正常查询在一个RR视图读取该账户全部物理事件/价格及已存资产/交易行，核对canonical内容、数量、合法版本范围、规则/schema、逐行与发布摘要；金融回放从最近状态接续。可选检查点不是查询依赖，坏检查点不阻断正常分析。Ready逐账户执行内容校验，重复输入也完整校验但不发布。

启用读模型时，先完成上述校验并提交只读事务，再尝试读取同一发布的稀疏状态。详见[读模型](#103-redis-与-clickhouse-读模型)。

因此查询仍有O(账户历史输入+存储结果)成本，不能称为原始输入SQL范围读或完整金融复算。canonical不含created_at/发布data_version；合法范围的版本改动不由内容哈希覆盖。INPUT_CHAIN_V1重建、逐点可信恢复和完整金融差分由verify-recovery显式维护承担。范围写即时验证所读范围和可信头，不保证即时发现未读历史的外部损坏。

incremental是IAppendRepository支持范围写策略的声明，不是算法开关或所有账户就绪承诺。SQL单/多币均true，完整回放后端false；实际请求按边界选择append、tail_replay、full_replay或duplicate。缺迁移/规则或派生格式未重建的503仍有效。

## 9. 部署、维护与客户端

服务读取PNL_MYSQL_DSN、PNL_OPERATOR_TOKEN、PNL_RULES_FILE、PNL_ADDR与超时配置，不自动读.env或迁移。默认127.0.0.1:8080，Token为32–256个Bearer字符。healthz不访问数据库；readyz用3秒上下文核对迁移/checksum/dirty、六张业务/派生表及账户发布规则。缺价不导致全局不就绪。就绪探针逐账户核对 MySQL 权威快照和规则身份，避免可选读模型超时影响探针。

HTTP请求默认30秒，Header/正文读取5/10秒，WriteTimeout为请求超时+5秒，空闲60秒，头部32KiB；SIGINT/SIGTERM默认10秒有界关闭。日志只记request_id、路由模板、账户、版本、错误分类和耗时，不记录原始URL/query/header/body或DSN。

旧库须显式迁移至004。002留下的NULL指纹不能自动证明原规则；控制写入窗口并核对目标规则后，逐账户显式重建。全部账户与服务目标规则一致之前readyz为503。目标规则必须能验证全部既有资产/币对/费用；无法验证则拒绝重建且不改变发布，不能删除输入伪装回滚。DDL失败保留dirty，须核对实际结构/校验和与备份后恢复。

```bash
go run ./cmd/pnl-db migrate
# target-rules.json 由操作者按目标规则提供。
go run ./cmd/pnl-db rebuild --account ACCOUNT_ID --rules ./target-rules.json
go run ./cmd/pnl-db verify-recovery --account ACCOUNT_ID --rules ./target-rules.json
PNL_RULES_FILE=./target-rules.json go run .
```

维护命令默认2分钟超时，支持--timeout；migrate输出schema_version=4。默认使用etc/rules.json的zeng-pnl-v3固定权重规则；更换资产集合必须新规则版本和显式重建。重建只更新派生状态/规则及发布头，不改变输入和data_version。完整启动和导入命令见[README](../README.md)。

CSV在infra/csvimport有界读取、保留物理行号，再经同一REST/Service/Domain导入；CLI不直写SQL或复制金融算法。事件500/价格1000/正文2MiB，同身份下一修订另起批；单文件32MiB。格式/服务端失败停止，已提交批次保留，按原身份重试；不承诺整文件原子性。

前端由独立仓库实现，不提供web包、静态资源或SPA fallback；capabilities.web=false。开发代理/部署网关转发业务路径，当前没有跨源CORS。Compose使用数据库卷、健康依赖、一次性迁移和非root Go服务，凭据以0600生成且不覆盖已有.env，不进入镜像。

## 10. 实时、数仓与批处理

### 10.1 Kafka 实时导入

独立进程 `pnl-consumer` 使用同一套 Wire 依赖和 MySQL 事务。输入主题 `pnl.ingest.v1` 按 `account_id` 分区，资金流水、成交和估值价格共用一个主题，避免跨主题乱序。消费者组为 `pnl-engine-ingest-v1`。同一账户的生产者须使用一致的按键分区算法，运行中扩分区前须先排空旧消息。

| Kafka 字段 | 约束 |
|---|---|
| Key | UTF-8 账户 ID，必须与正文 `account_id` 完全一致 |
| Header `pnl-version` | 固定字符串 `1` |
| Header `pnl-source` | 来源标识，1–64 个 ASCII 字符 |
| Header `pnl-message-id` | 来源内的稳定消息 ID，1–96 个 ASCII 字符，重试沿用原值 |
| Header `pnl-kind` | `events` 对应资金流水、成交和撤销，`prices` 对应行情及修订 |
| Value | UTF-8 JSON，直接使用 [导入接口](api.md) 的完整请求正文，最多 2 MiB。每条消息只含一个账户的一种批次 |

四个协议头各出现一次，大小写精确。来源和消息 ID 均以字母或数字开头，后续允许字母、数字、点、下划线、冒号和连字符。额外追踪头允许透传，`pnl-` 前缀保留给协议。例如 `demo` 账户的一条行情消息，键为 `demo`，四个头依次为 `pnl-version=1`、`pnl-source=market`、`pnl-message-id=btc-001`、`pnl-kind=prices`，正文为 `{"account_id":"demo","prices":[{"asset":"BTC","observed_at":"2026-12-08T23:59:00Z","revision":1,"price_usdt":"110"}]}`。

消息身份用于诊断，业务去重使用现有账户、事件 ID 或价格资产与观测时点、修订号及 canonical-v1 内容摘要。同内容重投不会推进版本，同修订异内容按冲突处理。跨来源必须先统一业务身份。

消费流程如下。新消费组从最早保留的位点开始，已提交位点越界时停止并等待人工核对。单条处理期限为 30 秒，消费者会话超时为 12 秒。

1. 每次取一条已提交的 Kafka 记录，关闭自动提交。校验消息头和账户键后，把原始正文交给 `IngestService.ImportEvents` 或 `ImportPrices`。原有严格校验、批次限额、修订检查及金融计算全部复用。
2. 导入成功后同步确认该分区的下一位点。提交前退出由 MySQL 回滚，提交后确认前退出由同一消费组重投，依靠已有幂等规则识别重复。
3. 格式错误、业务校验失败、账户不存在、超限或修订冲突进入 `pnl.ingest.v1.failed`。保留原始键、正文和消息头，追加原主题、分区、位点、错误码、原因和字段。隔离写入收到全部同步副本确认后才确认原位点。修订跳号须先补齐前序，再按原身份重投。重放时移除隔离诊断头。隔离记录按原主题、分区和位点去重。
4. 临时存储故障在处理期限内最多尝试三次。内部错误、数据完整性错误、隔离写入失败或位点提交失败时停止消费，重启后从已确认位点继续。日志只记录定位信息和分类，禁止记录正文及凭据。

部署前创建两个主题，按业务规模设置分区及副本。输入主题允许 3 MiB 消息，隔离主题允许 4 MiB，预留诊断头空间。两个主题使用按时间保留策略，禁止按账户键压缩。保留期须覆盖最长恢复窗口。只消费已提交的记录，隔离主题不参与自动消费。

### 10.2 WebSocket 提交后通知

`GET /notification/stream` 通过 Hertz 升级连接。认证与帧边界见[接口契约](api.md#api-15-get-notificationstream)。握手结束后连接使用服务生命周期，独立于普通 HTTP 请求超时。断线、服务退出或推送失败时取消订阅并释放连接。

`NotificationService` 每条连接维护一个已发送版本，认证后立即读取当前发布头，随后每秒检查一次。MySQL 在只读 RR 事务中校验账户发布头、投影版本及摘要，领域层复核规则身份。仅当版本前进时读取相应事件和价格的影响范围。当前实现每个连接独立轮询，空闲时只读取账户头，无需全历史回放。分析查询仍执行全量内容校验。

HTTP、CSV 和 Kafka 共用 MySQL 事务。回滚和纯重复写入均不会推进版本。进程在提交后退出时，在线订阅能从数据库发现已提交版本。一次轮询跨过多个版本时，合并为一条通知，取整个区间最早的影响时点。断线重连直接同步最新版本，客户端按版本重新取数。

### 10.3 Redis 与 ClickHouse 读模型

**发布身份。** MySQL 的只读 RR 事务校验发布头、历史输入、投影行摘要和行数。按资产、交易两组依次取行，各组按标识和 `as_of` 排序。发布头含 `account_id`、`data_version`、`rules_version`、`rules_digest`、`publication_hash` 和 `through`。每行保留类别、标识、UTC 时点、物理行版本和精确状态。稀疏追加保留的旧行以 `row_version` 标识，可早于本次发布。状态沿用 MySQL 的十进制字符串和空值。

**存储。** 发布头和完整有序行的 JSON 计算 SHA-256，得到 `snapshot_id`。相同版本下的规则重建和不同账户使用独立标识。空投影直接从 MySQL 返回。

- Redis 使用 `pnl:projection:v1:<snapshot_id>` 保存整份 JSON，TTL 为 10 分钟。命中时逐字节核对内容。
- ClickHouse 使用 [pnl.projection_rows](../biz/infra/readmodel/clickhouse.sql) 保存资产和交易明细。每行携带发布头，`ReplacingMergeTree` 按 `(snapshot_id, ordinal)` 合并重复写入，读取用 `FINAL` 并按序号排序。逐行核对完整内容及行数，UInt64 以字符串传输。镜像行按写入时间设置 7 天 TTL。

**查询。** MySQL 事务提交后依次尝试 Redis 和 ClickHouse，每个读取最多 150 毫秒。整份命中后取资产稀疏状态供现有计算器使用，交易状态参与一致性校验。任何缺行、额外行、内容差异或超时都会放弃该来源。两端均未命中时使用同一次 MySQL 快照。MySQL 校验出错时沿用原错误响应。查询仍承担全历史校验成本。

**恢复。** HTTP 进程启用任一读模型后立即扫描已提交账户头，每 2 秒检查新版本及规则指纹变化，成功后每分钟复核同版本。补送从已校验快照重新构造内容，提交只读事务后独立尝试两端。Redis 和 ClickHouse 单次同步分别限时 2 秒和 5 秒。写入后读回校验完整内容，确认成功后才记录本轮补送完成。任一端失败时后续扫描重试，已匹配的一端跳过写入。重启从 MySQL 重新发现当前发布，停机期间的多次提交可合并为最新快照。关闭时停止扫描并等待任务退出。HTTP、CSV 和 Kafka 的提交结果只由原事务决定。

启用方式见[部署说明](../README.md#redis-与-clickhouse-读模型)，故障验证见[验证记录](verification.md#redis-与-clickhouse-读模型)。

### 10.4 历史批处理与调度

`pnl-db batch` 通过 `MaintenanceService` 按账户执行。每个账户的 MySQL 只读 RR 事务一次读取发布头、全量修订、资产与交易行、检查点。校验输入摘要、发布身份、行数和逐行摘要后提交事务。完整回放、核对及文件写入均在事务外执行。并发新提交由下一轮读取，报告始终绑定本次快照。

1. **历史边界。** 以发布的 `through` 和已接受输入时间作为回放时钟，调用 `Engine.Project`。核对起止边界、规则指纹和来源覆盖。按实时发布的稀疏压缩及排序规则转换完整结果，逐行核对资产余额、市值、日盈亏、交易累计、费用、价格和诊断状态。允许已验证的历史行保留较早物理版本。
2. **金融核对。** 从首个有效事件所在 UTC 日开始，按最多 366 日的半开区间覆盖至 `through`。每个窗口以结束边界估值，分别调用 `Analyze` 和 `AnalyzeSparse`，在输出舍入前比较整个报告。每个窗口独立链接收益。空账户和没有完整日的发布生成空窗口数组。
3. **恢复。** 复用 `verify-recovery` 的检查点校验和续算差分。遇到损坏的检查点时记录拒绝原因，回退可信前缀或完整回放。权威输入、来源覆盖、规则或实时结果不符时拒绝该账户的报告。派生数据修复仍由显式 `rebuild` 执行。
4. **幂等输出。** 目录内按 `<account_id>-<data_version>-<publication_hash>.json` 保存每次核对通过的发布。文件包含规则身份、输入根、边界、密集行数及各窗口报告。金额和比率沿用现有 JSON 显示精度。恢复诊断单独输出到 stdout。重复调度重新核对，相同内容直接复用。缺失或损坏的文件通过同目录临时文件写入、同步并原子替换。旧版本迟到时写入各自的文件。重启只认正式报告，重新扫描当前已提交版本。
5. **调度。** 默认单次全账户执行，可指定账户。设置 `--interval` 后首轮立即运行，上一轮结束后等待指定间隔。每轮共用 `--timeout`，单账户失败后继续其他账户。连接、读取、计算或输出失败在下轮重试。中断时保留已完成的账户报告。批处理只读 MySQL，独立于 HTTP、Kafka 和读模型进程。

历史重算采用 Go 完整回放和窗口分析，定时执行、故障重试和重跑由独立 Go 进程负责。此实现覆盖 Spark 历史计算与 Airflow 调度在本项目中的业务职责，运行范围为单进程顺序处理账户。启动见[README](../README.md#历史批处理与调度)，能力映射与验收见[验证记录](verification.md#历史批处理与调度)。

## 11. 多实例与运行目标（M4待验收）

M4新增数据源时只在适配层完成身份、资产/币对、费用、时间、顺序和修订映射。保留来源名和原始记录身份用于诊断；模拟源与已验证的真实源分别列明。

跨实例并发由数据库行锁、唯一键、条件版本写入和Kafka消费组保证，不能使用进程mutex作为最终账户上限或写入协调方案。账户创建计数可在数据库使用独立命名锁保护窄临界区，连接释放前显式释放；不得串行化所有账户导入。

部署包含网关/负载均衡、多个Go实例、输入/分析存储、缓存和消息组件。Prometheus/Grafana覆盖请求、消费滞后、投影版本差、镜像滞后和错误；追踪记录request_id/消息身份/账户版本。SkyWalking或替代追踪组件须在来源映射中说明并验证。

组件离线、提交响应丢失、消息重放、实例退出、批处理重跑及备份恢复均进入验收；故障注入只在测试环境。具体负载目标、运行命令和组件版本随实施锁定并记录，文档不能预报测试通过。

## 12. 验证与演进

[验收标准](acceptance-criteria.md)规定最终门槛，[M1接口验收](m1-api-acceptance.md)、[M2统一验收](m2-acceptance.md)和[M3统一验收](m3-acceptance.md)记录实际范围。生成、竞态、SQL、性能和部署复现见[验证与复现](verification.md)。未来查询范围优化须先明确如何保持窗口外损坏检测，不通过降低精度、删除修订或跳过校验达标；后续里程碑见[实施计划](implementation-plan.md)。
