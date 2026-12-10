# 按 psych-core-api Agents 重构的计划与目标目录

日期：2026-12-11 · architecture-v2 · 金融v0.3不变；HTTP v0.4按业务/用例与账户载体迁移

## 1. 重构目标

上一版只沿用目录、却排除了原规范明确要求的 Hertz/IDL/Wire、Provider.Get 与生成 Req/Resp，并额外复制 DTO，不能视为按模板实现。本轮逐项纠正，以 [Agents](Agents.md) 为唯一工程规范。用户后续明确要求 IDL 使用 inno-agent 的业务拆分 Thrift；分层/装配仍按 psych-core-api 统一规范。基线为本地 pnl-engine `0b7b9a9` 及开始时未提交的 router.go 格式整理；保留该修改。

## 2. 目标目录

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
tests/testutil/                   # 仅测试：显式服务装配与单例fixture隔离
tests/architecture_test.go        # 分层与构造约束，随 go test ./... 执行
scripts/check_generated.py        # 只读核验：复制后执行相同的 make update
Makefile                          # 直接 hz update / wire / check-generated / check
```

Service 按业务组定义接口与 Wire Set，不为每个方法建空包。Domain 按已有归属/复用规则决定，不机械要求每个 CRUD 多一层。领域精确状态真实跨离线、持久化和 HTTP 复用，保留其业务值对象；HTTP 输出为生成 DTO。

## 3. 实施步骤

| 步骤 | 变更 | 验证门槛 |
|---|---|---|
| R01 对照基线 | 全文核对原 Agents；冻结工作树、金样例、规则和 SQL | 金融与响应预期不变，路径/账户参数按用户授权迁移，保留用户未提交修改 |
| R02 IDL/Hertz | 按业务模型/*_svc.thrift 与 api.thrift 聚合定义 12 个业务 RPC；真实生成分包 DTO/Router；完成薄 Controller | make check-generated 一致，固定协议自定义入口保持 |
| R03 Service/Domain | 直接使用生成 Req/Resp；删除镜像 DTO/convert；字段注入与 Wire Set | Controller 无业务逻辑，金融规则仍归已有 Domain |
| R04 Provider/Wire/httpx | 真实生成 wire_gen，集中错误/序列化；启动/维护/离线统一装配 | 无反向 Service/Domain Get，无手工伪造生成 |
| R05 文档和测试位置 | 全局规范一致；端到端测试独立，保留全部断言 | 不存在旧规范和失效代码链接 |
| R06 真实回归与落地 | 竞态/vet/build、完整 API/CLI 金样例、MySQL/Compose、性能 | 无未解释差异，生成可复现，实际工作树与验证版本一致 |

### Provider精简补充（2026-12-11）

1. 保留根目录Provider/Wire，移除重复Services/IAPIService、FromServices与请求上下文容器。
2. Controller和就绪检查统一 `provider.Get().<Feature>Service`；HTTP入口先Wire构造、注册cleanup、Init，再监听。
3. 维护/离线入口直接使用生成构造函数；删除New/NewMaintenance/NewOffline、Close、规则转发等包装。
4. 测试fixture自持显式装配和互斥隔离，不在生产保留测试分支；所有既有断言和金样例保留。
5. 再生Wire，执行生成一致性、竞态/静态/编译、MySQL/Compose及原性能预算，记录实际结果。

## 4. 行为冻结

费用独立扣除、真实余额/统计 holding、单资产不减 J、日链接收益、UTC 半开区间、选价时点、Decimal80/HalfEven/显示18位、未知 null、PT 子集、输入只追加修订、幂等版本、原子发布、RR 一致快照均不变。

API路径和account_id位置按v0.4更新；Bearer、request_id、错误码/reason/field、401/404/503、健康、正文/批次/日期/分页限额、字符串数值/空数组保持；SQL 迁移和状态/canonical 字节不变。CSV/CLI 的命令、flag、环境和输出保持。Compose 依赖顺序、非 root 与数据卷保持。前端独立，D05/M2–M4 不在本次范围。

## 5. 完成证据

各步骤实际结果、生成检查及真实组件回归见 [重构报告](refactoring-report.md)。未经执行的检查不写 PASS，历史 M1 性能证据不代替本轮测量。
