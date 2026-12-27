# pnl-engine 全局实现与接口生成约定

版本：architecture-v2 · 日期：2026-12-13 · 适用：整个仓库

## 1. 唯一工程基线

分层、Service/Domain 职责及 Provider/Wire 以 `psych-core-api/docs/Agents.md` 为主模板；按用户明确要求，IDL 采用 `inno-agent` 的“按业务拆分 Thrift + 主入口聚合”方式。两者统一落实为本文的一套规范，不能各处自行选用 Proto、镜像 DTO 或另一套装配方式。

```text
IDL / Thrift → 生成 DTO 与 Router → Controller → Application Service
                                             → Domain（按业务需要）→ Mapper / Client
```

业务口径以[Zeng对齐](zeng-alignment.md)、[需求](requirements.md)和[API](api.md)为准。金融v0.3、canonical-v1及001–004迁移校验和保持；HTTP采用业务/用例路径，现行契约v0.7去掉config.stage、统一规则/诊断元数据并完成错误分类拆分。默认规则为`zeng-pnl-v3`（BTC/ETH各一个USDT币对，权重1），单币与多币共用FIXED_WEIGHT_V1计算；独立多币fixture仍使用其既有`zeng-pnl-v2`规则与指纹。版本代表完整规则身份，不代表里程碑。M3 本地后端已验，独立前端、M4 及最终系统验收待完成。

### 里程碑与版本边界

M0–M4用于安排交付与验收，不是并行维护的产品模式。用户确认当前只有开发测试数据、没有外部客户端；已按[统一收敛计划](implementation-plan.md)使用现行计算、默认规则、接口与状态格式。单计价币通过唯一symbol权重1和USDT恒定换算进入通用路径，不以M1/M2选择金融实现。

M1金融算例、输入身份和独立数值预期继续回归；旧响应字段集合与旧派生格式不构成永久兼容义务。协议差异须显式列出、通过IDL及完整契约审查，不能为保留旧JSON而留下第二套业务路径，也不能借契约更新改变金融预期。规则/数据格式的实际版本仍保留其身份与校验职责。

正常运行只接受当前规则与state/checkpoint schema2、publication format3。旧格式只能读取权威输入用于显式重建；拒绝后不得由重复请求静默修复。完整参考、显式重建和安全完整回退继续保留。测试数据可重建不等于授权自动删除现有开发数据库或卷。

## 2. Controller：仅适配 HTTP

目录 `biz/adaptor/controller/pnl_api/`；按 account/config/ingest/analysis 接口组组织。常规入口统一如下：

```go
var req analysis.GetSummaryReq
if err := httpx.BindAndValidate(c, &req); err != nil {
    httpx.PostProcess(ctx, c, nil, err)
    return
}
p := application.Get()
resp, err := p.AnalysisService.GetSummary(ctx, &req)
httpx.PostProcess(ctx, c, resp, err)
```

- Controller 从 Provider 取得已注入 Service；不创建 Service/数据库/HTTP 客户端，不查询数据、实现金融规则或组装业务 DTO。
- 认证、request_id、日志、健康特例与请求校验在 `biz/adaptor/middleware`、`biz/adaptor/controller` 和根 `router.go`；服务器直接使用 Hertz 引擎和生成的 Router，不保留 net/http 兼容层或第二套业务 handler。
- 常规接口统一使用 `httpx.PostProcess`。固定响应协议遵守现行API契约的 HTTP 状态、错误信封、字段名、字符串金额、null 和空数组；专用兼容适配放 `pkg/httpx`，不得分散到 Controller。`pkg/httpx` 通过响应接口读取生成的 `base.Meta` 以注入 request_id 和版本上下文，是共享 `pkg` 对业务生成 DTO 的唯一允许依赖，由 `script/check_layers.py` 显式放行；其余 `pkg` 不依赖 `biz`。
- Controller与就绪检查统一使用 `application.Get().<Feature>Service`。HTTP入口在启动时初始化进程Provider；请求上下文只传取消、超时等请求信息，不承载Provider。Service/Domain禁止反查。
- WebSocket 由 Controller 处理握手、认证帧、心跳和连接生命周期。NotificationService 负责版本同步和刷新提示。Hertz hijack 回调只捕获独立值，禁止访问已回收的 RequestContext。

### 路径命名与账户参数

路径统一为 `/业务/用例`，多单词 snake_case，不添加公共前缀/URL版本。GET账户查询只接收query.account_id；POST账户操作只接收body.account_id。全局查询不接收账户字段。Thrift必须使用api.query/api.body明确声明，不使用api.path，服务以严格解析结果确定账户，禁止从其他位置回退或保留旧路由别名。具体清单与错误边界见[接口](api.md)。

## 3. Application Service：用例编排与 DTO 组装

`biz/application/service/` 为单一 `package service`，按 `account`、`analysis`、`config`、`ingest`、`maintenance`、`notification`、`offline` 分文件组织。每个业务定义 `I<Feature>Service`、`<Feature>Service`、`<Feature>ServiceSet` 和接口实现断言。通过 `wire.Struct`、`wire.Bind` 注入字段，由 Provider 汇总各业务的 Wire Set。

- 各业务共享同一 `service` 包。跨用例的严格请求解析、金额显示、UTC 和读取元数据作为同包非导出辅助函数（`request*.go`、`response.go`）；分析查询参数和诊断映射归 analysis 文件，导入正文与历史记录归 ingest 文件。
- HTTP 方法统一接收/返回生成的 `*<业务包>.<Method>Req/Resp`。不得再为同一 HTTP 接口创建字段镜像 Application DTO 或强制每个方法一个空接口/目录。
- Service 负责参数业务校验、输入转换、调用 Domain/Mapper/Client、组装生成响应 DTO，返回 Go error。Controller 不按错误内容决策。
- 依赖必须字段注入；业务路径不得 new 其他 Service/创建客户端，不导入 Controller/Hertz/request/writer，不反查 Provider。
- 简单 CRUD 可以直接编排已注入 Mapper/Client。已有领域规则必须扩展其 Domain；不能因“层次完整”增加空 Domain，也不能重复已有规则。
- PNL 的账户隔离、修订/幂等、完整候选校验、版本和原子发布已归 PortfolioDomain，多个接口共用，应继续扩展现有 Domain。
- Kafka 入口位于 `biz/adaptor/kafka`，由 `cmd/pnl-consumer` 使用 Wire 生成的 `NewProvider` 启动。消费进程只调用已装配的 `IIngestService`，传递原始 JSON 正文，沿用既有批次校验和账户事务。Kafka 头、错误隔离及位点确认只在适配层处理。独立进程使用 `conf.LoadRules` 共享规则文件校验。
- Maintenance/Offline 是非 HTTP 用例，使用现有业务值对象，不强造 HTTP Req/Resp；同样定义接口和 Wire Set。生产入口直接使用Wire生成的 `NewProvider` 或 `NewOfflineService`，不新增同名转发包装或聚合Services。测试装配在仓库外的自测副本维护。

### DTO组装与函数拆分

- 一次性响应对象在所属Service用例内直接构造；列表在循环内填充生成DTO字段，不再拆成“列表转换→单项转换→返回字面量”的调用链。
- 按职责和边界判断拆分，不按行数或调用次数机械决定。Decimal的零值/不可变性/精度、严格输入校验、事务/持久化信任校验和接口/生命周期端口承载独立约定，即使方法很短也应保留；不把这些规则散回调用处。
- 同一职责内的纯转发、一次性被动映射和重复查找应合并；不增加仅转调同名公共函数且不形成独立边界的包装。Service端口、Wire构造和实现协议的方法按真实依赖保留，Service边界需要的转发直接return结果。筛选校验显式传入匹配函数。
- 不为取址、同参数转发或一次性字面量组装创建辅助函数；直接使用局部业务变量、字段取址或结构体字面量，不用泛型指针工具、临时切片或立即调用闭包替代。函数返回值不可直接取址时，先用有业务含义的局部变量承接，保留 nil 与零值、值复制与共享引用的差别。
- 提取方法须有真实复用、独立规则或足够复杂的职责。字段一一对应、只被调用一次的映射不单独建方法；不为每个DTO机械配转换函数。
- 共享的金额舍入/错误收集、UTC、问题列表和可选诊断处理可以保留；仅一个用例使用的费用映射在该用例中组装。跨用例统一的元数据直接组装，不再套基础元数据或临时领域对象转发。
- 字段较多时展开结构体字面量，采用具体业务变量名；不以压成一行或引入通用泛型/反射转换器减少代码。保留原nil/空集合、optional字段、省略规则、首个显示错误及全部金融口径。

### 账户参数与严格输入/显示边界

Hertz 默认绑定无法保留重复键、未知键、原始数字形式和重复查询参数的诊断。`httpx.BindAndValidate` 先执行正文大小/媒体类型/严格 JSON 检查并完成 Hertz 类型绑定，将原始 query/body 放入生成 Req 的 `raw_query/raw_body` 私有元信息；Service 的同一套严格解析函数在任何写入前校验全部格式、字段和类型，并产生既有响应的 reason/field。框架绑定错误不代替这套兼容校验。直接调用 Service 也可以传正常的生成 Req，由同一解析函数处理。account_id是公共账户参数；RawQuery/RawBody元信息和 `http_status` 均为 `json:"-"`，不是新增公共 API 参数。

Service 直接构造生成 DTO，不保留 `application/convert` 或镜像模型。纯金融值跨离线/HTTP 复用，在所属 Service 中直接组装生成 DTO；`service` 包内的展示辅助统一应用 Decimal.Format(18)/UTC 约定；输入/状态/canonical 不从这个显示值反推。最终 HTTP 序列化由 httpx 完成；使用 encoding/json 保持既有 REST null/字符串行为。

## 4. Domain：按规则归属复用

- Domain 暴露 `I<Feature>Domain` 和 `<Feature>DomainSet`，Service 消费接口；`portfolio.DomainSet` 负责现有 PortfolioDomain。纯计算器 `pnl.ICalculator` 供离线与领域复用。
- `pnl.Decimal` 封装精确数值、舍入、业务输入和持久化状态解析。`pnl.Rules` 定义计算规则，其校验、规范化和指纹与引擎放在同一领域包内。回放、估值、投影和恢复共用该包的内部状态。
- Domain 不依赖 Hertz、Controller、HTTP 状态/writer 或 Provider，不临时创建 SQL/Redis/HTTP 客户端；允许注入 Mapper/Client 接口。
- Domain 不依赖生成的 DTO 或 `biz/application` 包，由 `script/check_layers.py` 强制；跨层使用领域值对象，由 Service 在组装响应时转换为生成 DTO，不为绕过边界在 Domain 镜像传输结构。
- 只有真实跨非 HTTP 入口复用、传输结构不适配或独立不变量时才保留领域输入/输出。PNL 的 Decimal、事件、精确状态和 Report 确实供离线 replay、SQL 状态及后续消息入口复用，继续保留；不把显示 DTO 用作金融状态。

进入 Domain 的判断顺序：①已有 Domain 则扩展；②两个以上用例共享规则；③独立不变量/聚合；④多阶段业务工作流；⑤均不满足时由 Service 完成一次性编排。不要只因调用多个 Mapper 就机械新增 Domain。

## 5. Infrastructure 与 Provider/Wire

`biz/infra/mapper/mysql` 拥有 SQL 行、连接、索引、锁、事务、迁移及持久化状态适配；不调用金融计算器。Repository/Mapper 接口按真实消费需要定义，事务与连接不穿过接口。

- MySQL 按事务职责组织。`Store` 持有连接池、锁和提交权，快照、范围读取、检查点与发布 SQL 共享同一事务。输入修订读写在 `mysql/internal/ledger`，共用的行编码在 `rowcodec`，迁移在 `migration`，稀疏投影压缩由 `mysql/projection_compact.go` 负责。事务入口与发布清单由 `mysql` 管理。包边界与验收条件见[MySQL 事务与拆包边界](technical-design.md#mysql-事务与拆包边界)。

`biz/application` 作为应用组合根，包含 Provider、Wire 入口和生命周期函数。Provider直接持有各业务Service接口，不暴露Config、Mapper等配置或基础设施实现；不再同时持有聚合Services，ApplicationSet直接汇总各FeatureServiceSet。

- 启动顺序：`application.Init(ctx, config)`构造并发布Provider，返回cleanup → main检查error并`defer cleanup()` → 创建HTTP适配器并监听。`application.Publish(p)`只在该入口内调用，运行期间不替换Provider。
- Controller与就绪检查只通过 `application.Get()` 获取进程Provider，再访问具体Service字段。无Get(ctx)、WithContext、FromServices、NewWithProvider和第二套服务容器。
- 维护命令直接调用 `NewProvider`，使用返回的 `p.MaintenanceService` 与cleanup；离线命令直接调用 `NewOfflineService`。两者不需要初始化HTTP单例。默认规则和规则校验直接使用pnl领域入口，不通过Provider转发。
- `ApplicationSet`、`DomainSet`、`InfrastructureSet`汇总真实Wire Set；配置规则/限额/时钟函数是Wire实际消费的构造依赖，保留。修改字段、依赖或Set后必须运行make wire，禁止手工伪造wire_gen.go。
- Wire返回的cleanup负责关闭Mapper，后续构造失败也必须清理。cmd负责退出、超时和调用cleanup，Provider不再复制Close/Maintenance生命周期包装。
- 与模板一致采用进程单例；本项目保留原子发布和未初始化检查。`application.Init`负责构造和发布Provider，main保留配置加载、连接超时、退出和cleanup。

## 6. 按业务拆分 Thrift 与原生 Hertz 生成

IDL 按业务拆分模型文件，模型统一使用 `pnl_api` namespace：

```text
idl/
  api.thrift                      # include 四组业务模型及通知帧，定义四个 service 与 HTTP 路径
  base.thrift                     # Meta、WriteData 等跨业务共享协议
  account/account.thrift
  config/config.thrift
  ingest/ingest.thrift
  analysis/analysis.thrift
  notification/notification.thrift   # WebSocket 消息模型，升级路径在 router.go 注册
```

- 业务文件定义该业务 Req/Resp 和输出模型；方法、HTTP 路径与动词集中在 `api.thrift`，不再维护独立 `*_svc.thrift`。
- 业务模型统一 namespace `pnl_api`，生成到 `biz/application/dto/pnl_api/`；跨业务共享定义进入 `base`，生成到 `biz/application/dto/base/`。Controller 仍统一在 `controller/pnl_api`，Service 直接接收/返回 `pnl_api` 生成 Req/Resp。
- 金额、收益率、sequence/data_version 继续为字符串；可空金融值用 `optional string`，不以 double 承载财务值。列表与可选字段的 JSON 行为以现行完整契约为准；`--unset_omitempty=true` 保留 null/空数组，确需省略的字段显式 `go.tag`。
- Thrift 无 uint32；修订/分页等原 uint32 字段以 i64 承载完整范围，Service/Domain 继续执行原无符号范围限制，禁止通过 IDL 改变 API 边界。
- 事件 payload 在 ingest 中定义为按 type 选择的可选字段结构。Service 校验 OPENING/TRANSFER/TRADE/VOID 的字段集合，生成模型本身不替代严格输入规则；历史输出只填对应 type 的字段。

根目录 [.hz](../.hz) 保存 hz 生成目录配置。`Makefile` 的 `update` 直接执行 `hz update --idl .../idl/api.thrift --enable_extends=true`，读取 `.hz` 并更新 DTO、Router 和 Controller scaffold；`make generate`、`make update-macos` 为同一入口的别名。`make update` 不经过 Python 写回脚本，不执行 hz new。

输出为 `biz/application/dto/{base,pnl_api}/*.go`、`biz/adaptor/router/register.go`、`biz/adaptor/router/pnl_api/api.go`、middleware，以及 `biz/adaptor/controller/pnl_api/*_service.go`。标记 DO NOT EDIT 的文件禁止手改；已有 Controller 由开发者维护。新增或删除接口后必须核对差异、完成 Service 调用、检查残留实现，不得提交空 scaffold。

业务 RPC 由 `router.GeneratedRegister` 注册，路由定义以 Thrift 为准。健康检查、WebSocket 升级和兜底行为由 HTTP 适配层实现。契约路由清单由仓库外的自测副本维护。

工具固定 hz v0.9.7、thriftgo v0.4.5、wire v0.7.0；Thrift 运行依赖 v0.13.0，与参考项目实际解析后的版本一致，详见 go.mod。先安装工具并加入 PATH：

```bash
go install github.com/cloudwego/hertz/cmd/hz@v0.9.7
go install github.com/cloudwego/thriftgo@v0.4.5
go install github.com/google/wire/cmd/wire@v0.7.0
make update
make wire             # 修改 Provider/Set 后运行
make check-generated
make check-wire
make check
```

可通过 `HZ=/path/hz`、`WIRE=/path/wire` 覆盖工具位置；thriftgo 由 PATH 查找。本项目接口生成不需要 protoc、Proto include 或注解源码副本。

`make check-generated` 只做核验：复制当前 `.hz`、IDL、Controller/Router/DTO 到临时目录，再执行完全相同的 make update，比较集合与字节；不写回工作树。`make check-wire` 复制模块源码到临时目录执行 wire，核对 `wire_gen.go` 是否与当前 Provider/Wire Set 一致，不修改工作树。生成说明只在本节维护，idl 中不再放 README。

HTTP 的 `BindAndValidate` 对生成请求做绑定，在 HTTP 边界用反射填写 RawQuery/RawBody 两个运输元字段；AccountID按Thrift query/body注解绑定，但实际用例以严格解析的原始query/body为准；反射不进入 Domain 或金融结果转换。Service 的原始 query/body 严格校验继续负责未知/重复字段、字符串/数字类型及错误 reason/field。直接 Service 查询通过显式类型分支读取生成字段，保留optional字段的nil/空值/false/0差异，不再做DTO→JSON→map→query往返。POST直接序列化生成请求一次（运输字段json:"-"），再进入同一严格正文校验；原始query/body存在时优先使用，不混合两套来源。去除ProtoReflect/protojson/Struct适配。

每次修改接口前先阅读本文，并按 IDL → Router/DTO → Controller → Service → Domain（如适用）→ Infra → Provider/Wire → Tests 顺序核验。生成工具版本见本节，运行依赖以 [go.mod](../go.mod) 为准。

## 7. 错误、测试与全局维护

- Service/Domain及HTTP适配直接使用共享pkg/errorx.Error（纯金融内核的pnl.Error由领域分类）。错误码/原因定义在`types/errno`，枚举定义在`types/enum`，调用方直接使用这些常量；`pnl`仅保留`Basis`/`EventType`类型别名。禁止再定义同字段requestError/apiError及Classification转接接口；固定状态码与错误信封集中在httpx，禁止按中文错误文本分类。错误码/HTTP 元数据由`script/check_errors.py`核验；目标分类与迁移见[错误分类](error-taxonomy.md)。
- Go 测试、测试辅助代码和固定样例在仓库外的自测副本维护。对照独立预期核验金融结果、API、并发和故障回滚，测试数据不作为生产运行的依赖。M1 与 M2 的验收范围见已有正式报告。
- 工作树使用 `make check` 做静态检查、分层依赖边界检查和构建（`script/check_layers.py` 核验 Domain/Service/Mapper/Controller/入口/pkg 的依赖方向），IDL 变更时运行 `make check-generated`，修改 Provider/Wire Set 后运行 `make check-wire`。竞态、真实 MySQL、性能及 Compose 在本地隔离环境执行，记录实际执行范围。
- 按业务组拆文件，不堆 utils/common，不新增提前占位的 M3 空包。新增接口同步更新 API/技术方案/验收说明；活动规范只以本文为准；变更时同步正式文档，不新增阶段流水账。
- 文档只维护需求、设计、规范和验收总结。测试样例和独立预期在仓库外维护。日志、响应副本、摘要清单及性能JSON放Git忽略的artifacts/，不在docs中建立evidence/examples目录，也不为每次验证新增报告文件。本地检查方式见[验证与复现](verification.md)。
- 保留用户未提交工作，不自动 commit。前端由用户单独实现，本仓库仅 API、CSV、离线/维护命令与 Compose。

### 注释约定

自行维护的 Go、测试、IDL、脚本和配置说明使用中文，必要时保留标识符、公式和通用缩写。重点说明业务目的、金融口径、边界条件和不变量；在分配守恒、费用估值、幂等修订、可信恢复、事务发布等关键决策附近解释原因，不逐行复述代码。

IDL 的业务注释从源文件修改并重新生成 DTO。工具指令（如go:build/go:embed/go:generate、indirect）、生成器固定文本和标记保持工具要求；001–004迁移已按原始字节校验，不因翻译改写。数据库结构的中文说明维护在schema.sql。过时的包名、阶段占位和已失效的行为描述应按当前实现纠正。

## 8. 金融模型约束

金融公式唯一权威在requirements.md；这里规定边界，不再复制一套公式。

- 实际quantity、交易统计holding、资产PNL是三个不同概念，DTO/代码名必须区分。不能把旧版移动成本R/C改名后充当Zeng聚合结果。
- 买入费用不资本化到交易Bv，总费用在closing独立扣除；转出进入统计卖出；单资产不扣内部成交流J。旧T/J算法不再作为业务基线。
- 账户日收益率从汇总金额计算；累计率链接每天的率；ROI按总PNL/总买入估值；零/未知分母按需求分别返回0/null。
- 周期期初、OPENING申报成本、充提市值与交易申报值明确区分，不强制账户PNL等于交易PNL。
- M2按[D05](d05-multi-quote-allocation.md)固定整数权重全量分配期初/充提，先分配后过滤、先分桶计算再加总；不得复制全额期初或跨桶重新配对。单/多币统一按当前固定权重规则运行，旧部署必须先完成004迁移及全部账户的显式规则重建；后续检查点等变更按[实施计划](implementation-plan.md)显式迁移，单币既有金融口径不变。
- 全部财务使用Decimal80位、HalfEven；输入普通小数、范围/精度明确。内部状态不从显示舍入值恢复；允许必要的受控舍入，拒绝非法运算/溢出/除零。
- 事件采用半开区间，估值价格可等于目标时刻。不得沿用v0.2“所有价格必须严格早于at”的旧断言。
- 缺价保持已知数量，依赖值null，不用0冒充未知；默认估值年龄是工程策略，不冒称原文唯一规定。

## 9. 事务、版本和运行

输入只追加修订；有效选择、幂等、规范化与候选校验由领域完成。Mapper拥有账户锁和事务，在锁内执行领域提供的纯内存回调；输入、投影与data_version/rules_version同事务发布，重复不增版本。RR快照一次取得一致状态；SQL事务、连接和框架Context不可穿过端口。

规则内容变更须新版本并显式验证/重建；普通重复导入不能修复投影。缺价返回null及issues，不能变0。API输出必须保留实际UTC区间/at、metric_basis、data_version/rules_version。CSV、HTTP、CLI遵守同一业务/身份基线。原限额、普通 GET 的 501 响应、健康/认证、退出和日志保密保持。

本仓库交付后端 API、CSV、Kafka 消费进程及 Compose。前端独立实现。Kafka 实时导入、WebSocket 通知、Redis/ClickHouse 读模型和历史批处理已接入。M4 验收多实例和最终负载。

## 10. 持久化、恢复与演进约束

- 复用pnl.New、PortfolioDomain、既有仓储端口和Provider/Wire，不另建平行计算器、恢复框架或镜像HTTP DTO。金融公式以requirements为唯一权威，配置/摘要字节以[rules.md](rules.md)为准。
- 001–004迁移不可改写；普通请求不执行DDL、不自动回填规则身份。Mapper在事务外检查迁移，再开始RR并锁账户；输入、结果、检查点和账户发布同事务提交。
- Mapper拥有SQL/锁/结构比较/摘要，不调用金融计算器；CheckpointDigest作为纯JSON完整性摘要是既有明确例外。精确状态保存Decimal.String，不从显示值恢复。
- state/checkpoint/publication版本独立校验，正常读写只接受2/2/3，旧格式拒绝并要求显式重建；同版本改规则拒绝，规则变化显式重建且保留权威输入/data_version。重复不修复、不切换格式，失败/取消不得部分提交。
- 追加与历史尾部必须给出真实范围读取、读算写计数及完整参考差分；计数不冒充ROWS_EXAMINED。边界、完整回退和稀疏比较规则见[技术方案](technical-design.md)，不得为优化删减损坏检测。
- 查询保留全历史内容校验；来源链重建/逐点恢复及完整金融差分属于显式verify-recovery。verified须结合full_replay/recovered_from/rejected判断，不能单独解释成可信检查点通过。
- 就绪探针直接核对 MySQL 快照，保留全历史校验。读模型写入成功后须读回核对内容，缺行或不一致保留重试。
- 读模型由 Provider 按配置启用，连接与后台任务由 Mapper 关闭。Redis、ClickHouse 访问限于 MySQL 事务外。按账户、发布版本、规则指纹与完整行内容校验，整份命中或回退本次权威快照。失败补送以已提交版本扫描为准，禁止用读模型修复 MySQL。
- 历史批处理由 `pnl-db batch` 调度。维护服务逐账户调用领域回放，Mapper 在同一只读事务取输入、投影和检查点，事务结束后核对精确状态。按发布身份原子写入报告，故障重跑保持幂等。禁止批作业自动重建或推进在线版本。
- incremental由IAppendRepository实际支持声明，单币与多币无差别，配置Service填写已有生成字段；不增加开关、路由或Provider容器，不代表所有账户就绪或每请求无全扫描。
- M2本地后端结论见[统一验收](m2-acceptance.md)。独立前端和 M4 仍按[实施计划](implementation-plan.md)交付，不把局部检查当最终项目签收。
