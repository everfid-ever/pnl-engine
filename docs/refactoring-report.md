# pnl-engine Provider精简报告

日期：2026-12-11 · architecture-v2 · HTTP v0.4 · 金融v0.3 / zeng-pnl-v1

## 1. 最终结构

保留根目录provider独立包，按本地psych-core-api/docs/Agents.md的Provider/Wire规范统一获取方式：Controller与就绪检查使用 `provider.Get().<Feature>Service`。ApplicationSet直接汇总各业务ServiceSet，Provider直接持有具体业务Service接口。

已删除重复Services/IAPIService聚合、service.New测试装配入口、未使用Error别名、Get(ctx)/WithContext/FromServices请求级适配、NewWithProvider，以及New/NewMaintenance/NewOffline、Maintenance/Close和规则转发包装。原service/service.go随聚合移除，不再保留空文件。

HTTP入口直接调用Wire生成的NewProvider，检查error、defer cleanup后Init进程Provider，再创建适配器并监听。就绪检查访问ConfigService；维护命令直接使用p.MaintenanceService，离线命令直接调用生成的NewOfflineService。默认规则/校验直接使用pnl领域入口；Wire实际消费的规则、限额、时钟构造依赖保留。

与模板相同采用进程Provider；本项目Init接收已生成的图，以保持cmd对启动配置、连接超时和cleanup的显式控制。原子发布与未初始化检查保留，生产只在开始处理请求前初始化一次，不在请求中替换。完整规则见[Agents](Agents.md)，目标结构见[重构计划](refactoring-plan.md)。

## 2. 测试隔离与边界

测试装配集中在tests/testutil，显式构造各业务Service，不提供第二套生产容器。既有内存/SQL测试需要在同一进程运行不同规则的服务器时，fixture Handler在互斥锁内选择对应Provider并执行整次请求；原有不同版本就绪、损坏、重建、重启和错误保密断言保留。

该测试隔离不进入生产请求链。架构检查阻止生产导入tests包、携带上下文调用Get或在请求层Init。fixture串行化不代表生产并发能力证明；生产实例按进程隔离，后续多实例/负载仍按M4验收。

## 3. 行为保持

本轮113个领域、存储、配置、IDL、生成DTO/Router、CSV客户端、httpx、依赖、SQL、Docker/Compose和金融Service文件逐字节不变。HTTP业务路径、account_id载体、Bearer、状态码/错误信封、request_id、限额、字符串金额、null与空数组保持。资源清理改为直接使用Wire返回的cleanup，构造失败仍清理已创建Mapper。

原101个命名测试全部保留。[28组完整HTTP响应](../testdata/contract/api-v0.3.json)、[5组CLI报告](../testdata/contract/cli-v0.3.json)、canonical-v1和全部金融fixture未改写或重采。Decimal80/HalfEven、显示精度18、修订/幂等、账户隔离、原子发布、估值边界与缺价处理保持。

## 4. 实际验证

```bash
make update
make check-generated
make wire
go test -race ./...
go vet ./...
go vet -tags=integration,performance ./biz/infra/mapper/mysql ./tests/integration
go build ./cmd/...
go test -race -tags=integration ./biz/infra/mapper/mysql ./tests/integration -count=1 -timeout=120s
go test -tags=integration,performance ./tests/integration -run TestM1Performance -count=1 -timeout=5m
```

以上检查通过。Wire真实再生，原生hz update与只读生成检查一致。首次受限执行因测试监听端口被禁止而失败，允许本地测试端口后完整竞态检查通过。

真实MySQL8.4.7与全新隔离Compose验证实际HTTP启动、显式迁移、维护重建、CSV、认证、旧路径404、非root UID65532、G=9/版本2、重试不增版本、更正=14/版本3、缺价期间PNL=40且累计率null、重启保持结果及凭据不进入日志。

| 物理事件 | CSV→HTTP→SQL | summary中位数 | trade中位数 | 累积进程峰值RSS |
|---|---:|---:|---:|---:|
| 1000 | 546.920ms | 10.586ms | 10.374ms | 35.19MiB |
| 10000 | 4499.765ms | 65.049ms | 65.735ms | 73.22MiB |

沿用原M1预算及512MiB RSS上限，全部通过。查询为3次中位数；RSS包含Go测试进程内客户端、服务、SQL驱动、fixture和参考计算，不含MySQL VM。本轮MySQL集成和性能检查使用同一专用MySQL容器内不同随机数据库，可能存在负载竞争；这些数字是本地M1回归证据，不能代替M4 SLO。

保留清单、命名测试、工具版本、Compose与性能原始结果见[Provider精简证据](evidence/provider-simplification.json)。先前[接口路径迁移](api-path-migration.md)、[路径验证证据](evidence/api-path-migration.json)及[Thrift迁移证据](evidence/thrift-migration.json)保留历史范围和结果，当前规范以Agents为准。

## 5. 范围

保留用户既有工作和删除，不修改Git索引、不自动commit。前端继续独立；本次装配精简不改变金融基线，不代表D05、M2–M4或最终项目验收完成。

## 6. 架构检查归入tests

分层和构造约束测试迁到 `tests/architecture_test.go`，包名改为tests，删除根目录architecture目录。测试函数、全部断言及相对仓库根目录的定位保持不变；常规 `go test ./...` 继续发现并执行TestArchitectureBoundaries。本次只调整测试位置和目录说明，生产代码、API与金融规则不变。


## DTO组装可读性整理（2026-12-12）

基线feff33b，调整仅限Application Service和工程规范。持仓、每日、交易、占比、摘要、BTC基准、账户及事件载荷在所属用例直接组装生成DTO；列表循环内填字段。删除单项/列表串联转换，presentation从24个函数减至7个；保留金额显示/首错收集、UTC、字符串指针、费用/问题列表和两处复用的base诊断处理。另移除accountDTO、versionMeta、uintString三处薄包装，写元数据不再通过临时ReadMeta转发。交易scope在构造时选择asset/symbol，省去事后清空的第二轮遍历。

没有引入泛型/反射映射器或新包。nil与空集合、字符串金额/显式null、可选字段省略、18位显示与错误处理保持；IDL/生成DTO/Router、金融Domain、canonical、规则、SQL迁移和全部testdata逐字节不变。[全局规范](Agents.md)新增DTO组装/函数拆分规则。

最终实际仓库make update、make wire、make check-generated、go test -race ./...、vet、build通过；真实MySQL两包669测试/子测试通过。M1内存/SQL各107例、v2共39例完整请求/响应摘要与本轮前一致，未修改任何golden。全部原1k/10k、追加/历史/365日查询性能预算及标准Dockerfile全新Compose的M1/v2/恢复/追加/历史/稀疏与重启闭环通过；只清理本次独立资源，未自动commit。[本轮完整证据](evidence/dto-readability.json)。历史M2验收结论不因本次结构整理改变。


## 请求适配与错误处理精简（2026-12-12）

基线5ead47a。删除Service/requestError、httpcompat/apiError、httpx/apiError三个重复结构，HTTP响应只分类共享errorx.Error和取消/超时，不再需要Classification接口。业务错误的code/reason/field/event_id及首个校验错误顺序保持，金融内核pnl.Error的领域分类仍保留。

移除cloneRules、httpcompat.ValidateToken、API.write薄包装，调用已有公共实现；维护Service重建直接返回Domain结果，保留Service/Provider/Wire边界。filter直接接收对应正则，去掉asset/symbol/event字符串分派。

查询有原始query时只解析该来源；直接Service调用在一个显式类型分支中读取生成请求字段，保留optional的缺席/空字符串/false/0和有符号分页、无符号版本边界。删除DTO→JSON→map→query编解码往返；POST有原始body时保持原文，无原文则直接序列化生成请求一次，运输字段由既有json:"-"排除，再复用严格正文/业务校验。HTTP绑定及原始输入的重复/未知键、金额字符串、JSON null和账户载体限制保持；没有新增镜像DTO、反射/泛型转换器、包、IDL字段或路由。

新增23组HTTP与直接Service完整响应对照，先在原实现通过，再随最终仓库竞态回归通过；覆盖七类查询、有效和非法日期/筛选/mode、分页边界、原始参数优先、重复/未知参数、创建、空与null批次。既有M1内存/MySQL各107例、v2共39例完整请求/响应摘要与本轮前逐项一致，不改golden。最终生成一致性、竞态/vet/build、真实MySQL两包669测试/子测试、全部原性能预算及标准Dockerfile全新Compose（M1/v2/恢复/追加/历史/稀疏/重启）通过。[完整证据](evidence/request-error-simplification.json)。仅清理本次独立资源，未自动提交；M2金融/验收结论保持。
