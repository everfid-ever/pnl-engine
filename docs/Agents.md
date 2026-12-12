# pnl-engine 全局实现与接口生成约定

版本：architecture-v2 · 日期：2026-12-12 · 适用：整个仓库

## 1. 唯一工程基线

分层、Service/Domain 职责及 Provider/Wire 以 `psych-core-api/docs/Agents.md` 为主模板；按用户明确要求，IDL 采用 `inno-agent` 的“按业务拆分 Thrift + 主入口聚合”方式。两者统一落实为本文的一套规范，不能各处自行选用 Proto、镜像 DTO 或另一套装配方式。

```text
IDL / Thrift → 生成 DTO 与 Router → Controller → Application Service
                                             → Domain（按业务需要）→ Mapper / Client
```

业务口径以 [Zeng对齐](zeng-alignment.md)、[需求](requirements.md) 和 [API](api.md) 为准。用户已授权HTTP v0.4采用业务/用例路径及query/body账户范围；M1金融v0.3/zeng-pnl-v1、canonical-v1与001迁移校验和保持；002新增账户发布规则指纹，v2规则使用schema2。前端独立；D05完整回放/SQL/API/CSV已完成本地后端验收；M2增量已验，M3–M4和最终系统验收仍待完成。

## 2. Controller：仅适配 HTTP

目录 `biz/adaptor/controller/pnl_api/`；按 account/config/ingest/analysis 接口组组织。常规入口统一如下：

```go
var req analysis.GetSummaryReq
if err := httpx.BindAndValidate(c, &req); err != nil {
    httpx.PostProcess(ctx, c, &req, nil, err)
    return
}
p := provider.Get()
resp, err := p.AnalysisService.GetSummary(ctx, &req)
httpx.PostProcess(ctx, c, &req, resp, err)
```

- Controller 从 Provider 取得已注入 Service；不创建 Service/数据库/HTTP 客户端，不查询数据、实现金融规则或组装业务 DTO。
- 认证公共入口、request_id、日志、健康特例与 net/http 生命周期在 `biz/adaptor/httpcompat`。此处实际调用 Hertz 引擎和生成的 Router，没有保留第二套业务 handler。
- 常规接口统一使用 `pkg/httpx.PostProcess`。固定响应协议必须保持原 HTTP 状态、错误信封、字段名、字符串金额、null 和空数组；专用兼容适配放 `pkg/httpx`，不得分散到 Controller。
- Controller与就绪检查统一使用 `provider.Get().<Feature>Service`。HTTP入口在启动时初始化进程Provider；请求上下文只传取消、超时等请求信息，不承载Provider。Service/Domain禁止反查。
- 真正流式接口只在 Controller 保留响应头、writer/hijack 等 HTTP 细节，业务编排仍进入 Service；当前 stream 仅返回原 M3 未启用声明。

### 路径命名与账户参数

路径统一为 `/业务/用例`，多单词 snake_case，不添加公共前缀/URL版本。GET账户查询只接收query.account_id；POST账户操作只接收body.account_id。全局查询不接收账户字段。Thrift必须使用api.query/api.body明确声明，不使用api.path，服务以严格解析结果确定账户，禁止从其他位置回退或保留旧路由别名。具体清单与错误边界见[接口](api.md)。

## 3. Application Service：用例编排与 DTO 组装

目录 `biz/application/service/`，每个业务组包含 `I<Feature>Service`、`<Feature>Service`、`<Feature>ServiceSet` 和接口实现断言。通过 `wire.Struct`、`wire.Bind` 注入字段，参照 Account/Config/Ingest/Analysis。

- HTTP 方法统一接收/返回生成的 `*<业务包>.<Method>Req/Resp`。不得再为同一 HTTP 接口创建字段镜像 Application DTO 或强制每个方法一个空接口/目录。
- Service 负责参数业务校验、输入转换、调用 Domain/Mapper/Client、组装生成响应 DTO，返回 Go error。Controller 不按错误内容决策。
- 依赖必须字段注入；业务路径不得 new 其他 Service/创建客户端，不导入 Controller/Hertz/request/writer，不反查 Provider。
- 简单 CRUD 可以直接编排已注入 Mapper/Client。已有领域规则必须扩展其 Domain；不能因“层次完整”增加空 Domain，也不能重复已有规则。
- PNL 的账户隔离、修订/幂等、完整候选校验、版本和原子发布已归 PortfolioDomain，多个接口共用，因此本次继续调用现有 Domain。
- Maintenance/Offline 是非 HTTP 用例，使用现有业务值对象，不强造 HTTP Req/Resp；同样定义接口和 Wire Set。生产入口直接使用Wire生成的 `NewProvider` 或 `NewOfflineService`，不新增同名转发包装或聚合Services。测试装配集中在 `tests/testutil`。

### DTO组装与函数拆分

- 一次性响应对象在所属Service用例内直接构造；列表在循环内填充生成DTO字段，不再拆成“列表转换→单项转换→返回字面量”的调用链。
- 不增加仅转调同名公共函数的包装，直接调用已有实现；Service边界需要的转发直接return结果。筛选校验显式传正则，不用字符串选择策略。
- 提取方法须有真实复用、独立规则或足够复杂的职责。字段一一对应、只被调用一次的映射不单独建方法；不为每个DTO机械配转换函数。
- 共享的金额舍入/错误收集、UTC、费用/问题列表和可选诊断处理可以保留。跨用例统一的元数据直接组装，不再套基础元数据或临时领域对象转发。
- 字段较多时展开结构体字面量，采用具体业务变量名；不以压成一行或引入通用泛型/反射转换器减少代码。保留原nil/空集合、optional字段、省略规则、首个显示错误及全部金融口径。

### 账户参数与严格输入/显示边界

Hertz 默认绑定无法保留重复键、未知键、原始数字形式和重复查询参数的诊断。`httpx.BindAndValidate` 先执行正文大小/媒体类型/严格 JSON 检查并完成 Hertz 类型绑定，将原始 query/body 放入生成 Req 的 `raw_query/raw_body` 私有元信息；Service 的同一套严格解析函数在任何写入前校验全部格式、字段和类型，并产生既有响应的 reason/field。框架绑定错误不代替这套兼容校验。直接调用 Service 也可以传正常的生成 Req，由同一解析函数处理。account_id是公共账户参数；RawQuery/RawBody元信息和 `http_status` 均为 `json:"-"`，不是新增公共 API 参数。

Service 直接构造生成 DTO，不保留 `application/convert` 或镜像模型。纯金融值跨离线/HTTP 复用，在所属 Service 中直接组装生成 DTO；`presentation` 仅保留共用显示处理，统一应用 Decimal.Format(18)/UTC 约定；输入/状态/canonical 不从这个显示值反推。最终 HTTP 序列化由 httpx 完成；使用 encoding/json 保持既有 REST null/字符串行为。

## 4. Domain：按规则归属复用

- Domain 暴露 `I<Feature>Domain` 和 `<Feature>DomainSet`，Service 消费接口；`portfolio.DomainSet` 负责现有 PortfolioDomain。纯计算器 `pnl.ICalculator` 供离线与领域复用。
- Domain 不依赖 Hertz、Controller、HTTP 状态/writer 或 Provider，不临时创建 SQL/Redis/HTTP 客户端；允许注入 Mapper/Client 接口。
- 与模板一致，HTTP 业务域必要时可以直接使用生成 DTO 作为数据载体，禁止为“DTO 不能进 Domain”镜像重构。
- 只有真实跨非 HTTP 入口复用、传输结构不适配或独立不变量时才保留领域输入/输出。PNL 的 Decimal、事件、精确状态和 Report 确实供离线 replay、SQL 状态及后续消息入口复用，继续保留；不把显示 DTO 用作金融状态。

进入 Domain 的判断顺序：①已有 Domain 则扩展；②两个以上用例共享规则；③独立不变量/聚合；④多阶段业务工作流；⑤均不满足时由 Service 完成一次性编排。不要只因调用多个 Mapper 就机械新增 Domain。

## 5. Infrastructure 与 Provider/Wire

`biz/infra/mapper/mysql` 拥有 SQL 行、连接、索引、锁、事务、迁移及持久化状态适配；不调用金融计算器。Repository/Mapper 接口按真实消费需要定义，事务与连接不穿过接口。

`provider/`保持独立，包含Provider及Wire入口。Provider直接持有Config、Mapper和各业务Service接口；不再同时持有聚合Services，ApplicationSet直接汇总各FeatureServiceSet。

- HTTP启动顺序：`NewProvider(ctx, config)`生成装配图 → 检查error → `defer cleanup()` → `provider.Init(p)` → 创建HTTP适配器并监听。Init只在开始处理请求前调用；运行期间不替换Provider。
- Controller与就绪检查只通过 `provider.Get()` 获取进程Provider，再访问具体Service字段。无Get(ctx)、WithContext、FromServices、NewWithProvider和第二套服务容器。
- 维护命令直接调用 `NewProvider`，使用返回的 `p.MaintenanceService` 与cleanup；离线命令直接调用 `NewOfflineService`。两者不需要初始化HTTP单例。默认规则和规则校验直接使用pnl领域入口，不通过Provider转发。
- `ApplicationSet`、`DomainSet`、`InfrastructureSet`汇总真实Wire Set；配置规则/限额/时钟函数是Wire实际消费的构造依赖，保留。修改字段、依赖或Set后必须运行make wire，禁止手工伪造wire_gen.go。
- Wire返回的cleanup负责关闭Mapper，后续构造失败也必须清理。cmd负责退出、超时和调用cleanup，Provider不再复制Close/Maintenance生命周期包装。
- 与模板一致采用进程单例；本项目保留原子发布和未初始化检查。Init接收已生成的Provider，使启动配置、连接超时和cleanup显式保留在cmd；这部分是本项目的生命周期约定。

内存/真实SQL测试在 `tests/testutil` 显式构造业务Service。需要在同一测试进程运行不同配置的服务器时，测试Handler在互斥锁内选择fixture的Provider并执行整次请求，避免互相串用；这种测试替换不进入生产请求链。该fixture只供测试导入，架构检查阻止生产依赖它。测试fixture的串行请求不作为生产并发能力证据，生产启动/并发能力另按实际进程与阶段目标验证。

## 6. 按业务拆分 Thrift 与原生 Hertz 生成

IDL 组织参照 inno-agent，按业务分文件，模型与服务定义分开：

```text
idl/
  api.thrift                      # include 各业务 *_svc.thrift，并用 extends 聚合
  base.thrift                     # Meta、WriteData 等跨业务共享协议
  account/{account,account_svc}.thrift
  config/{config,config_svc}.thrift
  ingest/{ingest,ingest_svc}.thrift
  analysis/{analysis,analysis_svc}.thrift
```

- `<业务>.thrift` 定义该业务 Req/Resp 和输出模型；`<业务>_svc.thrift` 定义方法、HTTP 路径与动词；`api.thrift` 只聚合服务，不堆业务模型。
- 业务模型使用各自 namespace（account/config/ingest/analysis），生成到 `biz/application/dto/<业务>/`；跨业务共享定义进入 base，不复制 DTO。Controller 仍统一在 `controller/pnl_api`，Service 直接接收/返回业务包生成 Req/Resp。
- 金额、收益率、sequence/data_version 继续为字符串；可空金融值用 `optional string`，不以 double 承载财务值。列表与可选字段的 JSON 行为以 v0.3 为准；`--unset_omitempty=true` 保留 null/空数组，确需省略的字段显式 `go.tag`。
- Thrift 无 uint32；修订/分页等原 uint32 字段以 i64 承载完整范围，Service/Domain 继续执行原无符号范围限制，禁止通过 IDL 改变 API 边界。
- 事件 payload 在 ingest 中定义为按 type 选择的可选字段结构。Service 校验 OPENING/TRANSFER/TRADE/VOID 的字段集合，生成模型本身不替代严格输入规则；历史输出只填对应 type 的字段。

根目录 [.hz](../.hz) 保存 hz 生成目录配置。`Makefile` 的 `update` 直接执行 `hz update --idl .../idl/api.thrift --enable_extends=true`，读取 `.hz` 并更新 DTO、Router 和 Controller scaffold；`make generate`、`make update-macos` 为同一入口的别名。`make update` 不经过 Python 写回脚本，不执行 hz new。

输出为 `biz/application/dto/{base,account,config,ingest,analysis,pnl_api}/*.go`、`biz/adaptor/router/register.go`、`biz/adaptor/router/pnl_api/api.go`、middleware，以及 `biz/adaptor/controller/pnl_api/*_service.go`。标记 DO NOT EDIT 的文件禁止手改；已有 Controller 由开发者维护。新增或删除接口后必须核对差异、完成 Service 调用、检查残留实现，不得提交空 scaffold。

运行时统一调用 `router.GeneratedRegister`。`router.Definitions` 仅保留原公开契约清单及用户的格式整理；健康、未启用 stream 与兜底为固定协议自定义入口，业务 RPC 均由生成 Router 注册。

工具固定 hz v0.9.7、thriftgo v0.4.3、wire v0.7.0；Thrift 运行依赖 v0.13.0，与参考项目实际解析后的版本一致，详见 go.mod。先安装工具并加入 PATH：

```bash
go install github.com/cloudwego/hertz/cmd/hz@v0.9.7
go install github.com/cloudwego/thriftgo@v0.4.3
go install github.com/google/wire/cmd/wire@v0.7.0
make update
make wire             # 修改 Provider/Set 后运行
make check-generated
make check
```

可通过 `HZ=/path/hz`、`WIRE=/path/wire` 覆盖工具位置；thriftgo 由 PATH 查找。本项目接口生成不需要 protoc、Proto include 或注解源码副本。

`make check-generated` 只做核验：复制当前 `.hz`、IDL、Controller/Router/DTO 到临时目录，再执行完全相同的 make update，比较集合与字节；不写回工作树。生成说明只在本节维护，idl 中不再放 README。

HTTP 的 `BindAndValidate` 对生成请求做绑定，在 HTTP 边界用反射填写 RawQuery/RawBody 两个运输元字段；AccountID按Thrift query/body注解绑定，但实际用例以严格解析的原始query/body为准；反射不进入 Domain 或金融结果转换。Service 的原始 query/body 严格校验继续负责未知/重复字段、字符串/数字类型及错误 reason/field。直接 Service 查询通过显式类型分支读取生成字段，保留optional字段的nil/空值/false/0差异，不再做DTO→JSON→map→query往返。POST直接序列化生成请求一次（运输字段json:"-"），再进入同一严格正文校验；原始query/body存在时优先使用，不混合两套来源。去除ProtoReflect/protojson/Struct适配。

每次修改接口前先阅读本文，并按 IDL → Router/DTO → Controller → Service → Domain（如适用）→ Infra → Provider/Wire → Tests 顺序核验。生成工具版本见本节，运行依赖以 [go.mod](../go.mod) 为准。

## 7. 错误、测试与全局维护

- Service/Domain及HTTP适配直接使用共享pkg/errorx.Error（纯金融内核的pnl.Error由领域分类）。禁止再定义同字段requestError/apiError及Classification转接接口；固定状态码与错误信封集中在httpx，禁止按中文错误文本分类。
- 保留全部现有金融、故障和事务断言，不为重构修改金样例或删除测试。开发不要求机械增加单测，但原有检查必须通过。
- M1逐接口请求、setup和完整预期响应在 `testdata/contract/m1`；内存及MySQL HTTP复用tests/testutil执行器。接口行为修改时逐项核对预期来源，禁止用实际输出自动覆盖金样例；完整JSON比对只规范化已校验的request_id。报告见[M1接口验收](m1-api-acceptance.md)。
- 仓库级分层与构造约束集中在 `tests/architecture_test.go`，使用tests测试包，随 `go test ./...` 执行；不单独设置根目录architecture目录。
- Mapper 私有事务测试留原包；跨 HTTP/CSV/MySQL 测试位于 `tests/integration`，避免 Controller→Provider→Mapper 与内部测试构成导入环。测试造故障通过真实 SQL/测试连接完成，不在生产 Mapper 增加故障开关。
- 修改后执行 gofmt、Go 单测/竞态、vet/build、生成一致性、真实 MySQL 集成、既有性能预算及全新 Compose；记录实际执行范围。集成未提供 DSN 时明确失败，只清理本次创建的库/卷。
- 按业务组拆文件，不堆 utils/common，不新增提前占位的 M3 空包。新增接口同步更新 API/技术方案/验收说明；活动规范只以本文为准，历史报告标识当前路径。
- 保留用户未提交工作，不自动 commit。前端由用户单独实现，本仓库仅 API、CSV、离线/维护命令与 Compose。

## 8. 金融模型约束

金融公式唯一权威在requirements.md；这里规定边界，不再复制一套公式。

- 实际quantity、交易统计holding、资产PNL是三个不同概念，DTO/代码名必须区分。不能把旧版移动成本R/C改名后充当Zeng聚合结果。
- 买入费用不资本化到交易Bv，总费用在closing独立扣除；转出进入统计卖出；单资产不扣内部成交流J。旧T/J算法不再作为业务基线。
- 账户日收益率从汇总金额计算；累计率链接每天的率；ROI按总PNL/总买入估值；零/未知分母按需求分别返回0/null。
- 周期期初、OPENING申报成本、充提市值与交易申报值明确区分，不强制账户PNL等于交易PNL。
- M2按[D05](d05-multi-quote-allocation.md)固定整数权重全量分配期初/充提，先分配后过滤、先分桶计算再加总；不得复制全额期初或跨桶重新配对。多币种按规则启用，部署必须先完成004迁移及全部账户的显式规则重建；后续检查点等变更按[M2计划](m2-implementation-plan.md)显式迁移，M1冻结口径不变。
- 全部财务使用Decimal80位、HalfEven；输入普通小数、范围/精度明确。内部状态不从显示舍入值恢复；允许必要的受控舍入，拒绝非法运算/溢出/除零。
- 事件采用半开区间，估值价格可等于目标时刻。不得沿用v0.2“所有价格必须严格早于at”的旧断言。
- 缺价保持已知数量，依赖值null，不用0冒充未知；默认估值年龄是工程策略，不冒称原文唯一规定。

## 9. 事务、版本和运行

输入只追加修订；有效选择、幂等、规范化与候选校验由领域完成。Mapper拥有账户锁和事务，在锁内执行领域提供的纯内存回调；输入、投影与data_version/rules_version同事务发布，重复不增版本。RR快照一次取得一致状态；SQL事务、连接和框架Context不可穿过端口。

规则内容变更须新版本并显式验证/重建；普通重复导入不能修复投影。缺价返回null及issues，不能变0。API输出必须保留实际UTC区间/at、metric_basis、data_version/rules_version。CSV、HTTP、CLI遵守同一业务/身份基线。原限额、503阶段能力、健康/认证、退出和日志保密保持。

本仓库仅后端API、CSV、Compose，无内置前端/静态资源。M3才增加Kafka/WS/缓存/数仓实际适配，M4才签收多实例和最终负载；架构迁移不能冒充新增业务阶段完成。

## 10. 多计价币状态、指纹与入口规范

统一使用pnl.New及现有Engine，Offline/HTTP/维护通过原Wire Set装配；不保留NewReference、临时门禁或第二套计算器。policy缺席为M1/schema1；FIXED_WEIGHT_V1为多计价币/schema2。multi_quote随实际规则能力输出，incremental按v2规则及范围增量仓储能力输出（M1/完整回放后端为false）。业务路径、query/body账户载体、M1字段集合/金额/null保持。

每个新账户从创建起绑定完整rules_digest；002对旧行保留NULL，由人工核对目标规则并显式rebuild完成绑定。读取、导入和重试都验证账户发布版本/digest；空账户也不能跳过。同版本不同内容拒绝重建，必须新rules_version；rebuild不改变输入和data_version。状态损坏只能显式重建修复，不借重复导入修复。

Mapper拥有迁移及状态校验，001内容/校验和不可修改；Migrate逐项验证001/002/003/004的连续历史、全部checksum和dirty，普通请求不执行DDL。业务入口先在SQL事务外检查迁移就绪，再开始RR事务并锁账户；禁止为检查元数据提前打开事务的一致读视图，导致等锁后账户/输入读到不同版本。

schema2保存规则指纹、策略、各symbol成交原币quote/USDT换算/base诊断及独立分配流量累计；周期初始不写入累计流量。完整状态保存Decimal.String，不能从DTO的18位显示值恢复。M1和完整重建行使用当前版本，普通追加的未影响前缀允许旧版本并校验逐行摘要/规则；拒绝混合schema或缺失身份。M1/旧格式查询仍完整回放，新格式恢复最近数量状态；查询均保留全量摘要校验；普通追加范围读取/累计见[追加报告](append-incremental.md)，历史尾部优化已按[报告](historical-tail.md)实现，稀疏查询已按[报告](sparse-state-query.md)实现。

base费用按申报成交单价×quote事件USDT价；已结算quote_amount独立换算成交值，base市场诊断独立。先分桶再按base汇总matched/holding/PNL，摊薄成本不计入费用。CSV保留表头与JSON payload，通过真实REST，v2摘要/批次进度附带指纹；不得直连SQL或另写金融算法。

迁移、切换、验收证据和未完成项见[多计价币持久化与接口闭环](multi-quote-persistence.md)，金融公式继续以requirements.md为唯一权威。

## 11. 检查点与恢复约束

检查点扩展现有pnl/portfolio和MySQL Mapper，不另建通用恢复框架；MaintenanceService→PortfolioDomain.VerifyRecovery→RecoverySnapshot通过原Provider/Wire装配。新增维护CLI没有HTTP DTO或路由变更，IDL与生成产物必须保持一致。

旧checkpoint schema1和新checkpoint schema2均恢复projection schema2，使用完整Decimal.String；真实余额、分配累计、费用、日链接起点和价格来源不可混用。旧格式绑定同版本完整输入集，新格式以来源链/基点及追加边界证明跨版本复用，绑定account、规则和来源版本。输入、实际更新的结果/检查点及账户清单在同一账户锁/事务内发布，重复不修复派生数据。Mapper只核对结构及摘要，不执行金融计算；CheckpointDigest是纯JSON完整性摘要，架构检查仅允许这一例外。

恢复校验是只读显式维护：验证权威输入后，从最近可用点恢复并对照完整参考；无可信点明确回退。损坏/删除检查点不阻断现有HTTP完整回放路径，损坏权威输入和规则不匹配仍拒绝。旧库必须显式迁移至004；不自动回填或更改版本。incremental按v2规则及范围增量仓储能力输出（M1/完整回放后端为false）；普通追加范围读取按下节已实现，历史尾部已单独验收，稀疏查询已局部验收，M2本地后端验收已通过。

## 12. 普通追加的边界与发布格式

沿用现有Domain/Mapper，不增加调度框架、第二套计算器或镜像HTTP DTO。IAppendRepository只服务真实范围追加用例；Domain提供纯追加/完整回退回调，Mapper持有同一账户锁及RR事务，不暴露SQL。M1沿原Update路径；多计价币只有新身份、顺序与边界合格才使用AppendProjection。修订、撤回、补录选择安全点重算尾部；无安全点或坏点同锁完整回退；重复完整审计但不写入、不推进版本。

004不自动回填可信元数据；首次有效导入或显式重建建立v2发布格式。checkpoint schema2的source.base_version/data_version与INPUT_CHAIN_V1在完整审计时可由不可变记录data_version和canonical哈希重建。普通追加只读所需身份、最近检查点/直接前点、边界后有效事件和价格，绝不能为旧全局SHA读取全历史。

v2历史结果行保持旧版本，以逐行摘要、发布头/计数与已验证追加边界证明有效；完整重建重置摘要基点。M1的每行同版本/全局哈希约束不删。范围读取即时校验覆盖和全审计覆盖分别写清；查询/Ready/重复仍全量内容校验（来源链/完整金融复算另见显式维护）。内部ExecutionStats不进入DTO或正文，差分/性能测试记录真实返回行、处理事件、重算边界及写行数，EXPLAIN另证明索引范围。HTTP生成字段/14个操作保持，incremental按v2规则和范围写仓储支持声明，历史尾部局部已验，稀疏查询局部已验，M2本地后端验收已通过。

## 13. 历史更正边界

复用TailPlan/UpdateAppend/AppendProjection，不建新Service、Provider、作业框架或计算器。Domain决定事件<=D、价格<D的安全约束及有效修订覆盖；Mapper选择检查点、验证候选到当前头的连续来源链，并拥有尾部删除/CAS/发布事务。旧恢复点来源版本可小于账户版本，下一发布版本必须等于账户版本+1。

点前及种子日结果保持原字节/版本，种子检查点只重绑覆盖；点后删除数量必须匹配旧清单，失败和取消全部回滚。OPENING/起点变化或不可信链同锁完整回放；权威输入损坏拒绝。范围反修订查询使用PRIMARY身份索引，避免全账户重复扫描。M1、canonical、IDL及001–004保持；完整查询/Ready/重复审计保持，稀疏查询已验，incremental已按规则/仓储能力声明。详见[报告](historical-tail.md)。

## 14. 稀疏状态和查询补齐

稀疏只影响多计价币结果存储与金融回放起点，不改金融公式/IDL/Provider。projection_format=3为既有004字段新发布值；state_schema与checkpoint_schema仍2。新完整发布/显式rebuild采用3，旧2追加保持密集，重复不切换。不得篡改001–004或把格式号当作API版本/规则版本。

Mapper负责结构相等压缩、逐行/发布摘要、删除数量与同事务发布；不计算新金融公式。初始资产/币对完整行及逐日可信检查点保留。历史尾部删除数从验证后的旧链按同一结构相等规则推导，不再依赖日数×维度。忽略AsOf标签；仅资产边界估值issues的日期可在相等比较时忽略，成交诊断日期/费用/价格来源不可丢失。

Domain核对同一Snapshot的规则与初始维度；Engine从<=T最近精确数量接续原replayFrom，每个查询日重新value/链接，不能前填market_value/daily_pnl/cumulative rate。查询仍全量核对输入/存储行摘要，不宣称SQL只读查询尾部。Source摘要链完整审计及金融恢复对照仍由显式verify-recovery负责。保持M1、原错误/空值/窗口和每日输出；incremental按v2规则及范围增量仓储能力输出（M1/完整回放后端为false），M2本地后端已统一验收。

## 15. M2验收后的能力与校验边界

M2本地后端结论以[统一报告](m2-acceptance.md)为准。IPortfolioDomain.SupportsIncremental依据既有规则和IAppendRepository能力判断；ConfigService直接消费该方法并填写已有生成Capabilities.Incremental字段。不新增IDL字段、配置开关、Provider容器或请求级适配；默认M1和无范围写仓储保持false，v2+MySQL为true。capability描述支持，不代表当前所有账户就绪或每次均走增量；Ready/账户规则及初始化检查继续生效。

普通追加/历史尾部仍按实际边界选择范围或安全完整回退，能力标志不驱动算法切换。查询/Ready/重复继续核对全部账户输入和已存结果的内容摘要、数量、版本范围及发布头；它们不等同完整金融复算、逐日检查点验证或INPUT_CHAIN_V1来源重建。canonical不含创建时间/发布版本；版本范围合法并不证明其来源分组未变。verify-recovery的verified可在完整回放成功时为true，可信恢复必须同时full_replay=false并核对rejected/recovered_from；不隐式修复输入/派生状态。

v2查询只验证逐行/发布摘要，不再计算丢弃的M1全局投影SHA；M1全局哈希原流程保持。所有public字段保持，唯一当前协议变化为真实增量仓储下的v2 config.capabilities.incremental=false→true。冻结金融JSON、canonical和001–004不改；历史序列化fixture的后端不支持范围写时仍false。
