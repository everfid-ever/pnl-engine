# architecture-v1 统一架构重构报告

日期：2026-12-10 · 主模板：psych-core-api · 金融/API：v0.3 · rules_version：zeng-pnl-v1

## 1. 结果与范围

已按U01–U06完成统一规范、目录、Application接口、DTO转换、Provider装配、代码迁移和回归。原工作区尚未提交的Service文件整理及文档已作为输入基线保留并迁移；未自动提交或修改Git索引。工程规范见[Agents](Agents.md)，目标目录和步骤见[重构计划](refactoring-plan.md)。

本次改变工程边界，不新增M2–M4业务、不关闭D05，也不恢复内置前端。现有API、CSV、三命令、配置和Compose继续可运行。采用单一Provider显式构造图，不增加Wire/Hertz/IDL或新的运行依赖。

## 2. 实际落点

| 原职责 | 当前位置 | 迁移内容 |
|---|---|---|
| HTTP入口/协议 | [Controller](../biz/adaptor/controller/pnlapi/api.go)、[路由定义](../biz/adaptor/router/router.go) | 按accounts/configuration/inputs/history/analysis组织，集中协议/认证/错误；只消费应用接口与DTO |
| 应用用例 | [应用服务](../biz/application/service/service.go) | Account、Config、Ingest、Analysis、Maintenance、Offline均有接口/实现与编译期断言 |
| 传输模型 | [DTO](../biz/application/dto/analysis.go)、[显式转换](../biz/application/convert/analysis.go) | 独立结构与字符串Decimal，按输入/配置/分析/应用元数据组织，不别名或嵌入领域结果 |
| 原Service领域职责 | [PortfolioDomain](../biz/domain/portfolio/domain.go)、[Repository](../biz/domain/portfolio/repository.go) | 修订、规范化、快照、发布和查询在领域，应用服务负责转换和入口 |
| 纯计算 | [pnl](../biz/domain/pnl/analyze.go)、[ICalculator](../biz/domain/pnl/calculator.go) | 八个原生产金融文件字节不变，增加计算器接口 |
| 持久化 | [MySQL Mapper](../biz/infra/mapper/mysql/store.go) | 原SQL/行模型/锁/事务/迁移及全套真实集成测试迁移，实现金融领域消费方接口 |
| 配置/装配 | [conf](../biz/conf/config.go)、[Provider](../provider/provider.go) | 配置校验归conf，服务/维护/离线入口统一经Provider构造并清理资源 |
| CSV/共享辅助 | [CSV](../biz/adaptor/csvimport/import.go)、[JSON](../pkg/jsonstrict/json.go)、[错误](../pkg/errorx/error.go)、[Token语法](../pkg/authn/token.go) | 复用原行为，禁止第二条直写SQL或认证规则路径 |
| 可执行约束 | [架构测试](../architecture/architecture_test.go) | Controller/DTO/Domain依赖、别名、反查Provider、Mapper计算和数据库构造边界 |

Mapper拥有数据库行、投影清单和SQL对象；既有state/canonical属于发布过的内部精确序列化协议，保留结构与哈希。领域类型中的既有JSON定义不作为外部API入口：HTTP和CLI完整报告现在都序列化独立DTO。

## 3. 行为等价证据

迁移前先捕获28组API完整响应，包含配置、认证/健康、空账户、G各指标/资产/币对/历史、重复、错误、更正、旧分页版本及阶段stream。迁移后由[TestFrozenAPIContract](../biz/adaptor/controller/pnlapi/contract_test.go)比较状态、Content-Type/Cache-Control及JSON所有字段。仅移除每次生成的request_id，业务值、创建时钟（固定测试时钟）、数组顺序、版本和null均保留。金样例见[api-v0.3.json](../testdata/contract/api-v0.3.json)，不由新DTO转换器生成预期。

[TestFrozenCLIReports](../cmd/pnl-cli/contract_test.go)对迁移前的[五组完整CLI金样例](../testdata/contract/cli-v0.3.json)逐字段对比：G、G更正、费用、买卖交错、充提，全部一致。没有只比较最终PNL或依赖报告中有限expected字段来声称完整等价。

八个纯金融生产源码（decimal/types/rules/input/balance/analyze/trade/projection）迁移前后字节一致；原规则文件、go.mod/go.sum、schema.sql、001迁移、canonical六组字节/哈希、Dockerfile、Compose及金融fixtures保持。现有命名测试全部保留，仅调整包/路径/应用入口；未删除故障断言或改变精度预期。

## 4. 已执行检查

```bash
go fmt ./...
go test ./...
go test -race ./...
go vet ./...
go vet -tags=integration,performance ./biz/infra/mapper/mysql
go build ./cmd/...
go test -race -tags=integration ./biz/infra/mapper/mysql -count=1 -v -timeout=120s
go test -tags=integration,performance ./biz/infra/mapper/mysql -run TestM1Performance -count=1 -v -timeout=5m
```

以上检查通过。真实MySQL8.4.7覆盖CSV→HTTP→Application→Domain→Mapper，幂等、更正、500成功/501失败、BOM/多行、dirty迁移、RR快照、原子回滚、并发、损坏拒绝与重建、丢失提交响应、等待锁取消等原有场景。测试只创建/删除独立随机pnl_test_库，未使用已有开发数据。

全新隔离Compose从空卷构建：数据库健康→显式迁移→Provider启动HTTP并ready；UID65532，14 REST、csv=true、web=false，旧页面无HTML，认证保留。G=9/版本2，重跑duplicates=2不增版本，更正=14/版本3；缺价期间40、累计率null；应用重启保持结果；pnl-db rebuild经新维护服务保持版本3；日志未含测试凭据。证据见[refactoring-compose.json](evidence/refactoring-compose.json)。

## 5. 本次性能边界

沿用原M1预先声明的1000/10000物理记录预算与512MiB进程RSS上限，未降低目标。新应用/DTO链路的本次结果：

| 物理事件 | CSV→HTTP→SQL | summary中位数 | trade中位数 | 参考全计算 | 累积进程峰值RSS |
|---|---:|---:|---:|---:|---:|
| 1000 | 411.325ms | 9.656ms | 9.428ms | 2.274ms | 24.89MiB |
| 10000 | 4116.205ms | 62.596ms | 62.567ms | 21.932ms | 59.83MiB |

金额/费用/PT/余额/版本和重复导入均通过原独立预期，全部M1预算通过。原始数据见[refactoring-performance.json](evidence/refactoring-performance.json)。环境Go1.25.5/darwin/arm64、10逻辑CPU、MySQL8.4.7；查询为3次中位数，导入包含CSV适配/真实HTTP/SQL，不包含独立CLI进程启动/磁盘读取。RSS是含测试客户端/服务/驱动/fixture/参考计算的同一Go进程累计峰值，不含MySQL VM/浏览器，不是生产服务单独RSS，也不是M4 SLO。

## 6. 完成边界

U01–U06是本次结构迁移，不代表项目最终对齐。独立前端、D05及M2–M4仍按原计划实施。原P07性能/验收证据保留历史范围，本报告提供本次新链路的证据；没有以目录迁移代替原业务或系统验收。
